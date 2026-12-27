package planner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/noa"
	"github.com/consolelabs/minihost/internal/probe"
)

type fakeDir struct {
	name  string
	isDir bool
}

func (e fakeDir) Name() string { return e.name }
func (e fakeDir) IsDir() bool  { return e.isDir }
func (e fakeDir) Type() fs.FileMode {
	if e.isDir {
		return fs.ModeDir
	}
	return 0
}
func (e fakeDir) Info() (fs.FileInfo, error) { return nil, os.ErrNotExist }

type fakeRunner struct {
	mu     sync.Mutex
	calls  []string
	cmds   func(string, []string) probe.CmdResult
	files  map[string][]byte
	dirs   map[string][]fs.DirEntry
	dirErr map[string]error
	stats  map[string]probe.PathStat
}

func newFake() *fakeRunner {
	return &fakeRunner{
		files:  map[string][]byte{},
		dirs:   map[string][]fs.DirEntry{},
		dirErr: map[string]error{},
		stats:  map[string]probe.PathStat{},
	}
}

func (f *fakeRunner) Run(_ context.Context, n string, a ...string) probe.CmdResult {
	f.mu.Lock()
	f.calls = append(f.calls, n+" "+strings.Join(a, " "))
	f.mu.Unlock()
	if f.cmds != nil {
		return f.cmds(n, a)
	}
	return probe.CmdResult{}
}

func (f *fakeRunner) HTTPGetStatus(context.Context, string) (int, error) { return 200, nil }
func (f *fakeRunner) ReadFile(p string) ([]byte, error) {
	if b, ok := f.files[p]; ok {
		return b, nil
	}
	return nil, os.ErrNotExist
}
func (f *fakeRunner) ReadDir(p string) ([]fs.DirEntry, error) {
	if err, ok := f.dirErr[p]; ok {
		return nil, err
	}
	if d, ok := f.dirs[p]; ok {
		return d, nil
	}
	return nil, os.ErrNotExist
}
func (f *fakeRunner) Stat(p string) (probe.PathStat, error) {
	if s, ok := f.stats[p]; ok {
		return s, nil
	}
	if _, ok := f.files[p]; ok {
		return probe.PathStat{Exists: true, Mode: 0o644}, nil
	}
	if _, ok := f.dirs[p]; ok {
		return probe.PathStat{Exists: true, IsDir: true, Mode: 0o755}, nil
	}
	return probe.PathStat{}, nil
}

func (f *fakeRunner) checkReadOnly(t *testing.T) {
	t.Helper()
	for _, c := range f.calls {
		if strings.Contains(c, "bootstrap") || strings.Contains(c, "bootout") || strings.Contains(c, "kickstart") || strings.Contains(c, "--speed") || strings.HasPrefix(c, "sudo ") {
			t.Fatalf("read-only invariant I8 violated: %s", c)
		}
	}
}

func fixBytes(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func probeFix(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "probe", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func testCfg(t *testing.T) *config.Config {
	t.Helper()
	c, err := config.Load(noa.Dir(t) + "/minihost.toml")
	if err == nil {
		c.HostTools, err = config.ReadHostTools(noa.Dir(t))
	}
	if err != nil {
		t.Fatal(err)
	}
	c.HostTools.Root, c.HostTools.Gone = "/repo", nil
	return c
}

func convergedFake(t *testing.T, cfg *config.Config, repo, home string) *fakeRunner {
	f := newFake()
	userDir := filepath.Join(home, "Library", "LaunchAgents")
	rootDir := "/Library/LaunchDaemons"
	f.files[filepath.Join(repo, "tools/home/root-helper/payloads.manifest")] = fixBytes(t, "payloads.manifest")
	sysJobs := map[string]string{}
	for _, j := range cfg.Jobs {
		sysJobs[j.Label] = j.SystemID
	}
	sysDoc := map[string]any{"systems": []any{}, "jobs": sysJobs}
	f.files[filepath.Join(repo, cfg.Host.SystemsFile)], _ = json.Marshal(sysDoc)

	for _, pkg := range cfg.Packages.BrewFormulae {
		f.stats[filepath.Join("/opt/homebrew/opt", filepath.Base(pkg))] = probe.PathStat{Exists: true, IsDir: true, Mode: 0o755}
	}
	for _, cask := range cfg.Packages.BrewCasks {
		f.stats[filepath.Join("/opt/homebrew/Caskroom", filepath.Base(cask))] = probe.PathStat{Exists: true, IsDir: true, Mode: 0o755}
	}
	if cfg.Packages.AgentPinsFile != "" {
		f.stats[filepath.Join(repo, cfg.Packages.AgentPinsFile)] = probe.PathStat{Exists: true, Mode: 0o644}
	}
	if cfg.Packages.OllamaPins != "" {
		f.stats[filepath.Join(repo, cfg.Packages.OllamaPins)] = probe.PathStat{Exists: true, Mode: 0o644}
	}

	f.stats[cfg.RootWall.LibexecDir] = probe.PathStat{Exists: true, IsDir: true, Mode: 0o755, UID: 0}
	f.stats[cfg.RootWall.LogDir] = probe.PathStat{Exists: true, IsDir: true, Mode: 0o755, UID: 0}
	f.stats[cfg.RootWall.EstateRootBin] = probe.PathStat{Exists: true, Mode: 0o755, UID: 0}
	for _, u := range cfg.UserList {
		mode := fs.FileMode(0o755)
		if u.HomeMode != "" {
			if m, err := strconv.ParseUint(u.HomeMode, 8, 32); err == nil {
				mode = fs.FileMode(m)
			}
		}
		f.stats["/Users/"+u.Name] = probe.PathStat{Exists: true, IsDir: true, Mode: mode, UID: uint32(u.UID)}
	}

	f.files[filepath.Join(rootDir, "com.noa.host.caddy.plist")] = fixBytes(t, "com.noa.host.caddy.xml")
	f.files[filepath.Join(repo, "tools/home/com.noa.host.caddy.plist")] = []byte(`<plist><dict><key>Label</key><string>com.noa.host.caddy</string><key>ProgramArguments</key><array><string>/usr/local/libexec/mini-root/caddy/start-mini-caddy</string></array></dict></plist>`)
	f.files[filepath.Join(rootDir, "com.noa.host.backup.plist")] = fixBytes(t, "com.noa.host.backup.xml")
	f.files[filepath.Join(repo, "tools/backup/com.noa.host.backup.plist")] = []byte(`<plist><dict><key>Label</key><string>com.noa.host.backup</string><key>ProgramArguments</key><array><string>/usr/local/libexec/mini-root/backup/backup-runner</string></array></dict></plist>`)
	f.files[filepath.Join(rootDir, "com.noa.host.1password-connect.plist")] = []byte(`<plist><dict><key>Label</key><string>com.noa.host.1password-connect</string><key>AssociatedBundleIdentifiers</key><array><string>com.noa.minihost</string></array><key>ProgramArguments</key><array><string>/usr/local/libexec/jobs/com.noa.host.1password-connect</string></array></dict></plist>`)
	f.files[filepath.Join(userDir, "so.console.minihost.upkeep.plist")] = fixBytes(t, "so.console.minihost.upkeep.xml")
	f.files[filepath.Join(repo, "tools/home/so.console.minihost.upkeep.plist")] = []byte(`<plist><dict><key>Label</key><string>so.console.minihost.upkeep</string><key>ProgramArguments</key><array><string>/Users/noa/workspace/home/tools/home/host-upkeep</string></array></dict></plist>`)
	f.files[filepath.Join(userDir, "com.noa.host.1password-connect-tailnet.plist")] = fixBytes(t, "com.noa.host.1password-connect-tailnet.xml")
	f.files[filepath.Join(repo, "tools/connect/com.noa.host.1password-connect-tailnet.plist")] = []byte(`<plist><dict><key>Label</key><string>com.noa.host.1password-connect-tailnet</string><key>ProgramArguments</key><array><string>/Users/noa/op-connect/op-connect-tailnet-fwd</string></array></dict></plist>`)

	var lcLines []string
	lcLines = append(lcLines, "PID\tStatus\tLabel")
	var rootEntries, userEntries []fs.DirEntry
	for _, j := range cfg.Jobs {
		dir := userDir
		if j.Domain == "system" {
			dir = rootDir
			rootEntries = append(rootEntries, fakeDir{name: j.Label + ".plist"})
		} else {
			userEntries = append(userEntries, fakeDir{name: j.Label + ".plist"})
			lcLines = append(lcLines, "123\t0\t"+j.Label)
		}
		p := filepath.Join(dir, j.Label+".plist")
		if _, ok := f.files[p]; !ok {
			f.files[p] = []byte(`<plist><dict><key>Label</key><string>` + j.Label + `</string></dict></plist>`)
		}
	}
	rootEntries = append(rootEntries, fakeDir{name: "org.nixos.nix-daemon.plist"}, fakeDir{name: "com.noa.work.assistant.plist"}, fakeDir{name: "com.example.updater.plist"}) // private-data: allow a public label
	userEntries = append(userEntries, fakeDir{name: "homebrew.mxcl.tailscale.plist"})
	f.dirs[rootDir] = rootEntries
	f.dirs[userDir] = userEntries
	lcOut := strings.Join(lcLines, "\n") + "\n"

	f.cmds = func(n string, a []string) probe.CmdResult {
		j := n + " " + strings.Join(a, " ")
		switch {
		case strings.Contains(j, "df -k"):
			return probe.CmdResult{Stdout: "FS 1024-blocks Used Available Capacity iused ifree %iused Mounted\n/dev/disk3s1s1 1000 500 500 50% 1 1 0% /\n"}
		case strings.Contains(j, "disk-link-check"):
			return probe.CmdResult{Stdout: probeFix(t, "disk-link-ok.txt")}
		case strings.Contains(j, "diskutil info /Volumes/Projects"):
			return probe.CmdResult{Stdout: probeFix(t, "diskutil-projects.txt")}
		case strings.Contains(j, "diskutil info /Volumes/TimeMachine"):
			return probe.CmdResult{Stdout: "Mount Point: /Volumes/TimeMachine\nOwners: Enabled\nEncrypted: Yes\n"}
		case strings.Contains(j, "diskutil info /Volumes/Backup"):
			return probe.CmdResult{Stdout: "Mount Point: /Volumes/Backup\nOwners: Enabled\nFileVault: Yes\n"}
		case strings.Contains(j, "diskutil info /Volumes/Archive"):
			return probe.CmdResult{Stdout: "Mount Point: /Volumes/Archive\nOwners: Enabled\nEncrypted: No\n"}
		case strings.Contains(j, "mini-tailnet-doctor"):
			return probe.CmdResult{Stdout: string(fixBytes(t, "tailnet-ok.txt"))}
		case strings.Contains(j, "ipconfig getsummary"):
			return probe.CmdResult{Stdout: string(fixBytes(t, "ipconfig-en1.txt"))}
		case strings.Contains(j, "dscl . -read /Users/"):
			if strings.Contains(j, "/Users/runner") { // private-data: allow a made-up account
				return probe.CmdResult{Stdout: "NFSHomeDirectory: /Users/runner\nPrimaryGroupID: 510\nUniqueID: 510\n"} // private-data: allow a made-up account
			}
			for _, u := range cfg.UserList {
				if strings.Contains(j, "/Users/"+u.Name) {
					return probe.CmdResult{Stdout: "UniqueID: " + strconv.Itoa(u.UID) + "\nPrimaryGroupID: " + strconv.Itoa(u.GID) + "\n"}
				}
			}
		case strings.Contains(j, "dscl . -read /Groups/"):
			if strings.Contains(j, "/Groups/runners") {
				return probe.CmdResult{Stdout: string(fixBytes(t, "dscl-group.txt"))}
			}
			for _, u := range cfg.UserList {
				if u.Group != "" && strings.Contains(j, "/Groups/"+u.Group) {
					return probe.CmdResult{Stdout: "PrimaryGroupID: " + strconv.Itoa(u.GID) + "\n"}
				}
			}
		case strings.Contains(j, "launchctl list"):
			return probe.CmdResult{Stdout: lcOut}
		case strings.Contains(j, "mini-jobs status"):
			return probe.CmdResult{Stdout: "label: com.noa.host.caddy\nstate: running\nlast exit: 0\n"}
		}
		return probe.CmdResult{}
	}
	return f
}

func jobIndex(t *testing.T, cfg *config.Config, label string) int {
	t.Helper()
	for i, j := range cfg.Jobs {
		if j.Label == label {
			return i
		}
	}
	t.Fatalf("job %q not found in config", label)
	return -1
}

func TestBuildPlan_CleanZeroDrift(t *testing.T) {
	cfg, repo, home := testCfg(t), "/repo", "/home/user"
	f := convergedFake(t, cfg, repo, home)
	p, code, err := BuildPlan(context.Background(), cfg, Options{
		Runner: f, RepoRoot: repo, Home: home, Target: "all",
		Now: time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if code != 0 || !p.DiffEmpty || len(p.Steps) != 0 {
		t.Fatalf("want clean exit 0, got code=%d diff_empty=%v steps=%+v errors=%v", code, p.DiffEmpty, p.Steps, p.Errors)
	}
	if len(p.IgnoredUnmanaged) < 3 {
		t.Fatalf("expected allowlisted labels in IgnoredUnmanaged, got %v", p.IgnoredUnmanaged)
	}
	f.checkReadOnly(t)
}

// A pins file that is gone is a step on a host that named it, and nothing on a host that never did.
func TestBuildPlanMissesOnlyANamedPinsFile(t *testing.T) {
	for _, named := range []bool{true, false} {
		cfg, repo, home := testCfg(t), "/repo", "/home/user"
		f := convergedFake(t, cfg, repo, home)
		delete(f.stats, filepath.Join(repo, cfg.Packages.AgentPinsFile))
		if !named {
			delete(cfg.HostTools.Read, "agent_pins")
		}
		p, _, err := BuildPlan(context.Background(), cfg, Options{Runner: f, RepoRoot: repo, Home: home, Target: "packages"})
		if err != nil || (len(p.Steps) == 1) != named {
			t.Errorf("named %v: %v, steps %+v", named, err, p.Steps)
		}
	}
}

func TestBuildPlan_TC_VERB_03(t *testing.T) {
	cfg, repo, home := testCfg(t), "/repo", "/home/user"
	f := convergedFake(t, cfg, repo, home)
	// Remove user job plist, change caddy live plist bundle ID (forces estate-root caddy-wall step),
	// and trigger disk warning (human_gate).
	delete(f.files, filepath.Join(home, "Library/LaunchAgents/so.console.minihost.upkeep.plist"))
	f.files["/Library/LaunchDaemons/com.noa.host.caddy.plist"] = []byte(`<plist><dict><key>Label</key><string>com.noa.host.caddy</string><key>ProgramArguments</key><array><string>/old/bin</string></array></dict></plist>`)
	base := f.cmds
	f.cmds = func(n string, a []string) probe.CmdResult {
		if strings.Contains(n+" "+strings.Join(a, " "), "df -k") {
			return probe.CmdResult{Stdout: probeFix(t, "df-root.txt")}
		}
		return base(n, a)
	}
	p, code, err := BuildPlan(context.Background(), cfg, Options{
		Runner: f, RepoRoot: repo, Home: home, Target: "all",
		Now: time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC),
	})
	if err != nil || code != 1 || p.DiffEmpty {
		t.Fatalf("TC-VERB-03 want exit 1 drift, got code=%d err=%v diff_empty=%v steps=%+v", code, err, p.DiffEmpty, p.Steps)
	}
	var hasUser, hasER, hasHuman bool
	for _, s := range p.Steps {
		if s.Privilege == "sudo" {
			t.Fatalf("invariant I1 violated: step %+v uses raw sudo", s)
		}
		switch s.Privilege {
		case "user":
			hasUser = true
		case "estate-root":
			hasER = true
		case "human_gate":
			hasHuman = true
		}
	}
	if !hasUser || !hasER || !hasHuman {
		t.Fatalf("expected user, estate-root, and human_gate steps, got %+v", p.Steps)
	}
	last := p.Steps[len(p.Steps)-1]
	if last.EstateRootVerb != "caddy-wall" || last.RollbackKind != "caddy-wall-self" {
		t.Fatalf("expected caddy-wall last with caddy-wall-self rollback, got %+v", last)
	}
	f.checkReadOnly(t)
}

func TestBuildPlan_TC_APPLY_14(t *testing.T) {
	cfg, repo, home := testCfg(t), "/repo", "/home/user"
	f := convergedFake(t, cfg, repo, home)
	// Point two root jobs at the same non-sudoers manifest slot so both emit writes to it.
	bIdx := jobIndex(t, cfg, "com.noa.host.backup")
	cfg.Jobs = append(cfg.Jobs, cfg.Jobs[bIdx])
	cfg.Jobs[len(cfg.Jobs)-1].Label = "com.noa.host.backup-dup"
	cfg.Jobs[len(cfg.Jobs)-1].PlistSource = "tools/backup/restic-backup"
	cfg.Jobs[bIdx].PlistSource = "tools/backup/restic-backup"
	delete(f.files, "/Library/LaunchDaemons/com.noa.host.backup.plist")

	p, code, err := BuildPlan(context.Background(), cfg, Options{
		Runner: f, RepoRoot: repo, Home: home, Target: "jobs",
		Now: time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if code != 3 || !p.DuplicateRootSlot || p.RefusalCode != "duplicate_root_slot" {
		t.Fatalf("TC-APPLY-14 want exit 3 duplicate_root_slot, got code=%d dup=%v refusal=%q steps=%+v", code, p.DuplicateRootSlot, p.RefusalCode, p.Steps)
	}
	f.checkReadOnly(t)
}

func TestBuildPlan_CaddyOrderedLast(t *testing.T) {
	cfg, repo, home := testCfg(t), "/repo", "/home/user"
	f := convergedFake(t, cfg, repo, home)
	// Put caddy first in cfg.Jobs and drift both caddy and a later user job.
	caddy := cfg.Jobs[jobIndex(t, cfg, "com.noa.host.caddy")]
	upkeep := cfg.Jobs[jobIndex(t, cfg, "so.console.minihost.upkeep")]
	cfg.Jobs = []config.JobSpec{caddy, upkeep}
	delete(f.files, "/Library/LaunchDaemons/com.noa.host.caddy.plist")
	delete(f.files, filepath.Join(home, "Library/LaunchAgents/so.console.minihost.upkeep.plist"))

	p, code, err := BuildPlan(context.Background(), cfg, Options{Runner: f, RepoRoot: repo, Home: home, Target: "jobs"})
	if err != nil || code != 1 || len(p.Steps) < 2 {
		t.Fatalf("code=%d err=%v steps=%+v", code, err, p.Steps)
	}
	if last := p.Steps[len(p.Steps)-1]; last.EstateRootVerb != "caddy-wall" {
		t.Fatalf("caddy-wall not last: %+v", p.Steps)
	}
}

func TestBuildPlan_SchemaV2(t *testing.T) {
	src := `schema_version = 2
[host]
name = "noa-mini"
systems_file = "tools/watch/systems.json"
[storage.internal]
mount = "/"
max_used_pct = 80
[network.tailscale]
[[network.tailscale.nodes]]
name = "noa-mini"
kind = "brew-tailscaled"
expected_ip = "198.51.100.10"
[packages]
brew_formulae = ["hashicorp/tap/terraform"]
brew_casks = ["stablyai/orca/orca"]
[[users]]
name = "runner"
uid = 510
group = "runners"
gid = 510
home_mode = "0710"
[root_wall]
libexec_dir = "/usr/local/libexec/mini-root"
log_dir = "/var/log/mini-root"
estate_root_bin = "/usr/local/libexec/estate-root"
required_team = "TEAM000000"
[[jobs]]
label = "com.noa.work.assistant"
domain = "system"
user = "runner"
ownership = "tenant"
system_id = "rooms"
packaging = "direct"
plist_source = "/Library/LaunchDaemons/com.noa.work.assistant.plist"
[[jobs]]
label = "com.noa.assistant"
domain = "gui/501"
user = "noa"
ownership = "managed"
system_id = "notes"
packaging = "direct"
plist_source = "~/Library/LaunchAgents/com.noa.assistant.plist"
`
	cfg, err := config.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	repo, home := "/repo", "/home/user"
	f := convergedFake(t, cfg, repo, home)
	base := f.cmds
	// Running KeepAlive job (PID 57870) with non-zero prior exit must NOT emit restart_job.
	f.cmds = func(n string, a []string) probe.CmdResult {
		if strings.Contains(n+" "+strings.Join(a, " "), "launchctl list") {
			return probe.CmdResult{Stdout: "PID\tStatus\tLabel\n57870\t1\tcom.noa.assistant\n"}
		}
		return base(n, a)
	}
	p, code, err := BuildPlan(context.Background(), cfg, Options{Runner: f, RepoRoot: repo, Home: home, Target: "all"})
	if err != nil || code != 0 || !p.DiffEmpty {
		t.Fatalf("v2 plan want clean exit 0, got code=%d err=%v steps=%+v errors=%v", code, err, p.Steps, p.Errors)
	}
	f.checkReadOnly(t)
}

func TestBuildPlan_TargetsAndErrors(t *testing.T) {
	cfg, repo, home := testCfg(t), "/repo", "/home/user"
	f := convergedFake(t, cfg, repo, home)
	if _, code, err := BuildPlan(context.Background(), cfg, Options{Runner: f, RepoRoot: repo, Home: home, Target: "bogus"}); err == nil || code != 2 {
		t.Fatalf("want unknown target error exit 2, got code=%d err=%v", code, err)
	}
	for _, tgt := range []string{"disks", "network", "users", "packages", "rootwall", "jobs"} {
		t.Run("target-"+tgt, func(t *testing.T) {
			p, code, err := BuildPlan(context.Background(), cfg, Options{Runner: f, RepoRoot: repo, Home: home, Target: tgt})
			if err != nil || code != 0 || !p.DiffEmpty {
				t.Fatalf("target=%s code=%d err=%v steps=%+v errors=%v", tgt, code, err, p.Steps, p.Errors)
			}
		})
	}
	f.cmds = func(n string, a []string) probe.CmdResult {
		if strings.Contains(n, "df") {
			return probe.CmdResult{ExitCode: 2, Err: errors.New("df boom")}
		}
		return probe.CmdResult{}
	}
	p, code, err := BuildPlan(context.Background(), cfg, Options{Runner: f, RepoRoot: repo, Home: home, Target: "disks"})
	if err != nil || code != 2 || len(p.Errors) == 0 {
		t.Fatalf("want exit 2 with errors[], got code=%d err=%v errors=%v", code, err, p.Errors)
	}
}

func TestBuildPlan_DeterministicContentPlanID(t *testing.T) {
	cfg, repo, home := testCfg(t), "/repo", "/home/user"
	f := convergedFake(t, cfg, repo, home)
	delete(f.files, filepath.Join(home, "Library/LaunchAgents/so.console.minihost.upkeep.plist"))
	p1, _, err := BuildPlan(context.Background(), cfg, Options{Runner: f, RepoRoot: repo, Home: home, Target: "jobs", Now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)})
	p2, _, _ := BuildPlan(context.Background(), cfg, Options{Runner: f, RepoRoot: repo, Home: home, Target: "jobs", Now: time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)})
	if err != nil || p1.PlanID != p2.PlanID || !strings.HasPrefix(p1.PlanID, "plan-") || len(p1.PlanID) != 21 {
		t.Fatalf("expected identical 16-hex content id: p1=%s p2=%s err=%v", p1.PlanID, p2.PlanID, err)
	}
	f.files[filepath.Join(repo, "tools/home/so.console.minihost.upkeep.plist")] = []byte(`<plist><dict><key>Label</key><string>so.console.minihost.upkeep</string><key>ProgramArguments</key><array><string>/other</string></array></dict></plist>`)
	pDesired, _, _ := BuildPlan(context.Background(), cfg, Options{Runner: f, RepoRoot: repo, Home: home, Target: "jobs"})
	f.files[filepath.Join(home, "Library/LaunchAgents/so.console.minihost.upkeep.plist")] = []byte(`<plist><dict><key>Label</key><string>so.console.minihost.upkeep</string><key>ProgramArguments</key><array><string>/live-a</string></array></dict></plist>`)
	pLiveA, _, _ := BuildPlan(context.Background(), cfg, Options{Runner: f, RepoRoot: repo, Home: home, Target: "jobs"})
	f.files[filepath.Join(home, "Library/LaunchAgents/so.console.minihost.upkeep.plist")] = []byte(`<plist><dict><key>Label</key><string>so.console.minihost.upkeep</string><key>ProgramArguments</key><array><string>/live-b</string></array></dict></plist>`)
	pLiveB, _, _ := BuildPlan(context.Background(), cfg, Options{Runner: f, RepoRoot: repo, Home: home, Target: "jobs"})
	pAll, _, _ := BuildPlan(context.Background(), cfg, Options{Runner: f, RepoRoot: repo, Home: home, Target: "all"})
	if pDesired.PlanID == p1.PlanID || pLiveA.PlanID == pLiveB.PlanID || pLiveA.PlanID == pDesired.PlanID || pAll.PlanID == pLiveB.PlanID {
		t.Fatalf("plan id did not change on content/target change: %s %s %s %s %s", p1.PlanID, pDesired.PlanID, pLiveA.PlanID, pLiveB.PlanID, pAll.PlanID)
	}
	// Planted defects 1 and 2: host and command hint must affect plan id.
	step := p1.Steps[0]
	if ComputePlanID("other-host", "jobs", []PlanStep{step}) == p1.PlanID {
		t.Fatalf("plan id ignored host")
	}
	hintStep := step
	hintStep.CommandHint = "different-cmd"
	if ComputePlanID(p1.Host, "jobs", []PlanStep{hintStep}) == p1.PlanID {
		t.Fatalf("plan id ignored command hint")
	}
	// Under-threshold disk use and changing failing exit codes keep plan id stable.
	baseCmds := f.cmds
	f.cmds = func(n string, a []string) probe.CmdResult {
		if strings.Contains(n+" "+strings.Join(a, " "), "df -k") {
			return probe.CmdResult{Stdout: "FS 1024-blocks Used Available Capacity iused ifree %iused Mounted\n/dev/disk3s1s1 1000 700 300 70% 1 1 0% /\n"}
		}
		if strings.Contains(n+" "+strings.Join(a, " "), "launchctl list") {
			return probe.CmdResult{Stdout: "PID\tStatus\tLabel\n-\t1\tso.console.minihost.upkeep\n"}
		}
		return baseCmds(n, a)
	}
	f.files[filepath.Join(home, "Library/LaunchAgents/so.console.minihost.upkeep.plist")] = f.files[filepath.Join(repo, "tools/home/so.console.minihost.upkeep.plist")]
	pe1, _, _ := BuildPlan(context.Background(), cfg, Options{Runner: f, RepoRoot: repo, Home: home, Target: "all"})
	f.cmds = func(n string, a []string) probe.CmdResult {
		if strings.Contains(n+" "+strings.Join(a, " "), "df -k") {
			return probe.CmdResult{Stdout: "FS 1024-blocks Used Available Capacity iused ifree %iused Mounted\n/dev/disk3s1s1 1000 400 600 40% 1 1 0% /\n"}
		}
		if strings.Contains(n+" "+strings.Join(a, " "), "launchctl list") {
			return probe.CmdResult{Stdout: "PID\tStatus\tLabel\n-\t2\tso.console.minihost.upkeep\n"}
		}
		return baseCmds(n, a)
	}
	pe2, _, _ := BuildPlan(context.Background(), cfg, Options{Runner: f, RepoRoot: repo, Home: home, Target: "all"})
	if pe1.PlanID != pe2.PlanID {
		t.Fatalf("plan id changed on under-threshold disk use or exit code: %s vs %s", pe1.PlanID, pe2.PlanID)
	}
	// App-starter path, bytes, resolved bundle id, and required team must enter plan id.
	scfg := *cfg
	scfg.App.StarterPath = filepath.Join(t.TempDir(), "starter")
	scfg.App.BundleID = "com.noa.one"
	scfg.RootWall.RequiredTeam = "TEAM1"
	scfg.Jobs = []config.JobSpec{{Label: "com.noa.test.starter", Domain: "gui/501", Packaging: "app-starter", PlistSource: "tools/test/com.noa.test.starter.plist"}}
	sf := convergedFake(t, &scfg, repo, home)
	sf.files[filepath.Join(repo, "tools/test/com.noa.test.starter.plist")] = []byte(`<plist><dict><key>Label</key><string>com.noa.test.starter</string><key>ProgramArguments</key><array><string>/bin/a</string></array></dict></plist>`)
	sf.files[scfg.App.StarterPath] = []byte("starter-v1")
	s1, _, _ := BuildPlan(context.Background(), &scfg, Options{Runner: sf, RepoRoot: repo, Home: home, Target: "jobs"})
	sf.files[scfg.App.StarterPath] = []byte("starter-v2")
	s2, _, _ := BuildPlan(context.Background(), &scfg, Options{Runner: sf, RepoRoot: repo, Home: home, Target: "jobs"})
	scfg.App.StarterPath += "-alt"
	sf.files[scfg.App.StarterPath] = []byte("starter-v2")
	s3, _, _ := BuildPlan(context.Background(), &scfg, Options{Runner: sf, RepoRoot: repo, Home: home, Target: "jobs"})
	scfg.App.BundleID = "com.noa.two"
	s4, _, _ := BuildPlan(context.Background(), &scfg, Options{Runner: sf, RepoRoot: repo, Home: home, Target: "jobs"})
	scfg.RootWall.RequiredTeam = "TEAM2"
	s5, _, _ := BuildPlan(context.Background(), &scfg, Options{Runner: sf, RepoRoot: repo, Home: home, Target: "jobs"})
	ids := map[string]bool{s1.PlanID: true, s2.PlanID: true, s3.PlanID: true, s4.PlanID: true, s5.PlanID: true}
	if len(ids) != 5 {
		t.Fatalf("expected 5 distinct starter plan ids, got %s %s %s %s %s", s1.PlanID, s2.PlanID, s3.PlanID, s4.PlanID, s5.PlanID)
	}
}

const (
	bootNow = "11111111-1111-1111-1111-111111111111"
	bootOld = "22222222-2222-2222-2222-222222222222"
)

func sysctlOf(boot string) string {
	return "kern.boottime: { sec = 1797742800, usec = 0 } Sun\nkern.bootsessionuuid: " + boot + "\n"
}

// writeRuns puts a history with one job into home: runs on the counter now, and 2 five minutes before.
func writeRuns(t *testing.T, home, boot, id string, seen time.Time, runs int) {
	t.Helper()
	p := probe.RunsPath(home)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	store := fmt.Sprintf(`{"schema_version":1,"jobs":{%q:{"seen_at":%q,"boot":%q,"up_ms":600000,"runs":%d,"samples":[{"up_ms":300000,"runs":2}]}}}`, id, seen.Format(time.RFC3339), boot, runs)
	if err := os.WriteFile(p, []byte(store), 0o600); err != nil {
		t.Fatal(err)
	}
}

// restart_job ends a run, so a job that runs now gets it only when it is always on and a fresh counter proves a crash
// loop. A job that does not run gets it for any last exit that is not 0.
func TestBuildPlan_RestartAfterABadExit(t *testing.T) {
	const alwaysOn, timed, onDemand = "<key>KeepAlive</key><true/>", "<key>StartInterval</key><integer>300</integer>", ""
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	type history struct {
		boot    string
		age     time.Duration
		runs    int
		damaged bool
	}
	calm := &history{boot: bootNow, age: time.Minute, runs: 3}
	loop := &history{boot: bootNow, age: time.Minute, runs: 40}
	cases := []struct {
		name, plist string
		running     bool
		exit        int
		file        *history
		restart     bool
		reads       int // of the start of the Mac, so of the history
	}{
		{"always on, runs again", alwaysOn, true, 255, calm, false, 1},
		{"always on, proven crash loop", alwaysOn, true, 255, loop, true, 1},
		{"always on, runs, no history", alwaysOn, true, 255, nil, false, 1},
		{"always on, runs, damaged history", alwaysOn, true, 255, &history{damaged: true}, false, 1},
		{"always on, runs, a loop seen an hour ago", alwaysOn, true, 255, &history{boot: bootNow, age: time.Hour, runs: 40}, false, 1},
		{"always on, runs, a loop before a restart", alwaysOn, true, 255, &history{boot: bootOld, age: time.Minute, runs: 40}, false, 1},
		{"always on, does not run", alwaysOn, false, 255, calm, true, 0},
		{"on a schedule, runs after a failed run", timed, true, 255, nil, false, 0},
		{"on a schedule, many runs are no loop", timed, true, 255, loop, false, 0},
		{"on a schedule, does not run", timed, false, 255, calm, true, 0},
		{"on demand, runs after a failed run", onDemand, true, 255, loop, false, 0},
		{"always on, good exit", alwaysOn, true, 0, loop, false, 0},
	}
	domains := []struct{ label, id, path string }{
		{"com.noa.work.assistant", "root:", "/Library/LaunchDaemons/com.noa.work.assistant.plist"},
		{"com.noa.models", "user:", ""},
	}
	for _, d := range domains {
		for _, c := range cases {
			t.Run(d.id+d.label+"/"+c.name, func(t *testing.T) {
				cfg, repo, home := testCfg(t), "/repo", t.TempDir()
				f := convergedFake(t, cfg, repo, home)
				path := d.path
				if path == "" {
					path = filepath.Join(home, "Library/LaunchAgents", d.label+".plist")
				}
				f.files[path] = []byte("<plist><dict><key>Label</key><string>" + d.label + "</string>" + c.plist + "</dict></plist>")
				base, reads := f.cmds, 0
				f.cmds = func(n string, a []string) probe.CmdResult {
					line := n + " " + strings.Join(a, " ")
					switch {
					case strings.Contains(line, "kern.bootsessionuuid"):
						reads++
						return probe.CmdResult{Stdout: sysctlOf(bootNow)}
					case d.id == "root:" && strings.HasSuffix(line, "status "+d.label):
						state := map[bool]string{true: "running", false: "waiting"}[c.running]
						return probe.CmdResult{Stdout: fmt.Sprintf("label: %s\nstate: %s\nlast exit: %d\n", d.label, state, c.exit)}
					case d.id == "user:" && strings.Contains(line, "launchctl list"):
						pid := map[bool]string{true: "57870", false: "-"}[c.running]
						out := base(n, a).Stdout
						return probe.CmdResult{Stdout: strings.Replace(out, "123\t0\t"+d.label+"\n", fmt.Sprintf("%s\t%d\t%s\n", pid, c.exit, d.label), 1)}
					}
					return base(n, a)
				}
				switch {
				case c.file == nil:
				case c.file.damaged:
					writeRuns(t, home, bootNow, d.id+d.label, now, 3)
					if err := os.WriteFile(probe.RunsPath(home), []byte("{"), 0o600); err != nil {
						t.Fatal(err)
					}
				default:
					writeRuns(t, home, c.file.boot, d.id+d.label, now.Add(-c.file.age), c.file.runs)
				}
				plan, _, err := BuildPlan(context.Background(), cfg, Options{Runner: f, RepoRoot: repo, Home: home, Target: "jobs", Now: now})
				if err != nil {
					t.Fatal(err)
				}
				got := slices.ContainsFunc(plan.Steps, func(s PlanStep) bool { return s.Subject == d.label && s.Action == "restart_job" })
				if got != c.restart || reads != c.reads {
					t.Fatalf("restart=%v reads=%d steps=%+v", got, reads, plan.Steps)
				}
			})
		}
	}
}

// Two running always-on jobs with a bad exit read the history once.
func TestBuildPlan_ReadsTheRunHistoryOnce(t *testing.T) {
	cfg, repo, home := testCfg(t), "/repo", t.TempDir()
	f := convergedFake(t, cfg, repo, home)
	for _, label := range []string{"com.noa.models", "com.noa.photos"} {
		f.files[filepath.Join(home, "Library/LaunchAgents", label+".plist")] = []byte("<plist><dict><key>Label</key><string>" + label + "</string><key>KeepAlive</key><true/></dict></plist>")
	}
	base, reads := f.cmds, 0
	f.cmds = func(n string, a []string) probe.CmdResult {
		if strings.Contains(strings.Join(a, " "), "kern.bootsessionuuid") {
			reads++
		}
		if strings.Contains(n+" "+strings.Join(a, " "), "launchctl list") {
			out := base(n, a).Stdout
			for _, label := range []string{"com.noa.models", "com.noa.photos"} {
				out = strings.Replace(out, "123\t0\t"+label+"\n", "9\t1\t"+label+"\n", 1)
			}
			return probe.CmdResult{Stdout: out}
		}
		return base(n, a)
	}
	plan, _, err := BuildPlan(context.Background(), cfg, Options{Runner: f, RepoRoot: repo, Home: home, Target: "jobs"})
	if err != nil || reads != 1 || len(plan.Steps) != 0 {
		t.Fatalf("err=%v reads=%d steps=%+v", err, reads, plan.Steps)
	}
}
