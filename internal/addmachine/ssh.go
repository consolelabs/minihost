package addmachine

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"net/netip"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/consolelabs/minihost/internal/gate"
)

const (
	sshBin    = "/usr/bin/ssh"
	maxAnswer = 512 << 10
	maxErrors = 16 << 10
)

// quoted is a path as one word in an option of ssh.
func quoted(path string) string { return `"` + strings.ReplaceAll(path, "%", "%%") + `"` }

// args are the words for ssh. The SSH settings of the person count for nothing: no file is read, nothing is forwarded, no other
// connection is used, and the host key stands in a file of our own. ssh gets the address that was checked, never the name.
func (e *Env) args(id string, a address, ip netip.Addr, more ...string) []string {
	args := []string{"-F", "none", "-T",
		"-o", "HostKeyAlias=" + id, "-o", "UserKnownHostsFile=" + quoted(e.hostsPath(id)), "-o", "GlobalKnownHostsFile=/dev/null", "-o", "UpdateHostKeys=no",
		"-o", "ForwardAgent=no", "-o", "ForwardX11=no", "-o", "ClearAllForwardings=yes", "-o", "PermitLocalCommand=no",
		"-o", "ProxyCommand=none", "-o", "ControlMaster=no", "-o", "ControlPath=none",
		"-o", "ConnectionAttempts=1", "-o", "Port=" + strconv.Itoa(a.Port), "-l", a.User}
	return append(append(args, more...), "--", ip.Unmap().String())
}

// capped keeps the first bytes and ends the copy when more come.
type capped struct {
	bytes.Buffer
	max    int
	isOver bool
}

func (c *capped) Write(p []byte) (int, error) {
	if c.Len()+len(p) > c.max {
		c.isOver = true
		return 0, errors.New("the answer is too large")
	}
	return c.Buffer.Write(p)
}

// result is what one call of ssh gave.
type result struct {
	out, err         string
	code             int
	timedOut, isOver bool
}

// readArgs are the words for a read: our key and no other one, nobody is asked, and only the host key that we know.
func (e *Env) readArgs(id string, a address, ip netip.Addr, mark string) []string {
	return append(e.args(id, a, ip,
		"-o", "BatchMode=yes", "-o", "IdentitiesOnly=yes", "-o", "IdentityFile="+quoted(e.keyPath(id)), "-o", "IdentityAgent=none",
		"-o", "PreferredAuthentications=publickey", "-o", "StrictHostKeyChecking=yes", "-o", "LogLevel=ERROR",
		"-o", "ConnectTimeout=3", "-o", "ServerAliveInterval=2", "-o", "ServerAliveCountMax=1"), "echo", mark)
}

// read connects with our key and no other one, and asks for a harmless command that is not the script.
// A machine that holds the key to the script answers with the script all the same. So each read also proves that the key is held.
func (e *Env) read(ctx context.Context, id string, a address, ip netip.Addr) (res result, mark string) {
	random := make([]byte, 8)
	_, _ = rand.Read(random) // it never fails
	mark = "minihost-" + hex.EncodeToString(random)
	args := e.readArgs(id, a, ip, mark)
	if gate.Cmd(ctx, e.Cfg, e.Run, sshBin, args...) != nil {
		return result{code: -1, err: Barred}, mark
	}
	cmd := exec.CommandContext(ctx, sshBin, args...)
	cmd.Env = []string{"HOME=" + e.Home, "PATH=/usr/bin:/bin", "LANG=C", "SSH_ASKPASS_REQUIRE=never"}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	out, errs := &capped{max: maxAnswer}, &capped{max: maxErrors}
	cmd.Stdout, cmd.Stderr = out, errs
	_ = cmd.Run()
	code := -1
	if cmd.ProcessState != nil {
		code = cmd.ProcessState.ExitCode()
	}
	return result{out: out.String(), err: errs.String(), code: code, timedOut: ctx.Err() != nil, isOver: out.isOver}, mark
}

// install runs our text once on the other machine, over a connection that the person opens in Terminal: ssh itself shows the host key
// and asks for the password. It stays in the group of Terminal, else ssh could not ask. It uses the usual keys and the agent of the person.
func (e *Env) install(ctx context.Context, id string, a address, ip netip.Addr, key string, screen io.Writer) result {
	more := append([]string{"-o", "StrictHostKeyChecking=ask", "-o", "ConnectTimeout=10", "-o", "ServerAliveInterval=5", "-o", "ServerAliveCountMax=3"}, e.installArgs...)
	args := append(e.args(id, a, ip, more...), "sh")
	if gate.Cmd(ctx, e.Cfg, e.Run, sshBin, args...) != nil {
		return result{code: -1, err: Barred}
	}
	cmd := exec.CommandContext(ctx, sshBin, args...)
	cmd.Env = []string{"HOME=" + e.Home, "PATH=/usr/bin:/bin", "TERM=" + os.Getenv("TERM"), "SSH_AUTH_SOCK=" + os.Getenv("SSH_AUTH_SOCK")}
	cmd.WaitDelay = time.Second
	out, errs := &capped{max: maxErrors}, &capped{max: maxErrors}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = strings.NewReader(installer(key)), out, io.MultiWriter(screen, errs)
	_ = cmd.Run()
	code := -1
	if cmd.ProcessState != nil {
		code = cmd.ProcessState.ExitCode()
	}
	return result{out: out.String(), err: errs.String(), code: code, timedOut: ctx.Err() != nil}
}

// sshFailure says why ssh itself gave up. It uses exit code 255 for that.
func sshFailure(stderr string) string {
	low := strings.ToLower(stderr)
	has := func(texts ...string) bool {
		for _, t := range texts {
			if strings.Contains(low, t) {
				return true
			}
		}
		return false
	}
	switch {
	case stderr == Barred:
		return Barred
	case has("host identification has changed", "host key verification failed", "host key is known for"):
		return HostChanged
	case has("permission denied", "too many authentication failures", "no more authentication methods"):
		return Refused
	}
	return NoAnswer
}

// judge reads the answer to one read: Ready, ScriptOld, or what is wrong. body is the part after the first line.
func judge(res result, mark string) (state, kind, body string) {
	head, body, _ := strings.Cut(res.out, "\n")
	switch m := headRe.FindStringSubmatch(head); {
	case strings.Contains(res.out, mark): // the machine did what we asked for
		return NotHeld, "", ""
	case res.isOver:
		return BadAnswer, "", ""
	case res.timedOut:
		return NoAnswer, "", ""
	case res.code == 255 || res.code == -1:
		return sshFailure(res.err), "", ""
	case res.out == "" && res.code != 0:
		return ScriptGone, "", ""
	case m == nil:
		return ScriptChanged, "", ""
	case m[1] == sum(lookMac):
		state, kind = Ready, "mac"
	case m[1] == sum(lookLinux):
		state, kind = Ready, "linux"
	case oldSums[m[1]] != "":
		state, kind = ScriptOld, oldSums[m[1]]
	default:
		return ScriptChanged, "", ""
	}
	if !strings.HasSuffix(body, "\n== end\n") {
		return BadAnswer, kind, ""
	}
	return state, kind, body
}
