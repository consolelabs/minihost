package fleet

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/testenv"
)

func init() {
	switch os.Getenv("PUSH_TEST_HELPER_ROLE") {
	case "codesign":
		os.Exit(pushFakeCodesign())
	case "ssh":
		os.Exit(pushFakeSSH())
	}
}

func pushFakeCodesign() int {
	if len(os.Args) < 5 || os.Args[1] != "--verify" || os.Args[2] != "--strict" || os.Args[3] != "-R" {
		_, _ = io.WriteString(os.Stderr, "missing --verify --strict -R requirement\n")
		return 2
	}
	req := os.Args[4]
	const prefix = `=anchor apple generic and certificate leaf[subject.OU] = "`
	if !strings.HasPrefix(req, prefix) || !strings.HasSuffix(req, `"`) {
		_, _ = io.WriteString(os.Stderr, "invalid codesign requirement\n")
		return 2
	}
	wantTeam := strings.TrimSuffix(strings.TrimPrefix(req, prefix), `"`)
	target := os.Args[len(os.Args)-1]
	b, err := os.ReadFile(target)
	if err != nil {
		return 1
	}
	line, _, _ := bytes.Cut(b, []byte("\n"))
	if !bytes.HasPrefix(line, []byte("SIGNED:")) {
		_, _ = io.WriteString(os.Stderr, "code object is not signed at all\n")
		return 1
	}
	team := strings.TrimPrefix(string(line), "SIGNED:")
	if team != wantTeam {
		_, _ = io.WriteString(os.Stderr, "test-requirement: code failed to satisfy specified code requirement(s)\n")
		return 1
	}
	return 0
}

func pushFakeSSH() int {
	if rec := os.Getenv("PUSH_TEST_CALL_FILE"); rec != "" {
		_ = os.WriteFile(rec, []byte("called\n"), 0o600)
	}
	if argsFile := os.Getenv("PUSH_TEST_ARGS_FILE"); argsFile != "" {
		b, _ := json.Marshal(os.Args[1:])
		_ = os.WriteFile(argsFile, b, 0o600)
	}
	remoteHome := os.Getenv("PUSH_TEST_REMOTE_HOME")
	script := os.Args[len(os.Args)-1]
	in, _ := io.ReadAll(os.Stdin)
	if os.Getenv("PUSH_TEST_CORRUPT_HASH") == "1" && len(in) > 0 {
		in[len(in)-1] ^= 0x01
	}
	loginShell := "sh"
	if s := os.Getenv("PUSH_TEST_LOGIN_SHELL"); s != "" {
		loginShell = s
	}
	cmd := testenv.Shell(loginShell, remoteHome, script)
	cmd.Stdin = bytes.NewReader(in)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return ee.ExitCode()
		}
		return 1
	}
	return 0
}

func pushWrapper(t *testing.T, dir, name, role string, extraEnv ...string) string {
	t.Helper()
	exe, err := os.Executable()
	must(t, err)
	var sb strings.Builder
	sb.WriteString("#!/bin/sh\nPUSH_TEST_HELPER_ROLE=" + role + " ")
	for _, kv := range extraEnv {
		sb.WriteString(kv + " ")
	}
	sb.WriteString("exec \"" + exe + "\" \"$@\"\n")
	p := filepath.Join(dir, name)
	must(t, os.WriteFile(p, []byte(sb.String()), 0o700))
	return p
}

func pushFixture(t *testing.T, content string, corrupt bool) (*config.Config, *fakeMac, PushOptions, string, string) {
	t.Helper()
	m := newMac(t)
	m.sshHost = "198.51.100.12"
	cfg := loadConfig(t)
	for i := range cfg.Devices {
		if cfg.Devices[i].ID == "air" {
			cfg.Devices[i].SSHUser = "noa"
			cfg.Devices[i].TailscaleIP = "198.51.100.12"
		}
	}
	src := filepath.Join(t.TempDir(), "minihost-cli")
	must(t, os.WriteFile(src, []byte(content), 0o755))
	binDir := t.TempDir()
	remoteHome := filepath.Join(t.TempDir(), "fake-air-home")
	must(t, os.MkdirAll(remoteHome, 0o700))
	callFile := filepath.Join(t.TempDir(), "ssh-called")
	extra := []string{"PUSH_TEST_REMOTE_HOME=" + remoteHome, "PUSH_TEST_CALL_FILE=" + callFile}
	if corrupt {
		extra = append(extra, "PUSH_TEST_CORRUPT_HASH=1")
	}
	cs := pushWrapper(t, binDir, "fake-codesign", "codesign")
	opts := PushOptions{
		Runner: m, Home: m.home, NodeID: "air", SourcePath: src,
		SSHBin: pushWrapper(t, binDir, "fake-ssh", "ssh", extra...), CodesignBin: cs, RemoteCSBin: cs,
	}
	return cfg, m, opts, remoteHome, callFile
}

func TestFleetPushDryRunAndApplyKeepsOldLink(t *testing.T) {
	v1 := "SIGNED:TEAM000000\nminihost-v1"
	v2 := "SIGNED:TEAM000000\nminihost-v2"
	cfg, _, opts, remoteHome, callFile := pushFixture(t, v1, false)

	// Dry run default: exit 0, zero SSH calls, remote home untouched.
	res, code, err := Push(context.Background(), cfg, opts)
	if err != nil || code != 0 || !res.DryRun || res.Applied || len(res.Steps) == 0 {
		t.Fatalf("dry-run: code=%d err=%v res=%+v", code, err, res)
	}
	if _, serr := os.Stat(callFile); !errors.Is(serr, fs.ErrNotExist) {
		t.Fatal("dry-run called ssh")
	}

	// Apply v1.
	opts.Apply = true
	res1, code, err := Push(context.Background(), cfg, opts)
	if err != nil || code != 0 || !res1.Applied {
		t.Fatalf("apply v1: code=%d err=%v res=%+v", code, err, res1)
	}
	link := filepath.Join(remoteHome, ".local/bin/minihost")
	sum1 := sha256.Sum256([]byte(v1))
	want1 := filepath.Join(remoteHome, ".local/lib/minihost/versions/minihost-"+hex.EncodeToString(sum1[:])[:12])
	if got, _ := os.Readlink(link); got != want1 {
		t.Fatalf("v1 link = %q, want %q", got, want1)
	}

	// Apply v2: swaps link atomically and keeps .prev pointing at v1.
	must(t, os.WriteFile(opts.SourcePath, []byte(v2), 0o755))
	res2, code, err := Push(context.Background(), cfg, opts)
	if err != nil || code != 0 || !res2.Applied || res2.PreviousLink != want1 {
		t.Fatalf("apply v2: code=%d err=%v res=%+v", code, err, res2)
	}
	if prev, _ := os.Readlink(link + ".prev"); prev != want1 {
		t.Fatalf("prev link = %q, want %q", prev, want1)
	}
	if b, _ := os.ReadFile(link + ".prev"); string(b) != v1 {
		t.Fatalf("old binary changed: %q", b)
	}
}

func TestFleetPushSSHBatchMode(t *testing.T) {
	cfg, _, opts, remoteHome, _ := pushFixture(t, "SIGNED:TEAM000000\nminihost-v1", false)
	argsFile := filepath.Join(t.TempDir(), "ssh-args.json")
	opts.SSHBin = pushWrapper(t, t.TempDir(), "rec-ssh", "ssh", "PUSH_TEST_REMOTE_HOME="+remoteHome, "PUSH_TEST_ARGS_FILE="+argsFile)
	opts.Apply = true
	res, code, err := Push(context.Background(), cfg, opts)
	if err != nil || code != 0 || !res.Applied {
		t.Fatalf("push apply failed: code=%d err=%v res=%+v", code, err, res)
	}
	b, err := os.ReadFile(argsFile)
	must(t, err)
	var args []string
	must(t, json.Unmarshal(b, &args))
	batchIdx, dashIdx := slices.Index(args, "BatchMode=yes"), slices.Index(args, "--")
	if batchIdx < 1 || args[batchIdx-1] != "-o" {
		t.Fatalf("missing -o BatchMode=yes in push ssh args: %q", args)
	}
	if dashIdx < 0 || dashIdx+1 >= len(args) || args[dashIdx+1] != "air" || args[dashIdx-1] != "noa" {
		t.Fatalf("missing -l noa -- air in push ssh args: %q", args)
	}
	for _, opt := range []string{"ControlPath=none", "PermitLocalCommand=no", "RemoteCommand=none", "UpdateHostKeys=no"} {
		if i := slices.Index(args, opt); i < 1 || args[i-1] != "-o" {
			t.Errorf("missing -o %s in push ssh args: %q", opt, args)
		}
	}
}

// A Match block can send one login elsewhere, so ssh is asked with the user of the real call.
func TestTheAliasIsAskedWithTheUserOfTheConfig(t *testing.T) {
	for user, want := range map[string]string{"noa": "/usr/bin/ssh -G -l noa -- air", "": "/usr/bin/ssh -G -- air"} {
		cfg, m, opts, _, _ := pushFixture(t, "SIGNED:TEAM000000\nminihost-v1", false)
		for i := range cfg.Devices {
			if cfg.Devices[i].ID == "air" {
				cfg.Devices[i].SSHUser = user
			}
		}
		if _, _, err := checkMachine(context.Background(), m, cfg); err != nil || !slices.Contains(m.calls, want) {
			t.Errorf("config check, user %q: err=%v calls=%q", user, err, m.calls)
		}
		m.calls = nil
		_, code, err := Push(context.Background(), cfg, opts)
		asked := strings.Count(strings.Join(m.calls, "\n")+"\n", want+"\n")
		// Push asks twice, for the config check and for its own call. Without a user it stops after the first.
		if user != "" && (code != 0 || asked != 2) || user == "" && (code != 2 || asked != 1) {
			t.Errorf("push, user %q: code=%d err=%v calls=%q", user, code, err, m.calls)
		}
	}
}

func TestFleetPushCallsTheAliasOnlyWhenItIsTheNode(t *testing.T) {
	for name, tc := range map[string]struct{ alias, leadsTo, ip, called string }{
		"the address":                 {"air", "198.51.100.12", "198.51.100.12", "air"},
		"the Tailscale name":          {"air", "Example-Air.invalid", "198.51.100.12", "air"},
		"a name with that address":    {"air", "localhost", "127.0.0.1", "air"},
		"no alias":                    {"", "198.51.100.99", "198.51.100.12", "198.51.100.12"},
		"another machine":             {"air", "198.51.100.99", "198.51.100.12", ""},
		"a name with another address": {"air", "localhost", "198.51.100.12", ""},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, m, opts, remoteHome, _ := pushFixture(t, "SIGNED:TEAM000000\nminihost-v1", false)
			m.sshHost = tc.leadsTo
			for i := range cfg.Devices {
				if cfg.Devices[i].ID == "air" {
					cfg.Devices[i].SSHAlias, cfg.Devices[i].TailscaleIP, cfg.Devices[i].TailscaleName = tc.alias, tc.ip, "example-air.invalid"
				}
			}
			argsFile := filepath.Join(t.TempDir(), "args")
			opts.SSHBin = pushWrapper(t, t.TempDir(), "rec-ssh", "ssh", "PUSH_TEST_REMOTE_HOME="+remoteHome, "PUSH_TEST_ARGS_FILE="+argsFile)
			opts.Apply = true
			res, code, err := Push(context.Background(), cfg, opts)
			b, _ := os.ReadFile(argsFile)
			if tc.called == "" {
				if code != 3 || res.ErrorCode != "alias_mismatch" || !strings.Contains(res.Error, tc.leadsTo) || strings.Contains(res.Error, "secret_key") || len(b) > 0 {
					t.Fatalf("code=%d err=%v args=%s", code, err, b)
				}
				return
			}
			if err != nil || !strings.Contains(string(b), `"--","`+tc.called+`"`) {
				t.Fatalf("code=%d err=%v args=%s", code, err, b)
			}
		})
	}
}

// Inside single quotes fish reads a backslash before a backslash or a quote in its own way, sh does not. See underSh.
func TestFleetPushScriptIsTheSameForFish(t *testing.T) {
	if got := regexp.MustCompile(`\\[\\']`).FindString(pushRemoteScript("/usr/bin/codesign", strings.Repeat("a", 64), "TEAM000000")); got != "" {
		t.Fatalf("the push script has %q, which fish changes", got)
	}
}

// The login shell on the Air is fish. sshd hands it the command as one text.
func TestFleetPushWhenTheLoginShellIsFish(t *testing.T) {
	if testenv.Shell("fish", "", "") == nil {
		t.Skip("no fish here")
	}
	cfg, _, opts, remoteHome, _ := pushFixture(t, "SIGNED:TEAM000000\nminihost-v1", false)
	opts.SSHBin = pushWrapper(t, t.TempDir(), "fish-ssh", "ssh", "PUSH_TEST_REMOTE_HOME="+remoteHome, "PUSH_TEST_LOGIN_SHELL=fish")
	opts.Apply = true
	res, code, err := Push(context.Background(), cfg, opts)
	if err != nil || code != 0 || !res.Applied {
		t.Fatalf("push apply failed: code=%d err=%v res=%+v", code, err, res)
	}
	if _, err := os.Stat(filepath.Join(remoteHome, ".local", "bin", "minihost")); err != nil {
		t.Fatal(err)
	}
}

func TestFleetPushRefusedForWrongAccess(t *testing.T) {
	cfg, _, opts, _, callFile := pushFixture(t, "SIGNED:TEAM000000\nok", false)
	opts.Apply = true
	for _, id := range []string{"build-mini", "work-gateway", "mini", "lab"} {
		t.Run(id, func(t *testing.T) {
			o := opts
			o.NodeID = id
			res, code, err := Push(context.Background(), cfg, o)
			if err == nil || code != 3 || res.ErrorCode != "refused_access" {
				t.Fatalf("%s: code=%d err=%v res=%+v", id, code, err, res)
			}
			if _, serr := os.Stat(callFile); !errors.Is(serr, fs.ErrNotExist) {
				t.Fatalf("%s invoked ssh", id)
			}
		})
	}
}

func TestFleetPushWrongHashLeavesOldLink(t *testing.T) {
	v1 := "SIGNED:TEAM000000\nold-binary"
	v2 := "SIGNED:TEAM000000\nnew-binary"
	cfg, _, opts, remoteHome, _ := pushFixture(t, v1, false)
	opts.Apply = true
	_, code, err := Push(context.Background(), cfg, opts)
	if err != nil || code != 0 {
		t.Fatalf("seed v1 failed: code=%d err=%v", code, err)
	}
	link := filepath.Join(remoteHome, ".local/bin/minihost")
	oldTarget, err := os.Readlink(link)
	must(t, err)

	// Push v2 with a corrupted byte in transit: hash check refuses, old link kept, stage removed.
	corruptSSH := pushWrapper(t, t.TempDir(), "corrupt-ssh", "ssh", "PUSH_TEST_REMOTE_HOME="+remoteHome, "PUSH_TEST_CORRUPT_HASH=1")
	opts.SSHBin = corruptSSH
	must(t, os.WriteFile(opts.SourcePath, []byte(v2), 0o755))
	res, code, err := Push(context.Background(), cfg, opts)
	if err == nil || code != 4 || res.ErrorCode != "hash_mismatch" {
		t.Fatalf("corrupt push: code=%d err=%v res=%+v", code, err, res)
	}
	if after, _ := os.Readlink(link); after != oldTarget {
		t.Fatalf("link changed on hash mismatch: got %q want %q", after, oldTarget)
	}
	if stage, _ := filepath.Glob(filepath.Join(remoteHome, ".local/lib/minihost/versions/.minihost.stage.*")); len(stage) != 0 {
		t.Fatalf("staging file leaked: %v", stage)
	}
}

func TestFleetPushBadSignatureRefused(t *testing.T) {
	cfg, _, opts, remoteHome, callFile := pushFixture(t, "UNSIGNED\nbad", false)
	opts.Apply = true
	res, code, err := Push(context.Background(), cfg, opts)
	if err == nil || code != 3 || res.ErrorCode != "invalid_signature" {
		t.Fatalf("local unsigned: code=%d err=%v res=%+v", code, err, res)
	}
	if _, serr := os.Stat(callFile); !errors.Is(serr, fs.ErrNotExist) {
		t.Fatal("unsigned binary invoked ssh")
	}
	// Local wrong team is also refused before SSH starts.
	must(t, os.WriteFile(opts.SourcePath, []byte("SIGNED:OTHERTEAM\nbad"), 0o755))
	res, code, err = Push(context.Background(), cfg, opts)
	if err == nil || code != 3 || res.ErrorCode != "invalid_signature" {
		t.Fatalf("local wrong team: code=%d err=%v res=%+v", code, err, res)
	}
	if _, serr := os.Stat(callFile); !errors.Is(serr, fs.ErrNotExist) {
		t.Fatal("wrong-team binary invoked ssh")
	}
	// Locally accepted, remotely rejected by codesign -R: old link kept.
	v1 := "SIGNED:TEAM000000\nold"
	must(t, os.WriteFile(opts.SourcePath, []byte(v1), 0o755))
	_, code, err = Push(context.Background(), cfg, opts)
	if err != nil || code != 0 {
		t.Fatalf("seed v1: code=%d err=%v", code, err)
	}
	link := filepath.Join(remoteHome, ".local/bin/minihost")
	oldTarget, _ := os.Readlink(link)
	badRemoteCS := filepath.Join(t.TempDir(), "bad-remote-cs")
	must(t, os.WriteFile(badRemoteCS, []byte("#!/bin/sh\nexit 1\n"), 0o700))
	opts.RemoteCSBin = badRemoteCS
	must(t, os.WriteFile(opts.SourcePath, []byte("SIGNED:TEAM000000\nnew"), 0o755))
	res, code, err = Push(context.Background(), cfg, opts)
	if err == nil || code != 4 || res.ErrorCode != "codesign_verify_failed" {
		t.Fatalf("remote codesign -R failure: code=%d err=%v res=%+v", code, err, res)
	}
	if after, _ := os.Readlink(link); after != oldTarget {
		t.Fatalf("link changed on remote signature failure: %q vs %q", after, oldTarget)
	}
}

func TestFleetPushRegularFileRemovesOldPrevSymlink(t *testing.T) {
	v1 := "SIGNED:TEAM000000\nminihost-v1"
	cfg, _, opts, remoteHome, _ := pushFixture(t, v1, false)
	binDir := filepath.Join(remoteHome, ".local/bin")
	must(t, os.MkdirAll(binDir, 0o755))
	link := filepath.Join(binDir, "minihost")
	victim := filepath.Join(remoteHome, "victim")
	must(t, os.WriteFile(victim, []byte("DO-NOT-TOUCH"), 0o600))
	must(t, os.WriteFile(link, []byte("OLD-REGULAR"), 0o755))
	must(t, os.Symlink(victim, link+".prev"))

	opts.Apply = true
	res, code, err := Push(context.Background(), cfg, opts)
	if err != nil || code != 0 || !res.Applied {
		t.Fatalf("apply over regular file failed: code=%d err=%v res=%+v", code, err, res)
	}
	if got, _ := os.ReadFile(victim); string(got) != "DO-NOT-TOUCH" {
		t.Fatalf("old .prev symlink target was overwritten: %q", got)
	}
	prevInfo, err := os.Lstat(link + ".prev")
	must(t, err)
	if prevInfo.Mode()&os.ModeSymlink != 0 || !prevInfo.Mode().IsRegular() {
		t.Fatalf("expected regular .prev file, got mode %v", prevInfo.Mode())
	}
	if got, _ := os.ReadFile(link + ".prev"); string(got) != "OLD-REGULAR" {
		t.Fatalf(".prev content = %q, want OLD-REGULAR", got)
	}
	sum1 := sha256.Sum256([]byte(v1))
	want1 := filepath.Join(remoteHome, ".local/lib/minihost/versions/minihost-"+hex.EncodeToString(sum1[:])[:12])
	if got, _ := os.Readlink(link); got != want1 {
		t.Fatalf("link = %q, want %q", got, want1)
	}
}

func TestFleetPushSameVersionTwice(t *testing.T) {
	v1 := "SIGNED:TEAM000000\nminihost-v1"
	v2 := "SIGNED:TEAM000000\nminihost-v2"
	cfg, _, opts, remoteHome, _ := pushFixture(t, v1, false)
	opts.Apply = true
	_, code, err := Push(context.Background(), cfg, opts)
	if err != nil || code != 0 {
		t.Fatalf("push v1 failed: code=%d err=%v", code, err)
	}
	must(t, os.WriteFile(opts.SourcePath, []byte(v2), 0o755))
	_, code, err = Push(context.Background(), cfg, opts)
	if err != nil || code != 0 {
		t.Fatalf("push v2 failed: code=%d err=%v", code, err)
	}
	// Push v2 a second time: .prev must stay pointing to v1, not v2.
	res, code, err := Push(context.Background(), cfg, opts)
	if err != nil || code != 0 || !res.Applied {
		t.Fatalf("second push v2 failed: code=%d err=%v res=%+v", code, err, res)
	}
	sum1 := sha256.Sum256([]byte(v1))
	want1 := filepath.Join(remoteHome, ".local/lib/minihost/versions/minihost-"+hex.EncodeToString(sum1[:])[:12])
	sum2 := sha256.Sum256([]byte(v2))
	want2 := filepath.Join(remoteHome, ".local/lib/minihost/versions/minihost-"+hex.EncodeToString(sum2[:])[:12])
	link := filepath.Join(remoteHome, ".local/bin/minihost")
	if got, _ := os.Readlink(link); got != want2 {
		t.Fatalf("link = %q, want %q", got, want2)
	}
	if prev, _ := os.Readlink(link + ".prev"); prev != want1 {
		t.Fatalf(".prev = %q, want %q", prev, want1)
	}
	if res.PreviousLink != want1 {
		t.Fatalf("res.PreviousLink = %q, want %q", res.PreviousLink, want1)
	}
}

// waitGone waits until a killed process runs no more. One that init did not collect yet (Z) is dead too, and under load init can be late.
func waitGone(t *testing.T, pid int) {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(25 * time.Millisecond) {
		out, err := exec.Command("/bin/ps", "-o", "stat=", "-p", strconv.Itoa(pid)).Output()
		if ee := new(exec.ExitError); err != nil && !errors.As(err, &ee) {
			t.Fatal(err)
		}
		if st := strings.TrimSpace(string(out)); st == "" || st[0] == 'Z' {
			return
		}
	}
	_ = syscall.Kill(pid, syscall.SIGKILL)
	t.Fatalf("the child %d still runs after its group was killed", pid)
}

func TestFleetPushTimeout(t *testing.T) {
	v1 := "SIGNED:TEAM000000\nminihost-v1"
	cfg, _, opts, remoteHome, _ := pushFixture(t, v1, false)
	opts.Apply = true
	_, code, err := Push(context.Background(), cfg, opts)
	if err != nil || code != 0 {
		t.Fatalf("seed v1 failed: code=%d err=%v", code, err)
	}
	link := filepath.Join(remoteHome, ".local/bin/minihost")
	oldTarget, err := os.Readlink(link)
	must(t, err)

	pidFile := filepath.Join(t.TempDir(), "child.pid")
	hangSSH := filepath.Join(t.TempDir(), "hang-ssh")
	script := "#!/bin/sh\n/bin/sleep 300 &\npid=$!\nprintf '%s\\n' \"$pid\" > \"" + pidFile + ".tmp\" && mv \"" + pidFile + ".tmp\" \"" + pidFile + "\"\nwait\n"
	must(t, os.WriteFile(hangSSH, []byte(script), 0o700))
	opts.SSHBin = hangSSH
	must(t, os.WriteFile(opts.SourcePath, []byte("SIGNED:TEAM000000\nminihost-v2"), 0o755))

	// Under load ssh can be killed before it has started its child. Then it gets more time.
	pid := 0
	for opts.Timeout = time.Second; pid == 0; opts.Timeout *= 2 {
		if opts.Timeout > time.Minute {
			t.Fatal("hang-ssh never wrote child pid file")
		}
		res, code, err := Push(context.Background(), cfg, opts)
		if err == nil || code != 4 || res.ErrorCode != "push_timeout" {
			t.Fatalf("timeout push: code=%d err=%v res=%+v", code, err, res)
		}
		b, _ := os.ReadFile(pidFile)
		pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
	}
	if after, _ := os.Readlink(link); after != oldTarget {
		t.Fatalf("link changed on timeout: %q vs %q", after, oldTarget)
	}
	waitGone(t, pid)
}

func TestFleetPushSSHReasonOneLineNoKeyPath(t *testing.T) {
	v1 := "SIGNED:TEAM000000\nminihost-v1"
	cfg, _, opts, _, _ := pushFixture(t, v1, false)
	opts.Apply = true
	failSSH := filepath.Join(t.TempDir(), "fail-ssh")
	script := "#!/bin/sh\n" +
		"cat >&2 <<'EOF'\n" +
		"Load key \"/Users/noa/.ssh/secret_id_ed25519\": bad permissions\n" +
		"Warning: Identity file ~/.ssh/other_key not accessible\n" +
		"Permission denied (publickey).\n" +
		"EOF\n" +
		"exit 255\n"
	must(t, os.WriteFile(failSSH, []byte(script), 0o700))
	opts.SSHBin = failSSH

	res, code, err := Push(context.Background(), cfg, opts)
	if err == nil || code != 4 || res.ErrorCode != "push_failed" {
		t.Fatalf("code=%d err=%v res=%+v", code, err, res)
	}
	if strings.ContainsAny(res.Error, "\r\n") {
		t.Fatalf("push error is not one line: %q", res.Error)
	}
	for _, want := range []string{"Permission denied (publickey).", "bad permissions", "Does this work: ssh air"} {
		if !strings.Contains(res.Error, want) {
			t.Fatalf("missing %q in %q", want, res.Error)
		}
	}
	for _, secret := range []string{"/Users/noa", "secret_id_ed25519", "other_key", ".ssh"} {
		if strings.Contains(res.Error, secret) {
			t.Fatalf("key path leaked (%q) in %q", secret, res.Error)
		}
	}
}
