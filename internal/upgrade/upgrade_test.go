package upgrade

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/executor"
	"github.com/consolelabs/minihost/internal/noa"
	"github.com/consolelabs/minihost/internal/probe"
	_ "github.com/consolelabs/minihost/internal/testenv"
	txpkg "github.com/consolelabs/minihost/internal/tx"
)

type fakeReader struct {
	files    map[string][]byte
	dirs     map[string][]fs.DirEntry
	stats    map[string]probe.PathStat
	httpResp map[string]struct {
		code int
		body []byte
		err  error
	}
	brewOutdated    string
	brewOutdatedErr error
	brewTaps        string
	diskLink        string
	diskLinkExit    int
	diskutilOut     string
	diskutilExit    int
	tailnetOut      string
	tailnetExit     int
	softwareOut     string
	softwareExit    int
	defaultsAutoOS  string
	defaultsExit    int
	tmutilSnaps     string
	openclawVer     string
	npmView         string
	containerVer    string
	commands        []string
}

func newFakeReader() *fakeReader {
	return &fakeReader{
		files: map[string][]byte{},
		dirs:  map[string][]fs.DirEntry{},
		stats: map[string]probe.PathStat{},
		httpResp: map[string]struct {
			code int
			body []byte
			err  error
		}{},
		brewOutdated:   `{"formulae":[],"casks":[]}`,
		brewTaps:       "noa/tools\n",
		diskLink:       "DISK   MODEL  BUS          LINK        VOLUMES\ndisk6  WD     Thunderbolt  TB3 40Gb/s  Projects (/Volumes/Projects)\n",
		diskutilOut:    "Mount Point: /Volumes/Projects\nOwners: Enabled\n",
		tailnetOut:     "  ✓ Homebrew tailscaled up (node noa-mini)\n  ✓ Tailscale.app node up (mac-mini)\n  ✓ 198.51.100.10 on utun0\n  ✓ 198.51.100.11 on utun5\n",
		softwareOut:    "Software Update Tool\n\nNo new software available.\n",
		defaultsAutoOS: "0\n",
	}
}

func (f *fakeReader) RunRead(_ context.Context, env []string, name string, args ...string) probe.CmdResult {
	j := name + " " + strings.Join(args, " ")
	f.commands = append(f.commands, j)
	if name == "brew" || strings.HasSuffix(name, "/brew") {
		if len(args) > 0 && args[0] == "outdated" {
			hasNoAuto := false
			for _, e := range env {
				if e == "HOMEBREW_NO_AUTO_UPDATE=1" {
					hasNoAuto = true
				}
			}
			if !hasNoAuto {
				return probe.CmdResult{ExitCode: 2, Err: errors.New("refused brew outdated without HOMEBREW_NO_AUTO_UPDATE=1")}
			}
			return probe.CmdResult{Stdout: f.brewOutdated, Err: f.brewOutdatedErr}
		}
		if len(args) > 0 && args[0] == "tap" && len(args) == 1 {
			return probe.CmdResult{Stdout: f.brewTaps}
		}
	}
	switch {
	case strings.Contains(j, "disk-link-check"):
		return probe.CmdResult{Stdout: f.diskLink, ExitCode: f.diskLinkExit}
	case strings.Contains(j, "diskutil info"):
		return probe.CmdResult{Stdout: f.diskutilOut, ExitCode: f.diskutilExit}
	case strings.Contains(j, "mini-tailnet-doctor"):
		return probe.CmdResult{Stdout: f.tailnetOut, ExitCode: f.tailnetExit}
	case strings.Contains(j, "softwareupdate"):
		return probe.CmdResult{Stdout: f.softwareOut, ExitCode: f.softwareExit}
	case strings.Contains(j, "defaults read"):
		return probe.CmdResult{Stdout: f.defaultsAutoOS, ExitCode: f.defaultsExit}
	case strings.Contains(j, "tmutil listlocalsnapshots"):
		return probe.CmdResult{Stdout: f.tmutilSnaps}
	case strings.Contains(j, "openclaw --version"):
		return probe.CmdResult{Stdout: f.openclawVer}
	case strings.Contains(j, "npm view openclaw"):
		return probe.CmdResult{Stdout: f.npmView}
	case strings.Contains(j, "container --version"):
		return probe.CmdResult{Stdout: f.containerVer}
	}
	return probe.CmdResult{ExitCode: 1}
}

func (f *fakeReader) ReadFile(p string) ([]byte, error) {
	if b, ok := f.files[p]; ok {
		return b, nil
	}
	return os.ReadFile(p)
}

func (f *fakeReader) ReadDir(p string) ([]fs.DirEntry, error) {
	if d, ok := f.dirs[p]; ok {
		return d, nil
	}
	return nil, os.ErrNotExist
}

func (f *fakeReader) Stat(p string) (probe.PathStat, error) {
	if s, ok := f.stats[p]; ok {
		return s, nil
	}
	return probe.PathStat{}, nil
}

func (f *fakeReader) HTTPGet(_ context.Context, url string) (int, []byte, error) {
	if r, ok := f.httpResp[url]; ok {
		return r.code, r.body, r.err
	}
	return 404, nil, nil
}

type fakeMutator struct {
	calls         []string
	snapName      string
	snapErr       error
	failStepMatch string
	failStepErr   error
	rollbackErr   error
	postPullHook  func(modelRef string)
	rolledBack    []string
}

func (m *fakeMutator) RunSnapshot(_ context.Context, helperPath string) (string, string, error) {
	m.calls = append(m.calls, "snapshot:"+filepath.Base(helperPath))
	if m.snapErr != nil {
		return "", "snapshot error", m.snapErr
	}
	name := m.snapName
	if name == "" {
		name = "com.apple.TimeMachine.2026-12-21-195500.local"
	}
	return name, name, nil
}

func (m *fakeMutator) RunBrew(_ context.Context, args ...string) probe.CmdResult {
	cmd := "brew:" + strings.Join(args, " ")
	m.calls = append(m.calls, cmd)
	if m.failStepMatch != "" && strings.Contains(cmd, m.failStepMatch) {
		return probe.CmdResult{ExitCode: 1, Stderr: "brew failed", Err: m.failStepErr}
	}
	return probe.CmdResult{}
}

func (m *fakeMutator) RunOllamaPull(_ context.Context, modelRef string) probe.CmdResult {
	cmd := "ollama:pull:" + modelRef
	m.calls = append(m.calls, cmd)
	if m.failStepMatch != "" && strings.Contains(cmd, m.failStepMatch) {
		return probe.CmdResult{ExitCode: 1, Stderr: "pull failed", Err: m.failStepErr}
	}
	if m.postPullHook != nil {
		m.postPullHook(modelRef)
	}
	return probe.CmdResult{}
}

func (m *fakeMutator) RunAgentUpgrade(_ context.Context, tool string, args ...string) probe.CmdResult {
	cmd := "agent:" + tool + ":" + strings.Join(args, " ")
	m.calls = append(m.calls, cmd)
	if m.failStepMatch != "" && strings.Contains(cmd, m.failStepMatch) {
		return probe.CmdResult{ExitCode: 1, Stderr: "agent upgrade failed", Err: m.failStepErr}
	}
	return probe.CmdResult{}
}

func (m *fakeMutator) RunEstateRoot(_ context.Context, _, verb string, args ...string) probe.CmdResult {
	if !allowedUpgradeEstateRootVerbs[verb] {
		return probe.CmdResult{ExitCode: 3, Err: ErrMissingEstateRootVerb}
	}
	cmd := "estate-root:" + verb + ":" + strings.Join(args, " ")
	m.calls = append(m.calls, cmd)
	if m.failStepMatch != "" && strings.Contains(cmd, m.failStepMatch) {
		return probe.CmdResult{ExitCode: 1, Stderr: "estate-root failed", Err: m.failStepErr}
	}
	return probe.CmdResult{}
}

func (m *fakeMutator) RollbackStep(_ context.Context, _, snapshotName string, step TxStep) error {
	m.calls = append(m.calls, "rollback:"+step.ID+":"+snapshotName)
	if m.rollbackErr != nil {
		return m.rollbackErr
	}
	m.rolledBack = append(m.rolledBack, step.ID)
	return nil
}

func testConfig(t *testing.T) *config.Config {
	src := `
schema_version = 2
[host]
name = "noa-mini"
systems_file = "tools/watch/systems.json"
[storage.internal]
mount = "/"
max_used_pct = 80
[[storage.external]]
id = "projects"
volume = "Projects"
mount = "/Volumes/Projects"
tier = "ci-warm"
required_bus = "Thunderbolt"
owners_enabled = true
[network.tailscale]
peer_probe_ip = "198.51.100.12"
[[network.tailscale.nodes]]
name = "noa-mini"
kind = "brew-tailscaled"
expected_ip = "198.51.100.10"
[[network.tailscale.nodes]]
name = "mac-mini"
kind = "app"
expected_ip = "198.51.100.11"
[packages]
brew_taps = ["noa/tools"]
brew_formulae = ["age", "gh", "mosh"]
brew_casks = ["ghostty"]
agent_pins_file = "tools/home/agent-pins.txt"
ollama_pins = "tools/home/ollama-models.txt"
[packages.brew_formula_opts]
mosh = { args = ["HEAD"] }
[system_settings.security]
softwareupdate_auto_os = false
[root_wall]
libexec_dir = "/usr/local/libexec/mini-root"
log_dir = "/var/log/mini-root"
estate_root_bin = "/usr/local/libexec/estate-root"
required_team = "TEAM000000"
[backup]
snapshot_helper = "tools/home/snapshot-now.sh"
`
	cfg, err := config.Parse(src)
	if err == nil {
		cfg.HostTools, err = config.ReadHostTools(noa.Dir(t))
	}
	if err != nil {
		panic(err)
	}
	cfg.HostTools.Gone = nil // the tests have stand-ins for the scripts
	return cfg
}

func seedInstalled(fr *fakeReader, optDir, caskDir string, formulae, casks []string) {
	for _, f := range formulae {
		fr.stats[filepath.Join(optDir, filepath.Base(f))] = probe.PathStat{Exists: true, IsDir: true}
	}
	for _, c := range casks {
		fr.stats[filepath.Join(caskDir, filepath.Base(c))] = probe.PathStat{Exists: true, IsDir: true}
	}
}

func synthDigest(ch string) string { return "sha256:" + strings.Repeat(ch, 64) }

// covers: H13 H27 A13
func TestUpgrade_TC_HOST_05_HappyPathWithSnapshot(t *testing.T) {
	cfg := testConfig(t)
	tmp := t.TempDir()
	optDir, caskDir, locksDir, stateDir, repo := filepath.Join(tmp, "opt"), filepath.Join(tmp, "cask"), filepath.Join(tmp, "locks"), filepath.Join(tmp, "state"), filepath.Join(tmp, "repo")
	fr := newFakeReader()
	seedInstalled(fr, optDir, caskDir, []string{"age", "gh", "mosh"}, []string{"ghostty"})
	fr.brewOutdated = `{"formulae":[{"name":"age","installed_versions":["1.3.2"],"current_version":"1.4.0","pinned":false}],"casks":[]}`
	fm := &fakeMutator{}
	tx := NewFileTxStore(stateDir)
	rep, code, err := RunUpgrade(context.Background(), cfg, Options{
		Reader: fr, Mutator: fm, Tx: tx, RepoRoot: repo, StateDir: stateDir,
		BrewOptDir: optDir, BrewCaskDir: caskDir, BrewLocksDir: locksDir,
		Layer: "brew", Apply: true, Now: time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC),
	})
	if err != nil || code != 0 {
		t.Fatalf("code=%d err=%v rep=%+v", code, err, rep)
	}
	if !rep.SnapshotTaken || rep.HostState != "converged" || rep.TxState != "committed" {
		t.Fatalf("unexpected state snap=%v host=%s tx=%s", rep.SnapshotTaken, rep.HostState, rep.TxState)
	}
	if len(fm.calls) < 2 || !strings.HasPrefix(fm.calls[0], "snapshot:") || fm.calls[1] != "brew:upgrade age" {
		t.Fatalf("snapshot must run before brew upgrade, calls=%v", fm.calls)
	}
	if held, _, _, _ := tx.HasLock(); held {
		t.Fatalf("apply.lock still held after commit")
	}
	j, jerr := tx.LoadJournal(rep.PlanID)
	if jerr != nil || j.State != "committed" {
		t.Fatalf("journal load err=%v state=%+v", jerr, j)
	}
}

// A script that is gone or has no name stops upgrade before the snapshot and the first step.
func TestUpgradeNeedsItsScripts(t *testing.T) {
	for _, name := range []string{"disk_links", "snapshot", "tailnet"} {
		for _, isGone := range []bool{true, false} {
			cfg, tmp := testConfig(t), t.TempDir()
			want := name + " is not set up on this host"
			if isGone {
				cfg.HostTools.Gone, want = []string{name}, cfg.Path(name)+" is not there"
			} else {
				delete(cfg.HostTools.Run, name)
			}
			fr, fm, tx := newFakeReader(), &fakeMutator{}, NewFileTxStore(filepath.Join(tmp, "state"))
			seedInstalled(fr, filepath.Join(tmp, "opt"), filepath.Join(tmp, "cask"), []string{"age", "gh", "mosh"}, []string{"ghostty"})
			fr.brewOutdated = `{"formulae":[{"name":"age","installed_versions":["1.3.2"],"current_version":"1.4.0","pinned":false}],"casks":[]}`
			rep, code, err := RunUpgrade(context.Background(), cfg, Options{
				Reader: fr, Mutator: fm, Tx: tx, RepoRoot: filepath.Join(tmp, "repo"), StateDir: filepath.Join(tmp, "state"),
				BrewOptDir: filepath.Join(tmp, "opt"), BrewCaskDir: filepath.Join(tmp, "cask"), BrewLocksDir: filepath.Join(tmp, "locks"), Layer: "brew", Apply: true,
			})
			held, _, _, _ := tx.HasLock()
			if err != nil || code != 3 || rep.RefusalCode != "script_missing" || !strings.Contains(strings.Join(rep.Preflight.Reasons, " "), want) || len(fm.calls) > 0 || held {
				t.Errorf("without %s (gone %v): code %d %v, ran %v, %+v", name, isGone, code, err, fm.calls, rep)
			}
		}
	}
}

// covers: H13r A2g
func TestUpgrade_TC_HOST_06_RefusedWithoutSnapshot(t *testing.T) {
	cfg := testConfig(t)
	tmp := t.TempDir()
	optDir, caskDir, locksDir, stateDir, repo := filepath.Join(tmp, "opt"), filepath.Join(tmp, "cask"), filepath.Join(tmp, "locks"), filepath.Join(tmp, "state"), filepath.Join(tmp, "repo")
	fr := newFakeReader()
	seedInstalled(fr, optDir, caskDir, []string{"age", "gh", "mosh"}, []string{"ghostty"})
	fr.brewOutdated = `{"formulae":[{"name":"age","installed_versions":["1.3.2"],"current_version":"1.4.0","pinned":false}],"casks":[]}`
	fm := &fakeMutator{snapErr: errors.New("permission denied")}
	rep, code, err := RunUpgrade(context.Background(), cfg, Options{
		Reader: fr, Mutator: fm, Tx: NewFileTxStore(stateDir), RepoRoot: repo, StateDir: stateDir,
		BrewOptDir: optDir, BrewCaskDir: caskDir, BrewLocksDir: locksDir,
		Layer: "brew", Apply: true,
	})
	if err != nil || code != 3 || rep.RefusalCode != "snapshot_failed" || rep.HostState != "converged" || rep.TxState != "planned" {
		t.Fatalf("expected snapshot_failed exit 3, got code=%d refusal=%s host=%s tx=%s err=%v", code, rep.RefusalCode, rep.HostState, rep.TxState, err)
	}
	for _, c := range fm.calls {
		if strings.HasPrefix(c, "brew:") || strings.HasPrefix(c, "ollama:") || strings.HasPrefix(c, "agent:") {
			t.Fatalf("mutated after snapshot failure: %v", fm.calls)
		}
	}
	for _, layer := range []string{"brew", "macos", "all"} {
		fm2 := &fakeMutator{}
		r2, c2, e2 := RunUpgrade(context.Background(), cfg, Options{
			Reader: fr, Mutator: fm2, Tx: NewFileTxStore(stateDir), RepoRoot: repo, StateDir: stateDir,
			BrewOptDir: optDir, BrewCaskDir: caskDir, BrewLocksDir: locksDir,
			Layer: layer, SkipSnapshot: true, Apply: true,
		})
		if e2 != nil || c2 != 3 || r2.RefusalCode != "snapshot_failed" || len(fm2.calls) != 0 {
			t.Fatalf("layer=%s --skip-snapshot must refuse exit 3 with 0 calls, got code=%d refusal=%s calls=%v err=%v", layer, c2, r2.RefusalCode, fm2.calls, e2)
		}
	}
	ollamaDir := filepath.Join(tmp, "ollama")
	fr.files[filepath.Join(repo, cfg.Packages.OllamaPins)] = []byte("qwen3-vl:30b # " + synthDigest("a") + "\n")
	fr.tmutilSnaps = "Snapshots for disk /:\n"
	fm3 := &fakeMutator{}
	r3, c3, e3 := RunUpgrade(context.Background(), cfg, Options{
		Reader: fr, Mutator: fm3, Tx: NewFileTxStore(stateDir), RepoRoot: repo, StateDir: stateDir,
		OllamaManifestDir: ollamaDir, Layer: "ollama", SkipSnapshot: true, Apply: true,
		Now: time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC),
	})
	if e3 != nil || c3 != 3 || r3.RefusalCode != "snapshot_failed" || len(fm3.calls) != 0 {
		t.Fatalf("ollama --skip-snapshot without today snapshot must refuse exit 3, got code=%d refusal=%s calls=%v err=%v", c3, r3.RefusalCode, fm3.calls, e3)
	}
}

// covers: H28 A2a
func assertOpenJournalNoLock(t *testing.T, tx *FileTxStore) {
	t.Helper()
	if held, _, _, _ := tx.HasLock(); held {
		t.Fatalf("apply.lock flock must be released while open journal blocks next run")
	}
	if id, st, _ := tx.FindUnfinishedTx(); id == "" || st != "partial_failed" {
		t.Fatalf("expected open partial_failed journal, got id=%q st=%q", id, st)
	}
}

func TestUpgrade_TC_HOST_07_UpgradeFailRollsBack(t *testing.T) {
	cfg := testConfig(t)
	tmp := t.TempDir()
	optDir, caskDir, locksDir, stateDir, repo := filepath.Join(tmp, "opt"), filepath.Join(tmp, "cask"), filepath.Join(tmp, "locks"), filepath.Join(tmp, "state"), filepath.Join(tmp, "repo")
	fr := newFakeReader()
	seedInstalled(fr, optDir, caskDir, []string{"age", "gh", "mosh"}, []string{"ghostty"})
	fr.brewOutdated = `{"formulae":[{"name":"age","installed_versions":["1.3.2"],"current_version":"1.4.0","pinned":false},{"name":"gh","installed_versions":["2.1.0"],"current_version":"2.2.0","pinned":false}],"casks":[]}`
	fm := &fakeMutator{failStepMatch: "gh", failStepErr: errors.New("checksum mismatch")}
	tx := NewFileTxStore(stateDir)
	rep, code, err := RunUpgrade(context.Background(), cfg, Options{
		Reader: fr, Mutator: fm, Tx: tx, RepoRoot: repo, StateDir: stateDir,
		BrewOptDir: optDir, BrewCaskDir: caskDir, BrewLocksDir: locksDir,
		Layer: "brew", Apply: true,
	})
	if err != nil || code != 4 || rep.TxState != "partial_failed" || rep.HostState != "degraded" || rep.ErrorCode != "manual_rollback_required" {
		t.Fatalf("expected partial_failed degraded manual_rollback_required exit 4, got code=%d tx=%s host=%s errCode=%s err=%v", code, rep.TxState, rep.HostState, rep.ErrorCode, err)
	}
	if rep.HumanGate == nil || rep.HumanGate.Code != "human_gate_required" ||
		!strings.Contains(rep.HumanGate.Reason, rep.SnapshotName) ||
		!strings.Contains(rep.HumanGate.CommandHint, rep.SnapshotName) {
		t.Fatalf("expected human_gate naming snapshot %q, got %+v", rep.SnapshotName, rep.HumanGate)
	}
	for _, s := range rep.Steps {
		if s.Status != "manual_restore_required" {
			t.Fatalf("step %s status=%q want=manual_restore_required", s.ID, s.Status)
		}
	}
	if len(fm.rolledBack) != 2 || fm.rolledBack[0] != "u2" || fm.rolledBack[1] != "u1" {
		t.Fatalf("expected reverse rollback [u2 u1], got %v", fm.rolledBack)
	}
	assertOpenJournalNoLock(t, tx)
	if j, jerr := tx.LoadJournal(rep.PlanID); jerr != nil || j.State != "partial_failed" || j.ErrorCode != "manual_rollback_required" {
		t.Fatalf("journal load err=%v j=%+v", jerr, j)
	}
	repNext, codeNext, errNext := RunUpgrade(context.Background(), cfg, Options{
		Reader: fr, Mutator: &fakeMutator{}, Tx: tx, RepoRoot: repo, StateDir: stateDir,
		BrewOptDir: optDir, BrewCaskDir: caskDir, BrewLocksDir: locksDir,
		Layer: "brew", Apply: true,
	})
	if errNext != nil || codeNext != 3 || repNext.RefusalCode != "unfinished_tx_exists" {
		t.Fatalf("follow-up run must refuse unfinished_tx_exists exit 3, got code=%d refusal=%s err=%v", codeNext, repNext.RefusalCode, errNext)
	}
}

// covers: A2d A2e
// Tests degraded disk/tailnet preflight refusals, not TC-HOST-10 (fresh + upgrade_start is IMPOSSIBLE in sm-host).
func TestUpgrade_DegradedPreflightRefused(t *testing.T) {
	cfg := testConfig(t)
	tmp := t.TempDir()
	cases := []struct {
		name     string
		mod      func(*fakeReader)
		wantCode string
	}{
		{"disk_missing", func(f *fakeReader) { f.diskLink = "FLAG: Projects not found\n"; f.diskLinkExit = 1 }, "disk_missing"},
		{"disk_usb_fallback", func(f *fakeReader) {
			f.diskLink = "Projects links over USB instead of Thunderbolt\n"
			f.diskLinkExit = 1
		}, "disk_usb_fallback"},
		{"tailnet_down", func(f *fakeReader) { f.tailnetOut = "  ✗ Tailscale.app accept-routes=true\n"; f.tailnetExit = 1 }, "tailnet_down"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fr := newFakeReader()
			tc.mod(fr)
			fm := &fakeMutator{}
			rep, code, err := RunUpgrade(context.Background(), cfg, Options{
				Reader: fr, Mutator: fm, Tx: NewFileTxStore(filepath.Join(tmp, tc.name)),
				RepoRoot: filepath.Join(tmp, "repo"), StateDir: filepath.Join(tmp, tc.name),
				Layer: "brew", Apply: true,
			})
			if err != nil || code != 3 || rep.RefusalCode != tc.wantCode || len(fm.calls) != 0 {
				t.Fatalf("got code=%d refusal=%s calls=%v err=%v", code, rep.RefusalCode, fm.calls, err)
			}
		})
	}
}

// covers: A2f
func TestUpgrade_TC_APPLY_04_BrewLockRefused(t *testing.T) {
	cfg := testConfig(t)
	tmp := t.TempDir()
	locksDir := filepath.Join(tmp, "locks")
	if err := os.MkdirAll(locksDir, 0o700); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join(locksDir, "age.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	defer syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	fr := newFakeReader()
	fm := &fakeMutator{}
	rep, code, rerr := RunUpgrade(context.Background(), cfg, Options{
		Reader: fr, Mutator: fm, Tx: NewFileTxStore(filepath.Join(tmp, "state")),
		RepoRoot: filepath.Join(tmp, "repo"), StateDir: filepath.Join(tmp, "state"),
		BrewLocksDir: locksDir, Layer: "brew", Apply: true,
	})
	if rerr != nil || code != 3 || rep.RefusalCode != "brew_lock_held" || len(fm.calls) != 0 {
		t.Fatalf("expected brew_lock_held exit 3, got code=%d refusal=%s calls=%v err=%v", code, rep.RefusalCode, fm.calls, rerr)
	}
}

func TestUpgrade_TC_APPLY_09_UpgradePreflightWithoutSnapshot(t *testing.T) {
	if err := checkSnapshotGate(true, false); err == nil || !strings.Contains(err.Error(), "snapshot_failed") {
		t.Fatalf("expected snapshot_failed error, got %v", err)
	}
	if err := checkSnapshotGate(true, true); err != nil {
		t.Fatalf("unexpected error when snapshot taken: %v", err)
	}
	if err := checkSnapshotGate(false, false); err != nil {
		t.Fatalf("unexpected error when snapshot not required: %v", err)
	}
}

// covers: H28
func TestUpgrade_TC_APPLY_11_FirstStepFailRollsBack(t *testing.T) {
	cfg := testConfig(t)
	tmp := t.TempDir()
	optDir, caskDir, stateDir := filepath.Join(tmp, "opt"), filepath.Join(tmp, "cask"), filepath.Join(tmp, "state")
	fr := newFakeReader()
	seedInstalled(fr, optDir, caskDir, []string{"age", "gh", "mosh"}, []string{"ghostty"})
	fr.brewOutdated = `{"formulae":[{"name":"age","installed_versions":["1.3.2"],"current_version":"1.4.0","pinned":false}],"casks":[]}`
	fm := &fakeMutator{failStepMatch: "age", failStepErr: errors.New("write interrupted")}
	tx := NewFileTxStore(stateDir)
	rep, code, err := RunUpgrade(context.Background(), cfg, Options{
		Reader: fr, Mutator: fm, Tx: tx, RepoRoot: filepath.Join(tmp, "repo"), StateDir: stateDir,
		BrewOptDir: optDir, BrewCaskDir: caskDir, BrewLocksDir: filepath.Join(tmp, "locks"),
		Layer: "brew", Apply: true,
	})
	if err != nil || code != 4 || rep.TxState != "partial_failed" || rep.HostState != "degraded" || rep.ErrorCode != "manual_rollback_required" {
		t.Fatalf("first-step fail (A6) must report partial_failed degraded, got code=%d tx=%s host=%s errCode=%s err=%v", code, rep.TxState, rep.HostState, rep.ErrorCode, err)
	}
	if rep.HumanGate == nil || !strings.Contains(rep.HumanGate.Reason, rep.SnapshotName) || rep.Steps[0].Status != "manual_restore_required" {
		t.Fatalf("expected human_gate naming snapshot and manual_restore_required step, got gate=%+v steps=%+v", rep.HumanGate, rep.Steps)
	}
	assertOpenJournalNoLock(t, tx)
	if len(fm.rolledBack) != 1 || fm.rolledBack[0] != "u1" {
		t.Fatalf("expected u1 rolled back, got %v", fm.rolledBack)
	}
}

// covers: A2a
func TestUpgrade_TC_APPLY_12_ApplyLockHeldRefused(t *testing.T) {
	cfg := testConfig(t)
	stateDir := t.TempDir()
	tx := NewFileTxStore(stateDir)
	if err := tx.AcquireLock("other-plan"); err != nil {
		t.Fatalf("AcquireLock failed: %v", err)
	}
	fr := newFakeReader()
	fm := &fakeMutator{}
	rep, code, err := RunUpgrade(context.Background(), cfg, Options{
		Reader: fr, Mutator: fm, Tx: tx, StateDir: stateDir, RepoRoot: t.TempDir(),
		Layer: "brew", Apply: true,
	})
	if err != nil || code != 3 || rep.RefusalCode != "apply_lock_held" || len(fm.calls) != 0 {
		t.Fatalf("expected apply_lock_held exit 3, got code=%d refusal=%s calls=%v err=%v", code, rep.RefusalCode, fm.calls, err)
	}
}

// covers: A2a A12 A17
func TestUpgrade_TC_APPLY_13_KilledTxAndPartialFailure(t *testing.T) {
	cfg := testConfig(t)
	tmp := t.TempDir()
	optDir, caskDir, stateDir := filepath.Join(tmp, "opt"), filepath.Join(tmp, "cask"), filepath.Join(tmp, "state")
	fr := newFakeReader()
	seedInstalled(fr, optDir, caskDir, []string{"age", "gh", "mosh"}, []string{"ghostty"})
	fr.brewOutdated = `{"formulae":[{"name":"age","installed_versions":["1.3.2"],"current_version":"1.4.0","pinned":false}],"casks":[]}`
	tx := NewFileTxStore(stateDir)
	rep, code, err := RunUpgrade(context.Background(), cfg, Options{
		Reader: fr, Mutator: &fakeMutator{}, Tx: tx, StateDir: stateDir, RepoRoot: filepath.Join(tmp, "repo"),
		BrewOptDir: optDir, BrewCaskDir: caskDir, BrewLocksDir: filepath.Join(tmp, "locks"),
		Layer: "brew", Apply: true,
		FaultHook: func(phase, _ string) error {
			if phase == "applying" {
				return ErrProcessKilled
			}
			return nil
		},
	})
	if err != nil || code != 4 || rep.TxState != "partial_failed" {
		t.Fatalf("killed tx must land partial_failed exit 4, got code=%d tx=%s err=%v", code, rep.TxState, err)
	}
	assertOpenJournalNoLock(t, tx)
	rep2, code2, err2 := RunUpgrade(context.Background(), cfg, Options{
		Reader: fr, Mutator: &fakeMutator{}, Tx: tx, StateDir: stateDir, RepoRoot: filepath.Join(tmp, "repo"),
		BrewOptDir: optDir, BrewCaskDir: caskDir, BrewLocksDir: filepath.Join(tmp, "locks"),
		Layer: "brew", Apply: true,
	})
	if err2 != nil || code2 != 3 || rep2.RefusalCode != "unfinished_tx_exists" {
		t.Fatalf("subsequent run must refuse unfinished_tx_exists, got code=%d refusal=%s err=%v", code2, rep2.RefusalCode, err2)
	}

	stateDir2 := filepath.Join(tmp, "state2")
	tx2 := NewFileTxStore(stateDir2)
	fm2 := &fakeMutator{failStepMatch: "age", failStepErr: errors.New("boom"), rollbackErr: errors.New("rb failed")}
	r3, c3, e3 := RunUpgrade(context.Background(), cfg, Options{
		Reader: fr, Mutator: fm2, Tx: tx2, StateDir: stateDir2, RepoRoot: filepath.Join(tmp, "repo"),
		BrewOptDir: optDir, BrewCaskDir: caskDir, BrewLocksDir: filepath.Join(tmp, "locks"),
		Layer: "brew", Apply: true,
	})
	if e3 != nil || c3 != 4 || r3.TxState != "partial_failed" || r3.ErrorCode != "rollback_failed" {
		t.Fatalf("rollback_fail must leave partial_failed exit 4, got code=%d tx=%s errCode=%s err=%v", c3, r3.TxState, r3.ErrorCode, e3)
	}
	assertOpenJournalNoLock(t, tx2)
}

func TestUpgrade_TC_VERB_05_SnapshotAndMacOSHumanGate(t *testing.T) {
	cfg := testConfig(t)
	tmp := t.TempDir()
	optDir, caskDir, stateDir := filepath.Join(tmp, "opt"), filepath.Join(tmp, "cask"), filepath.Join(tmp, "state")
	fr := newFakeReader()
	seedInstalled(fr, optDir, caskDir, []string{"age", "gh", "mosh"}, []string{"ghostty"})
	fr.brewOutdated = `{"formulae":[{"name":"age","installed_versions":["1.3.2"],"current_version":"1.4.0","pinned":false}],"casks":[]}`
	fr.softwareOut = "Software Update Tool\n\nFinding available software\nSoftware Update found the following new or updated software:\n* Label: macOS Tahoe 26.2-25C56\n\tTitle: macOS Tahoe 26.2, Version: 26.2, Action: restart\n"
	fm := &fakeMutator{}
	rep, code, err := RunUpgrade(context.Background(), cfg, Options{
		Reader: fr, Mutator: fm, Tx: NewFileTxStore(stateDir), StateDir: stateDir, RepoRoot: filepath.Join(tmp, "repo"),
		BrewOptDir: optDir, BrewCaskDir: caskDir, BrewLocksDir: filepath.Join(tmp, "locks"),
		Layer: "macos", Apply: true,
	})
	if err != nil || code != 5 || rep.HumanGate == nil || rep.RefusalCode != "human_gate_required" || len(fm.calls) != 0 {
		t.Fatalf("macos SSV must exit 5 human_gate with 0 calls, got code=%d gate=%+v refusal=%s calls=%v err=%v", code, rep.HumanGate, rep.RefusalCode, fm.calls, err)
	}
	fm2 := &fakeMutator{}
	rep2, code2, err2 := RunUpgrade(context.Background(), cfg, Options{
		Reader: fr, Mutator: fm2, Tx: NewFileTxStore(filepath.Join(tmp, "state-all")), StateDir: filepath.Join(tmp, "state-all"), RepoRoot: filepath.Join(tmp, "repo"),
		BrewOptDir: optDir, BrewCaskDir: caskDir, BrewLocksDir: filepath.Join(tmp, "locks"),
		Layer: "all", Apply: true,
	})
	if err2 != nil || code2 != 5 || rep2.HumanGate == nil || !rep2.SnapshotTaken {
		t.Fatalf("all layer with pending macOS must exit 5 after snapshotting brew, got code=%d snap=%v gate=%+v err=%v", code2, rep2.SnapshotTaken, rep2.HumanGate, err2)
	}
	for _, c := range fm2.calls {
		if strings.Contains(c, "softwareupdate") {
			t.Fatalf("must never invoke softwareupdate -i, calls=%v", fm2.calls)
		}
	}
	fm3 := &fakeMutator{snapErr: errors.New("no snapshot")}
	_, code3, _ := RunUpgrade(context.Background(), cfg, Options{
		Reader: fr, Mutator: fm3, Tx: NewFileTxStore(filepath.Join(tmp, "state-nosnap")), StateDir: filepath.Join(tmp, "state-nosnap"), RepoRoot: filepath.Join(tmp, "repo"),
		BrewOptDir: optDir, BrewCaskDir: caskDir, BrewLocksDir: filepath.Join(tmp, "locks"),
		Layer: "brew", Apply: true,
	})
	if code3 != 3 {
		t.Fatalf("missing snapshot must exit 3, got %d", code3)
	}
}

func TestUpgrade_DryRunDefaultNeverMutates(t *testing.T) {
	cfg := testConfig(t)
	tmp := t.TempDir()
	stateDir := filepath.Join(tmp, "missing-state")
	fr := newFakeReader()
	seedInstalled(fr, filepath.Join(tmp, "opt"), filepath.Join(tmp, "cask"), []string{"age", "gh", "mosh"}, []string{"ghostty"})
	fm := &fakeMutator{}
	rep, code, err := RunUpgrade(context.Background(), cfg, Options{
		Reader: fr, Mutator: fm, Tx: NewFileTxStore(stateDir), StateDir: stateDir, RepoRoot: filepath.Join(tmp, "repo"),
		BrewOptDir: filepath.Join(tmp, "opt"), BrewCaskDir: filepath.Join(tmp, "cask"), BrewLocksDir: filepath.Join(tmp, "locks"),
		Layer: "brew",
	})
	if err != nil || code != 0 || rep.Mode != "dry-run" || len(fm.calls) != 0 {
		t.Fatalf("dry-run failed: code=%d mode=%s calls=%v err=%v", code, rep.Mode, fm.calls, err)
	}
	if _, serr := os.Stat(stateDir); !os.IsNotExist(serr) {
		t.Fatalf("dry-run must not create stateDir %s", stateDir)
	}
}

func TestUpgrade_BrewManifestPackagesAndPinnedHeld(t *testing.T) {
	cfg := testConfig(t)
	tmp := t.TempDir()
	optDir, caskDir := filepath.Join(tmp, "opt"), filepath.Join(tmp, "cask")
	fr := newFakeReader()
	seedInstalled(fr, optDir, caskDir, []string{"age", "gh"}, []string{"ghostty"})
	fr.brewOutdated = `{"formulae":[{"name":"age","installed_versions":["1.3.2"],"current_version":"1.4.0","pinned":false},{"name":"gh","installed_versions":["2.1.0"],"current_version":"2.2.0","pinned":true,"pinned_version":"2.1.0"},{"name":"ada-url","installed_versions":["1.0"],"current_version":"1.1","pinned":false}],"casks":[{"name":"ghostty","installed_versions":"1.0","current_version":"1.1"}]}`
	fm := &fakeMutator{}
	rep, code, err := RunUpgrade(context.Background(), cfg, Options{
		Reader: fr, Mutator: fm, Tx: NewFileTxStore(filepath.Join(tmp, "state")), StateDir: filepath.Join(tmp, "state"),
		RepoRoot: filepath.Join(tmp, "repo"), BrewOptDir: optDir, BrewCaskDir: caskDir, BrewLocksDir: filepath.Join(tmp, "locks"),
		Layer: "brew", Apply: true,
	})
	if err != nil || code != 0 {
		t.Fatalf("code=%d err=%v rep=%+v", code, err, rep)
	}
	if len(rep.Checks.Brew.PinnedHeld) != 1 || rep.Checks.Brew.PinnedHeld[0].Name != "gh" {
		t.Fatalf("expected pinned gh, got %+v", rep.Checks.Brew.PinnedHeld)
	}
	if len(rep.Checks.Brew.OutdatedTransitive) != 1 || rep.Checks.Brew.OutdatedTransitive[0].Name != "ada-url" {
		t.Fatalf("expected transitive ada-url, got %+v", rep.Checks.Brew.OutdatedTransitive)
	}
	joined := strings.Join(fm.calls, "|")
	if !strings.Contains(joined, "brew:install --HEAD mosh") || !strings.Contains(joined, "brew:upgrade age") || !strings.Contains(joined, "brew:upgrade --cask ghostty") {
		t.Fatalf("missing expected brew calls: %v", fm.calls)
	}
	for _, c := range fm.calls {
		if strings.HasSuffix(c, " gh") || strings.Contains(c, " gh ") || strings.Contains(c, "ada-url") {
			t.Fatalf("must not upgrade pinned gh or transitive ada-url: %v", fm.calls)
		}
	}
}

func TestUpgrade_AgentPinsAndRiskClassifier(t *testing.T) {
	cfg := testConfig(t)
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "repo")
	pins := "# comment\njournal | example/journal | abc1234 | review diff && echo pwned\n"
	fr := newFakeReader()
	fr.files[filepath.Join(repo, cfg.Packages.AgentPinsFile)] = []byte(pins)
	compareJSON, _ := json.Marshal(map[string]any{
		"ahead_by": 2,
		"html_url": "https://github.com/example/journal/compare/abc1234...def5678",
		"commits": []map[string]any{
			{"sha": "def5678901234", "commit": map[string]any{"message": "CVE-2026-1234 fix <script>@everyone " + strings.Repeat("x", 200)}},
		},
	})
	fr.httpResp["https://api.github.com/repos/example/journal/compare/abc1234...HEAD"] = struct {
		code int
		body []byte
		err  error
	}{code: 200, body: compareJSON}

	verdict, ev := ClassifyBump("breaking: dropped support for v1", false)
	if verdict != "breaking" || ev == "" {
		t.Fatalf("expected breaking verdict, got %q %q", verdict, ev)
	}
	verdict2, _ := ClassifyBump("docs typo", true)
	if verdict2 != "untrusted" {
		t.Fatalf("expected untrusted verdict, got %q", verdict2)
	}
	verdict3, _ := ClassifyBump("minor tweak", false)
	if verdict3 != "routine" {
		t.Fatalf("expected routine verdict, got %q", verdict3)
	}

	fm := &fakeMutator{}
	rep, code, err := RunUpgrade(context.Background(), cfg, Options{
		Reader: fr, Mutator: fm, Tx: NewFileTxStore(filepath.Join(tmp, "state")), StateDir: filepath.Join(tmp, "state"),
		RepoRoot: repo, Layer: "agents", Apply: true,
	})
	if err != nil || code != 5 || len(fm.calls) != 0 {
		t.Fatalf("commit pin update must be human_gate exit 5 with 0 calls, got code=%d calls=%v err=%v", code, fm.calls, err)
	}
	if len(rep.Checks.Agents.Items) != 1 || rep.Checks.Agents.Items[0].Risk != "security" {
		t.Fatalf("expected security item, got %+v", rep.Checks.Agents.Items)
	}
	if strings.ContainsAny(rep.Checks.Agents.Items[0].Evidence, "@<>") || len(rep.Checks.Agents.Items[0].Evidence) > 140 {
		t.Fatalf("unsanitized or uncapped evidence: %q", rep.Checks.Agents.Items[0].Evidence)
	}
}

func TestUpgrade_OllamaDigestCheckAndVerifyFailRollback(t *testing.T) {
	cfg := testConfig(t)
	tmp := t.TempDir()
	repo, ollamaDir := filepath.Join(tmp, "repo"), filepath.Join(tmp, "ollama")
	pinDigest := synthDigest("a")
	badDigest := synthDigest("0")
	manifestPath := filepath.Join(ollamaDir, "registry.ollama.ai", "library", "qwen3-vl", "30b-a3b-instruct")
	fr := newFakeReader()
	fr.files[filepath.Join(repo, cfg.Packages.OllamaPins)] = []byte("qwen3-vl:30b-a3b-instruct # " + pinDigest + "\n")
	fr.files[manifestPath] = []byte(fmt.Sprintf(`{"config":{"digest":"%s"}}`, badDigest))

	fm := &fakeMutator{postPullHook: func(string) {
		fr.files[manifestPath] = []byte(fmt.Sprintf(`{"config":{"digest":"%s"}}`, badDigest))
	}}
	txOllama := NewFileTxStore(filepath.Join(tmp, "state"))
	rep, code, err := RunUpgrade(context.Background(), cfg, Options{
		Reader: fr, Mutator: fm, Tx: txOllama, StateDir: filepath.Join(tmp, "state"),
		RepoRoot: repo, OllamaManifestDir: ollamaDir, Layer: "ollama", Apply: true,
	})
	if err != nil || code != 4 || rep.TxState != "partial_failed" || rep.HostState != "degraded" || rep.ErrorCode != "manual_rollback_required" {
		t.Fatalf("post-pull digest mismatch must fail verify and report partial_failed exit 4, got code=%d tx=%s host=%s errCode=%s err=%v", code, rep.TxState, rep.HostState, rep.ErrorCode, err)
	}
	if rep.HumanGate == nil || !strings.Contains(rep.HumanGate.Reason, rep.SnapshotName) || rep.Steps[0].Status != "manual_restore_required" {
		t.Fatalf("expected human_gate naming snapshot and manual_restore_required step, got gate=%+v steps=%+v", rep.HumanGate, rep.Steps)
	}
	assertOpenJournalNoLock(t, txOllama)
	if len(fm.calls) < 2 || !strings.HasPrefix(fm.calls[0], "snapshot:") || fm.calls[1] != "ollama:pull:qwen3-vl:30b-a3b-instruct" {
		t.Fatalf("unexpected calls: %v", fm.calls)
	}
	fm2 := &fakeMutator{postPullHook: func(string) {
		fr.files[manifestPath] = []byte(fmt.Sprintf(`{"config":{"digest":"%s"}}`, pinDigest))
	}}
	rep2, code2, err2 := RunUpgrade(context.Background(), cfg, Options{
		Reader: fr, Mutator: fm2, Tx: NewFileTxStore(filepath.Join(tmp, "state2")), StateDir: filepath.Join(tmp, "state2"),
		RepoRoot: repo, OllamaManifestDir: ollamaDir, Layer: "ollama", Apply: true,
	})
	if err2 != nil || code2 != 0 || rep2.TxState != "committed" {
		t.Fatalf("matching post-pull digest must commit exit 0, got code=%d tx=%s err=%v", code2, rep2.TxState, err2)
	}
}

func TestUpgrade_EstateRootAutoOSDrift(t *testing.T) {
	cfg := testConfig(t)
	fr := newFakeReader()
	fr.defaultsAutoOS = "1\n"
	fm := &fakeMutator{}
	stateDir := t.TempDir()
	rep, code, err := RunUpgrade(context.Background(), cfg, Options{
		Reader: fr, Mutator: fm, Tx: NewFileTxStore(stateDir), StateDir: stateDir,
		RepoRoot: t.TempDir(), Layer: "macos", Apply: true,
	})
	if err != nil || code != 0 || rep.TxState != "committed" {
		t.Fatalf("expected auto_os drift committed via estate-root, got code=%d tx=%s err=%v", code, rep.TxState, err)
	}
	if len(fm.calls) != 1 || fm.calls[0] != "estate-root:softwareupdate-auto-os:off" {
		t.Fatalf("unexpected mutator calls: %v", fm.calls)
	}
}

func TestUpgrade_AgentsFailReportsPartialFailedWithHumanGate(t *testing.T) {
	cfg := testConfig(t)
	tmp := t.TempDir()
	repo, stateDir := filepath.Join(tmp, "repo"), filepath.Join(tmp, "state")
	fr := newFakeReader()
	fr.files[filepath.Join(repo, cfg.Packages.AgentPinsFile)] = []byte("# empty\n")
	fr.stats["/opt/homebrew/bin/openclaw"] = probe.PathStat{Exists: true, Mode: 0o755}
	fr.openclawVer = "OpenClaw 1.0.0\n"
	fr.npmView = "1.1.0\n"
	fm := &fakeMutator{failStepMatch: "openclaw", failStepErr: errors.New("npm error")}
	tx := NewFileTxStore(stateDir)
	rep, code, err := RunUpgrade(context.Background(), cfg, Options{
		Reader: fr, Mutator: fm, Tx: tx, StateDir: stateDir, RepoRoot: repo,
		Layer: "agents", Apply: true,
	})
	if err != nil || code != 4 || rep.TxState != "partial_failed" || rep.HostState != "degraded" || rep.ErrorCode != "manual_rollback_required" {
		t.Fatalf("agents fail must report partial_failed degraded exit 4, got code=%d tx=%s host=%s errCode=%s err=%v", code, rep.TxState, rep.HostState, rep.ErrorCode, err)
	}
	if rep.HumanGate == nil || !strings.Contains(rep.HumanGate.Reason, rep.SnapshotName) || !strings.Contains(rep.HumanGate.Reason, "agents") {
		t.Fatalf("expected human_gate naming agents and snapshot %q, got %+v", rep.SnapshotName, rep.HumanGate)
	}
	if rep.Steps[0].Status != "manual_restore_required" {
		t.Fatalf("step status=%q want=manual_restore_required", rep.Steps[0].Status)
	}
	assertOpenJournalNoLock(t, tx)
}

func TestUpgrade_EstateRootAutoOSVerifyFailRollsBackCleanly(t *testing.T) {
	cfg := testConfig(t)
	fr := newFakeReader()
	fr.defaultsAutoOS = "1\n"
	fm := &fakeMutator{}
	stateDir := t.TempDir()
	tx := NewFileTxStore(stateDir)
	rep, code, err := RunUpgrade(context.Background(), cfg, Options{
		Reader: fr, Mutator: fm, Tx: tx, StateDir: stateDir, RepoRoot: t.TempDir(),
		Layer: "macos", Apply: true,
		FaultHook: func(phase, _ string) error {
			if phase == "verifying" {
				return errors.New("probe failed")
			}
			return nil
		},
	})
	if err != nil || code != 4 || rep.TxState != "rolled_back" || rep.HostState != "converged" || rep.ErrorCode != "half_apply_rolled_back" || rep.HumanGate != nil {
		t.Fatalf("auto_os verify fail must roll back cleanly exit 4, got code=%d tx=%s host=%s errCode=%s gate=%+v err=%v", code, rep.TxState, rep.HostState, rep.ErrorCode, rep.HumanGate, err)
	}
	if rep.Steps[0].Status != "rolled_back" {
		t.Fatalf("step status=%q want=rolled_back", rep.Steps[0].Status)
	}
	if held, _, _, _ := tx.HasLock(); held {
		t.Fatalf("apply.lock must be released after genuine rollback")
	}
}

func TestUpgrade_MixedBrewAndAutoOSFailReportsPartialFailed(t *testing.T) {
	cfg := testConfig(t)
	tmp := t.TempDir()
	optDir, caskDir, stateDir := filepath.Join(tmp, "opt"), filepath.Join(tmp, "cask"), filepath.Join(tmp, "state")
	fr := newFakeReader()
	seedInstalled(fr, optDir, caskDir, []string{"age", "gh", "mosh"}, []string{"ghostty"})
	fr.brewOutdated = `{"formulae":[{"name":"age","installed_versions":["1.3.2"],"current_version":"1.4.0","pinned":false}],"casks":[]}`
	fr.defaultsAutoOS = "1\n"
	fm := &fakeMutator{failStepMatch: "softwareupdate-auto-os", failStepErr: errors.New("estate-root failed")}
	tx := NewFileTxStore(stateDir)
	rep, code, err := RunUpgrade(context.Background(), cfg, Options{
		Reader: fr, Mutator: fm, Tx: tx, StateDir: stateDir, RepoRoot: filepath.Join(tmp, "repo"),
		BrewOptDir: optDir, BrewCaskDir: caskDir, BrewLocksDir: filepath.Join(tmp, "locks"),
		Layer: "all", Apply: true,
	})
	if err != nil || code != 4 || rep.TxState != "partial_failed" || rep.HostState != "degraded" || rep.ErrorCode != "manual_rollback_required" {
		t.Fatalf("mixed fail must report partial_failed degraded exit 4, got code=%d tx=%s host=%s errCode=%s err=%v", code, rep.TxState, rep.HostState, rep.ErrorCode, err)
	}
	if len(rep.Steps) != 2 || rep.Steps[0].Status != "manual_restore_required" || rep.Steps[1].Status != "rolled_back" {
		t.Fatalf("expected u1 manual_restore_required and u2 rolled_back, got %+v", rep.Steps)
	}
	if rep.HumanGate == nil || !strings.Contains(rep.HumanGate.Reason, rep.SnapshotName) || !strings.Contains(rep.HumanGate.Reason, "brew") {
		t.Fatalf("expected human_gate naming brew and snapshot %q, got %+v", rep.SnapshotName, rep.HumanGate)
	}
	assertOpenJournalNoLock(t, tx)
}

func TestUpgrade_OSMutatorRunSnapshotOperatorLog(t *testing.T) {
	tmp := t.TempDir()
	binDir, opHome := filepath.Join(tmp, "bin"), filepath.Join(tmp, "op-home")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(opHome, 0o755); err != nil {
		t.Fatal(err)
	}
	tmutilStub := "#!/usr/bin/env bash\ncase \"${1:-}\" in\n  localsnapshot) echo 'Created local snapshot with date: 2026-12-21-203000' ;;\n  listlocalsnapshots) echo 'Snapshots for disk /:'; echo 'com.apple.TimeMachine.2026-12-21-203000.local' ;;\n  *) exit 1 ;;\nesac\n"
	if err := os.WriteFile(filepath.Join(binDir, "tmutil"), []byte(tmutilStub), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", opHome)
	// A stand-in for the script of a host: it says what tmutil says, and keeps a log in the home folder.
	helper := filepath.Join(tmp, "snapshot-now.sh")
	log := `"$HOME/Library/Logs/minihost/snapshots.log"`
	if err := os.WriteFile(helper, []byte("mkdir -p \"$HOME/Library/Logs/minihost\"\n"+binDir+"/tmutil localsnapshot / | tee -a "+log+"\n"+binDir+"/tmutil listlocalsnapshots /\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	name, _, err := (&OSMutator{}).RunSnapshot(context.Background(), helper)
	if err != nil {
		t.Fatalf("RunSnapshot failed: %v", err)
	}
	if name != "com.apple.TimeMachine.2026-12-21-203000.local" {
		t.Fatalf("got snapshot %q want com.apple.TimeMachine.2026-12-21-203000.local", name)
	}
	logPath := filepath.Join(opHome, "Library", "Logs", "minihost", "snapshots.log")
	b, rerr := os.ReadFile(logPath)
	if rerr != nil || !strings.Contains(string(b), "Created local snapshot with date: 2026-12-21-203000") {
		t.Fatalf("expected operator snapshot log at %s, err=%v body=%q", logPath, rerr, string(b))
	}
}

func TestUpgrade_PlainRollbackRefusedAndAckResetPreservesFields(t *testing.T) {
	cfg := testConfig(t)
	for _, tc := range []string{"failed", "killed"} {
		t.Run(tc, func(t *testing.T) {
			tmp := t.TempDir()
			optDir, caskDir := filepath.Join(tmp, "opt"), filepath.Join(tmp, "cask")
			st := txpkg.NewStore(tmp)
			fr := newFakeReader()
			seedInstalled(fr, optDir, caskDir, []string{"age", "gh", "mosh"}, []string{"ghostty"})
			fr.brewOutdated = `{"formulae":[{"name":"age","installed_versions":["1.3.2"],"current_version":"1.4.0","pinned":false}],"casks":[]}`
			mut := &fakeMutator{}
			var hook func(string, string) error
			if tc == "failed" {
				mut.failStepMatch, mut.failStepErr = "age", errors.New("boom")
			} else {
				hook = func(ph, _ string) error {
					if ph == "applying" {
						panic("SIGKILL stand-in")
					}
					return nil
				}
			}
			opts := Options{
				Reader: fr, Mutator: mut, StateDir: st.StateDir, RepoRoot: filepath.Join(tmp, "repo"),
				BrewOptDir: optDir, BrewCaskDir: caskDir, BrewLocksDir: filepath.Join(tmp, "locks"),
				Layer: "brew", Apply: true, FaultHook: hook,
			}
			var snapName string
			func() {
				defer func() { _ = recover() }()
				rep, _, _ := RunUpgrade(context.Background(), cfg, opts)
				if rep != nil {
					snapName = rep.SnapshotName
				}
			}()
			js, err := st.ListJournals()
			if err != nil || len(js) != 1 {
				t.Fatalf("expected 1 journal, len=%d err=%v", len(js), err)
			}
			j := js[0]
			wantCmd := fmt.Sprintf("minihost rollback %s --ack-reset --apply --plan-id %s", j.EffectiveRunID(), j.PlanID)

			// Next upgrade refusal prints exact rollback command with --ack-reset.
			opts.FaultHook = nil
			rep2, code2, _ := RunUpgrade(context.Background(), cfg, opts)
			if code2 != 3 || rep2.RefusalCode != "unfinished_tx_exists" || !strings.Contains(strings.Join(rep2.Preflight.Reasons, "; "), wantCmd) {
				t.Fatalf("next upgrade code=%d refusal=%s reasons=%v want=%q", code2, rep2.RefusalCode, rep2.Preflight.Reasons, wantCmd)
			}

			before, _ := os.ReadFile(st.JournalPath(j.EffectiveRunID()))
			if snapName == "" {
				var raw map[string]any
				_ = json.Unmarshal(before, &raw)
				snapName, _ = raw["snapshot_name"].(string)
			}
			if snapName == "" {
				t.Fatalf("missing snapshot_name before rollback: %s", before)
			}

			// Plain rollback without --plan-id and with --plan-id must both refuse and keep snapshot_name.
			rb := executor.RollbackOptions{Runner: txpkg.NewFakeRunner(tmp), Store: st, Latest: true, UID: "501", Home: tmp}
			if r0, c0, _ := executor.Rollback(context.Background(), rb); c0 != 3 || r0.ErrorCode == nil || *r0.ErrorCode != txpkg.CodeUnfinishedTxExists || !strings.Contains(r0.Error, wantCmd) {
				t.Fatalf("plain rollback (no plan-id): code=%d res=%+v want=%q", c0, r0, wantCmd)
			}
			rb.ExpectedPlanID = j.PlanID
			if r1, c1, _ := executor.Rollback(context.Background(), rb); c1 != 3 || r1.ErrorCode == nil || *r1.ErrorCode != txpkg.CodeUnfinishedTxExists || !strings.Contains(r1.Error, wantCmd) {
				t.Fatalf("plain rollback (with plan-id): code=%d res=%+v want=%q", c1, r1, wantCmd)
			}
			if c, _ := st.CheckLockAndTx(); c != txpkg.CodeUnfinishedTxExists {
				t.Fatalf("next run must stay blocked after plain rollback, got %q", c)
			}
			mid, _ := os.ReadFile(st.JournalPath(j.EffectiveRunID()))
			if !strings.Contains(string(mid), snapName) {
				t.Fatalf("plain rollback erased snapshot_name %q: %s", snapName, mid)
			}

			// --ack-reset archives cleanly, unblocks next run, and preserves upgrade fields and exact integer schema_version.
			rb.AckReset = true
			if r2, c2, _ := executor.Rollback(context.Background(), rb); c2 != 0 || r2.FinalState != txpkg.StateIdle {
				t.Fatalf("ack-reset: code=%d res=%+v", c2, r2)
			}
			if c, msg := st.CheckLockAndTx(); c != "" {
				t.Fatalf("ack-reset must unblock next run, got %s %s", c, msg)
			}
			after, _ := os.ReadFile(st.JournalPath(j.EffectiveRunID()))
			for _, want := range []string{snapName, `"target_version": "1.4.0"`, `"host_state"`, `"schema_version": 1`} {
				if !strings.Contains(string(after), want) {
					t.Fatalf("archived journal missing %s:\n%s", want, after)
				}
			}
		})
	}
}

func TestUpgrade_CorruptJournalBlocks(t *testing.T) {
	cfg := testConfig(t)
	tmp := t.TempDir()
	optDir, caskDir := filepath.Join(tmp, "opt"), filepath.Join(tmp, "cask")
	st := txpkg.NewStore(tmp)
	badPath := st.JournalPath("bad")
	_ = os.MkdirAll(st.TxDir(), 0o700)
	_ = os.WriteFile(badPath, []byte(`{"plan_id":"p","state":"app`), 0o600)
	fr := newFakeReader()
	seedInstalled(fr, optDir, caskDir, []string{"age", "gh", "mosh"}, []string{"ghostty"})
	fm := &fakeMutator{}
	rep, code, _ := RunUpgrade(context.Background(), cfg, Options{
		Reader: fr, Mutator: fm, StateDir: st.StateDir, RepoRoot: filepath.Join(tmp, "repo"),
		BrewOptDir: optDir, BrewCaskDir: caskDir, BrewLocksDir: filepath.Join(tmp, "locks"),
		Layer: "brew", Apply: true,
	})
	reasons := strings.Join(rep.Preflight.Reasons, "; ")
	if code != 3 || rep.RefusalCode != "unfinished_tx_exists" || !strings.Contains(reasons, badPath) || !strings.Contains(reasons, "mv "+badPath+" "+badPath+".corrupt") {
		t.Fatalf("corrupt journal: code=%d refusal=%s reasons=%q", code, rep.RefusalCode, reasons)
	}
	if len(fm.calls) != 0 {
		t.Fatalf("upgrade mutated over corrupt journal: %v", fm.calls)
	}
}
