package fleet

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/gate"
	"github.com/consolelabs/minihost/internal/probe"
)

const (
	defaultPushSource  = "/Applications/Mini Host.app/Contents/Helpers/minihost-cli"
	defaultCodesignBin = "/usr/bin/codesign"
	pushTimeout        = 30 * time.Second
	pushMaxBytes       = 100 << 20
)

var (
	safeAbsPathRe = regexp.MustCompile(`^/[A-Za-z0-9/_.-]+$`)
	teamIDRe      = regexp.MustCompile(`^[A-Za-z0-9]+$`)
)

// PushOptions configures `minihost fleet push <node>`. Dry run is the default.
type PushOptions struct {
	Runner                                                     probe.CmdRunner
	Home, NodeID, SourcePath, SSHBin, CodesignBin, RemoteCSBin string
	Apply                                                      bool
	Measure                                                    string // on or off: only the marker file, no copy
	Timeout                                                    time.Duration
}

// PushResult is the answer of `minihost fleet push <node>`.
type PushResult struct {
	SchemaVersion int      `json:"schema_version"`
	Node          string   `json:"node"`
	DryRun        bool     `json:"dry_run"`
	Applied       bool     `json:"applied"`
	Measure       string   `json:"measure,omitempty"`
	Source        string   `json:"source"`
	SHA256        string   `json:"sha256,omitempty"`
	TeamID        string   `json:"team_id,omitempty"`
	Target        string   `json:"target,omitempty"`
	RemoteLink    string   `json:"remote_link,omitempty"`
	PreviousLink  string   `json:"previous_link,omitempty"`
	Steps         []string `json:"steps,omitempty"`
	ErrorCode     string   `json:"error_code,omitempty"`
	Error         string   `json:"error,omitempty"`
}

// Push verifies a signed CLI binary and, only with Apply=true, copies it to a jobs node
// with the normal SSH key of the owner, checking hash and signature before swapping one symlink.
func Push(ctx context.Context, cfg *config.Config, opts PushOptions) (*PushResult, int, error) {
	if opts.SourcePath == "" {
		opts.SourcePath = defaultPushSource
	}
	if opts.SSHBin == "" {
		opts.SSHBin = defaultSSHBin
	}
	if opts.CodesignBin == "" {
		opts.CodesignBin = defaultCodesignBin
	}
	if opts.RemoteCSBin == "" {
		opts.RemoteCSBin = defaultCodesignBin
	}
	res := &PushResult{SchemaVersion: schemaVersion, Node: opts.NodeID, DryRun: !opts.Apply, Source: opts.SourcePath}
	fail := func(code int, errCode, msg string) (*PushResult, int, error) {
		res.ErrorCode, res.Error = errCode, msg
		return res, code, errors.New(msg)
	}
	if opts.NodeID == "" {
		return fail(2, "usage_or_config", "fleet push requires a node id")
	}
	if _, _, err := checkMachine(ctx, opts.Runner, cfg); err != nil {
		return fail(2, "usage_or_config", err.Error())
	}
	var target *Node
	nodes := Nodes(cfg)
	for i := range nodes {
		if nodes[i].ID == opts.NodeID {
			target = &nodes[i]
			break
		}
	}
	if target == nil {
		return fail(2, "node_not_found", fmt.Sprintf("no node %q in the config", opts.NodeID))
	}
	if target.Access != AccessJobs || !Allow(target.Access, CopyCLI) || isIsolatedDevice(cfg, target.ID) {
		return fail(3, "refused_access", fmt.Sprintf("fleet push is only allowed for access=jobs nodes (%s is %s)", target.ID, target.Access))
	}
	dev := deviceSpec(cfg, target.ID)
	ip, err := netip.ParseAddr(strings.TrimSpace(dev.TailscaleIP))
	if !sshUserRe.MatchString(dev.SSHUser) || err != nil {
		return fail(2, "usage_or_config", "node has invalid ssh_user or tailscale_ip")
	}
	callee, try, err := loginHost(ctx, opts.Runner, dev, ip)
	if err != nil {
		return fail(3, "alias_mismatch", err.Error())
	}
	if opts.Measure != "" {
		return pushMeasure(ctx, cfg, opts, res, fail, target.Access, dev.SSHUser, callee, ip, try)
	}
	teamID := cfg.RootWall.RequiredTeam
	if !teamIDRe.MatchString(teamID) || !filepath.IsAbs(opts.CodesignBin) || !safeAbsPathRe.MatchString(opts.RemoteCSBin) || !filepath.IsAbs(opts.SSHBin) {
		return fail(2, "usage_or_config", "invalid required_team or binary paths")
	}
	srcFile, shaHex, err := openAndHashSource(opts.SourcePath)
	if err != nil {
		return fail(2, "source_invalid", err.Error())
	}
	defer srcFile.Close()
	if err := verifyLocalCodesign(ctx, opts.CodesignBin, opts.SourcePath, teamID); err != nil {
		return fail(3, "invalid_signature", err.Error())
	}
	res.Target, res.SHA256, res.TeamID = dev.SSHUser+"@"+ip.String(), shaHex, teamID
	res.Steps = []string{
		fmt.Sprintf("copy %s (%s) to %s", opts.SourcePath, shaHex[:12], res.Target),
		"verify sha256 on remote node",
		"verify codesign anchor apple generic and TeamIdentifier=" + teamID + " on remote node",
		"move verified binary to $HOME/.local/lib/minihost/versions/minihost-" + shaHex[:12] + " and atomically switch ~/.local/bin/minihost (keeping ~/.local/bin/minihost.prev)",
	}
	if !opts.Apply {
		return res, 0, nil
	}
	remoteLink, prevLink, errCode, err := pushApply(ctx, cfg, opts.Runner, opts.SSHBin, opts.RemoteCSBin, dev.SSHUser, callee, srcFile, shaHex, teamID, opts.Timeout)
	if err != nil {
		if errCode == "push_failed" {
			err = fmt.Errorf("%w. Does this work: %s", err, try)
		}
		return fail(4, errCode, err.Error())
	}
	res.Applied, res.RemoteLink, res.PreviousLink = true, remoteLink, prevLink
	return res, 0, nil
}

const deleteUse = "The numbers so far stay on that Mac. To delete them, type there: rm -r ~/.local/state/minihost/use"

// measureScript makes or removes the marker file, and touches nothing else. The old time makes the first sample due at once.
func measureScript(on bool) string {
	if !on {
		return `set -eu
rm -f "$HOME/.local/state/minihost/measure-use"
echo OK`
	}
	return `set -eu
umask 077
dir="$HOME/.local/state/minihost"; mkdir -p "$dir"
[ -f "$dir/measure-use" ] || touch -t 200001010000 "$dir/measure-use"
echo OK`
}

func pushMeasure(ctx context.Context, cfg *config.Config, opts PushOptions, res *PushResult, fail func(int, string, string) (*PushResult, int, error), access Access, user, callee string, ip netip.Addr, try string) (*PushResult, int, error) {
	if opts.Measure != "on" && opts.Measure != "off" || !filepath.IsAbs(opts.SSHBin) {
		return fail(2, "usage_or_config", "--measure is on or off")
	} else if !Allow(access, SeeUse) {
		return fail(3, "refused_access", "this node may not tell its measured use")
	}
	res.Source, res.Measure, res.Target = "", opts.Measure, user+"@"+ip.String()
	if res.Steps = []string{"make the file ~/.local/state/minihost/measure-use there. While it is there, each read by this Mac also measures the processor and network of each program"}; opts.Measure == "off" {
		res.Steps = []string{"remove the file ~/.local/state/minihost/measure-use there. Nothing is measured any more, the jobs are read as before", deleteUse}
	}
	if !opts.Apply {
		return res, 0, nil
	}
	out, _, errCode, err := ownerSSH(ctx, cfg, opts.Runner, opts.SSHBin, user, callee, measureScript(opts.Measure == "on"), nil, opts.Timeout)
	if err == nil && !slices.Contains(strings.Fields(out), "OK") {
		errCode, err = "push_failed", errors.New("the node did not confirm it")
	}
	if err != nil {
		if errCode == "push_failed" {
			err = fmt.Errorf("%w. Does this work: %s", err, try)
		}
		return fail(4, errCode, err.Error())
	}
	res.Applied = true
	return res, 0, nil
}

// loginHost is what the login of the owner calls, and the same call for a person to try. It is the ssh_alias, because the key can
// belong to that name in the ssh config, but only when the alias leads to the machine of the config.
func loginHost(ctx context.Context, r probe.CmdRunner, dev config.DeviceSpec, ip netip.Addr) (callee, try string, err error) {
	if dev.SSHAlias == "" {
		return ip.String(), "ssh " + dev.SSHUser + "@" + ip.String(), nil
	}
	host := gate.SSHHost(ctx, r, dev.SSHAlias, dev.SSHUser)
	good := host != "" && strings.EqualFold(host, dev.TailscaleName)
	if !good && host != "" {
		lctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		ips, _ := net.DefaultResolver.LookupNetIP(lctx, "ip", host) // an address gives itself
		good = slices.ContainsFunc(ips, func(a netip.Addr) bool { return a.Unmap() == ip.Unmap() })
	}
	if !good {
		return "", "", fmt.Errorf("ssh_alias %q leads to %q, which is not %s (%s)", dev.SSHAlias, host, dev.ID, ip)
	}
	return dev.SSHAlias, "ssh " + dev.SSHAlias, nil
}

func openAndHashSource(path string) (*os.File, string, error) {
	lfi, err := os.Lstat(path)
	if err != nil || lfi.Mode()&os.ModeSymlink != 0 || !lfi.Mode().IsRegular() {
		return nil, "", errors.New("source binary must be a regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, "", errors.New("source binary unreadable")
	}
	ffi, err := f.Stat()
	if err != nil || !os.SameFile(lfi, ffi) || !ffi.Mode().IsRegular() || ffi.Size() == 0 || ffi.Size() > pushMaxBytes {
		_ = f.Close()
		return nil, "", errors.New("source binary changed or invalid size")
	}
	h := sha256.New()
	if _, err := io.Copy(h, io.LimitReader(f, pushMaxBytes+1)); err != nil {
		_ = f.Close()
		return nil, "", errors.New("failed to hash source binary")
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		_ = f.Close()
		return nil, "", errors.New("failed to rewind source binary")
	}
	return f, hex.EncodeToString(h.Sum(nil)), nil
}

func pushCodesignReq(teamID string) string {
	return fmt.Sprintf(`=anchor apple generic and certificate leaf[subject.OU] = "%s"`, teamID)
}

func verifyLocalCodesign(ctx context.Context, codesignBin, sourcePath, teamID string) error {
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := exec.CommandContext(cctx, codesignBin, "--verify", "--strict", "-R", pushCodesignReq(teamID), sourcePath).Run(); err != nil {
		return errors.New("local codesign verification failed")
	}
	return nil
}

func pushRemoteScript(remoteCS, shaHex, teamID string) string {
	return fmt.Sprintf(`set -eu
bin_dir="$HOME/.local/bin"; ver_dir="$HOME/.local/lib/minihost/versions"
mkdir -p "$bin_dir" "$ver_dir"
stage="$ver_dir/.minihost.stage.$$"
trap 'rm -f "$stage" "$bin_dir/.minihost.new.$$" "$bin_dir/.minihost.prev.new.$$"' EXIT
cat > "$stage"; chmod 0755 "$stage"
if command -v shasum >/dev/null 2>&1; then got="$(shasum -a 256 "$stage" | awk '{print $1}')"; else got="$(sha256sum "$stage" | awk '{print $1}')"; fi
[ "$got" = "%s" ] || { echo "hash_mismatch" >&2; exit 11; }
"%s" --verify --strict -R '%s' "$stage" >/dev/null 2>&1 || { echo "codesign_verify_failed" >&2; exit 12; }
dest="$ver_dir/minihost-%s"; mv -f "$stage" "$dest"
link="$bin_dir/minihost"; prev=""
if [ -L "$link" ]; then
  cur="$(readlink "$link")"
  if [ "$cur" != "$dest" ]; then
    ln -sfn "$cur" "$bin_dir/.minihost.prev.new.$$"
    mv -f "$bin_dir/.minihost.prev.new.$$" "$link.prev"
    prev="$cur"
  elif [ -L "$link.prev" ]; then
    prev="$(readlink "$link.prev")"
  elif [ -f "$link.prev" ]; then
    prev="$link.prev"
  fi
elif [ -f "$link" ]; then
  rm -f "$link.prev"
  cp -p "$link" "$bin_dir/.minihost.prev.new.$$"
  mv -f "$bin_dir/.minihost.prev.new.$$" "$link.prev"
  prev="$link.prev"
fi
ln -sfn "$dest" "$bin_dir/.minihost.new.$$"; mv -f "$bin_dir/.minihost.new.$$" "$link"
printf 'OK %%s\nPREV %%s\n' "$dest" "$prev"
`, shaHex, remoteCS, pushCodesignReq(teamID), shaHex[:12])
}

// underSh makes one word of a script for the login shell of the node, which can be fish and cannot read sh.
func underSh(script string) string {
	return "/bin/sh -c '" + strings.ReplaceAll(script, "'", `'\''`) + "'"
}

type limitedBuffer struct {
	buf bytes.Buffer
	max int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if rem := b.max - b.buf.Len(); rem > 0 {
		if len(p) > rem {
			_, _ = b.buf.Write(p[:rem])
		} else {
			_, _ = b.buf.Write(p)
		}
	}
	return len(p), nil
}

var (
	quotedPathRe = regexp.MustCompile(`"[^"\r\n]*/[^"\r\n]*"|'[^'\r\n]*/[^'\r\n]*'`)
	barePathRe   = regexp.MustCompile(`(?:~|/)[A-Za-z0-9._/@:+-]+`)
)

func summarizeSSHStderr(stderr string) string {
	var parts []string
	for _, raw := range strings.Split(stderr, "\n") {
		s := quotedPathRe.ReplaceAllString(raw, "")
		s = barePathRe.ReplaceAllString(s, "")
		s = strings.Join(strings.Fields(s), " ")
		s = strings.ReplaceAll(s, " :", ":")
		s = strings.TrimSpace(s)
		if s != "" {
			parts = append(parts, s)
		}
	}
	out := strings.Join(parts, "; ")
	if len(out) > 200 {
		out = strings.TrimSpace(out[:200])
	}
	return out
}

func pushApply(ctx context.Context, cfg *config.Config, ask probe.CmdRunner, sshBin, remoteCS, user, callee string, srcFile *os.File, shaHex, teamID string, timeout time.Duration) (string, string, string, error) {
	out, em, errCode, err := ownerSSH(ctx, cfg, ask, sshBin, user, callee, pushRemoteScript(remoteCS, shaHex, teamID), srcFile, timeout)
	if err != nil {
		for _, c := range [][2]string{{"hash_mismatch", "remote hash check failed; old link kept"}, {"codesign_verify_failed", "remote signature check failed; old link kept"}} {
			if strings.Contains(em, c[0]) {
				return "", "", c[0], errors.New(c[1])
			}
		}
		if strings.HasPrefix(err.Error(), "fleet push failed") {
			err = fmt.Errorf("%w; old link kept", err)
		}
		return "", "", errCode, err
	}
	var remoteLink, prevLink string
	for _, line := range strings.Split(out, "\n") {
		if v, ok := strings.CutPrefix(line, "OK "); ok {
			remoteLink = strings.TrimSpace(v)
		} else if v, ok := strings.CutPrefix(line, "PREV "); ok {
			prevLink = strings.TrimSpace(v)
		}
	}
	if remoteLink == "" {
		return "", "", "push_failed", errors.New("remote push did not confirm link switch")
	}
	return remoteLink, prevLink, "", nil
}

// ownerSSH runs one script on the node with the normal key of the owner.
func ownerSSH(ctx context.Context, cfg *config.Config, ask probe.CmdRunner, sshBin, user, callee, script string, stdin io.Reader, timeout time.Duration) (stdout, stderr, errCode string, err error) {
	if timeout <= 0 {
		timeout = pushTimeout
	}
	pctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	args := []string{
		"-T", "-o", "BatchMode=yes",
		"-o", "ClearAllForwardings=yes", "-o", "ForwardAgent=no", "-o", "ForwardX11=no",
		"-o", "PermitLocalCommand=no", "-o", "RemoteCommand=none", "-o", "StrictHostKeyChecking=yes", "-o", "UpdateHostKeys=no",
		"-o", "ControlPath=none", // a shared connection from the ssh config would skip these options
		"-l", user, "--", callee, underSh(script),
	}
	if err := gate.Cmd(pctx, cfg, ask, "ssh", args...); err != nil {
		return "", "", "push_failed", err
	}
	cmd := exec.Command(sshBin, args...)
	cmd.Stdin, cmd.SysProcAttr = stdin, &syscall.SysProcAttr{Setpgid: true}
	var out bytes.Buffer
	errb := limitedBuffer{max: airStderrMax}
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Start(); err != nil {
		return "", "", "push_failed", errors.New("ssh failed to start")
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			em := errb.buf.String()
			if reason := summarizeSSHStderr(em); reason != "" {
				return "", em, "push_failed", errors.New("fleet push failed: " + reason)
			}
			return "", em, "push_failed", errors.New("fleet push failed")
		}
	case <-pctx.Done():
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		select {
		case <-done:
		case <-time.After(500 * time.Millisecond):
		}
		return "", "", "push_timeout", errors.New("fleet push timed out")
	}
	return out.String(), "", "", nil
}

// Print writes a human-readable summary of fleet push.
func (r *PushResult) Print(w io.Writer) {
	mode, flag := "dry-run", ""
	if r.Measure != "" {
		flag = " --measure " + r.Measure
	}
	if !r.DryRun {
		mode = "apply"
	}
	if r.Error != "" {
		fmt.Fprintf(w, "minihost fleet push %s (%s): REFUSED [%s] %s\n", r.Node, mode, r.ErrorCode, r.Error)
		return
	}
	if r.DryRun {
		fmt.Fprintf(w, "minihost fleet push %s (dry-run): %s\n", r.Node, r.Target)
		for _, s := range r.Steps {
			fmt.Fprintf(w, "  - %s\n", s)
		}
		fmt.Fprintf(w, "  run: minihost fleet push %s%s --apply\n", r.Node, flag)
		return
	}
	if r.Measure != "" {
		fmt.Fprintf(w, "minihost fleet push %s (apply): measuring is %s there\n", r.Node, r.Measure)
		if r.Measure == "off" {
			fmt.Fprintf(w, "  %s\n", deleteUse)
		}
		return
	}
	fmt.Fprintf(w, "minihost fleet push %s (apply): switched to %s", r.Node, r.RemoteLink)
	if r.PreviousLink != "" {
		fmt.Fprintf(w, " (previous: %s)", r.PreviousLink)
	}
	fmt.Fprintln(w)
}
