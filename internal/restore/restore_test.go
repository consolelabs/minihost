package restore

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/executor"
	"github.com/consolelabs/minihost/internal/noa"
	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/tx"
)

// The brew node has 100.0.0.10: the product wants an answer that starts with "100.", and private-facts refuses the real nodes, 100.64.0.0/10.
const testTOML = `schema_version = 2
[host]
name = "noa-mini"
local_hostname = "Noa-Mini"
timezone = "Europe/Lisbon"
autologin_user = "noa"
filevault = false
systems_file = "tools/watch/systems.json"
[storage.internal]
mount = "/"
max_used_pct = 80
[[storage.external]]
id = "projects"
volume = "Projects"
mount = "/Volumes/Projects"
required_bus = "Thunderbolt"
[[storage.external]]
id = "backup"
volume = "Backup"
mount = "/Volumes/Backup"
required_bus = "USB"
encrypted = true
passphrase_ref = "op://example/backup-disk/credential"
[[network.tailscale.nodes]]
name = "noa-mini"
kind = "brew"
socket = "/var/run/tailscaled.socket"
expected_ip = "100.0.0.10"
tags = ["tag:home"]
[[network.tailscale.nodes]]
name = "mac-mini"
kind = "app"
expected_ip = "198.51.100.11"
[secrets.onepassword_connect]
loopback_url = "http://127.0.0.1:8090"
tailnet_url = "http://198.51.100.11:8090"
credentials_file = "/Users/noa/op-connect/1password-credentials.json"
credentials_ref = "op://example/connect-file/credential"
token_file = "/Users/noa/op-connect/.connect-token"
token_ref = "op://example/connect-token/credential"
verify_cmd = "tools/connect/connect-read-check.sh"
[system_settings.power]
autorestart = 1
sleep = 0
disksleep = 0
powernap = 0
[system_settings.security]
autologin_user = "noa"
sshd_keys_only = true
sshd_key_path = "~/.ssh/id_rsa"
softwareupdate_auto_os = false
[packages]
brewfile_source = "tools/home/Brewfile"
[root_wall]
libexec_dir = "/usr/local/libexec/mini-root"
log_dir = "/var/log/mini-root"
estate_root_bin = "/usr/local/libexec/estate-root"
required_team = "TEAM000000"
[[users]]
name = "runner"
uid = 502
group = "runners"
gid = 502
[backup]
restic_repo = "/Volumes/Backup/noa-mini"
restic_bin = "/usr/local/libexec/mini-root/bin/restic"
password_ref = "op://example/backup-disk/credential" # secret-scan: allow a made-up reference
sample_path = "/Users/noa/sample/Brewfile"
`

// connectReadLine is the exact success line of connect-read-check.sh.
const connectReadLine = "connect-read-check: OK host=http://127.0.0.1:8090 sha8_toolkit=0a1b2c3d sha8_example=4e5f6a7b"

// fakeHost is a healthy Mini modelled on tx.FakeRunner. Tests break one fact
// at a time. No real host command runs.
type fakeHost struct {
	home    string // empty: /Users/noa
	f       *tx.FakeRunner
	root    string
	repo    string
	out     map[string]string
	exit    map[string]int
	http    map[string]int
	live    []byte // live sample file
	snap    []byte // what restic restores
	doctor  bool
	tmpDirs []string
}

func newHost(t *testing.T) (*fakeHost, *config.Config) {
	t.Helper()
	cfg, err := config.Parse(testTOML)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	h := &fakeHost{f: tx.NewFakeRunner(root), root: root, repo: filepath.Join(root, "repo"), doctor: true,
		live: []byte("brew \"fish\"\n"), snap: []byte("brew \"fish\"\n"),
		http: map[string]int{}, exit: map[string]int{}}
	if cfg.HostTools, err = config.ReadHostTools(noa.Dir(t)); err != nil {
		t.Fatal(err)
	}
	cfg.HostTools.Root, cfg.HostTools.Gone = h.repo, nil
	rc := filepath.Join(h.repo, "tools/connect/connect-read-check.sh")
	h.out = map[string]string{
		"scutil --get ComputerName":  "noa-mini\n",
		"scutil --get LocalHostName": "Noa-Mini\n",
		"readlink /etc/localtime":    "/var/db/timezone/zoneinfo/Europe/Lisbon\n",
		"fdesetup status":            "FileVault is Off.\n",
		"pmset -g":                   " autorestart          1\n sleep                0\n disksleep            0\n powernap             0\n",
		"defaults read /Library/Preferences/com.apple.loginwindow autoLoginUser": "noa\n",
		"dscl . -read /Users/runner UniqueID":                                    "UniqueID: 502\n", // private-data: allow a made-up account
		"dscl . -read /Groups/runners PrimaryGroupID":                            "PrimaryGroupID: 502\n",
		"/opt/homebrew/bin/tailscale --socket /var/run/tailscaled.socket status": "100.0.0.10  noa-mini  tag:home macOS -\n",
		"/Applications/Tailscale.app/Contents/MacOS/Tailscale status":            "198.51.100.11  mac-mini  noa@ macOS -\n",
		"df -P /": "Filesystem 1024-blocks Used Available Capacity Mounted on\n/dev/disk3s1 1000 500 500 50% /\n",
		"/bin/bash " + filepath.Join(h.repo, "tools/home/disk-link-check"): "ok: Projects (disk6) is on Thunderbolt.\n",
		"/bin/bash " + rc: connectReadLine + "\n",
		"sudo -n /usr/local/libexec/estate-root verify": "ok\n",
	}
	for _, p := range []string{"/etc/ssh/sshd_config.d/000-keys-only.conf", "/etc/kcpassword", "/Users/noa/.ssh/id_rsa",
		"/var/run/tailscaled.socket", "/opt/homebrew/bin/fish", "/opt/homebrew/bin/tailscale",
		"/Applications/Tailscale.app", "/Volumes/Projects", "/Volumes/Backup", "/usr/local/libexec/estate-root",
		"/usr/local/libexec/mini-root", "/Library/LaunchDaemons/so.console.watchkeeper.plist"} {
		h.f.Stats[p] = probe.PathStat{Exists: true, Mode: 0o755}
	}
	h.f.Stats["/etc/kcpassword"] = probe.PathStat{Exists: true, Mode: 0o600}
	h.f.Files[keysOnlyFile] = []byte("PasswordAuthentication no\nKbdInteractiveAuthentication no\n")
	h.f.Files["/etc/ssh/sshd_config"] = []byte("Include /etc/ssh/sshd_config.d/*\n#Match User anoncvs\n")
	h.f.Files["/etc/ssh/sshd_config.d/100-macos.conf"] = []byte("UsePAM yes\n")
	h.f.Dirs["/etc/ssh/sshd_config.d"], _ = fstest.MapFS{"000-keys-only.conf": {}, "100-macos.conf": {}}.ReadDir(".")
	h.out["/usr/sbin/sshd -G"] = "PasswordAuthentication no\nKbdInteractiveAuthentication no\n"
	for _, p := range []string{cfg.Secrets.OnePasswordConnect.CredentialsFile, cfg.Secrets.OnePasswordConnect.TokenFile} {
		h.f.Stats[p] = probe.PathStat{Exists: true, Mode: 0o600}
	}
	h.f.OnRun = func(name string, args []string) (probe.CmdResult, bool) {
		k := strings.TrimSpace(name + " " + strings.Join(args, " "))
		if c, ok := h.exit[k]; ok {
			return probe.CmdResult{ExitCode: c}, true
		}
		return probe.CmdResult{Stdout: h.out[k]}, true
	}
	h.f.OnHTTP = func(url string) (int, error) {
		if c, ok := h.http[url]; ok {
			return c, nil
		}
		return 200, nil
	}
	h.f.OnMutate = func(name string, args []string) (probe.CmdResult, bool) {
		k := strings.TrimSpace(name + " " + strings.Join(args, " "))
		if c, ok := h.exit[k]; ok {
			return probe.CmdResult{ExitCode: c, Stderr: "boom"}, true
		}
		if filepath.Base(name) == "restic" {
			target := args[indexOf(args, "--target")+1]
			sample := args[indexOf(args, "--include")+1]
			p := filepath.Join(target, sample)
			_ = os.MkdirAll(filepath.Dir(p), 0o700)
			_ = os.WriteFile(p, h.snap, 0o600)
		}
		return probe.CmdResult{}, true
	}
	return h, cfg
}

func (h *fakeHost) removeDropIn() {
	delete(h.f.Stats, keysOnlyFile)
	delete(h.f.Files, keysOnlyFile)
}

func indexOf(a []string, v string) int {
	for i, x := range a {
		if x == v {
			return i
		}
	}
	return -1
}

func (h *fakeHost) store() *tx.Store {
	s := tx.NewStore(h.root)
	s.Now = func() time.Time { return time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC) }
	return s
}

func (h *fakeHost) run(t *testing.T, cfg *config.Config, dry bool, phase, vm string) (*Result, int) {
	t.Helper()
	h.f.Files[cfg.Backup.SamplePath] = h.live
	res, code, err := Run(context.Background(), cfg, Options{
		Runner: h.f, Store: h.store(), RepoRoot: h.repo, Home: probe.DefStr(h.home, "/Users/noa"), DryRun: dry, Phase: phase, VMTarget: vm,
		Doctor:    func(context.Context) (bool, string) { return h.doctor, "doctor stub" },
		ApplyJobs: func(context.Context) (int, *tx.HumanGate, string) { return 0, nil, "jobs converged" },
		TempDir: func() (string, error) {
			d, err := os.MkdirTemp(h.root, "chk-")
			h.tmpDirs = append(h.tmpDirs, d)
			return d, err
		},
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return res, code
}

func status(res *Result, id string) string {
	for _, c := range res.Checks {
		if c.ID == id {
			return c.Status
		}
	}
	return ""
}

func loadStateT(t *testing.T, h *fakeHost) *State {
	t.Helper()
	st, err := loadState(h.store())
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestDryRunIsReadOnlyAndListsEveryGate(t *testing.T) {
	h, cfg := newHost(t)
	h.out["fdesetup status"] = "FileVault is On.\n"
	h.out["dscl . -read /Users/runner UniqueID"] = "" // private-data: allow a made-up account
	delete(h.f.Stats, "/opt/homebrew/bin/fish")
	res, code := h.run(t, cfg, true, "", "")
	if code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	ids := []string{}
	for _, g := range res.Gates {
		ids = append(ids, g.ID)
	}
	if strings.Join(ids, ",") != "HG-01,HG-03" {
		t.Fatalf("gates %v, want HG-01,HG-03", ids)
	}
	if status(res, "usr-fish") != StatusWouldFix || status(res, "dmn-restic-stable") != StatusPlanned || status(res, "vfy-backup") != StatusPlanned {
		t.Fatalf("dry-run statuses: fish=%s restic=%s backup=%s", status(res, "usr-fish"), status(res, "dmn-restic-stable"), status(res, "vfy-backup"))
	}
	if len(h.f.MutateCalls)+len(h.f.EstateRootCalls)+len(h.f.WriteCalls) != 0 {
		t.Fatalf("dry-run mutated: mutate=%v er=%v write=%v", h.f.MutateCalls, h.f.EstateRootCalls, h.f.WriteCalls)
	}
	if _, err := os.Stat(h.store().StateDir); !os.IsNotExist(err) {
		t.Fatalf("dry-run created state dir: %v", err)
	}
	if len(res.PhasesRun) != len(Phases) {
		t.Fatalf("dry-run phases %v", res.PhasesRun)
	}
}

// TC-VERB-06 / TC-VERB-09 / TC-HOST-11: gate pauses with exit 5, a re-run
// before the fix stays paused (H38), and the run after the fix resumes from
// the last finished phase and converges.
// covers: H31 H34 H35 H38 P1 P3 P4 P5 P6 P8 P10
func TestGateWalkResumesFromLastFinishedPhase(t *testing.T) {
	h, cfg := newHost(t)
	h.out["dscl . -read /Users/runner UniqueID"] = "" // private-data: allow a made-up account
	delete(h.f.Stats, "/opt/homebrew/bin/fish")
	h.f.OnMutate = wrapFish(h, h.f.OnMutate)

	res, code := h.run(t, cfg, false, "", "")
	if code != 5 || res.HostState != StateAwaitingHuman || len(res.Gates) != 1 || res.Gates[0].ID != "HG-03" {
		t.Fatalf("run1 exit=%d state=%s gates=%+v", code, res.HostState, res.Gates)
	}
	if !strings.Contains(res.Gates[0].Command, "service-account.sh") {
		t.Fatalf("gate command %q", res.Gates[0].Command)
	}
	st := loadStateT(t, h)
	if strings.Join(st.CompletedPhases, ",") != "system" || st.PendingGate == nil || st.PendingGate.ID != "HG-03" {
		t.Fatalf("state after gate: %+v", st)
	}
	if held, err := h.store().IsLockHeld(); err != nil || held {
		t.Fatalf("apply.lock held=%v err=%v", held, err)
	}
	js, _ := h.store().ListJournals()
	if len(js) != 1 || js[0].State != tx.StateCommitted || js[0].Verb != "restore" || js[0].Steps[0].RollbackKind != "none" {
		t.Fatalf("journal after users phase: %+v", js)
	}

	h.f.ReadCalls = nil
	res, code = h.run(t, cfg, false, "", "")
	if code != 5 || res.HostState != StateAwaitingHuman {
		t.Fatalf("run2 exit=%d state=%s", code, res.HostState)
	}
	for _, c := range h.f.ReadCalls {
		if strings.HasPrefix(c, "scutil") {
			t.Fatalf("finished system phase re-probed on resume: %s", c)
		}
	}

	h.out["dscl . -read /Users/runner UniqueID"] = "UniqueID: 502\n" // private-data: allow a made-up account
	res, code = h.run(t, cfg, false, "", "")
	if code != 0 || res.HostState != StateConverged || !res.SecretsReady || !res.DoctorOK {
		t.Fatalf("run3 exit=%d state=%s err=%s", code, res.HostState, res.Error)
	}
	if strings.Join(res.PhasesRun, ",") != "users,network,disks,secrets,packages,daemons,verify" {
		t.Fatalf("resume order %v", res.PhasesRun)
	}
	want := "restic-stable,caddy-wall,softwareupdate-auto-os off"
	if got := strings.Join(h.f.EstateRootCalls, ","); got != want {
		t.Fatalf("estate-root calls %q, want %q", got, want)
	}
	for _, c := range h.f.MutateCalls {
		if strings.HasPrefix(c, "sudo") {
			t.Fatalf("raw sudo ran: %s", c)
		}
	}
	if st := loadStateT(t, h); st.PendingGate != nil || st.HostState != StateConverged {
		t.Fatalf("final state %+v", st)
	}
}

func wrapFish(h *fakeHost, next func(string, []string) (probe.CmdResult, bool)) func(string, []string) (probe.CmdResult, bool) {
	return func(name string, args []string) (probe.CmdResult, bool) {
		if name == "brew" && strings.Join(args, " ") == "install fish" {
			h.f.Stats["/opt/homebrew/bin/fish"] = probe.PathStat{Exists: true, Mode: 0o755}
		}
		return next(name, args)
	}
}

// TC-HOST-12: with Connect down the secrets phase fails and daemons never runs.
// covers: H32 P2 P7
func TestSecretsGateBlocksDaemons(t *testing.T) {
	h, cfg := newHost(t)
	h.http["http://127.0.0.1:8090/heartbeat"] = 503
	res, code := h.run(t, cfg, false, "", "")
	if code != 4 || res.HostState != StateDegraded || res.SecretsReady || res.ErrorCode != CodePhaseFailed {
		t.Fatalf("exit=%d state=%s secrets=%t code=%s", code, res.HostState, res.SecretsReady, res.ErrorCode)
	}
	if len(h.f.EstateRootCalls) != 0 || contains(res.PhasesRun, "daemons") {
		t.Fatalf("daemons ran with secrets down: %v %v", h.f.EstateRootCalls, res.PhasesRun)
	}
	res, code = h.run(t, cfg, false, "daemons", "")
	if code != 3 || res.ErrorCode != CodeSecretsNotReady || len(h.f.EstateRootCalls) != 0 {
		t.Fatalf("--phase daemons exit=%d code=%s er=%v", code, res.ErrorCode, h.f.EstateRootCalls)
	}
}

// An address that never_connect bars is not asked, although it would answer.
func TestRestoreDoesNotAskABarredConnect(t *testing.T) {
	h, cfg := newHost(t)
	cfg.HostTools.Never = &config.NeverConnect{Names: []string{"localhost-connect"}}
	cfg.Secrets.OnePasswordConnect.LoopbackURL = "http://localhost-connect:8090"
	x := &run{cfg: cfg, r: h.f}
	if ok, why := x.http200(cfg.Secrets.OnePasswordConnect.LoopbackURL + "/heartbeat")(context.Background()); ok || !strings.Contains(why, "was not asked: Mini Host must never connect to localhost-connect") {
		t.Errorf("%v %s", ok, why)
	}
}

// I9: every phase finished but secrets_ready false must not converge (H31r).
// covers: H31r
func TestI9RefusesConvergeWithoutSecretsReady(t *testing.T) {
	h, cfg := newHost(t)
	st := &State{SchemaVersion: 1, HostState: StateRestoring, CompletedPhases: Phases[:7], SecretsReady: false}
	if err := saveState(h.f, h.store(), st, time.Now()); err != nil {
		t.Fatal(err)
	}
	res, code := h.run(t, cfg, false, "verify", "")
	if code != 3 || res.ErrorCode != CodeRestoreUnverified || res.HostState != StateRestoring {
		t.Fatalf("exit=%d code=%s state=%s", code, res.ErrorCode, res.HostState)
	}
	h.doctor = false
	res, code = h.run(t, cfg, false, "verify", "")
	if code != 4 || res.DoctorOK || res.HostState == StateConverged {
		t.Fatalf("doctor fail: exit=%d doctor=%t state=%s", code, res.DoctorOK, res.HostState)
	}
}

// covers: H31 P6
func TestVMTargetSkipsHardwareGates(t *testing.T) {
	h, cfg := newHost(t)
	h.out["scutil --get ComputerName"] = "noa-mini-rehearsal\n"
	h.out["scutil --get LocalHostName"] = "Noa-Mini-rehearsal\n"
	h.out["pmset -g"] = " sleep                0\n disksleep            0\n powernap             0\n"
	h.out["fdesetup status"] = "FileVault is On.\n"
	h.out["df -Pk /"] = dfFree(100)
	delete(h.f.Stats, "/Volumes/Backup")
	h.out["/bin/bash "+filepath.Join(h.repo, "tools/home/disk-link-check")] = "Projects not found\n"
	res, code := h.run(t, cfg, false, "", "lume-clean")
	if code != 0 || res.HostState != StateConverged {
		t.Fatalf("vm exit=%d state=%s err=%s", code, res.HostState, res.Error)
	}
	if status(res, "sys-power") != StatusPass {
		t.Fatalf("sys-power=%s, want pass", status(res, "sys-power"))
	}
	for _, id := range []string{"sys-filevault-off", "sys-power-autorestart", "dsk-projects", "dsk-backup", "vfy-backup"} {
		if status(res, id) != StatusVMSkipped {
			t.Fatalf("%s = %s, want vm-skipped", id, status(res, id))
		}
	}
	h2, cfg2 := newHost(t)
	h2.out["fdesetup status"] = "FileVault is On.\n"
	res, code = h2.run(t, cfg2, false, "", "")
	if code != 5 || res.Gates[0].ID != "HG-01" {
		t.Fatalf("bare hardware exit=%d gates=%+v", code, res.Gates)
	}
}

func TestBackupCheckRestoresSampleReadOnly(t *testing.T) {
	h, cfg := newHost(t)
	res, code := h.run(t, cfg, false, "", "")
	if code != 0 || status(res, "vfy-backup") != StatusPass {
		t.Fatalf("exit=%d backup=%s err=%s", code, status(res, "vfy-backup"), res.Error)
	}
	var restic string
	for _, c := range h.f.MutateCalls {
		if strings.Contains(c, "restic") {
			restic = c
		}
	}
	for _, want := range []string{"-r /Volumes/Backup/noa-mini", "--no-lock", "--password-command op read op://example/backup-disk/credential", "restore latest", "--include /Users/noa/sample/Brewfile"} {
		if !strings.Contains(restic, want) {
			t.Fatalf("restic call %q lacks %q", restic, want)
		}
	}
	for _, d := range h.tmpDirs {
		if _, err := os.Stat(d); !os.IsNotExist(err) {
			t.Fatalf("temp dir %s not removed", d)
		}
	}
}

// covers: P7
func TestBackupCheckMismatchFailsVerify(t *testing.T) {
	h, cfg := newHost(t)
	h.snap = []byte("stale\n")
	res, code := h.run(t, cfg, false, "", "")
	if code != 4 || status(res, "vfy-backup") != StatusFail || res.HostState == StateConverged {
		t.Fatalf("exit=%d backup=%s state=%s", code, status(res, "vfy-backup"), res.HostState)
	}
	if !strings.Contains(res.Error, "sha256 mismatch") {
		t.Fatalf("error %q", res.Error)
	}
}

// covers: H32 P9
func TestActionFailureRecordsJournalAndReleasesLock(t *testing.T) {
	h, cfg := newHost(t)
	delete(h.f.Stats, "/opt/homebrew/bin/fish")
	h.exit["brew install fish"] = 1
	res, code := h.run(t, cfg, false, "", "")
	if code != 4 || res.HostState != StateDegraded {
		t.Fatalf("exit=%d state=%s", code, res.HostState)
	}
	js, _ := h.store().ListJournals()
	if len(js) != 1 || js[0].State != tx.StateRolledBack || js[0].Steps[0].Status != tx.StepFailed {
		b, _ := json.Marshal(js)
		t.Fatalf("journal %s", b)
	}
	if code, _ := h.store().CheckLockAndTx(); code != "" {
		t.Fatalf("lock or unfinished tx left: %s", code)
	}
}

// covers: L2
func TestApplyRefusedWhileLockHeld(t *testing.T) {
	h, cfg := newHost(t)
	s := h.store()
	lock, err := s.AcquireLock("run-other", "apply-other", "apply")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Release() }()
	res, code := h.run(t, cfg, false, "", "")
	if code != 3 || res.ErrorCode != tx.CodeApplyLockHeld || len(h.f.MutateCalls) != 0 {
		t.Fatalf("exit=%d code=%s mutate=%v", code, res.ErrorCode, h.f.MutateCalls)
	}
}

func TestUnknownPhaseIsUsageError(t *testing.T) {
	_, cfg := newHost(t)
	if _, code, err := Run(context.Background(), cfg, Options{Runner: tx.NewFakeRunner(t.TempDir()), Phase: "nope"}); code != 2 || err == nil {
		t.Fatalf("exit=%d err=%v", code, err)
	}
}

func TestBackupPasswordMustBeOpRef(t *testing.T) {
	src := strings.Replace(testTOML, `password_ref = "op://example/backup-disk/credential" # secret-scan: allow a made-up reference`+"\nsample_path", `password_ref = "plain-text-password"`+"\nsample_path", 1) // secret-scan: allow made up
	if _, err := config.Parse(src); err == nil || !strings.Contains(err.Error(), "op://") {
		t.Fatalf("raw backup password accepted: %v", err)
	}
}

// covers: P11
func TestFailedPhaseResumesOnRunAgain_P11(t *testing.T) {
	h, cfg := newHost(t)
	delete(h.f.Stats, "/opt/homebrew/bin/fish")
	h.exit["brew install fish"] = 1
	res, code := h.run(t, cfg, false, "", "")
	if code != 4 || res.HostState != StateDegraded || strings.Join(res.CompletedPhases, ",") != "system" {
		t.Fatalf("run1 exit=%d state=%s completed=%v", code, res.HostState, res.CompletedPhases)
	}
	if c, _ := h.store().CheckLockAndTx(); c != "" {
		t.Fatalf("lock left after run1 failure: %s", c)
	}
	delete(h.exit, "brew install fish")
	h.f.OnMutate = wrapFish(h, h.f.OnMutate)
	h.f.ReadCalls = nil
	res, code = h.run(t, cfg, false, "", "")
	if code != 0 || res.HostState != StateConverged || !res.SecretsReady || !res.DoctorOK {
		t.Fatalf("run2 exit=%d state=%s secrets=%t doctor=%t err=%s", code, res.HostState, res.SecretsReady, res.DoctorOK, res.Error)
	}
	if strings.Join(res.PhasesRun, ",") != "users,network,disks,secrets,packages,daemons,verify" {
		t.Fatalf("P11 phases_run=%v", res.PhasesRun)
	}
	for _, c := range h.f.ReadCalls {
		if strings.HasPrefix(c, "scutil") {
			t.Fatalf("P11 re-probed finished system phase: %s", c)
		}
	}
}

func TestRestore_OpenJournalMidRunRefusesBeforeMutate(t *testing.T) {
	h, cfg := newHost(t)
	delete(h.f.Stats, "/opt/homebrew/bin/fish")
	s := h.store()
	old := h.f.OnRun
	injected := false
	h.f.OnRun = func(n string, a []string) (probe.CmdResult, bool) {
		if !injected && strings.Contains(n, "scutil") {
			injected = true
			_ = os.MkdirAll(s.TxDir(), 0o700)
			_ = os.WriteFile(s.JournalPath("apply-dead"), []byte(`{"run_id":"apply-dead","plan_id":"plan-d","verb":"apply","state":"applying","steps":[]}`), 0o600)
		}
		return old(n, a)
	}
	res, code := h.run(t, cfg, false, "", "")
	if code != 3 || res.ErrorCode != tx.CodeUnfinishedTxExists || !strings.Contains(res.Error, "minihost rollback apply-dead --apply --plan-id plan-d") {
		t.Fatalf("got code=%d errCode=%s err=%q", code, res.ErrorCode, res.Error)
	}
	if len(h.f.MutateCalls) != 0 {
		t.Fatalf("restore mutated over open journal: %v", h.f.MutateCalls)
	}
}

func TestRestore_CorruptJournalBlocks(t *testing.T) {
	h, cfg := newHost(t)
	s := h.store()
	badPath := s.JournalPath("bad")
	_ = os.MkdirAll(s.TxDir(), 0o700)
	_ = os.WriteFile(badPath, []byte(`{"plan_id":"p","state":"app`), 0o600)
	res, code := h.run(t, cfg, false, "", "")
	if code != 3 || res.ErrorCode != tx.CodeUnfinishedTxExists || !strings.Contains(res.Error, badPath) || !strings.Contains(res.Error, "mv "+badPath+" "+badPath+".corrupt") {
		t.Fatalf("got code=%d errCode=%s err=%q", code, res.ErrorCode, res.Error)
	}
	if len(h.f.MutateCalls) != 0 {
		t.Fatalf("restore mutated over corrupt journal: %v", h.f.MutateCalls)
	}
}

func TestB2_SSHDKeysOnlyAfterUsersUsesManifestKey(t *testing.T) {
	h, cfg := newHost(t)
	cfg.SystemSettings.Security.SSHDKeyPath = "/Users/noa/.ssh/id_ed25519"
	h.removeDropIn()
	h.f.Stats["/Users/noa/.ssh/id_ed25519"] = probe.PathStat{Exists: true, Mode: 0o600}

	res, code := h.run(t, cfg, false, "system", "")
	if code != 0 || status(res, "sys-sshd-keys-only") != "" {
		t.Fatalf("system phase should not include sshd keys-only: code=%d checks=%+v", code, res.Checks)
	}

	res, code = h.run(t, cfg, false, "users", "")
	if code != 5 || len(res.Gates) != 1 || res.Gates[0].ID != "HG-03" {
		t.Fatalf("users phase want HG-03 gate, got code=%d gates=%+v", code, res.Gates)
	}
	idxServer, idxGroup, idxSSHD := -1, -1, -1
	for i, c := range res.Checks {
		switch c.ID {
		case "usr-runner":
			idxServer = i
		case "usr-runners":
			idxGroup = i
		case "usr-sshd-keys-only":
			idxSSHD = i
		}
	}
	if idxServer < 0 || idxGroup < 0 || idxSSHD <= idxServer || idxSSHD <= idxGroup {
		t.Fatalf("usr-sshd-keys-only must run after usr-runner and usr-runners: %+v", res.Checks)
	}
	if !strings.Contains(res.Gates[0].Command, "--key /Users/noa/.ssh/id_ed25519") {
		t.Fatalf("gate command %q missing manifest key", res.Gates[0].Command)
	}
	wantRemote := "ssh -o PasswordAuthentication=no -o KbdInteractiveAuthentication=no noa@Noa-Mini.local true"
	if !strings.Contains(res.Gates[0].Reason, wantRemote) {
		t.Fatalf("gate reason %q missing remote check %q", res.Gates[0].Reason, wantRemote)
	}

	delete(h.f.Stats, "/Users/noa/.ssh/id_ed25519")
	res, code = h.run(t, cfg, false, "users", "")
	if code != 5 || len(res.Gates) != 1 || !strings.Contains(res.Gates[0].Reason, "Remote Login") || !strings.Contains(res.Gates[0].Reason, wantRemote) {
		t.Fatalf("missing key gate reason want Remote Login and remote check, got code=%d gates=%+v", code, res.Gates)
	}

	h.f.Stats["/Users/noa/.ssh/id_ed25519"] = probe.PathStat{Exists: true, Mode: 0o600}
	h.f.Stats["/etc/ssh/sshd_config.d/000-keys-only.conf"] = probe.PathStat{Exists: true, Mode: 0o644}
	for _, marker := range []string{"/etc/ssh/000-keys-only.conf.pending", "/etc/ssh/000-keys-only.conf.prev"} {
		h.f.Stats[marker] = probe.PathStat{Exists: true, Mode: 0o644}
		res, code = h.run(t, cfg, false, "users", "")
		if code != 5 || len(res.Gates) != 1 || res.Gates[0].ID != "HG-03" || !strings.Contains(res.Gates[0].Reason, "did not end") {
			t.Fatalf("marker %s must block sshd keys-only pass, got code=%d gates=%+v", marker, code, res.Gates)
		}
		delete(h.f.Stats, marker)
	}

	h.removeDropIn()
	cfg.SystemSettings.Security.SSHDKeyPath = ""
	res, code = h.run(t, cfg, false, "users", "")
	if code != 4 || status(res, "usr-sshd-keys-only") != StatusFail {
		t.Fatalf("empty sshd_key_path should fail, got code=%d checks=%+v", code, res.Checks)
	}
}

func TestB3_AutologinRequiresKCPasswordWithoutReading(t *testing.T) {
	h, cfg := newHost(t)
	delete(h.f.Stats, "/etc/kcpassword")
	res, code := h.run(t, cfg, false, "system", "")
	if code != 5 || len(res.Gates) != 1 || res.Gates[0].ID != "HG-02" || !strings.Contains(res.Gates[0].Reason, "/etc/kcpassword") {
		t.Fatalf("missing /etc/kcpassword want HG-02, got code=%d gates=%+v", code, res.Gates)
	}
	h.f.Stats["/etc/kcpassword"] = probe.PathStat{Exists: true, Mode: 0o600}
	res, code = h.run(t, cfg, false, "system", "")
	if code != 0 || status(res, "sys-autologin") != StatusPass {
		t.Fatalf("present /etc/kcpassword want pass, got code=%d status=%s err=%s", code, status(res, "sys-autologin"), res.Error)
	}
	for _, c := range append(h.f.ReadCalls, h.f.MutateCalls...) {
		if strings.Contains(c, "kcpassword") {
			t.Fatalf("command touched /etc/kcpassword: %s", c)
		}
	}
}

func TestB4B5_TailscaleCaskAndServiceAreHumanGates(t *testing.T) {
	h, cfg := newHost(t)
	delete(h.f.Stats, "/Applications/Tailscale.app")
	res, code := h.run(t, cfg, false, "network", "")
	if code != 5 || len(res.Gates) != 1 || res.Gates[0].ID != "HG-05" || res.Gates[0].Command != "brew install --cask tailscale-app" {
		t.Fatalf("missing Tailscale.app want HG-05 cask gate, got code=%d gates=%+v", code, res.Gates)
	}
	for _, m := range h.f.MutateCalls {
		if strings.Contains(m, "tailscale-app") {
			t.Fatalf("cask mutated directly: %s", m)
		}
	}

	h.f.Stats["/Applications/Tailscale.app"] = probe.PathStat{Exists: true, Mode: 0o755}
	delete(h.f.Stats, "/var/run/tailscaled.socket")
	res, code = h.run(t, cfg, false, "network", "")
	if code != 5 || len(res.Gates) != 1 || res.Gates[0].ID != "HG-04" || res.Gates[0].Command != "sudo brew services start tailscale" {
		t.Fatalf("missing socket want HG-04 start gate, got code=%d gates=%+v", code, res.Gates)
	}

	h.f.Stats["/var/run/tailscaled.socket"] = probe.PathStat{Exists: true, Mode: 0o755}
	h.out["/opt/homebrew/bin/tailscale --socket /var/run/tailscaled.socket status"] = "failed to connect to local Tailscale service; is Tailscale running?\n"
	res, code = h.run(t, cfg, false, "network", "")
	if code != 5 || len(res.Gates) != 1 || res.Gates[0].ID != "HG-04" || res.Gates[0].Command != "sudo brew services start tailscale" {
		t.Fatalf("refused tailscaled want HG-04 start gate, got code=%d gates=%+v", code, res.Gates)
	}

	for _, tc := range []struct {
		name string
		out  string
		exit int
	}{
		{"empty exit 1", "", 1},
		{"empty exit 0", "", 0},
		{"unknown exit 1", "unexpected error\n", 1},
		{"unknown exit 0", "unexpected error\n", 0},
		{"an address that is not at the start", "198.51.100.10  noa-mini\n", 0},
	} {
		h.out["/opt/homebrew/bin/tailscale --socket /var/run/tailscaled.socket status"] = tc.out
		if tc.exit == 0 {
			delete(h.exit, "/opt/homebrew/bin/tailscale --socket /var/run/tailscaled.socket status")
		} else {
			h.exit["/opt/homebrew/bin/tailscale --socket /var/run/tailscaled.socket status"] = tc.exit
		}
		res, code = h.run(t, cfg, false, "network", "")
		if code != 5 || status(res, "net-tailscaled-service") != StatusGate || len(res.Gates) != 1 || res.Gates[0].ID != "HG-04" || res.Gates[0].Command != "sudo brew services start tailscale" {
			t.Fatalf("%s must gate net-tailscaled-service, got code=%d checks=%+v gates=%+v", tc.name, code, res.Checks, res.Gates)
		}
	}
	delete(h.exit, "/opt/homebrew/bin/tailscale --socket /var/run/tailscaled.socket status")

	h.out["/opt/homebrew/bin/tailscale --socket /var/run/tailscaled.socket status"] = "Logged out.\n"
	res, code = h.run(t, cfg, false, "network", "")
	if code != 5 || status(res, "net-tailscaled-service") != StatusPass || len(res.Gates) != 1 || res.Gates[0].ID != "HG-04" || !strings.Contains(res.Gates[0].Command, "tailscale --socket /var/run/tailscaled.socket up") {
		t.Fatalf("logged-out tailscaled want service pass then login gate, got code=%d checks=%+v gates=%+v", code, res.Checks, res.Gates)
	}
}

func TestB8_GateReasonsArePlainWords(t *testing.T) {
	h, cfg := newHost(t)
	h.exit["dscl . -read /Users/runner UniqueID"] = 56 // private-data: allow a made-up account
	h.exit["dscl . -read /Groups/runners PrimaryGroupID"] = 56
	h.exit["/opt/homebrew/bin/tailscale --socket /var/run/tailscaled.socket status"] = 1

	res, code := h.run(t, cfg, true, "", "")
	if code != 1 {
		t.Fatalf("dry-run exit=%d, want 1", code)
	}
	reasons := map[string]string{}
	for _, c := range res.Checks {
		if c.Status == StatusGate {
			reasons[c.ID] = c.Detail
		}
	}
	for id, want := range map[string]string{
		"usr-runner":        "runner",
		"usr-runners":       "runners",
		"net-node-noa-mini": "noa-mini",
	} {
		d := reasons[id]
		if !strings.Contains(d, want) || strings.Contains(d, "exited 56") || strings.Contains(d, "exited 1") {
			t.Errorf("%s reason = %q, want plain mention of %q without raw exit code", id, d, want)
		}
	}
}

func TestB6_KilledRestorePrintsExactClearCommand(t *testing.T) {
	h, cfg := newHost(t)
	s := h.store()
	_ = s.SaveJournal(&tx.Journal{
		RunID: "restore-run-1", PlanID: "restore-plan-1", Verb: "restore", Host: "noa-mini", State: tx.StateApplying,
		Steps: []tx.StepRecord{
			{ID: "pkg-brew-bundle", Target: "restore/packages", Action: "restore_step", Subject: "brew bundle", Privilege: "user", RollbackKind: "none", Status: tx.StepInProgress},
		},
	})
	wantCmd := "minihost rollback restore-run-1 --apply --plan-id restore-plan-1"
	res, code := h.run(t, cfg, false, "", "")
	if code != 3 || res.ErrorCode != tx.CodeUnfinishedTxExists || !strings.Contains(res.Error, wantCmd) {
		t.Fatalf("killed restore blocked want %q, got code=%d errCode=%s err=%q", wantCmd, code, res.ErrorCode, res.Error)
	}
	rbRes, rbCode, rbErr := executor.Rollback(context.Background(), executor.RollbackOptions{
		Runner: h.f, Store: s, PlanID: "restore-run-1", ExpectedPlanID: "restore-plan-1", DryRun: false, UID: "501",
	})
	if rbErr != nil || rbCode != 0 || rbRes.FinalState != tx.StateRolledBack || len(rbRes.Reverted) != 0 || len(rbRes.NotReverted) != 1 || rbRes.NotReverted[0] != "pkg-brew-bundle" {
		t.Fatalf("rollback failed: code=%d err=%v res=%+v", rbCode, rbErr, rbRes)
	}
	if res, code = h.run(t, cfg, false, "", ""); code != 0 || res.HostState != StateConverged {
		t.Fatalf("subsequent restore failed: code=%d state=%s err=%s", code, res.HostState, res.Error)
	}
}

func TestB1A3_RealRunStaysStrict(t *testing.T) {
	h, cfg := newHost(t)
	h.out["pmset -g"] = " sleep                0\n disksleep            0\n powernap             0\n"
	res, code := h.run(t, cfg, false, "system", "")
	if code != 5 || len(res.Gates) != 1 || res.Gates[0].ID != "HG-02" || !strings.Contains(res.Gates[0].Command, "autorestart 1") {
		t.Fatalf("real run must gate missing autorestart, got code=%d gates=%+v", code, res.Gates)
	}
	hvm, cfgvm := newHost(t)
	res, code = hvm.run(t, cfgvm, true, "system", "mh-restore-rehearsal")
	if code != 1 {
		t.Fatalf("vm dry-run with real host names want exit 1, got %d", code)
	}
	if len(res.Gates) < 2 || !strings.Contains(res.Gates[0].Command, "noa-mini-rehearsal") || !strings.Contains(res.Gates[1].Command, "Noa-Mini-rehearsal") {
		t.Fatalf("vm gates missing -rehearsal suffix: %+v", res.Gates)
	}
	hreal, cfgreal := newHost(t)
	hreal.out["scutil --get ComputerName"] = "other\n"
	hreal.out["scutil --get LocalHostName"] = "other\n"
	res, _ = hreal.run(t, cfgreal, true, "system", "")
	if strings.Contains(res.Gates[0].Command, "-rehearsal") || strings.Contains(res.Gates[1].Command, "-rehearsal") {
		t.Fatalf("real run must not use -rehearsal suffix: %+v", res.Gates)
	}
}

func TestB7_RestoreDoctorUsesVMTargetAndStaysStrictReal(t *testing.T) {
	runVerify := func(vm string) (*Result, int, *fakeHost) {
		h, cfg := newHost(t)
		h.out["/bin/df -k /"] = "FS 1024-blocks Used Available Capacity iused ifree %iused Mounted\n/dev/disk3s1s1 1000 400 400 40% 1 1 0% /\n"
		h.exit["/bin/bash "+filepath.Join(h.repo, "tools/home/mini-jobs")+" status so.console.minihost.1password-connect"] = 1
		h.out["/bin/bash "+filepath.Join(h.repo, "tools/home/disk-link-check")] = "FLAG: Projects not found\n"
		h.exit["/bin/bash "+filepath.Join(h.repo, "tools/home/disk-link-check")] = 1
		h.exit["/usr/sbin/diskutil info /Volumes/Projects"] = 1
		h.exit["/usr/sbin/diskutil info /Volumes/Backup"] = 1
		res, code, err := Run(context.Background(), cfg, Options{Runner: h.f, Store: h.store(), RepoRoot: h.repo, Home: "/Users/noa", Phase: "verify", VMTarget: vm})
		if err != nil {
			t.Fatal(err)
		}
		return res, code, h
	}
	res, code, hvm := runVerify("mh-restore-rehearsal")
	if code != 0 || status(res, "vfy-doctor") != StatusPass || !strings.Contains(res.Checks[0].Detail, "vm-skipped") {
		t.Fatalf("vm verify want pass with vm-skipped, got code=%d checks=%+v err=%s", code, res.Checks, res.Error)
	}
	for _, c := range hvm.f.ReadCalls {
		if strings.Contains(c, "disk-link-check") || strings.Contains(c, "diskutil") {
			t.Fatalf("vm verify ran hardware disk probe: %s", c)
		}
	}
	res, code, _ = runVerify("")
	if code != 4 || status(res, "vfy-doctor") != StatusFail {
		t.Fatalf("real verify must stay strict, got code=%d checks=%+v", code, res.Checks)
	}
}

// A probe that hits its deadline must fail and say "timed out", never claim missing.
func TestRestore_TimeoutReasonSaysTimedOut(t *testing.T) {
	h, cfg := newHost(t)
	prev := h.f.OnRun
	h.f.OnRun = func(n string, a []string) (probe.CmdResult, bool) {
		if n == "dscl" || n == "scutil" || n == "pmset" || n == "defaults" || strings.HasSuffix(n, "/tailscale") {
			return probe.CmdResult{ExitCode: 2, Err: context.DeadlineExceeded}, true
		}
		return prev(n, a)
	}
	res, _ := h.run(t, cfg, true, "", "")
	for _, c := range res.Checks {
		switch c.ID {
		case "sys-computer-name", "sys-power", "sys-autologin", "usr-runner", "usr-runners", "net-tailscaled-service", "net-node-noa-mini":
			if c.Status != StatusFail || c.Command != "" {
				t.Errorf("%s status=%s command=%q, want fail with empty command", c.ID, c.Status, c.Command)
			}
			if !strings.Contains(c.Detail, "timed out") {
				t.Errorf("%s detail=%q, want 'timed out'", c.ID, c.Detail)
			}
		}
	}
}

type slowRunner struct {
	tx.Runner
	starved []string
	hung    int
}

func (s *slowRunner) Run(ctx context.Context, name string, args ...string) probe.CmdResult {
	line := name + " " + strings.Join(args, " ")
	if ctx.Err() != nil {
		s.starved = append(s.starved, line)
		return probe.CmdResult{ExitCode: 2, Err: ctx.Err()}
	}
	if strings.Contains(line, "mini-tailnet-doctor") {
		s.hung++
		<-ctx.Done()
		return probe.CmdResult{ExitCode: 2, Err: ctx.Err()}
	}
	return s.Runner.Run(ctx, name, args...)
}

func TestRestore_TargetSwitchResetsProgress(t *testing.T) {
	t.Run("vm to real", func(t *testing.T) {
		h, cfg := newHost(t)
		h.out["scutil --get ComputerName"] = "noa-mini-rehearsal\n"
		h.out["scutil --get LocalHostName"] = "Noa-Mini-rehearsal\n"
		h.out["fdesetup status"] = "FileVault is On.\n"
		h.out["pmset -g"] = " sleep 0\n disksleep 0\n powernap 0\n"
		if res, code := h.run(t, cfg, false, "system", "vm1"); code != 0 || res.Notice != "" {
			t.Fatalf("initial vm system phase: code=%d notice=%q err=%s", code, res.Notice, res.Error)
		}
		if res, code := h.run(t, cfg, false, "users", "vm1"); code != 0 || res.Notice != "" {
			t.Fatalf("same-target resume: code=%d notice=%q err=%s", code, res.Notice, res.Error)
		}
		res, code := h.run(t, cfg, false, "", "")
		if code == 0 && res.HostState == StateConverged {
			t.Fatalf("real run converged with FileVault On, no autorestart, and -rehearsal names")
		}
		if !contains(res.PhasesRun, "system") {
			t.Fatalf("real run did not re-run system: phases_run=%v", res.PhasesRun)
		}
		for _, want := range []string{"vm-target vm1", "real host", "starting again"} {
			if !strings.Contains(res.Notice, want) {
				t.Fatalf("notice %q missing %q", res.Notice, want)
			}
		}
	})

	t.Run("vm disks to real", func(t *testing.T) {
		h, cfg := newHost(t)
		h.out["fdesetup status"] = "FileVault is On.\n"
		delete(h.f.Stats, "/Volumes/Backup")
		if _, code := h.run(t, cfg, false, "disks", "vm1"); code != 0 {
			t.Fatalf("vm disks code=%d", code)
		}
		h.out["fdesetup status"] = "FileVault is Off.\n"
		res, code := h.run(t, cfg, false, "", "")
		if code == 0 && res.HostState == StateConverged {
			t.Fatalf("real run converged with Backup not mounted: phases_run=%v", res.PhasesRun)
		}
		if !contains(res.PhasesRun, "disks") {
			t.Fatalf("real run did not re-run disks: phases_run=%v", res.PhasesRun)
		}
	})

	t.Run("real to vm", func(t *testing.T) {
		h, cfg := newHost(t)
		if _, code := h.run(t, cfg, false, "system", ""); code != 0 {
			t.Fatalf("real system code=%d", code)
		}
		res, code := h.run(t, cfg, false, "", "vm1")
		if code == 0 && res.HostState == StateConverged {
			t.Fatalf("vm run converged using real system progress")
		}
		if !contains(res.PhasesRun, "system") {
			t.Fatalf("vm run did not re-run system: phases_run=%v", res.PhasesRun)
		}
		for _, want := range []string{"real host", "vm-target vm1", "starting again"} {
			if !strings.Contains(res.Notice, want) {
				t.Fatalf("notice %q missing %q", res.Notice, want)
			}
		}
	})

	t.Run("vm to another vm", func(t *testing.T) {
		h, cfg := newHost(t)
		h.out["scutil --get ComputerName"] = "noa-mini-rehearsal\n"
		h.out["scutil --get LocalHostName"] = "Noa-Mini-rehearsal\n"
		if _, code := h.run(t, cfg, false, "system", "vm1"); code != 0 {
			t.Fatalf("vm1 system code=%d", code)
		}
		h.f.ReadCalls = nil
		res, _ := h.run(t, cfg, false, "", "vm2")
		if !contains(res.PhasesRun, "system") {
			t.Fatalf("vm2 run did not re-run system: phases_run=%v", res.PhasesRun)
		}
		for _, want := range []string{"vm-target vm1", "vm-target vm2", "starting again"} {
			if !strings.Contains(res.Notice, want) {
				t.Fatalf("notice %q missing %q", res.Notice, want)
			}
		}
	})
}

func TestRestore_DoctorHungProbeDoesNotStarveLaterProbes(t *testing.T) {
	h, cfg := newHost(t)
	s := &slowRunner{Runner: h.f}
	res, code, err := Run(context.Background(), cfg, Options{
		Runner: s, Store: h.store(), RepoRoot: h.repo, Home: "/Users/noa",
		Phase: "verify", DryRun: true, ProbeTimeout: 500 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	if s.hung == 0 {
		t.Fatal("hung probe never ran")
	}
	if code == 0 {
		t.Fatal("hung probe counted as pass")
	}
	if len(s.starved) > 0 {
		t.Fatalf("one hung probe starved %d later probes, detail=%q", len(s.starved), res.Checks[0].Detail)
	}
}

func TestRestore_WatchkeeperGateUsesRehearsalHostID(t *testing.T) {
	h, cfg := newHost(t)
	delete(h.f.Stats, "/Library/LaunchDaemons/so.console.watchkeeper.plist")
	res, code := h.run(t, cfg, true, "daemons", "mh-restore-rehearsal")
	if code != 1 {
		t.Fatalf("vm daemons dry-run exit=%d, want 1", code)
	}
	var vmCmd string
	for _, g := range res.Gates {
		if g.ID == "HG-11" {
			vmCmd = g.Command
		}
	}
	if !strings.Contains(vmCmd, "--host-id noa-mini-rehearsal") || !strings.Contains(vmCmd, "watch-noa-mini-rehearsal/key") {
		t.Fatalf("vm watchkeeper gate missing rehearsal host id: %q", vmCmd)
	}
	if strings.Contains(vmCmd, "--host-id noa-mini ") || strings.Contains(vmCmd, "watch-noa-mini/key") {
		t.Fatalf("vm watchkeeper gate leaked real host id: %q", vmCmd)
	}

	res, _ = h.run(t, cfg, true, "daemons", "")
	var realCmd string
	for _, g := range res.Gates {
		if g.ID == "HG-11" {
			realCmd = g.Command
		}
	}
	if !strings.Contains(realCmd, "--host-id noa-mini ") || !strings.Contains(realCmd, "watch-noa-mini/key") || strings.Contains(realCmd, "-rehearsal") {
		t.Fatalf("real watchkeeper gate wrong: %q", realCmd)
	}
}
