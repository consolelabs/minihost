package fleet

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/noa"
	"github.com/consolelabs/minihost/internal/probe"
)

var (
	now      = time.Date(2026, 12, 22, 7, 2, 0, 0, time.UTC)
	earlier  = stamp(now.Add(-42 * time.Minute))
	allState = []State{Unread, Up, Away, Old, Refused}
)

// fakeMac answers the commands of this Mac. A command it does not know gives an empty answer.
type fakeMac struct {
	home     string
	brew     string // what the brew client of Tailscale answers, and the exit code of it
	brewExit int
	app      string // what the app answers, and its exit code
	appExit  int
	sshHost  string // where every ssh_alias leads, or "" for host-of-<alias>
	silent   bool   // the job list cannot be read
	jobExit  string
	mu       sync.Mutex
	calls    []string
	timeLeft time.Duration
}

func newMac(t *testing.T) *fakeMac {
	t.Helper()
	m := &fakeMac{home: t.TempDir(), brew: tailscale("Running", "example-mini.example.ts.net."), app: tailscale("Running", "example-mini-app.example.ts.net."), jobExit: "0"}
	agents := filepath.Join(m.home, "Library", "LaunchAgents")
	must(t, os.MkdirAll(agents, 0o700))
	must(t, os.WriteFile(filepath.Join(agents, "com.noa.example.sync.plist"), []byte(`<plist><dict><key>Label</key><string>com.noa.example.sync</string><key>StandardErrorPath</key><string>/Users/noa/logs/sync.log</string></dict></plist>`), 0o600))
	return m
}

// tailscale is an answer of `tailscale status --json`. The host name is always the right one, and proves nothing.
func tailscale(state, dnsName string) string {
	return `{"BackendState":"` + state + `","Self":{"HostName":"example-mini","DNSName":"` + dnsName + `"},"Peer":{}}`
}

func (m *fakeMac) Run(ctx context.Context, name string, args ...string) probe.CmdResult {
	line := name + " " + strings.Join(args, " ")
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = append(m.calls, line)
	switch {
	case strings.Contains(line, "tailscaled.socket"):
		return probe.CmdResult{Stdout: m.brew, ExitCode: m.brewExit}
	case strings.HasSuffix(line, "/Tailscale status --json"):
		return probe.CmdResult{Stdout: m.app, ExitCode: m.appExit}
	case strings.HasPrefix(line, "/usr/bin/ssh -G "):
		host := m.sshHost
		if host == "" {
			host = "host-of-" + args[len(args)-1]
		}
		return probe.CmdResult{Stdout: "user x\nhostname " + host + "\nport 22\nidentityfile ~/.ssh/secret_key\n"}
	case strings.Contains(line, "vm.loadavg"):
		return probe.CmdResult{Stdout: "vm.loadavg: { 6.10 5.00 4.00 }\n"}
	case strings.Contains(line, "/bin/df"):
		return probe.CmdResult{Stdout: "FS blocks Used Available Capacity\n/dev/disk3 100 61 39 61% /\n"}
	case strings.Contains(line, "job-systems list"):
		if at, ok := ctx.Deadline(); ok {
			m.timeLeft = time.Until(at)
		}
		if m.silent {
			return probe.CmdResult{ExitCode: 1}
		}
		return probe.CmdResult{Stdout: "Kit and workspace upkeep\n  job    com.noa.example.sync  owner: example\n"}
	case strings.HasPrefix(line, "/bin/launchctl list"):
		return probe.CmdResult{Stdout: "PID\tStatus\tLabel\n-\t" + m.jobExit + "\tcom.noa.example.sync\n"}
	case strings.Contains(line, "mini-jobs --json"):
		return probe.CmdResult{Stdout: "[]"}
	}
	return probe.CmdResult{}
}

func (m *fakeMac) HTTPGetStatus(context.Context, string) (int, error) { return 200, nil }
func (m *fakeMac) Stat(string) (probe.PathStat, error)                { return probe.PathStat{}, nil }
func (m *fakeMac) ReadFile(p string) ([]byte, error) {
	if !strings.HasPrefix(p, m.home) {
		return nil, fs.ErrNotExist
	}
	return os.ReadFile(p)
}
func (m *fakeMac) ReadDir(p string) ([]fs.DirEntry, error) {
	if !strings.HasPrefix(p, m.home) {
		return nil, fs.ErrNotExist
	}
	return os.ReadDir(p)
}

func (m *fakeMac) reads() int {
	return len(slices.DeleteFunc(slices.Clone(m.calls), func(c string) bool { return !strings.Contains(c, "job-systems list") }))
}

func (m *fakeMac) store() store { return store{filepath.Join(m.home, ".local/state/minihost/fleet")} }

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func loadConfig(t *testing.T) *config.Config {
	t.Helper()
	c, err := config.Load("testdata/access-ok.toml")
	must(t, err)
	c.HostTools, err = config.ReadHostTools(noa.Dir(t))
	must(t, err)
	c.HostTools.Gone = nil
	return c
}

// miniOnlyConfig matches live minihost.toml before build-mini and air enable fleet_access.
func miniOnlyConfig(t *testing.T) *config.Config {
	t.Helper()
	c := loadConfig(t)
	for i := range c.Devices {
		if c.Devices[i].ID == "build-mini" || c.Devices[i].ID == "air" {
			c.Devices[i].FleetAccess = ""
		}
	}
	return c
}

func fleetRun(t *testing.T, m *fakeMac, cfg *config.Config, change func(*Options)) (*Report, int) {
	t.Helper()
	opts := Options{Runner: m, ConfigPath: filepath.Join(m.home, "minihost.toml"), Home: m.home, Version: "v-test", Now: now}
	if change != nil {
		change(&opts)
	}
	rep, code, err := Status(context.Background(), cfg, opts)
	must(t, err)
	return rep, code
}

func node(t *testing.T, rep *Report, id string) NodeView {
	t.Helper()
	i := slices.IndexFunc(rep.Nodes, func(n NodeView) bool { return n.ID == id })
	if i < 0 {
		t.Fatalf("no node %s in %+v", id, rep.Nodes)
	}
	return rep.Nodes[i]
}

func keys(rep *Report) []string {
	out := []string{}
	for _, g := range rep.Groups {
		for _, r := range g.Rows {
			out = append(out, r.Key)
		}
	}
	return out
}

func text(s *string) string {
	if s == nil {
		return "null"
	}
	return *s
}

func oldRows(state string) *Answer {
	code := 0
	if state == "failed" {
		code = 1
	}
	return &Answer{CLIVersion: "v-old", Groups: []probe.SystemGroup{{ID: "kit-and-workspace-upkeep", Title: "Kit and workspace upkeep", Rows: []probe.JobRow{
		{ID: "user:com.noa.example.old", Name: "com.noa.example.old", State: state, LastExitCode: &code},
	}}}}
}

// seed saves the file that an earlier run would have left.
func seed(t *testing.T, m *fakeMac, id string, s State, a *Answer) {
	t.Helper()
	if s == Unread {
		return
	}
	f := nodeFile{ID: id, State: s, ReadAt: earlier, AsOf: earlier, Answer: a}
	if s == Refused {
		f.Reason = "key_refused"
	}
	must(t, m.store().save(f))
}

// The Mini is read in a new run after every state the last run can have saved, and answers.
// covers: N2a N2b N2c N2d N3 N4 N8 N9 N13 N14 N18 N19 N23 N24
func TestMiniAnswersAfterEveryState(t *testing.T) {
	for _, before := range allState {
		t.Run(string(before), func(t *testing.T) {
			m, cfg := newMac(t), miniOnlyConfig(t)
			seed(t, m, "mini", before, oldRows("ok"))
			last, _ := fleetRun(t, m, cfg, func(o *Options) { o.Last = true })
			if got := node(t, last, "mini"); got.State != before || m.reads() != 0 {
				t.Fatalf("resumed %s with %d reads, want %s and none", got.State, m.reads(), before)
			}
			if has := slices.Contains(keys(last), "mini/user:com.noa.example.old"); has != (before != Unread) {
				t.Fatalf("rows after resume: %v", keys(last))
			}
			rep, code := fleetRun(t, m, cfg, nil)
			got := node(t, rep, "mini")
			if got.State != Up || code != 0 || got.Reason != nil || text(got.AsOf) != stamp(now) || text(got.ReadAt) != stamp(now) || text(got.Source) != "local" || got.CLIVersion != "v-test" {
				t.Fatalf("code=%d node=%+v", code, got)
			}
			if k := keys(rep); !slices.Equal(k, []string{"mini/user:com.noa.example.sync"}) {
				t.Fatalf("rows %v", k)
			}
			if got.Load == nil || *got.Load != (Load{6.1, got.Load.Cores}) || !slices.Equal(got.Disks, []Disk{{"/", 61}}) {
				t.Fatalf("load %+v disks %+v", got.Load, got.Disks)
			}
			if m.reads() != 1 || m.timeLeft <= 0 || m.timeLeft > miniLimit {
				t.Fatalf("reads=%d, time left %s", m.reads(), m.timeLeft)
			}
			if f := m.store().load(Node{ID: "mini", Access: AccessFull}); f.State != Up || f.AsOf != stamp(now) || f.Reason != "" {
				t.Fatalf("saved %+v", f)
			}
		})
	}
}

// The Mini is read in a new run after every state, and its job list cannot be read.
// covers: N5c N10c N15c N20c N25
func TestMiniDoesNotAnswerAfterEveryState(t *testing.T) {
	for _, before := range allState {
		t.Run(string(before), func(t *testing.T) {
			m, cfg := newMac(t), miniOnlyConfig(t)
			m.silent = true
			seed(t, m, "mini", before, oldRows("ok"))
			want, reason, asOf, rows := Old, reasonNoAnswer, earlier, []string{"mini/user:com.noa.example.old"}
			switch before {
			case Refused:
				want, reason = Refused, "key_refused"
			case Unread:
				asOf, rows = "null", []string{}
			}
			for run := range 2 { // the second run starts from what the first one saved
				rep, code := fleetRun(t, m, cfg, nil)
				got := node(t, rep, "mini")
				if got.State != want || code != 1 || text(got.Reason) != reason || text(got.AsOf) != asOf || text(got.ReadAt) != stamp(now) || !slices.Equal(keys(rep), rows) {
					t.Fatalf("run %d: code=%d rows=%v node=%+v reason=%s as_of=%s", run, code, keys(rep), got, text(got.Reason), text(got.AsOf))
				}
			}
		})
	}
}

// covers: N2e
func TestUnusableNodeFileIsUnread(t *testing.T) {
	good := `{"schema_version":1,"id":"mini","state":"up","read_at":"2026-12-22T06:20:00Z","as_of":"2026-12-22T06:20:00Z","reason":"no_answer","answer":{"groups":[{"id":"g","rows":[{"id":"r"}]}]}}`
	for name, body := range map[string]string{
		"good": good, "reason": strings.Replace(good, "no_answer", "dial tcp: timeout", 1), "read_at": strings.Replace(good, `"read_at":"2026-12-22T06:20:00Z"`, `"read_at":"today"`, 1), "as_of": strings.Replace(good, `"as_of":"2026-12-22T06:20:00Z"`, `"as_of":"06:20"`, 1),
		"missing": "", "cut": good[:60], "schema": strings.Replace(good, `:1,`, `:2,`, 1), "other node": strings.Replace(good, `"mini"`, `"air"`, 1),
		"unknown state": strings.Replace(good, `"up"`, `"fine"`, 1), "isolated before": strings.Replace(good, `"up"`, `"isolated"`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			m := newMac(t)
			must(t, os.MkdirAll(m.store().dir, 0o700))
			if body != "" {
				must(t, os.WriteFile(filepath.Join(m.store().dir, "mini.json"), []byte(body), 0o600))
			}
			rep, _ := fleetRun(t, m, miniOnlyConfig(t), func(o *Options) { o.Last = true })
			got := node(t, rep, "mini")
			if name == "good" { // else the other cases prove nothing
				if got.State != Up || len(keys(rep)) != 1 {
					t.Fatalf("node=%+v rows=%v", got, keys(rep))
				}
				return
			}
			if got.State != Unread || got.AsOf != nil || len(keys(rep)) != 0 {
				t.Fatalf("node=%+v rows=%v", got, keys(rep))
			}
		})
	}
}

// A new run keeps what is known of a node that has no reader yet, says so, and writes nothing.
func TestNodesWithoutAReader(t *testing.T) {
	for _, before := range allState {
		m, cfg := newMac(t), miniOnlyConfig(t)
		seed(t, m, "lab", before, oldRows("failed"))
		files := m.store()
		f := nodeFile{ID: "lab", State: before, ReadAt: earlier, AsOf: earlier, Answer: oldRows("failed")}
		got, probs := read(context.Background(), cfg, Options{Runner: m, Home: m.home, Now: now}, files, Node{ID: "lab", Access: "future"}, f)
		if got.State != before || !strings.Contains(strings.Join(probs, "\n"), `not read, this version has no reader for access "future"`) {
			t.Errorf("%s: node=%+v probs=%v", before, got, probs)
		}
		rep, code := fleetRun(t, m, cfg, nil)
		for _, id := range []string{"air", "build-mini", "lab"} {
			if n := node(t, rep, id); n.State != Unread {
				t.Errorf("%s is %s", id, n.State)
			}
		}
		if code != 0 {
			t.Errorf("%s: exit %d, want 0", before, code)
		}
	}
}

// The rule wins even over primary_host, which the config check would refuse long before.
// covers: N1 N28a
func TestIsolatedNodeIsNeverRead(t *testing.T) {
	m, cfg := newMac(t), miniOnlyConfig(t)
	cfg.DeviceIsolation = append(cfg.DeviceIsolation, config.IsolationSpec{To: "mini"}, config.IsolationSpec{To: "mini"})
	seed(t, m, "mini", Up, oldRows("failed"))
	before, err := os.ReadFile(filepath.Join(m.store().dir, "mini.json"))
	must(t, err)
	// CheckMachine would stop here too, so the rule is tested behind it.
	files := m.store()
	rep := &Report{}
	for _, n := range Nodes(cfg) {
		f, _ := read(context.Background(), cfg, Options{Runner: m, Home: m.home, Now: now}, files, n, files.load(n))
		rep.add(n, f)
	}
	if got := node(t, rep, "mini"); got.State != Isolated || got.Access != AccessLiveness || got.AsOf != nil || got.Alive != nil {
		t.Errorf("node %+v", got)
	}
	if m.reads() != 0 || len(keys(rep)) != 0 || len(rep.Nodes) != 5 {
		t.Errorf("reads=%d rows=%v nodes=%d", m.reads(), keys(rep), len(rep.Nodes))
	}
	if after, _ := os.ReadFile(filepath.Join(m.store().dir, "mini.json")); string(after) != string(before) {
		t.Error("the file of an isolated node was written")
	}
}

func TestIsolatedNodeKeepsItsLastWord(t *testing.T) {
	for _, alive := range []bool{true, false} {
		m := newMac(t)
		must(t, m.store().save(nodeFile{ID: "work-gateway", State: Isolated, ReadAt: earlier, AsOf: earlier, Alive: &alive, Answer: oldRows("ok")}))
		rep, code := fleetRun(t, m, miniOnlyConfig(t), nil)
		got := node(t, rep, "work-gateway")
		if got.Name != "Gateway" || got.State != Isolated || got.Alive == nil || *got.Alive != alive || text(got.AsOf) != earlier || len(keys(rep)) != 1 || (code == 0) != alive {
			t.Errorf("alive=%v code=%d rows=%v node=%+v", alive, code, keys(rep), got)
		}
	}
}

// A refused Watchkeeper key is for the owner to fix, so the next run still knows it.
func TestIsolatedNodeKeepsItsReason(t *testing.T) {
	m, alive := newMac(t), true
	must(t, m.store().save(nodeFile{ID: "work-gateway", State: Isolated, Reason: "watch_key_refused", ReadAt: earlier, AsOf: earlier, Alive: &alive}))
	rep, code := fleetRun(t, m, miniOnlyConfig(t), nil)
	if got := node(t, rep, "work-gateway"); text(got.Reason) != "watch_key_refused" || code != 1 {
		t.Fatalf("code=%d node=%+v reason=%s", code, got, text(got.Reason))
	}
}

func TestRightsTable(t *testing.T) {
	b, err := os.ReadFile("testdata/rights.json")
	must(t, err)
	var table map[Access]map[Action]bool
	must(t, json.Unmarshal(b, &table))
	accesses := []Access{AccessNone, AccessFull, AccessJobs, AccessRunnerpool, AccessLiveness}
	actions := []Action{SeeJobs, SeeRunner, SeeAlive, ReadLog, RunJob, ChangeHost, ChangeCINode, HandToAgent, OpenSSH, CopyCLI, SeeUse}
	if len(table) != len(accesses) {
		t.Fatalf("the file has %d kinds of access", len(table))
	}
	for _, access := range accesses {
		if len(table[access]) != len(actions) {
			t.Errorf("%s: the file has %d actions", access, len(table[access]))
		}
		for _, action := range actions {
			want, ok := table[access][action]
			if got := Allow(access, action); !ok || got != want {
				t.Errorf("Allow(%s, %s) = %v, the file says %v (listed: %v)", access, action, got, want, ok)
			}
		}
		if Allow(access, "format_disk") {
			t.Errorf("%s allows an unknown action", access)
		}
	}
	if Allow("root", SeeJobs) || Allow("", SeeJobs) {
		t.Error("an unknown access may see jobs")
	}
}

// Rows in the file of a node that may not show jobs stay in the file.
func TestRowsNeedTheRight(t *testing.T) {
	m := newMac(t)
	for _, id := range []string{"build-mini", "lab"} {
		seed(t, m, id, Up, oldRows("ok"))
	}
	cfg := loadConfig(t)
	for i := range cfg.Devices {
		if cfg.Devices[i].ID == "air" {
			cfg.Devices[i].FleetAccess = ""
		}
	}
	if rep, _ := fleetRun(t, m, cfg, nil); !slices.Equal(keys(rep), []string{"mini/user:com.noa.example.sync"}) {
		t.Fatalf("rows %v", keys(rep))
	}
}

func TestSameLabelOnTwoNodes(t *testing.T) {
	m := newMac(t)
	a := oldRows("ok")
	a.Groups[0].Rows[0].ID, a.Groups[0].Rows[0].Name = "user:com.noa.example.sync", "com.noa.example.sync"
	seed(t, m, "mini", Up, a)
	seed(t, m, "air", Away, a)
	rep, code := fleetRun(t, m, loadConfig(t), func(o *Options) { o.Last = true })
	if len(rep.Groups) != 1 || code != 0 || !slices.Equal(keys(rep), []string{"mini/user:com.noa.example.sync", "air/user:com.noa.example.sync"}) {
		t.Fatalf("code=%d groups=%d rows=%v", code, len(rep.Groups), keys(rep))
	}
	if r := rep.Groups[0].Rows; r[0].Node != "mini" || r[1].Node != "air" || r[0].Job.ID != r[1].Job.ID {
		t.Fatalf("rows %+v", r)
	}
}

func TestLogPathStaysOnTheMini(t *testing.T) {
	m := newMac(t)
	rep, _ := fleetRun(t, m, miniOnlyConfig(t), nil)
	if rep.Groups[0].Rows[0].Job.LogPath == "" {
		t.Error("the Mini's own fresh row lost its log path")
	}
	path := filepath.Join(m.store().dir, "mini.json")
	b, err := os.ReadFile(path)
	must(t, err)
	if strings.Contains(string(b), "log") {
		t.Errorf("the node file names a log: %s", b)
	}
	st, err := os.Stat(path)
	must(t, err)
	if st.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", st.Mode())
	}
	r := &Report{}
	a := oldRows("ok")
	a.Groups[0].Rows[0].LogPath = "/Users/noa/x.log"
	r.add(Node{ID: "air", Access: AccessJobs}, nodeFile{State: Up, Answer: a})
	if r.Groups[0].Rows[0].Job.LogPath != "" {
		t.Error("a log path of the Air came out")
	}
}

func TestCrashBetweenWriteAndRename(t *testing.T) {
	m := newMac(t)
	seed(t, m, "mini", Refused, oldRows("ok"))
	mini := Node{ID: "mini", Access: AccessFull}
	tmp, err := m.store().writeTemp("mini", []byte(`{"schema_version":1,"id":"mini","state":"up"}`))
	must(t, err) // and here the process dies
	if f := m.store().load(mini); f.State != Refused || f.Answer == nil {
		t.Fatalf("the old file is gone: %+v", f)
	}
	if st, err := os.Stat(tmp); err != nil || st.Mode().Perm() != 0o600 || filepath.Dir(tmp) != m.store().dir {
		t.Fatalf("temp file %s: %v %v", tmp, st, err)
	}
	if rep, _ := fleetRun(t, m, miniOnlyConfig(t), nil); node(t, rep, "mini").State != Up || m.store().load(mini).State != Up {
		t.Fatal("the next run did not go on")
	}
	// A rename that fails leaves no temp file and says so.
	must(t, os.MkdirAll(filepath.Join(m.store().dir, "air.json", "x"), 0o700))
	if m.store().save(nodeFile{ID: "air", State: Up}) == nil {
		t.Fatal("no error")
	}
	if left, _ := filepath.Glob(filepath.Join(m.store().dir, ".air.tmp-*")); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
}

func TestTwoRunsAtTheSameTime(t *testing.T) {
	m, cfg := newMac(t), miniOnlyConfig(t)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, _, err := Status(context.Background(), cfg, Options{Runner: m, Home: m.home, Now: now}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if f := m.store().load(Node{ID: "mini", Access: AccessFull}); f.State != Up || f.Answer == nil {
		t.Fatalf("file %+v", f)
	}
	if left, _ := filepath.Glob(filepath.Join(m.store().dir, ".*")); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
}

func TestNodeFileNames(t *testing.T) {
	m := newMac(t)
	for _, id := range []string{"../air", "a/b", "Air", "air.json", "", ".."} {
		if m.store().save(nodeFile{ID: id, State: Up}) == nil {
			t.Errorf("saved a file for %q", id)
		}
	}
	if files, _ := filepath.Glob(filepath.Join(m.home, ".local/state/minihost/*")); len(files) != 0 {
		t.Errorf("wrote %v", files)
	}
}

func TestFileGoesWithTheNode(t *testing.T) {
	m := newMac(t)
	seed(t, m, "gone", Up, nil)
	seed(t, m, "air", Up, nil)
	other := filepath.Join(m.store().dir, "Notes.json")
	must(t, os.WriteFile(other, nil, 0o600))
	fleetRun(t, m, miniOnlyConfig(t), func(o *Options) { o.Last = true })
	if _, err := os.Stat(filepath.Join(m.store().dir, "gone.json")); err != nil {
		t.Fatal("--last removed a file")
	}
	fleetRun(t, m, miniOnlyConfig(t), func(o *Options) { o.NodeID = "mini" })
	if _, err := os.Stat(filepath.Join(m.store().dir, "gone.json")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("the file of a node that left is still there")
	}
	for _, keep := range []string{other, filepath.Join(m.store().dir, "air.json")} {
		if _, err := os.Stat(keep); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLastWritesNothing(t *testing.T) {
	m := newMac(t)
	fleetRun(t, m, miniOnlyConfig(t), func(o *Options) { o.Last = true })
	if _, err := os.Stat(m.store().dir); !errors.Is(err, fs.ErrNotExist) || m.reads() != 0 {
		t.Fatalf("reads=%d err=%v", m.reads(), err)
	}
}

func TestMiniStatusOnStandardInput(t *testing.T) {
	at := now.Add(-30 * time.Second)
	given := func(change func(*probe.HostStatus)) string {
		s := probe.HostStatus{SchemaVersion: 1, CheckedAt: stamp(at), Host: "example-mini", CoreCount: 14, Metrics: probe.SystemMetrics{Load1: 2},
			Groups: []probe.SystemGroup{{ID: "ci", Title: "CI runners", Rows: []probe.JobRow{{ID: "user:com.noa.example.given", State: "ok"}}}}}
		if change != nil {
			change(&s)
		}
		b, _ := json.Marshal(s)
		return string(b)
	}
	age := func(d time.Duration) string {
		return given(func(s *probe.HostStatus) { s.CheckedAt = stamp(now.Add(-d)) })
	}
	for name, tc := range map[string]struct {
		in   string
		used bool
	}{
		"fresh": {given(nil), true},
		"kept steps": {given(func(s *probe.HostStatus) {
			s.ReadAt = map[string]string{"steps": stamp(at.Add(-9 * time.Minute)), "job_systems": "soon"}
		}), true},
		"almost too old":    {age(4*time.Minute + 59*time.Second), true},
		"too old":           {age(5 * time.Minute), false},
		"from the future":   {age(-time.Second), false},
		"no time":           {given(func(s *probe.HostStatus) { s.CheckedAt = "" }), false},
		"another host":      {given(func(s *probe.HostStatus) { s.Host = "example-air" }), false},
		"another schema":    {given(func(s *probe.HostStatus) { s.SchemaVersion = 2 }), false},
		"no job list":       {given(func(s *probe.HostStatus) { s.Groups = nil }), false},
		"cut in the middle": {given(nil)[:80], false},
		"empty":             {"", false},
		"too large":         {given(nil) + strings.Repeat(" ", miniStatusMax), false},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMac(t)
			rep, _ := fleetRun(t, m, miniOnlyConfig(t), func(o *Options) { o.MiniStatus = strings.NewReader(tc.in) })
			row, reads, asOf := "mini/user:com.noa.example.sync", 1, stamp(now)
			if tc.used {
				row, reads, asOf = "mini/user:com.noa.example.given", 0, checkedAt(tc.in)
			}
			if name == "kept steps" {
				asOf = stamp(at.Add(-9 * time.Minute))
			}
			if got := node(t, rep, "mini"); m.reads() != reads || !slices.Equal(keys(rep), []string{row}) || got.State != Up || text(got.AsOf) != asOf {
				t.Fatalf("reads=%d rows=%v node=%+v", m.reads(), keys(rep), got)
			}
		})
	}
}

func TestStandardInputThatNeverEnds(t *testing.T) {
	m := newMac(t)
	r, w := io.Pipe()
	defer w.Close()
	if rep, _ := fleetRun(t, m, miniOnlyConfig(t), func(o *Options) { o.MiniStatus = r }); m.reads() != 1 || node(t, rep, "mini").State != Up {
		t.Fatalf("reads=%d", m.reads())
	}
}

func checkedAt(status string) string {
	var s probe.HostStatus
	_ = json.Unmarshal([]byte(status), &s)
	return s.CheckedAt
}

func TestFailedJobGivesExitOne(t *testing.T) {
	m := newMac(t)
	m.jobExit = "3"
	if _, code := fleetRun(t, m, miniOnlyConfig(t), nil); code != 1 {
		t.Fatalf("exit %d", code)
	}
}

func TestOneNode(t *testing.T) {
	m := newMac(t)
	if rep, _ := fleetRun(t, m, miniOnlyConfig(t), func(o *Options) { o.NodeID = "air" }); len(rep.Nodes) != 1 || m.reads() != 0 {
		t.Fatalf("nodes=%+v reads=%d", rep.Nodes, m.reads())
	}
	seed(t, m, "gone", Up, nil)
	if _, code, err := Status(context.Background(), miniOnlyConfig(t), Options{Runner: m, Home: m.home, NodeID: "ghost"}); err == nil || code != 2 {
		t.Fatalf("code=%d err=%v", code, err)
	}
	if _, err := os.Stat(filepath.Join(m.store().dir, "gone.json")); err != nil {
		t.Fatal("a run for an unknown node removed a file")
	}
}

// A Mac that is not the primary host of the file, or cannot prove it, reads and writes nothing, and says why.
func TestOnlyThePrimaryHostRuns(t *testing.T) {
	right := tailscale("Running", "example-mini.example.ts.net.")
	for name, tc := range map[string]struct {
		brew string
		exit int
		want string
	}{
		"another Mac":           {tailscale("Running", "example-air.example.ts.net."), 0, "example-air"},
		"signed out":            {tailscale("NeedsLogin", ""), 0, "NeedsLogin"},
		"signed out, old name":  {tailscale("NeedsLogin", "example-mini.example.ts.net."), 0, "NeedsLogin"},
		"stopped":               {tailscale("Stopped", "example-mini.example.ts.net."), 0, "Stopped"},
		"no state":              {tailscale("", "example-mini.example.ts.net."), 0, "state"},
		"no DNS name":           {tailscale("Running", ""), 0, "DNS name"},
		"right answer, failed":  {right, 1, "exit code 1"},
		"no answer":             {"", 1, "exit code 1"},
		"an answer but no JSON": {"Tailscale is stopped.", 0, "no JSON"},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMac(t)
			m.brew, m.brewExit, m.app, m.appExit = tc.brew, tc.exit, "", 1
			rep, code, err := Status(context.Background(), miniOnlyConfig(t), Options{Runner: m, Home: m.home, Now: now})
			if err == nil || code != 2 || m.reads() != 0 {
				t.Fatalf("code=%d err=%v reads=%d", code, err, m.reads())
			}
			if rep == nil || len(rep.Nodes) != 0 || len(rep.Errors) != 1 || !strings.Contains(rep.Errors[0], tc.want) || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("want %q in err=%v and in rep=%+v", tc.want, err, rep)
			}
			if _, err := os.Stat(m.store().dir); !errors.Is(err, fs.ErrNotExist) {
				t.Error("wrote node files")
			}
		})
	}
}

// One client is enough to know this Mac. The peers of the other one are not checked, and the answer says so.
func TestOneTailscaleClientIsSilent(t *testing.T) {
	m := newMac(t)
	m.app = tailscale("Stopped", "")
	rep, code := fleetRun(t, m, miniOnlyConfig(t), nil)
	if code != 0 || !strings.Contains(strings.Join(rep.Errors, "\n"), "Tailscale app: state is \"Stopped\"") {
		t.Fatalf("code=%d errors=%v", code, rep.Errors)
	}
	m = newMac(t)
	if rep, _ := fleetRun(t, m, miniOnlyConfig(t), nil); strings.Contains(strings.Join(rep.Errors, "\n"), "Tailscale") {
		t.Fatalf("both clients answer, but %v", rep.Errors)
	}
}

// The name a peer gives itself counts too: Tailscale adds a number to a DNS name that is taken.
func TestPeerWithTheIsolatedHostName(t *testing.T) {
	m, cfg := newMac(t), miniOnlyConfig(t)
	m.app = `{"BackendState":"Running","Self":{"DNSName":"example-mini-app.example.ts.net."},"Peer":{"k":{"HostName":"work-gateway","DNSName":"other-1.example.ts.net.","TailscaleIPs":["198.51.100.9"]}}}`
	cfg.Devices[1].TailscaleIP = "::ffff:198.51.100.9"
	if _, code, err := Status(context.Background(), cfg, Options{Runner: m, Home: m.home, Now: now}); err == nil || code != 2 {
		t.Fatalf("code=%d err=%v", code, err)
	}
}
