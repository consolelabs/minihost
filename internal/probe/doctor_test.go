package probe

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/jobnames"
)

type docFakeDir struct {
	name  string
	isDir bool
}

func (e docFakeDir) Name() string { return e.name }
func (e docFakeDir) IsDir() bool  { return e.isDir }
func (e docFakeDir) Type() fs.FileMode {
	if e.isDir {
		return fs.ModeDir
	}
	return 0
}
func (e docFakeDir) Info() (fs.FileInfo, error) { return nil, os.ErrNotExist }

type docFake struct {
	mu      sync.Mutex
	calls   []string
	cmds    func(string, []string) CmdResult
	cmdsCtx func(context.Context, string, []string) CmdResult
	http    map[string]int
	asked   []string
	files   map[string][]byte
	dirs    map[string][]fs.DirEntry
	dirErr  map[string]error
	stats   map[string]PathStat
}

func newDocFake() *docFake {
	return &docFake{http: map[string]int{}, files: map[string][]byte{}, dirs: map[string][]fs.DirEntry{}, dirErr: map[string]error{}, stats: map[string]PathStat{}}
}
func (f *docFake) Run(ctx context.Context, n string, a ...string) CmdResult {
	f.mu.Lock()
	f.calls = append(f.calls, n+" "+strings.Join(a, " "))
	f.mu.Unlock()
	if f.cmdsCtx != nil {
		return f.cmdsCtx(ctx, n, a)
	}
	if f.cmds != nil {
		return f.cmds(n, a)
	}
	return CmdResult{}
}
func (f *docFake) HTTPGetStatus(_ context.Context, u string) (int, error) {
	f.asked = append(f.asked, u)
	if c, ok := f.http[u]; ok {
		return c, nil
	}
	return 200, nil
}
func (f *docFake) ReadFile(p string) ([]byte, error) {
	if b, ok := f.files[p]; ok {
		return b, nil
	}
	return nil, os.ErrNotExist
}
func (f *docFake) ReadDir(p string) ([]fs.DirEntry, error) {
	if err, ok := f.dirErr[p]; ok {
		return nil, err
	}
	if d, ok := f.dirs[p]; ok {
		return d, nil
	}
	return nil, os.ErrNotExist
}
func (f *docFake) Stat(p string) (PathStat, error) {
	if s, ok := f.stats[p]; ok {
		return s, nil
	}
	if _, ok := f.files[p]; ok {
		return PathStat{Exists: true, Mode: 0o644}, nil
	}
	if _, ok := f.dirs[p]; ok {
		return PathStat{Exists: true, IsDir: true, Mode: 0o755}, nil
	}
	return PathStat{}, nil
}
func (f *docFake) calledSudo() bool {
	for _, c := range f.calls {
		if strings.HasPrefix(c, "sudo ") {
			return true
		}
	}
	return false
}
func (f *docFake) checkReadOnly(t *testing.T) {
	t.Helper()
	for _, c := range f.calls {
		if strings.Contains(c, "bootstrap") || strings.Contains(c, "bootout") || strings.Contains(c, "kickstart") || strings.Contains(c, "--speed") || (strings.HasPrefix(c, "sudo ") && !strings.Contains(c, "estate-root verify")) {
			t.Fatalf("read-only invariant I8 violated: %s", c)
		}
	}
}

func TestCollectDoctor_TC_VERB_02(t *testing.T) {
	cfg, repo, home := testCfg(t), "/repo", "/home/user"
	f := newDocFake()
	f.files[filepath.Join(repo, "tools/home/root-helper/payloads.manifest")] = []byte("s sha256:a b\n")
	f.cmds = func(n string, a []string) CmdResult {
		j := n + " " + strings.Join(a, " ")
		switch {
		case strings.Contains(j, "disk-link-check"):
			return CmdResult{ExitCode: 1, Stdout: fix(t, "disk-link-usb.txt")}
		case strings.Contains(j, "duplicate-jobs"):
			return CmdResult{ExitCode: 1, Stdout: fix(t, "duplicate-jobs-dupe.txt")}
		case strings.Contains(j, "mini-tailnet-doctor"):
			return CmdResult{ExitCode: 1, Stdout: fix(t, "tailnet-drift.txt")}
		case strings.Contains(j, "df -k"):
			return CmdResult{Stdout: "FS 1024-blocks Used Available Capacity iused ifree %iused Mounted\n/dev/disk3s1s1 1000 400 400 40% 1 1 0% /\n"}
		}
		return CmdResult{}
	}
	rep, code, err := CollectDoctor(context.Background(), cfg, DoctorOptions{Runner: f, RepoRoot: repo, Home: home, Section: "all", NoSudo: true})
	if err != nil || code != 1 || f.calledSudo() {
		t.Fatalf("TC-VERB-02 code=%d err=%v sudo=%v", code, err, f.calledSudo())
	}
	codes := map[string]bool{}
	for _, fn := range rep.Findings {
		codes[fn.Code] = true
	}
	for _, want := range []string{"disk_usb_fallback", "duplicate_job", "tailnet_down"} {
		if !codes[want] {
			t.Fatalf("missing %q in %+v", want, rep.Findings)
		}
	}
	f.checkReadOnly(t)
}

func TestDoctorMissesOnlyANamedPinsFile(t *testing.T) {
	for want, named := range map[string]bool{"warn": true, "skip": false} {
		cfg := testCfg(t)
		if !named {
			delete(cfg.HostTools.Read, "agent_pins")
		}
		d, _, _ := CollectDoctor(context.Background(), cfg, DoctorOptions{Runner: newDocFake(), RepoRoot: "/repo", Home: "/home/user", Section: "packages"})
		got := ""
		for _, f := range d.Findings {
			if f.Name == cfg.Packages.AgentPinsFile {
				got = f.Status
			}
		}
		if got != want {
			t.Errorf("named %v: got %q, want %q", named, got, want)
		}
	}
}

// Without the whole file doctor names what minihost.toml has and nothing looks at. A Mac that has none of it gets no line.
func TestDoctorNamesWhatALostFileHides(t *testing.T) {
	for want, change := range map[string]func(*config.Config){
		"":                            func(*config.Config) {},
		"agent_pins_file":             func(c *config.Config) { c.HostTools = nil },
		"required_bus of ":            func(c *config.Config) { c.HostTools = nil },
		"nothing named, nothing said": func(c *config.Config) { *c = config.Config{Host: c.Host} },
	} {
		cfg := testCfg(t)
		change(cfg)
		d, _, _ := CollectDoctor(context.Background(), cfg, DoctorOptions{Runner: newDocFake(), RepoRoot: "/repo", Home: "/home/user", Section: "jobs"})
		got := ""
		for _, f := range d.Findings {
			if f.Name == config.HostToolsFile && f.Status == "warn" {
				got += f.Message
			}
		}
		if isSaid := cfg.HostTools == nil && cfg.Packages.AgentPinsFile != ""; (got != "") != isSaid || isSaid && !strings.Contains(got, want) {
			t.Errorf("%q: got %q", want, got)
		}
	}
}

func TestCollectDoctor_TableChecks(t *testing.T) {
	cfg, repo, home := testCfg(t), "/repo", "/home/user"
	cases := []struct {
		name, section, wantCode, wantStat string
		noSudo, wantErr, sudoSeen         bool
		setup                             func(*docFake)
	}{
		{"unknown section", "bogus", "", "", true, true, false, nil},
		{"projects missing", "disks", "disk_missing", "fail", true, false, false, func(f *docFake) {
			f.cmds = func(n string, a []string) CmdResult {
				if strings.Contains(strings.Join(a, " "), "disk-link-check") {
					return CmdResult{ExitCode: 1, Stdout: "FLAG: Projects not found"}
				}
				if strings.Contains(n, "df") {
					return CmdResult{Stdout: fix(t, "df-root.txt")}
				}
				return CmdResult{ExitCode: 1}
			}
		}},
		{"stale plist and allowlist", "jobs", "stale_plist_leftover", "warn", true, false, false, func(f *docFake) {
			f.dirs["/Library/LaunchDaemons"] = []fs.DirEntry{docFakeDir{name: "old.plist.prev"}, docFakeDir{name: "org.nixos.nix-daemon.plist"}, docFakeDir{name: "com.example.unknown.plist"}} // private-data: allow a public label
			f.files[filepath.Join(repo, "tools/watch/systems.json")] = []byte(`{"jobs":{}}`)
			f.cmds = func(_ string, _ []string) CmdResult { return CmdResult{Stdout: fix(t, "duplicate-jobs-ok.txt")} }
		}},
		{"rootwall gap and 0700 skip", "rootwall", "root_wall_gap", "fail", true, false, false, func(f *docFake) {
			f.stats[cfg.RootWall.LibexecDir] = PathStat{Exists: true, IsDir: true, Mode: 0o777}
			f.dirs[cfg.RootWall.LibexecDir] = []fs.DirEntry{docFakeDir{name: "restic-secrets", isDir: true}}
			f.stats[filepath.Join(cfg.RootWall.LibexecDir, "restic-secrets")] = PathStat{Exists: true, IsDir: true, Mode: 0o700}
			f.dirErr[filepath.Join(cfg.RootWall.LibexecDir, "restic-secrets")] = os.ErrPermission
			f.files[filepath.Join(repo, "tools/home/root-helper/payloads.manifest")] = []byte("s sha256:a b\n")
		}},
		{"sudo verify drift", "rootwall", "", "warn", false, false, true, func(f *docFake) {
			f.stats[cfg.RootWall.LibexecDir] = PathStat{Exists: true, IsDir: true, Mode: 0o755}
			f.stats[cfg.RootWall.LogDir] = PathStat{Exists: true, IsDir: true, Mode: 0o750}
			f.stats[cfg.RootWall.EstateRootBin] = PathStat{Exists: true, Mode: 0o755}
			f.cmds = func(n string, _ []string) CmdResult {
				if n == "sudo" {
					return CmdResult{Stdout: fix(t, "estate-root-verify-drift.txt")}
				}
				return CmdResult{}
			}
		}},
		{"sudo denied", "rootwall", "estate_root_denied", "warn", false, false, true, func(f *docFake) {
			f.files[filepath.Join(repo, "tools/home/root-helper/payloads.manifest")] = []byte("s sha256:a b\n")
			f.cmds = func(n string, _ []string) CmdResult {
				if n == "sudo" {
					return CmdResult{ExitCode: 1, Stderr: "password required"}
				}
				return CmdResult{}
			}
		}},
		{"bad codesign", "codesign", "bad_codesign", "fail", true, false, false, func(f *docFake) {
			f.stats["/Applications/Mini Host.app"] = PathStat{Exists: true, IsDir: true}
			f.cmds = func(_ string, a []string) CmdResult {
				if strings.Contains(strings.Join(a, " "), "-dv") {
					return CmdResult{Stderr: "TeamIdentifier=WRONG"}
				}
				return CmdResult{}
			}
		}},
		{"app not installed", "codesign", "not_installed", "fail", true, false, false, func(f *docFake) {
			f.cmds = func(n string, _ []string) CmdResult {
				return CmdResult{ExitCode: 1, Stderr: n + ": No such file or directory"}
			}
		}},
		{"1p connect down", "secrets", "", "fail", true, false, false, func(f *docFake) {
			f.http["http://127.0.0.1:8200/heartbeat"] = 503
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newDocFake()
			if tc.setup != nil {
				tc.setup(f)
			}
			rep, _, err := CollectDoctor(context.Background(), cfg, DoctorOptions{Runner: f, RepoRoot: repo, Home: home, Section: tc.section, NoSudo: tc.noSudo})
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected error")
				}
				return
			}
			if err != nil || f.calledSudo() != tc.sudoSeen {
				t.Fatalf("err=%v sudo=%v want=%v", err, f.calledSudo(), tc.sudoSeen)
			}
			ok := false
			for _, fn := range rep.Findings {
				if (tc.wantCode == "" || fn.Code == tc.wantCode) && fn.Status == tc.wantStat {
					ok = true
				}
			}
			if !ok {
				t.Fatalf("missing (%q,%q) in %+v", tc.wantCode, tc.wantStat, rep.Findings)
			}
		})
	}
}

// doctor asks the two addresses of the settings, and none when they are not set.
func TestDoctorAsksTheConnectOfTheSettings(t *testing.T) {
	cfg, f := testCfg(t), newDocFake()
	connect := &cfg.Secrets.OnePasswordConnect
	f.http[connect.LoopbackURL+"/heartbeat"] = 503
	answers := func() string {
		rep, _, err := CollectDoctor(context.Background(), cfg, DoctorOptions{Runner: f, RepoRoot: "/repo", Home: "/home/user", Section: "secrets", NoSudo: true})
		if err != nil {
			t.Fatal(err)
		}
		out := ""
		for _, fn := range rep.Findings {
			if strings.HasSuffix(fn.Name, "/heartbeat") {
				out += fn.Status + " " + fn.Name + "\n"
			}
		}
		return out
	}
	if got := answers(); got != "fail http://127.0.0.1:8200/heartbeat\npass http://198.51.100.11:8200/heartbeat\n" {
		t.Errorf("got %s", got)
	}
	asked := len(f.asked)
	cfg.HostTools.Never = &config.NeverConnect{Names: []string{"work-gateway"}, Nets: []netip.Prefix{netip.MustParsePrefix("203.0.113.0/24")}}
	connect.LoopbackURL, connect.TailnetURL = "http://203.0.113.7:8200", "http://work-gateway.example:8200"
	if got := answers(); got != "fail http://203.0.113.7:8200/heartbeat\nfail http://work-gateway.example:8200/heartbeat\n" || len(f.asked) != asked {
		t.Errorf("got %s and asked %v", got, f.asked[asked:])
	}
	connect.LoopbackURL, connect.TailnetURL = "", ""
	if got := answers(); got != "" {
		t.Errorf("no address is set, and doctor says %s", got)
	}
}

// A job that has its second name already is still the job of the registry. Another job is not.
func TestCollectDoctor_SecondNameOfAJobIsManaged(t *testing.T) {
	cfg, repo, home := testCfg(t), "/repo", "/home/user"
	cfg.Jobs = nil
	const second = "so.console.minihost.upkeep"
	old := jobnames.Other(second)
	f := newDocFake()
	f.dirs["/Library/LaunchDaemons"] = []fs.DirEntry{docFakeDir{name: second + ".plist"}, docFakeDir{name: second + "2.plist"}}
	// An empty key is the second name of no job.
	f.files[filepath.Join(repo, cfg.Host.SystemsFile)] = []byte(`{"jobs":{"":"net","` + old + `":"upkeep"}}`)
	rep, _, err := CollectDoctor(context.Background(), cfg, DoctorOptions{Runner: f, RepoRoot: repo, Home: home, Section: "jobs", NoSudo: true})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, fn := range rep.Findings {
		if name, ok := strings.CutPrefix(fn.Name, "unmanaged:"); ok {
			got = append(got, name)
		}
	}
	if len(got) != 1 || got[0] != second+"2" {
		t.Fatalf("unmanaged %q, want only %q", got, second+"2")
	}
}

// The host jobs get their new names one by one. Doctor gives the same rows before, during and after, each with the live name.
func TestCollectDoctor_SameRowsUnderEachName(t *testing.T) {
	cfg, home := testCfg(t), "/home/user"
	repo := "/repo"
	var registry struct {
		Jobs map[string]string `json:"jobs"`
	}
	registry.Jobs = map[string]string{}
	for _, j := range cfg.Jobs {
		registry.Jobs[j.Label] = j.SystemID
	}
	systems, err := json.Marshal(registry)
	if err != nil {
		t.Fatal(err)
	}
	// rows runs doctor with the jobs that renamed picks under their new name, and gives each row under the old one.
	rows := func(renamed func(n int) bool, missing string) (out []string) {
		f, live, n := newDocFake(), map[string]string{}, 0
		f.files[filepath.Join(repo, cfg.Host.SystemsFile)] = systems
		for _, j := range cfg.Jobs {
			label := j.Label
			if to := jobnames.Other(label); to != "" {
				if n++; renamed(n) {
					label = to
				}
			}
			live[j.Label] = label
			if j.Label == missing {
				continue
			}
			dir := home + "/Library/LaunchAgents"
			if j.Domain == "system" {
				dir = "/Library/LaunchDaemons"
			}
			f.dirs[dir] = append(f.dirs[dir], docFakeDir{name: label + ".plist"})
			f.files[filepath.Join(dir, label+".plist")] = []byte("<plist><dict><key>AssociatedBundleIdentifiers</key><array><string>so.console.minihost</string></array></dict></plist>")
		}
		if n != 9 {
			t.Fatalf("minihost.toml has %d jobs with two names, want 9", n)
		}
		f.cmds = func(_ string, a []string) CmdResult {
			if len(a) == 3 && a[1] == "status" {
				label := live[a[2]]
				if label == "" { // doctor asks for some jobs under their new name
					label = live[jobnames.Other(a[2])]
				}
				return CmdResult{Stdout: "label:     " + label + "\nstate:     running\nlast exit: 0\n"}
			}
			return CmdResult{}
		}
		rep, _, err := CollectDoctor(context.Background(), cfg, DoctorOptions{Runner: f, RepoRoot: repo, Home: home, NoSudo: true})
		if err != nil {
			t.Fatal(err)
		}
		for _, fn := range rep.Findings {
			name, suffix := fn.Name, ""
			for _, s := range []string{"-bundle-id", "-heartbeat"} {
				if base, ok := strings.CutSuffix(name, s); ok {
					name, suffix = base, s
				}
			}
			if o := jobnames.Other(name); live[o] == name {
				name = o
			} else if to := live[name]; to != "" && to != name {
				t.Errorf("row %q has the old name, live is %q", fn.Name, to)
			}
			out = append(out, fn.Section+" "+name+suffix+" "+fn.Status)
		}
		return out
	}
	old := rows(func(int) bool { return false }, "")
	for state, renamed := range map[string]func(int) bool{"new": func(int) bool { return true }, "mixed": func(n int) bool { return n%2 == 0 }} {
		if got := rows(renamed, ""); !slices.Equal(got, old) {
			lost := slices.DeleteFunc(slices.Clone(old), func(row string) bool { return slices.Contains(got, row) })
			t.Errorf("%s: %d rows, old has %d, lost %q", state, len(got), len(old), lost)
		}
	}
	caddy := jobnames.Other("so.console.minihost.caddy")
	gone := rows(func(int) bool { return false }, caddy)
	if len(gone) != len(old) || !slices.Contains(gone, "codesign "+caddy+"-bundle-id warn") {
		t.Errorf("no plist under either name: %d rows, want %d with a warning for caddy", len(gone), len(old))
	}
}

func TestCollectDoctor_ProbeCrashExits2(t *testing.T) {
	cfg, repo, home := testCfg(t), "/repo", "/home/user"
	cases := []struct {
		name, section, match string
	}{
		{"df crash", "disks", "/bin/df"},
		{"disk-link-check crash", "disks", "disk-link-check"},
		{"diskutil crash", "disks", "/usr/sbin/diskutil"},
		{"tailnet crash", "tailnet", "mini-tailnet-doctor"},
		{"duplicate-jobs crash", "jobs", "duplicate-jobs"},
		{"job-systems crash", "jobs", "job-systems"},
		{"codesign crash", "codesign", "codesign"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newDocFake()
			f.stats["/Applications/Mini Host.app"] = PathStat{Exists: true, IsDir: true}
			f.cmds = func(n string, a []string) CmdResult {
				j := n + " " + strings.Join(a, " ")
				if strings.Contains(j, tc.match) {
					return CmdResult{ExitCode: 2, Err: errors.New("exec timeout")}
				}
				return CmdResult{}
			}
			rep, code, err := CollectDoctor(context.Background(), cfg, DoctorOptions{Runner: f, RepoRoot: repo, Home: home, Section: tc.section, NoSudo: true})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if code != 2 || len(rep.Errors) == 0 {
				t.Fatalf("want exit=2 and errors[], got code=%d errors=%v", code, rep.Errors)
			}
		})
	}
}

func TestCollectDoctor_VMTargetSkipsHardwareNotRealRun(t *testing.T) {
	cfg, repo, home := testCfg(t), "/repo", "/home/user"
	mk := func() *docFake {
		f := newDocFake()
		f.cmds = func(n string, a []string) CmdResult {
			j := n + " " + strings.Join(a, " ")
			if strings.Contains(j, "df -k") {
				return CmdResult{Stdout: "FS 1024-blocks Used Available Capacity iused ifree %iused Mounted\n/dev/disk3s1s1 1000 400 400 40% 1 1 0% /\n"}
			}
			if strings.Contains(j, "disk-link-check") {
				return CmdResult{ExitCode: 1, Stdout: "FLAG: Projects not found"}
			}
			if strings.Contains(j, "diskutil") {
				return CmdResult{ExitCode: 1}
			}
			return CmdResult{}
		}
		return f
	}
	fvm := mk()
	rep, _, err := CollectDoctor(context.Background(), cfg, DoctorOptions{Runner: fvm, RepoRoot: repo, Home: home, VMTarget: "mh-restore-rehearsal", NoSudo: true})
	if err != nil {
		t.Fatal(err)
	}
	wantSkip := map[string]bool{"projects-link": true, "projects-mount": true, "timemachine-mount": true, "backup-mount": true, "archive-mount": true, "restic-repo": true}
	for _, fn := range rep.Findings {
		if wantSkip[fn.Name] {
			if fn.Status != "vm-skipped" {
				t.Errorf("%s status=%s, want vm-skipped", fn.Name, fn.Status)
			}
			delete(wantSkip, fn.Name)
		}
	}
	if len(wantSkip) != 0 || rep.Summary.VMSkipped != 6 || rep.VMTarget != "mh-restore-rehearsal" {
		t.Fatalf("vm skip mismatch: missing=%v summary=%+v vm=%q", wantSkip, rep.Summary, rep.VMTarget)
	}
	for _, c := range fvm.calls {
		if strings.Contains(c, "disk-link-check") || strings.Contains(c, "diskutil") {
			t.Fatalf("vm-target called hardware probe: %s", c)
		}
	}
	freal := mk()
	rrep, _, err := CollectDoctor(context.Background(), cfg, DoctorOptions{Runner: freal, RepoRoot: repo, Home: home, Section: "disks", NoSudo: true})
	if err != nil || rrep.Summary.VMSkipped != 0 || rrep.Summary.Fail < 5 {
		t.Fatalf("real run must stay strict: err=%v summary=%+v", err, rrep.Summary)
	}
}

func TestCollectDoctor_SlowTailnetDoesNotStarveDuplicateJobs(t *testing.T) {
	cfg, repo, home := testCfg(t), "/repo", "/home/user"
	f := newDocFake()
	f.cmdsCtx = func(ctx context.Context, n string, a []string) CmdResult {
		j := n + " " + strings.Join(a, " ")
		if strings.Contains(j, "mini-tailnet-doctor") {
			<-ctx.Done()
			return CmdResult{ExitCode: 2, Err: ctx.Err()}
		}
		if strings.Contains(j, "duplicate-jobs") {
			return CmdResult{Stdout: fix(t, "duplicate-jobs-ok.txt")}
		}
		return CmdResult{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	rep, code, err := CollectDoctor(ctx, cfg, DoctorOptions{Runner: f, RepoRoot: repo, Home: home, ProbeTimeout: 40 * time.Millisecond, NoSudo: true})
	if err != nil || code != 2 {
		t.Fatalf("got code=%d err=%v", code, err)
	}
	if !strings.Contains(strings.Join(rep.Errors, "\n"), "mini-tailnet-doctor probe failed") {
		t.Fatalf("missing tailnet timeout error in %v", rep.Errors)
	}
	dup := ""
	for _, fn := range rep.Findings {
		if fn.Name == "duplicate-jobs" {
			dup = fn.Status
		}
	}
	if dup != "pass" {
		t.Fatalf("duplicate-jobs status=%q, want pass", dup)
	}
}

// Without a job for 1Password Connect the addresses and the heartbeat files of the jobs still count.
func TestDoctorLooksAtHeartbeatsWithoutAConnectJob(t *testing.T) {
	cfg, f := testCfg(t), newDocFake()
	cfg.Secrets.OnePasswordConnect.DaemonJob = ""
	f.http[cfg.Secrets.OnePasswordConnect.LoopbackURL+"/heartbeat"] = 503
	cfg.Jobs = []config.JobSpec{{Label: "com.noa.sync", HeartbeatFile: "/nowhere/beat"}}
	rep, _, err := CollectDoctor(context.Background(), cfg, DoctorOptions{Runner: f, RepoRoot: "/repo", Home: "/home/user", Section: "secrets", NoSudo: true})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, fn := range rep.Findings {
		got[fn.Name] = fn.Status
	}
	if got["1password-connect"] != "skip" || got["com.noa.sync-heartbeat"] != "warn" || got[cfg.Secrets.OnePasswordConnect.LoopbackURL+"/heartbeat"] != "fail" {
		t.Error(got)
	}
}

// Only the whole name of the team counts, and without a team in the settings nobody can say who may sign.
func TestDoctorComparesTheWholeTeam(t *testing.T) {
	for _, tc := range []struct {
		team, says string
		code       int
		want       string
	}{
		{"NOATEAM123", "TeamIdentifier=NOATEAM123\n", 0, "pass"}, {"", "TeamIdentifier=not set\n", 0, "fail"}, {"", "TeamIdentifier=\n", 0, "fail"}, {"", "TeamIdentifier=OTHER12345\n", 0, "fail"},
		{"NOA", "TeamIdentifier=NOATEAM123\n", 0, "fail"}, {"NOATEAM123", "OldTeamIdentifier=NOATEAM123\n", 0, "fail"}, {"NOATEAM123", "TeamIdentifier=NOATEAM123\n", 1, "fail"},
	} {
		cfg, f := testCfg(t), newDocFake()
		cfg.Jobs, cfg.Checks = nil, cfg.Checks[:1]
		cfg.Checks[0].Kind, cfg.Checks[0].Path, cfg.Checks[0].TeamID = "codesign", "/Applications/X.app", tc.team
		f.stats["/Applications/X.app"] = PathStat{Exists: true, IsDir: true}
		f.cmds = func(_ string, a []string) CmdResult {
			if a[0] == "-dv" {
				return CmdResult{Stderr: "Identifier=x\n" + tc.says, ExitCode: tc.code}
			}
			return CmdResult{}
		}
		rep, _, err := CollectDoctor(context.Background(), cfg, DoctorOptions{Runner: f, RepoRoot: "/repo", Home: "/home/user", Section: "codesign", NoSudo: true})
		if err != nil || len(rep.Findings) != 1 || rep.Findings[0].Status != tc.want {
			t.Errorf("%+v: %v %+v", tc, err, rep.Findings)
		}
	}
}
