package addmachine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/gate"
	"github.com/consolelabs/minihost/internal/testenv"
)

// silent answers nothing, so no program of this Mac is asked.
type silent struct{}

func (silent) Run(context.Context, string, ...string) gate.CmdResult {
	return gate.CmdResult{ExitCode: 1, Err: errors.New("not here")}
}

// there is a throwaway SSH server on 127.0.0.1. It runs as this user, and its home, its keys and its settings are in a temp folder.
type there struct {
	home, hostKey, key string
	at                 address
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte(text), 0o600)); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func newKey(t *testing.T, path string) (public string) {
	t.Helper()
	if out, err := exec.Command(keygenBin, "-q", "-t", "ed25519", "-N", "", "-C", "test", "-f", path).CombinedOutput(); err != nil {
		t.Skipf("ssh-keygen does not work here: %s", out)
	}
	return strings.TrimSpace(read(t, path+".pub"))
}

func (s there) installArgs() []string {
	return []string{"-o", "BatchMode=yes", "-o", "IdentitiesOnly=yes", "-o", "IdentityFile=" + quoted(s.key), "-o", "IdentityAgent=none"}
}

// startServer starts the server and stops it with the test. It skips where sshd is missing, or where a login does not land in the temp home.
func startServer(t *testing.T) there {
	t.Helper()
	const sshd = "/usr/sbin/sshd"
	if _, err := os.Stat(sshd); err != nil {
		t.Skip("no " + sshd + " here, so nothing is tried against a real SSH server")
	}
	me, err := user.Current()
	if err != nil || me.Uid == "0" {
		t.Skip("this test never runs a server as root")
	}
	dir := t.TempDir()
	s := there{home: filepath.Join(dir, "home"), key: filepath.Join(dir, "person")}
	s.hostKey = newKey(t, filepath.Join(dir, "host"))
	write(t, filepath.Join(s.home, ".ssh/authorized_keys"), newKey(t, s.key)+"\n")
	// sshd starts in the home folder that the system knows for this user. These two files go to the temp home first.
	write(t, filepath.Join(s.home, ".zshenv"), "cd \"$HOME\"\n")
	write(t, filepath.Join(s.home, "bash-env"), "cd \"$HOME\"\n")
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s.at = address{User: me.Username, Host: "kitchen-mac", Port: free.Addr().(*net.TCPAddr).Port}
	free.Close()
	write(t, filepath.Join(dir, "conf"), strings.Join([]string{
		"ListenAddress 127.0.0.1:" + strconv.Itoa(s.at.Port), "HostKey " + filepath.Join(dir, "host"), "PidFile none",
		"AuthorizedKeysFile " + filepath.Join(s.home, ".ssh/authorized_keys"), "StrictModes no", "UsePAM no", "PasswordAuthentication no",
		"KbdInteractiveAuthentication no", "PermitUserRC no", "SetEnv HOME=" + s.home + " BASH_ENV=" + filepath.Join(s.home, "bash-env"), ""}, "\n"))
	var log bytes.Buffer
	// The shell waits for the end of its input, then it stops the server. That end also comes when the test is killed.
	cmd := testenv.Shell("sh", s.home, sshd+` -D -e -f "`+filepath.Join(dir, "conf")+`" & read -r _; kill $!; wait`)
	cmd.Stderr = &log
	alive, err := cmd.StdinPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		t.Skipf("sshd does not start: %v", err)
	}
	t.Cleanup(func() {
		_ = alive.Close()
		_ = cmd.Wait()
		if t.Failed() {
			t.Log(log.String())
		}
	})
	// The safety check. Before anything of Mini Host runs there, a harmless command has to say that it is in the temp home.
	var out []byte
	for range 50 {
		args := append([]string{"-F", "none", "-T", "-o", "StrictHostKeyChecking=no", "-o", "UserKnownHostsFile=/dev/null", "-o", "GlobalKnownHostsFile=/dev/null", "-o", "LogLevel=ERROR", "-o", "Port=" + strconv.Itoa(s.at.Port)}, s.installArgs()...)
		if out, err = exec.Command(sshBin, append(args, "-l", me.Username, "--", "127.0.0.1", `pwd -P; cd "$HOME" && pwd -P`)...).Output(); err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	real, _ := filepath.EvalSymlinks(s.home)
	if string(out) != real+"\n"+real+"\n" {
		t.Skipf("a login on the throwaway server does not land in the temp home, so nothing is tried there (%v)", err)
	}
	return s
}

// here is this Mac, with a made-up home. The person has accepted the host key of the server already, as ssh would ask in Terminal.
func (s there) here(t *testing.T) *Env {
	t.Helper()
	e := New(config.BuiltIn("noa"), silent{}, t.TempDir())
	e.lookup = func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
	}
	e.installArgs = s.installArgs()
	e.readLimit = 20 * time.Second // a machine that runs all tests at once is slow
	write(t, e.hostsPath("kitchen-mac"), "kitchen-mac "+s.hostKey+"\n")
	return e
}

func (s there) keys() string { return filepath.Join(s.home, ".ssh/authorized_keys") }

func add(t *testing.T, e *Env, s there) string {
	t.Helper()
	var out bytes.Buffer
	if code := e.Add(t.Context(), s.at.String(), "Kitchen Mac", &out, &out); code != 0 {
		t.Fatalf("exit %d: %s", code, out.String())
	}
	return out.String()
}

func check(t *testing.T, e *Env, want string) Checked {
	t.Helper()
	c, err := e.Check(t.Context(), "kitchen-mac")
	if err != nil || c.State != want {
		t.Fatalf("the check says %+v, %v, want %s", c, err, want)
	}
	return c
}

// The whole way against a real SSH server: add, add again, try to do more, read, forget.
func TestAddOnARealServer(t *testing.T) {
	t.Parallel()
	s := startServer(t)
	e := s.here(t)
	const secret = "hunter2-of-noa"
	write(t, filepath.Join(s.home, "Library/LaunchAgents/sync.plist"), `<?xml version="1.0"?><plist version="1.0"><dict><key>Label</key><string>com.noa.never-loaded</string>
<key>ProgramArguments</key><array><string>/bin/echo</string><string>`+secret+`</string></array><key>StartInterval</key><integer>60</integer></dict></plist>`)
	person := strings.TrimSuffix(read(t, s.keys()), "\n")
	write(t, s.keys(), person) // no end of the last line
	busy := exec.Command("/bin/sleep", "98765")
	if err := busy.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = busy.Process.Kill(); _ = busy.Wait() }()

	if out := add(t, e, s); !strings.Contains(out, "is new") || !strings.Contains(out, "minihost add forget kitchen-mac") {
		t.Errorf("the first run says: %s", out)
	}
	first := read(t, s.keys())
	public := strings.Join(strings.Fields(read(t, e.keyPath("kitchen-mac")+".pub"))[:2], " ")
	if want := person + "\nrestrict,command=\"sh .minihost/look.sh\" " + public + " minihost\n"; first != want {
		t.Errorf("authorized_keys is %q, want %q", first, want)
	}
	if out := add(t, e, s); !strings.Contains(out, "was right already") || read(t, s.keys()) != first {
		t.Errorf("a second run changes the line: %s", out)
	}
	for path, mode := range map[string]os.FileMode{
		s.keys(): 0o600, filepath.Join(s.home, ".ssh"): 0o700, filepath.Join(s.home, ".minihost"): 0o700, filepath.Join(s.home, ".minihost/look.sh"): 0o600,
		filepath.Join(e.Home, ".ssh"): 0o700, e.keyPath("kitchen-mac"): 0o600, e.dir(): 0o700, filepath.Join(e.dir(), "kitchen-mac.json"): 0o600,
	} {
		if st, err := os.Stat(path); err != nil || st.Mode().Perm() != mode {
			t.Errorf("%s: %v, %v, want %v", filepath.Base(path), st.Mode().Perm(), err, mode)
		}
	}
	kind := e.load("kitchen-mac").Kind
	if read(t, filepath.Join(s.home, ".minihost/look.sh")) != Script(kind) {
		t.Error("another script was put there than the one that `add script` prints")
	}

	// The key asks for another command, and gets the script.
	ip := netip.MustParseAddr("127.0.0.1")
	res, mark := e.read(t.Context(), "kitchen-mac", s.at, ip)
	if state, _, _ := judge(res, mark); state != Ready || strings.Contains(res.out, mark) || !strings.HasPrefix(res.out, "look.sh 1 ") {
		t.Errorf("another command gives %s: %.200s %s", state, res.out, res.err)
	}
	for _, text := range []string{"98765", secret} {
		if strings.Contains(res.out, text) {
			t.Errorf("the answer has %q, which stands in the words of a program", text)
		}
	}
	if !strings.Contains(res.out, "sleep") {
		t.Error("the program itself is not in the answer")
	}

	if c := check(t, e, Ready); c.Name != "Kitchen Mac" || c.Kind != kind || c.Target != s.at.String() || c.Undo != "" {
		t.Errorf("the check says %+v", c)
	}
	all := e.ReadAll(t.Context(), false)
	if len(all.Machines) != 1 || all.Code() != 0 {
		t.Fatalf("added says %+v", all)
	}
	m := all.Machines[0]
	if m.State != "up" || m.OS == "" || m.Numbers.Cores == nil || m.Numbers.CPUPct == nil || m.Numbers.MemoryUsed == nil || m.Numbers.UptimeS == nil || m.Numbers.DiskUsedPct == nil {
		t.Errorf("something was not read: %+v %+v", m, m.Numbers)
	}
	if !slices.ContainsFunc(m.Apps, func(a App) bool {
		return slices.ContainsFunc(a.Ports, func(p Port) bool { return p.Port == s.at.Port && p.Scope == "local" })
	}) {
		t.Error("the port of the server itself is not in the answer")
	}
	if kind == "mac" && !slices.ContainsFunc(m.Jobs, func(j Job) bool { return j.ID == "user:com.noa.never-loaded" && j.State == "scheduled" }) {
		t.Errorf("jobs: %+v", m.Jobs)
	}
	kept, _ := json.Marshal(e.ReadAll(t.Context(), true).Machines)
	if fresh, _ := json.Marshal(all.Machines); !bytes.Equal(kept, fresh) {
		t.Error("--last does not give the kept answer")
	}

	f, err := e.Forget("kitchen-mac")
	if err != nil || f.State != "forgotten" || !strings.Contains(f.Undo, public[len(public)-8:]+" minihost") {
		t.Errorf("forget says %+v, %v", f, err)
	}
	left, _ := filepath.Glob(filepath.Join(e.Home, ".ssh/*"))
	kept2, _ := filepath.Glob(filepath.Join(e.dir(), "kitchen*"))
	if len(left)+len(kept2) != 0 {
		t.Errorf("left on this Mac: %v %v", left, kept2)
	}
	if f, _ := e.Forget("kitchen-mac"); f.State != "unknown" {
		t.Errorf("a second forget says %+v", f)
	}
}

// Each thing that can be wrong on the other machine has its own word, and a second run of add puts it right.
func TestWhatIsWrongThere(t *testing.T) {
	t.Parallel()
	s := startServer(t)
	e := s.here(t)
	add(t, e, s)
	good, script := read(t, s.keys()), filepath.Join(s.home, ".minihost/look.sh")
	state := func(want, reason string) {
		t.Helper()
		m := e.ReadAll(t.Context(), false).Machines[0]
		if got, _ := json.Marshal(m.Reason); m.State != want || string(got) != reason || m.AsOf == nil || m.OS == "" {
			t.Errorf("added says %s, %s, want %s, %s with the last answer", m.State, got, want, reason)
		}
	}

	write(t, script, read(t, script)+"# one more line\n")
	check(t, e, ScriptChanged)
	state("refused", `"script_changed"`)
	add(t, e, s)
	check(t, e, Ready)

	if err := os.Remove(script); err != nil {
		t.Fatal(err)
	}
	check(t, e, ScriptGone)
	state("refused", `"script_gone"`)
	add(t, e, s)

	write(t, s.keys(), strings.SplitAfter(good, "\n")[0])
	check(t, e, Refused)
	state("refused", `"refused"`)
	add(t, e, s)
	if read(t, s.keys()) != good {
		t.Error("the line did not come back as it was")
	}

	hosts := read(t, e.hostsPath("kitchen-mac"))
	write(t, e.hostsPath("kitchen-mac"), "kitchen-mac "+newKey(t, filepath.Join(t.TempDir(), "other"))+"\n")
	check(t, e, HostChanged)
	state("refused", `"host_changed"`)
	var out bytes.Buffer
	if code := e.Add(t.Context(), s.at.String(), "", &out, io.Discard); code != 4 || !strings.Contains(out.String(), "another host key") || read(t, s.keys()) != good {
		t.Errorf("add goes on with another host key: %d %s", code, out.String())
	}
	write(t, e.hostsPath("kitchen-mac"), hosts)
	state("up", "null")

	// The line without command= opens a whole shell. The check finds it and throws our half of the key away.
	write(t, s.keys(), strings.Replace(good, `restrict,command="sh .minihost/look.sh" `, "", 1))
	if c := check(t, e, NotHeld); !strings.Contains(c.Undo, " minihost") || e.hasKey("kitchen-mac") {
		t.Errorf("not held: %+v, key there: %v", c, e.hasKey("kitchen-mac"))
	}
	state("refused", `"not_held"`)
	if c := check(t, e, NoKey); c.Undo == "" {
		t.Errorf("after it: %+v", c)
	}
}

// `added` finds a key that is not held too, not only the check.
func TestAReadFindsAKeyThatIsNotHeld(t *testing.T) {
	t.Parallel()
	s := startServer(t)
	e := s.here(t)
	add(t, e, s)
	write(t, s.keys(), strings.Replace(read(t, s.keys()), `command="sh .minihost/look.sh"`, "no-pty", 1))
	m := e.ReadAll(t.Context(), false).Machines[0]
	if m.State != "refused" || *m.Reason != NotHeld || e.hasKey("kitchen-mac") {
		t.Errorf("added says %+v", m)
	}
}

// A person who does not accept the host key, and one who may not log in: nothing is put there and no key stays here.
func TestAddThatDoesNotGetIn(t *testing.T) {
	t.Parallel()
	s := startServer(t)
	before := read(t, s.keys())
	for name, change := range map[string]func(*Env){
		"the host key is not accepted": func(e *Env) { _ = os.Remove(e.hostsPath("kitchen-mac")) },
		"the login is refused": func(e *Env) {
			other := filepath.Join(t.TempDir(), "other")
			newKey(t, other)
			e.installArgs = there{key: other}.installArgs()
		},
	} {
		e := s.here(t)
		change(e)
		var out bytes.Buffer
		if code := e.Add(t.Context(), s.at.String(), "", &out, io.Discard); code != 4 {
			t.Errorf("%s: exit %d: %s", name, code, out.String())
		}
		if _, err := os.Stat(filepath.Join(s.home, ".minihost")); err == nil || read(t, s.keys()) != before || e.hasKey("kitchen-mac") || len(e.ReadAll(t.Context(), true).Machines) != 0 {
			t.Errorf("%s: something is left behind: %s", name, out.String())
		}
	}
}

// In a real terminal ssh asks the person about the host key, and the answer reaches it. The password goes the same way, but no test has one.
func TestTheHostKeyIsAskedInTerminal(t *testing.T) {
	t.Parallel()
	const expect = "/usr/bin/expect"
	if _, err := os.Stat(expect); err != nil {
		t.Skip("no " + expect + " here, so there is no terminal to try")
	}
	s := startServer(t)
	for answer, isIn := range map[string]bool{"no": false, "yes": true} {
		home := t.TempDir()
		file := filepath.Join(home, "terminal")
		write(t, file, `set timeout 40
spawn `+os.Args[0]+` -test.run=^TestAddInTerminalHelper$
expect "continue connecting" { send "`+answer+`\r" }
expect eof
`)
		cmd := exec.Command(expect, "-f", file)
		cmd.Env = []string{"ADD_HELPER_ROLE=add", "HOME=" + home, "PATH=" + testenv.Path, "ADD_KEY=" + s.key, "ADD_TARGET=" + s.at.String()}
		out, err := cmd.CombinedOutput()
		hosts, _ := os.ReadFile(filepath.Join(home, ".local/state/minihost/added/kitchen-mac.hosts"))
		if err != nil || !strings.Contains(string(out), "authenticity of host 'kitchen-mac (") || isIn != strings.Contains(string(out), "To undo it") || isIn != strings.Contains(string(hosts), strings.Fields(s.hostKey)[1]) {
			t.Errorf("%s: %v, kept %q\n%s", answer, err, hosts, out)
		}
	}
}

func TestAddInTerminalHelper(t *testing.T) {
	if os.Getenv("ADD_HELPER_ROLE") != "add" {
		t.Skip("only the test above starts it")
	}
	e := New(config.BuiltIn("noa"), silent{}, os.Getenv("HOME"))
	e.lookup = func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
	}
	e.readLimit = 20 * time.Second
	e.installArgs = append(there{key: os.Getenv("ADD_KEY")}.installArgs()[2:], "-o", "PreferredAuthentications=publickey") // without BatchMode ssh may ask
	e.Add(t.Context(), os.Getenv("ADD_TARGET"), "", os.Stdout, os.Stderr)
}
