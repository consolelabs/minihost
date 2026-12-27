package upgrade

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/testenv"
)

type stubCheckReader struct {
	files        map[string][]byte
	stats        map[string]probe.PathStat
	brewOutdated string
	brewTaps     string
	softwareOut  string
	defaultsOut  string
	httpBody     map[string][]byte
}

func (s *stubCheckReader) RunRead(_ context.Context, env []string, name string, args ...string) probe.CmdResult {
	j := name + " " + strings.Join(args, " ")
	switch {
	case strings.Contains(j, "brew tap"):
		return probe.CmdResult{Stdout: s.brewTaps}
	case strings.Contains(j, "brew outdated"):
		if !hasEnvValue(env, "HOMEBREW_NO_AUTO_UPDATE=1") {
			return probe.CmdResult{ExitCode: 2, Err: errors.New("missing HOMEBREW_NO_AUTO_UPDATE=1")}
		}
		return probe.CmdResult{Stdout: s.brewOutdated}
	case strings.Contains(j, "softwareupdate"):
		return probe.CmdResult{Stdout: s.softwareOut}
	case strings.Contains(j, "defaults read"):
		return probe.CmdResult{Stdout: s.defaultsOut}
	}
	return probe.CmdResult{ExitCode: 1}
}
func (s *stubCheckReader) ReadFile(p string) ([]byte, error) {
	if b, ok := s.files[p]; ok {
		return b, nil
	}
	return nil, os.ErrNotExist
}
func (s *stubCheckReader) ReadDir(string) ([]fs.DirEntry, error) { return nil, os.ErrNotExist }
func (s *stubCheckReader) Stat(p string) (probe.PathStat, error) { return s.stats[p], nil }
func (s *stubCheckReader) HTTPGet(_ context.Context, url string) (int, []byte, error) {
	if b, ok := s.httpBody[url]; ok {
		return 200, b, nil
	}
	return 404, nil, nil
}

func TestUpgradeGuards_ReadAndMutate(t *testing.T) {
	er := "/usr/local/libexec/estate-root"
	readRefused := []struct {
		env  []string
		cmd  string
		args []string
	}{
		{nil, "sudo", []string{"ls"}},
		{nil, "op", []string{"read", "op://example/y/z"}},
		{nil, "snapshot-now.sh", nil},
		{nil, "/bin/bash", []string{"tools/home/snapshot-now.sh"}},
		{nil, "launchctl", []string{"kickstart", "-k", "system/foo"}},
		{nil, "softwareupdate", []string{"-i", "-a"}},
		{nil, "softwareupdate", []string{"--install", "--all"}},
		{nil, "defaults", []string{"write", "com.apple.SoftwareUpdate", "AutomaticallyInstallMacOSUpdates", "-bool", "false"}},
		{nil, "tmutil", []string{"localsnapshot"}},
		{nil, "ollama", []string{"pull", "qwen3-vl:30b"}},
		{nil, "npm", []string{"install", "-g", "openclaw@1.0.0"}},
		{nil, "brew", []string{"upgrade", "age"}},
		{nil, "brew", []string{"outdated", "--json=v2"}},
	}
	for _, tc := range readRefused {
		if err := checkUpgradeReadCmd(er, tc.env, tc.cmd, tc.args); err == nil {
			t.Fatalf("read guard allowed %s %v", tc.cmd, tc.args)
		}
	}
	if err := checkUpgradeReadCmd(er, []string{"HOMEBREW_NO_AUTO_UPDATE=1"}, "brew", []string{"outdated", "--json=v2"}); err != nil {
		t.Fatalf("read guard refused safe brew outdated: %v", err)
	}
	if err := checkUpgradeReadCmd(er, nil, "/usr/sbin/softwareupdate", []string{"-l", "--no-scan"}); err != nil {
		t.Fatalf("read guard refused safe softwareupdate -l: %v", err)
	}
	if err := checkUpgradeMutateCmd(er, "estate-root", []string{"bogus-verb"}); !errors.Is(err, ErrMissingEstateRootVerb) {
		t.Fatalf("expected ErrMissingEstateRootVerb, got %v", err)
	}
	if err := checkUpgradeMutateCmd(er, "estate-root", []string{"softwareupdate-auto-os", "off"}); err != nil {
		t.Fatalf("expected allowed softwareupdate-auto-os, got %v", err)
	}
	if err := checkUpgradeMutateCmd(er, "brew", []string{"--evil"}); err == nil {
		t.Fatalf("mutate guard allowed unsafe brew subcommand")
	}
	if err := checkUpgradeMutateCmd(er, "ollama", []string{"--flag:latest"}); err == nil {
		t.Fatalf("mutate guard allowed unsafe ollama ref")
	}
	if err := checkProtectedReadPath("/Users/noa/.caddy/secrets.env"); err == nil {
		t.Fatalf("protected path guard allowed secrets.env")
	}
	if err := checkProtectedReadPath("/Users/noa/.config/minihost/fleet-hub-token"); err == nil {
		t.Fatalf("protected path guard allowed fleet-hub-token")
	}
	if err := checkProtectedReadPath("/Users/noa/.config/minihost/fleet-watch-key"); err == nil {
		t.Fatalf("protected path guard allowed fleet-watch-key")
	}
	if err := checkProtectedReadPath("/Users/noa/.config/minihost/fleet-connect-token"); err == nil {
		t.Fatalf("protected path guard allowed fleet-connect-token")
	}
	if got := ParseSnapshotName("Created local snapshot with date: 2026-12-21-195500\ncom.apple.TimeMachine.2026-12-21-195500.local"); got != "com.apple.TimeMachine.2026-12-21-195500.local" {
		t.Fatalf("unexpected snapshot name %q", got)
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

func TestRunCmdWithPgid_KillsChildProcessGroupOnTimeout(t *testing.T) {
	script := testenv.Script(t, "sleep 300 & echo $!; wait")
	// Under load the shell can be killed before it has started its child. Then it gets more time.
	for limit := 150 * time.Millisecond; ; limit *= 2 {
		ctx, cancel := context.WithTimeout(context.Background(), limit)
		res := runCmdWithPgid(ctx, nil, "/bin/sh", script)
		cancel()
		if !errors.Is(res.Err, context.DeadlineExceeded) {
			t.Fatalf("expected timeout error, got %v (stdout=%q)", res.Err, res.Stdout)
		}
		if pid, err := strconv.Atoi(strings.TrimSpace(res.Stdout)); err == nil && pid > 0 {
			waitGone(t, pid)
			return
		}
		if limit > 30*time.Second {
			t.Fatalf("the shell never started its child: %q", res.Stdout)
		}
	}
}

func TestFileTxStore_LockAndJournal(t *testing.T) {
	stateDir := filepath.Join(t.TempDir(), "state")
	s := NewFileTxStore(stateDir)
	if held, _, _, err := s.HasLock(); err != nil || held {
		t.Fatalf("expected no lock, got held=%v err=%v", held, err)
	}
	if id, st, err := s.FindUnfinishedTx(); err != nil || id != "" || st != "" {
		t.Fatalf("expected no unfinished tx, got id=%q st=%q err=%v", id, st, err)
	}
	if _, err := os.Stat(stateDir); !os.IsNotExist(err) {
		t.Fatalf("read-only tx checks must not create stateDir")
	}
	if err := s.AcquireLock("p1"); err != nil {
		t.Fatalf("AcquireLock failed: %v", err)
	}
	if err := s.AcquireLock("p2"); err == nil {
		t.Fatalf("expected exclusive lock collision")
	}
	if err := s.ReleaseLock("p2"); err == nil {
		t.Fatalf("expected owner mismatch refusal")
	}
	for _, st := range []string{"preflight_ok", "applying", "verifying", "rolling_back", "partial_failed"} {
		if err := s.SaveJournal(&TxJournal{SchemaVersion: 1, PlanID: "p1", Kind: "upgrade", State: st}); err != nil {
			t.Fatalf("SaveJournal(%s): %v", st, err)
		}
		id, got, err := s.FindUnfinishedTx()
		if err != nil || id != "p1" || got != st {
			t.Fatalf("FindUnfinishedTx(%s) got id=%q st=%q err=%v", st, id, got, err)
		}
	}
	if err := s.SaveJournal(&TxJournal{SchemaVersion: 1, PlanID: "p1", Kind: "upgrade", State: "committed"}); err != nil {
		t.Fatal(err)
	}
	if id, _, err := s.FindUnfinishedTx(); err != nil || id != "" {
		t.Fatalf("committed tx should not be unfinished, got id=%q err=%v", id, err)
	}
	if err := s.ReleaseLock("p1"); err != nil {
		t.Fatalf("ReleaseLock(p1) failed: %v", err)
	}
}

func TestCheckParsersAndRiskClassifier(t *testing.T) {
	layers, err := ParseLayers("all")
	if err != nil || len(layers) != 4 {
		t.Fatalf("ParseLayers(all) got %v %v", layers, err)
	}
	if _, err := ParseLayers("bogus"); err == nil {
		t.Fatalf("expected invalid layer error")
	}
	if risk, ev := ClassifyBump("CVE-2026-9999 <script>@all "+strings.Repeat("a", 180), false); risk != "security" || strings.ContainsAny(ev, "@<>") || len(ev) > 140 {
		t.Fatalf("bad security classification: %q %q", risk, ev)
	}
	if risk, _ := ClassifyBump("breaking: changed api", false); risk != "breaking" {
		t.Fatalf("expected breaking, got %q", risk)
	}
	if risk, _ := ClassifyBump("typo fix", true); risk != "untrusted" {
		t.Fatalf("expected untrusted, got %q", risk)
	}
	pins, err := ParseAgentPins([]byte("# c\nody | ex/ody | abc1234 | review\n"))
	if err != nil || len(pins) != 1 || pins[0].Repo != "ex/ody" {
		t.Fatalf("ParseAgentPins: %v %v", pins, err)
	}
	digest := "sha256:" + strings.Repeat("a", 64)
	opins, err := ParseOllamaPins([]byte("# c\nqwen3-vl:30b # " + digest + "\n"))
	if err != nil || len(opins) != 1 || opins[0].PinnedDigest != digest {
		t.Fatalf("ParseOllamaPins: %v %v", opins, err)
	}

	tmp := t.TempDir()
	locksDir := filepath.Join(tmp, "locks")
	if err := os.MkdirAll(locksDir, 0o700); err != nil {
		t.Fatal(err)
	}
	lf, err := os.OpenFile(filepath.Join(locksDir, "brew.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer lf.Close()
	if err := syscall.Flock(int(lf.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	defer syscall.Flock(int(lf.Fd()), syscall.LOCK_UN)

	cfg, err := config.Parse(`
schema_version = 2
[host]
name = "noa-mini"
systems_file = "tools/watch/systems.json"
[storage.internal]
mount = "/"
max_used_pct = 80
[packages]
brew_formulae = ["age"]
agent_pins_file = "agent-pins.txt"
ollama_pins = "ollama-models.txt"
[system_settings.security]
softwareupdate_auto_os = false
[root_wall]
libexec_dir = "/usr/local/libexec/mini-root"
log_dir = "/var/log/mini-root"
estate_root_bin = "/usr/local/libexec/estate-root"
required_team = "TEAM000000"
`)
	if err != nil {
		t.Fatal(err)
	}
	optDir, ollamaDir := filepath.Join(tmp, "opt"), filepath.Join(tmp, "ollama")
	sr := &stubCheckReader{
		files: map[string][]byte{
			filepath.Join(tmp, "agent-pins.txt"):                                []byte("# empty\n"),
			filepath.Join(tmp, "ollama-models.txt"):                             []byte("qwen3-vl:30b # " + digest + "\n"),
			filepath.Join(ollamaDir, "registry.ollama.ai/library/qwen3-vl/30b"): []byte(`{"config":{"digest":"` + digest + `"}}`),
		},
		stats:        map[string]probe.PathStat{filepath.Join(optDir, "age"): {Exists: true, IsDir: true}},
		brewOutdated: `{"formulae":[{"name":"age","installed_versions":["1.0"],"current_version":"1.1","pinned":false}],"casks":[]}`,
		softwareOut:  "* Label: macOS Update\n",
		defaultsOut:  "1\n",
	}
	rep, cerr := CollectChecks(context.Background(), cfg, layers, Options{
		Reader: sr, RepoRoot: tmp, BrewOptDir: optDir, BrewLocksDir: locksDir, OllamaManifestDir: ollamaDir,
	})
	if cerr != nil {
		t.Fatalf("CollectChecks: %v", cerr)
	}
	if !rep.Brew.LockHeld || len(rep.Brew.OutdatedDeclared) != 1 || rep.Ollama.Models[0].Status != "current" || len(rep.MacOS.UpdatesAvailable) != 1 || !rep.MacOS.AutoOSDrift {
		t.Fatalf("unexpected CollectChecks report: %+v", rep)
	}
}
