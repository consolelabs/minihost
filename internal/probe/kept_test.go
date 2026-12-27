package probe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const daily = `<key>StartCalendarInterval</key><dict><key>Hour</key><integer>23</integer></dict>`

type keptMac struct {
	*testMac
	mount  string
	asked  []string             // what launchd was asked about
	answer map[string]CmdResult // in place of the good answer
	isOff  bool                 // no answer from the internet
	webs   int                  // how often it was asked
	ended  bool                 // the process of the root job is gone
	begun  int64                // when the process with the number of the root job began
	tunnel string               // the interface with the address of the second node
}

func (m *keptMac) StartOf(pid int) int64 {
	if pid != 7 || m.ended {
		return 0
	}
	return 1000 + m.begun
}

func (m *keptMac) OwnAddresses() map[string]string {
	return map[string]string{"198.51.100.10": "utun0", "198.51.100.11": m.tunnel}
}

func (m *keptMac) TCPCheck(context.Context, string) bool { return false }

func (m *keptMac) HTTPGetBody(context.Context, string) (int, string, error) {
	m.webs++
	if m.isOff {
		return 0, "", errors.New("no route to host")
	}
	return 200, "h=1.1.1.1\nip=192.0.2.1\n", nil
}

func (m *keptMac) ReadJob(ctx context.Context, target string) (JobFacts, error) {
	m.mu.Lock()
	m.asked = append(m.asked, target)
	m.mu.Unlock()
	return m.testMac.ReadJob(ctx, target)
}

func newKeptMac(t *testing.T, plist string) *keptMac {
	m := &keptMac{testMac: newTestMac(t, plist), answer: map[string]CmdResult{}}
	m.job, m.tunnel = &JobFacts{Runs: 1, Exit: intPtr(0)}, "utun5"
	m.files["/home/user/.local/state/minihost-app/jobs-check.sh"] = []byte("x")
	for i, v := range []string{"Projects", "TimeMachine", "Backup", "Archive"} {
		m.mount += "/dev/disk" + string(rune('6'+i)) + "s1 on /Volumes/" + v + " (apfs, local, journaled)\n"
	}
	m.files["/repo/tools/watch/job-systems"] = []byte("x")
	m.files["/repo/tools/home/job-names.tsv"] = []byte("x")
	base := m.cmds
	m.cmds = func(name string, args []string) CmdResult {
		line := name + " " + strings.Join(args, " ")
		for part, res := range m.answer {
			if strings.Contains(line, part) {
				return res
			}
		}
		if name == "/sbin/mount" {
			return CmdResult{Stdout: m.mount}
		}
		if name == "/bin/ps" {
			out := "  PID  PPID UCOMM            COMMAND\n    7     1 caddy            /opt/caddy run\n"
			if m.job != nil && m.job.PID > 0 {
				out += fmt.Sprintf("%5d     1 notes            /opt/notes\n", m.job.PID)
			}
			return CmdResult{Stdout: out}
		}
		return base(name, args)
	}
	return m
}

const everySlowPart = "disk-link-check job-systems mini-jobs mini-tailnet-doctor"

// read gives the answer after some time, and the slow programs that it started.
func (m *keptMac) read(later time.Duration, kept bool) (*HostStatus, string) {
	m.now, m.calls, m.asked = m.now.Add(later), nil, nil
	snap, _ := CollectStatus(context.Background(), m.cfg, StatusOptions{Runner: m, RepoRoot: "/repo", Home: "/home/user", IncludeStages: true, CoreCount: 14, Now: m.now, RunsPath: m.path, KeptPath: m.keptPath(), UseKept: kept})
	return snap, strings.Join(slices.DeleteFunc(strings.Fields(everySlowPart), func(slow string) bool {
		return !slices.ContainsFunc(m.calls, func(c string) bool { return strings.Contains(c, slow) })
	}), " ")
}

func (m *keptMac) keptPath() string { return filepath.Join(filepath.Dir(m.path), "kept.json") }

func facts(s *HostStatus) string {
	b, _ := json.Marshal([]any{s.Disks, s.Tailnet, s.Groups, s.Status, s.Errors})
	return string(b)
}

func oldest(s *HostStatus) string { return s.At(PartDisks, PartTailnet, PartSteps, PartJobSystems) }

// The guard against a slow return: a new program in the read of each minute has to be counted here.
func TestAKeptReadStartsFewPrograms(t *testing.T) {
	m := newKeptMac(t, daily)
	first, started := m.read(0, true)
	if started != everySlowPart || len(first.Errors) > 0 || len(m.calls) != 14 {
		t.Fatalf("first read: %d programs %q, errors %q", len(m.calls), m.calls, first.Errors)
	}
	// Each part has a pace of its own, in minutes, and the programs that it starts.
	pace := map[string]int{PartChecks: 5, PartInternet: 5, PartSteps: 10, PartDisks: 15, PartTailnet: 15, PartJobSystems: 15}
	starts := map[string]int{PartChecks: 1, PartSteps: 1, PartDisks: 5, PartTailnet: 1, PartJobSystems: 1}
	for minute := 1; minute < 15; minute++ {
		snap, _ := m.read(time.Minute, true)
		want := 4 // sysctl, df, mount, launchctl list
		if minute == 10 {
			want++ // ps, in case a job started another program
		}
		// The answer is new, and each part says its own time.
		if snap.CheckedAt != m.now.Format(time.RFC3339) || len(snap.ReadAt) != len(pace) || facts(snap) != facts(first) {
			t.Fatalf("checked at %s, parts %v, facts %s", snap.CheckedAt, snap.ReadAt, facts(snap))
		}
		for part, at := range snap.ReadAt {
			if minute%pace[part] == 0 {
				want += starts[part]
			}
			if read := m.now.Add(-time.Duration(minute%pace[part]) * time.Minute).Format(time.RFC3339); at != read || snap.At(part) != at {
				t.Errorf("minute %d: %s says %s, it was read at %s", minute, part, at, read)
			}
		}
		if len(m.calls) != want {
			t.Fatalf("minute %d started %d programs, want %d: %q", minute, len(m.calls), want, m.calls)
		}
	}
	if snap, started := m.read(time.Minute, true); started != "disk-link-check job-systems mini-tailnet-doctor" || snap.ReadAt[PartDisks] != snap.CheckedAt {
		t.Fatalf("after 15 minutes it started %q, parts %v", started, snap.ReadAt)
	}
	refreshed, started := m.read(5*time.Minute, false)
	if started != everySlowPart || oldest(refreshed) != refreshed.CheckedAt {
		t.Fatalf("Refresh started %q, parts %v", started, refreshed.ReadAt)
	}
	if snap, started := m.read(9*time.Minute, true); started != "" || oldest(snap) != refreshed.CheckedAt {
		t.Fatalf("after Refresh: %q %v", started, snap.ReadAt)
	}
}

// A kept answer must not hide that the script of the disks is gone, and a new script is asked at once.
func TestAKeptDiskFollowsItsScript(t *testing.T) {
	m := newKeptMac(t, daily)
	m.read(0, true)
	tools := m.cfg.HostTools
	path := tools.Run["disk_links"]
	tools.Gone = []string{"disk_links"}
	if snap, _ := m.read(time.Minute, true); !strings.Contains(strings.Join(snap.Errors, " "), path+" is not there") {
		t.Errorf("gone: errors %q", snap.Errors)
	}
	tools.Gone = nil
	delete(tools.Run, "disk_links")
	if snap, _ := m.read(time.Minute, true); !slices.Contains(snap.NotSetUp, "disk_links") || strings.Contains(facts(snap), "Gb/s") {
		t.Errorf("not set up: %s", facts(snap))
	}
	tools.Run["disk_links"] = path
	if snap, started := m.read(time.Minute, true); !strings.Contains(started, "disk-link-check") || !strings.Contains(facts(snap), "Gb/s") {
		t.Errorf("not set up, then set up: started %q, %s", started, facts(snap))
	}
	delete(tools.Run, "disk_links")
	m.read(time.Minute, true)
	tools.Run["disk_links"], tools.Gone = path, []string{"disk_links"}
	if snap, _ := m.read(time.Minute, true); !strings.Contains(strings.Join(snap.Errors, " "), "is not there") {
		t.Errorf("not set up, then gone: errors %q", snap.Errors)
	}
	tools.Gone = nil
	if snap, started := m.read(time.Minute, true); !strings.Contains(started, "disk-link-check") || !strings.Contains(facts(snap), "Gb/s") {
		t.Errorf("set up again: started %q, %s", started, facts(snap))
	}
}

func TestALostInternetIsSeenAfterFiveMinutes(t *testing.T) {
	m := newKeptMac(t, daily)
	first, _ := m.read(0, true)
	if !first.InternetUp || first.ReadAt[PartInternet] != first.CheckedAt {
		t.Fatalf("first read: up %v, read at %q", first.InternetUp, first.ReadAt[PartInternet])
	}
	m.isOff = true
	for minute := 1; minute < 5; minute++ {
		if snap, _ := m.read(time.Minute, true); !snap.InternetUp || snap.ReadAt[PartInternet] != first.CheckedAt || m.webs != 1 {
			t.Fatalf("minute %d: up %v, read at %q, asked %d times", minute, snap.InternetUp, snap.ReadAt[PartInternet], m.webs)
		}
	}
	// The look at the clock can come a moment early.
	if snap, _ := m.read(time.Minute-time.Second, true); snap.InternetUp || snap.ReadAt[PartInternet] != snap.CheckedAt {
		t.Fatalf("after 5 minutes: up %v, read at %q", snap.InternetUp, snap.ReadAt[PartInternet])
	}
	// Tailscale alone is enough, as for topology.
	m.answer["netcheck"] = CmdResult{Stdout: "note\n{\"GlobalV4\": \"192.0.2.1:4242\"}"}
	if snap, _ := m.read(time.Minute, true); !snap.InternetUp {
		t.Fatal("no internet, and Tailscale says a public address")
	}
	delete(m.answer, "netcheck")
	// No public address, and a delay: the app takes that as an answer in the map, so it is one here too.
	for word, out := range map[string]string{"netcheck": `{"GlobalV4": "", "RegionV4Latency": {"4": 21000000}}`, "/sbin/ping": "round-trip min/avg/max/stddev = 21.4/21.4/21.4/0.000 ms\n"} {
		m.answer[word] = CmdResult{Stdout: out}
		if snap, _ := m.read(5*time.Minute, true); !snap.InternetUp {
			t.Fatalf("no internet, and %s has an answer", word)
		}
		delete(m.answer, word)
	}
	if snap, _ := m.read(5*time.Minute, true); snap.InternetUp {
		t.Fatal("it is off")
	}
	m.isOff = false
	if snap, _ := m.read(time.Minute, true); !snap.InternetUp {
		t.Fatal("a failure was kept, so the internet that came back is not seen")
	}
}

func TestEachReadTellsHowFullTheOuterDisksAre(t *testing.T) {
	m := newKeptMac(t, daily)
	df := func(used, tm string) CmdResult {
		return CmdResult{ExitCode: 1, Stdout: "Filesystem 1024-blocks Used Available Capacity iused ifree %iused Mounted on\n" +
			"/dev/disk3s1s1 1000 400 400 40% 1 1 0% /\n/dev/disk6s1 1000 " + used + " 40% 1 1 0% /Volumes/Projects\n" + tm}
	}
	m.answer["/bin/df"] = df("100 900", "/dev/disk7s1 1000 500 500 50% 1 1 0% /Volumes/TimeMachine\n")
	full := func(s *HostStatus) string {
		out := ""
		for _, d := range s.Disks[:3] {
			if d.UsedPct == nil {
				out += d.ID + " nil "
			} else {
				out += fmt.Sprintf("%s %d ", d.ID, *d.UsedPct)
			}
		}
		return out
	}
	m.read(0, true)
	m.answer["/bin/df"] = df("950 50", "") // the second disk gives no line
	snap, started := m.read(time.Minute, true)
	if got, want := full(snap), "internal 60 projects 95 timemachine nil "; got != want || started != "" {
		t.Fatalf("got %q, want %q, started %q", got, want, started)
	}
	if n := strings.Count(strings.Join(m.calls, "\n"), "/bin/df"); n != 1 {
		t.Errorf("%d calls of df", n)
	}
}

func TestTheInsideDiskIsAskedAloneWhenTheOthersHang(t *testing.T) {
	m := newKeptMac(t, daily)
	base := m.cmds
	m.cmds = func(name string, args []string) CmdResult {
		if name == "/bin/df" && len(args) > 2 {
			return CmdResult{ExitCode: 2, Err: context.DeadlineExceeded}
		}
		return base(name, args)
	}
	snap, _ := m.read(0, true)
	if d := snap.Disks[0]; d.ID != "internal" || d.UsedPct == nil || *d.UsedPct != 60 || snap.Disks[1].UsedPct != nil || slices.Contains(snap.Errors, "df probe failed") {
		t.Fatalf("disks %+v, errors %q", snap.Disks, snap.Errors)
	}
}

func TestAPartThatFailedIsAskedAgain(t *testing.T) {
	tailnet := fix(t, "noa-tailnet-ok.txt")
	for name, c := range map[string]struct {
		program string
		res     CmdResult
		again   string
	}{
		"links not read":     {"disk-link-check", CmdResult{ExitCode: 2}, "disk-link-check"},
		"a disk on USB":      {"disk-link-check", CmdResult{Stdout: fix(t, "disk-link-usb.txt"), ExitCode: 1}, "disk-link-check"},
		"diskutil is silent": {"info /Volumes/TimeMachine", CmdResult{ExitCode: 1}, "disk-link-check"},
		"doctor timed out":   {"mini-tailnet-doctor", CmdResult{Stdout: tailnet, Err: errors.New("late")}, "mini-tailnet-doctor"},
		"a node is down":     {"mini-tailnet-doctor", CmdResult{Stdout: strings.Replace(tailnet, "✓ Tailscale.app node", "✗ Tailscale.app node", 1)}, "mini-tailnet-doctor"},
		"routes not read":    {"mini-tailnet-doctor", CmdResult{Stdout: tailnet + "\n  ✗ Tailscale.app accept-routes: not read\n"}, "mini-tailnet-doctor"},
		"no job systems":     {"job-systems", CmdResult{ExitCode: 2, Stdout: fix(t, "job-systems-list.txt")}, "job-systems mini-jobs"},
		"no list of steps":   {"mini-jobs", CmdResult{ExitCode: 1, Stdout: `[{"name":"a","runner":"b"}]`}, "mini-jobs"},
	} {
		m := newKeptMac(t, daily)
		good, _ := m.read(0, true)
		// The good part is too old when the failure comes, so it must not come back either.
		m.answer[c.program] = c.res
		if bad, _ := m.read(15*time.Minute, true); facts(bad) == facts(good) && name != "routes not read" {
			t.Errorf("%s: the failure does not show", name)
		}
		delete(m.answer, c.program)
		if snap, started := m.read(time.Minute, true); started != c.again || facts(snap) != facts(good) {
			t.Errorf("%s: started %q, facts %s", name, started, facts(snap))
		}
	}
}

func TestAKeptFileThatCannotBeUsedIsIgnored(t *testing.T) {
	each := func(f func(*keptPart)) func(*keptFile) {
		return func(k *keptFile) {
			for name, p := range k.Parts {
				f(&p)
				k.Parts[name] = p
			}
		}
	}
	for name, change := range map[string]func(*keptFile){
		"as it was":          func(*keptFile) {},
		"cut off":            nil,
		"another version":    func(k *keptFile) { k.Schema++ },
		"another start":      func(k *keptFile) { k.Boot = bootTwo },
		"from the future":    each(func(p *keptPart) { p.At = p.At.Add(2 * time.Minute) }),
		"the clock was set":  func(k *keptFile) { each(func(p *keptPart) { p.At = p.At.Add(-8 * time.Minute) })(k) },
		"without a time":     each(func(p *keptPart) { p.At = time.Time{} }),
		"of another config":  each(func(p *keptPart) { p.Key = "x" }),
		"values are null":    each(func(p *keptPart) { p.Value = json.RawMessage("null") }),
		"values are strange": each(func(p *keptPart) { p.Value = json.RawMessage(`[{"runner":7}]`) }),
	} {
		m := newKeptMac(t, daily)
		good, _ := m.read(0, true)
		b, err := os.ReadFile(m.keptPath())
		var k keptFile
		if err = errors.Join(err, json.Unmarshal(b, &k)); err != nil {
			t.Fatal(err)
		}
		if b = b[:len(b)/2]; change != nil {
			change(&k)
			b, _ = json.Marshal(k)
		}
		if err := os.WriteFile(m.keptPath(), b, 0o600); err != nil {
			t.Fatal(err)
		}
		want, at := everySlowPart, m.now.Add(time.Minute).Format(time.RFC3339)
		if name == "as it was" {
			want, at = "", good.CheckedAt
		}
		if snap, started := m.read(time.Minute, true); started != want || oldest(snap) != at || facts(snap) != facts(good) {
			t.Errorf("%s: started %q, parts %v, errors %q", name, started, snap.ReadAt, snap.Errors)
		}
	}
}

// Nine minutes, and then the clock goes back by eight: the part is not one minute old.
func TestAClockThatWentBackMakesNoPartYounger(t *testing.T) {
	m := newKeptMac(t, daily)
	m.read(0, true)
	m.bootAt = m.bootAt.Add(-8 * time.Minute) // macOS moves it with the clock
	if snap, started := m.read(time.Minute, true); started != everySlowPart || oldest(snap) != snap.CheckedAt {
		t.Errorf("started %q, parts %v", started, snap.ReadAt)
	}
}

// Two reads at the same time: a slow one that began before must not put its good parts over what the other one saw.
func TestASaveNeverReplacesANewerFile(t *testing.T) {
	boot := func(m *keptMac, began time.Time) bootInfo { return bootInfo{m.bootID, m.bootAt, began} }
	for name, c := range map[string]struct{ mine, theirs, want string }{
		"their failure stays":                {"kept", "failed", ""},
		"their new part stays":               {"kept", "read", "theirs"},
		"mine failed, theirs is from before": {"failed", "kept", ""},
	} {
		m := newKeptMac(t, daily)
		now := m.now
		clock := func() time.Time { return now }
		start := func() *keeper { return newKeeper(m.keptPath(), boot(m, now), true, clock) }
		part := func(k *keeper, how, value string) {
			if how == "read" {
				k.old = nil
			}
			key := map[bool]string{true: "other", false: "key"}[how == "failed"]
			ask(k, PartDisks, key, func(v string) bool { return v != "bad" }, func() string {
				if how == "failed" {
					return "bad"
				}
				return value
			})
			now = now.Add(time.Second)
			k.save()
		}
		if err := os.MkdirAll(filepath.Dir(m.keptPath()), 0o700); err != nil {
			t.Fatal(err)
		}
		part(start(), "read", "first")
		now = now.Add(time.Minute)
		mine := start()
		now = now.Add(time.Second)
		part(start(), c.theirs, "theirs")
		part(mine, c.mine, "mine")
		got := ""
		if p, ok := start().load().Parts[PartDisks]; ok {
			_ = json.Unmarshal(p.Value, &got)
		}
		if got != c.want {
			t.Errorf("%s: %q is kept, want %q", name, got, c.want)
		}
	}
}

// What the cheap reads of each minute see ends a kept part early.
func TestAChangeEndsAKeptPart(t *testing.T) {
	for name, c := range map[string]struct {
		plist  string
		change func(*keptMac)
		want   string
	}{
		"a disk went away":                {daily, func(m *keptMac) { _, m.mount, _ = strings.Cut(m.mount, "\n") }, "disk-link-check"},
		"a disk came back as another":     {daily, func(m *keptMac) { m.mount = strings.Replace(m.mount, "disk6", "disk12", 1) }, "disk-link-check"},
		"a new list of systems":           {daily, func(m *keptMac) { m.files["/repo/tools/watch/systems.json"] = []byte("{}") }, "job-systems"},
		"a daily job ran":                 {daily, func(m *keptMac) { m.job.Runs++ }, "mini-jobs"},
		"a daily job runs now":            {daily, func(m *keptMac) { m.job.Runs, m.job.PID = 2, 9 }, "mini-jobs"},
		"a job of every 5 minutes ran":    {timed, func(m *keptMac) { m.job.Runs++ }, ""},
		"a job of every 5 minutes failed": {timed, func(m *keptMac) { m.job.Runs, m.job.Exit = 2, intPtr(1) }, "mini-jobs"},
		"launchd is silent about the job": {daily, func(m *keptMac) { m.silent = true }, "mini-jobs"},
		"an always-on job started again":  {alwaysOn, func(m *keptMac) { m.job.Runs, m.job.PID = 2, 9 }, ""},
		"a node lost its address":         {daily, func(m *keptMac) { m.tunnel = "" }, "mini-tailnet-doctor"},
	} {
		m := newKeptMac(t, c.plist)
		m.read(0, true)
		c.change(m)
		if _, started := m.read(time.Minute, true); started != c.want {
			t.Errorf("%s: started %q, want %q", name, started, c.want)
		}
	}
}

// A job with the same process had no new run. Every other job is asked, and Refresh asks about all.
func TestLaunchdIsNotAskedAboutTheSameProcess(t *testing.T) {
	m := newKeptMac(t, alwaysOn)
	for i, c := range []struct {
		facts       JobFacts
		kept, asked bool
	}{
		{JobFacts{Runs: 3, PID: 41, Exit: intPtr(1)}, true, true},
		{JobFacts{Runs: 3, PID: 41, Exit: intPtr(1)}, true, false},
		{JobFacts{Runs: 3, PID: 41, Exit: intPtr(1)}, false, true},
		{JobFacts{Runs: 4, PID: 42, Exit: intPtr(1)}, true, true},
		{JobFacts{Runs: 4, PID: 0, Exit: intPtr(0)}, true, true},
	} {
		m.job = &c.facts
		snap, _ := m.read(time.Minute, c.kept)
		row := rowOf(snap, "user:"+testJob)
		if asked := slices.Contains(m.asked, "system/"+caddyOld); asked != (i == 0 || !c.kept) {
			t.Errorf("read %d: the process of the root job is the same one, asked %v", i, asked)
		}
		asked := slices.ContainsFunc(m.asked, func(target string) bool { return strings.HasSuffix(target, "/"+testJob) })
		if asked != c.asked || *row.RunCount != c.facts.Runs || *row.LastExitCode != *c.facts.Exit || row.Running != (c.facts.PID > 0) {
			t.Errorf("read %d: asked %v, row %+v", i, asked, row)
		}
	}
}

// No list names the root jobs, so a process that is gone is what shows that one ended.
func TestARootJobIsAskedWhenItsProcessIsGone(t *testing.T) {
	m := newKeptMac(t, daily)
	m.read(0, true)
	m.ended = true
	if m.read(time.Minute, true); !slices.Contains(m.asked, "system/"+caddyOld) {
		t.Errorf("asked only %q", m.asked)
	}
}

// The number of a job that ended is given to another program, in the next minute or right away.
func TestANumberThatIsGivenAgainIsNoJob(t *testing.T) {
	asked := func(m *keptMac) bool {
		m.read(time.Minute, true)
		return slices.Contains(m.asked, "system/"+caddyOld)
	}
	m := newKeptMac(t, daily)
	m.read(0, true)
	if asked(m) {
		t.Fatal("the process is the same one")
	}
	m.begun = 5
	if !asked(m) {
		t.Error("another process with the same number began later, and the job was not asked")
	}
	m = newKeptMac(t, daily)
	m.read(0, true)
	if m.ended = true; !asked(m) {
		t.Error("the process is gone, and the job was not asked")
	}
	if m.ended = false; !asked(m) {
		t.Error("the number is there again, and the job that had it counts as running")
	}
}

func (m *keptMac) started(program string) bool {
	return slices.ContainsFunc(m.calls, func(c string) bool { return strings.Contains(c, program) })
}

// The checks are kept only while they pass and each job is as it was.
func TestTheChecksFollowTheJobs(t *testing.T) {
	const script = "/home/user/.local/state/minihost-app/jobs-check.sh"
	for name, c := range map[string]struct {
		change func(*keptMac)
		want   bool
	}{
		"nothing changed":                  {func(*keptMac) {}, false},
		"a job failed":                     {func(m *keptMac) { m.job.Runs, m.job.PID, m.job.Exit = 2, 0, intPtr(1) }, true},
		"a job is not loaded":              {func(m *keptMac) { m.job = nil }, true},
		"an always-on job started again":   {func(m *keptMac) { m.job.Runs, m.job.PID = 2, 10 }, true},
		"launchd is silent about a job":    {func(m *keptMac) { m.silent, m.job.PID = true, 10 }, true},
		"another script":                   {func(m *keptMac) { m.files[script] = []byte("y") }, true},
		"no list of the jobs":              {func(m *keptMac) { m.answer["launchctl list"] = CmdResult{ExitCode: 1} }, true},
		"no job systems, so no jobs known": {func(m *keptMac) { delete(m.cfg.HostTools.Run, "job_systems") }, true},
	} {
		m := newKeptMac(t, alwaysOn)
		m.job = &JobFacts{Runs: 1, PID: 9, Exit: intPtr(0)}
		first, _ := m.read(0, true)
		c.change(m)
		snap, _ := m.read(time.Minute, true)
		if m.started("jobs-check.sh") != c.want || len(snap.Checks.Passes) != len(first.Checks.Passes) || len(first.Checks.Passes) == 0 {
			t.Errorf("%s: asked %v, checks %+v", name, !c.want, snap.Checks)
		}
	}
	m := newKeptMac(t, daily)
	m.answer["jobs-check.sh"] = CmdResult{ExitCode: 1, Stdout: "PASS a\nFAIL b: no answer\n"}
	for range 3 {
		if snap, _ := m.read(time.Minute, true); !m.started("jobs-check.sh") || len(snap.Checks.Failures) != 1 {
			t.Fatalf("a failure is asked again each time, started %q", m.calls)
		}
	}
}

// The programs of a job stay the same as long as its process. A new process is looked at in the same read.
func TestTheProcessListIsReadForANewProcess(t *testing.T) {
	m := newKeptMac(t, alwaysOn)
	m.job = &JobFacts{Runs: 1, PID: 9}
	names := func(s *HostStatus) string {
		if e := rowOf(s, "user:"+testJob).Evidence; e != nil {
			return strings.Join(e.Programs, " ")
		}
		return ""
	}
	for i, c := range []struct {
		pid  int
		want bool
	}{{9, true}, {9, false}, {10, true}, {10, false}, {0, false}} {
		m.job.PID = c.pid
		snap, _ := m.read(time.Minute, true)
		if m.started("/bin/ps") != c.want || (names(snap) == "notes") != (c.pid > 0) {
			t.Errorf("read %d: ps %v, programs %q", i, !c.want, names(snap))
		}
	}
	m.job.PID, m.answer["/bin/ps"] = 11, CmdResult{ExitCode: 1}
	if snap, _ := m.read(time.Minute, true); names(snap) != "" {
		t.Errorf("without a list nobody knows what runs: %q", names(snap))
	}
	delete(m.answer, "/bin/ps")
	if snap, _ := m.read(time.Minute, true); names(snap) != "notes" {
		t.Error("a list that was not read was kept")
	}
}

// The file is written when a part is new, and only up to its limit.
func TestAKeptFileIsWrittenOnlyWithSomethingNew(t *testing.T) {
	m := newKeptMac(t, daily)
	m.read(0, true)
	written := func() os.FileInfo {
		fi, err := os.Stat(m.keptPath())
		if err != nil {
			t.Fatal(err)
		}
		return fi
	}
	first := written()
	if m.read(time.Minute, true); !os.SameFile(first, written()) {
		t.Error("nothing was new, and the file was written")
	}
	if m.read(4*time.Minute, true); os.SameFile(first, written()) {
		t.Error("the checks are new, and the file was not written")
	}
	big := newKeptMac(t, daily)
	big.answer["mini-jobs"] = CmdResult{Stdout: `[{"name":"` + strings.Repeat("a", maxKeptFile) + `","runner":"b"}]`}
	big.read(0, true)
	if _, err := os.Stat(big.keptPath()); err == nil {
		t.Error("a file over the limit was written")
	}
	// A good file from before must not come back after a read that was too large to keep.
	steps := big.answer["mini-jobs"]
	delete(big.answer, "mini-jobs")
	big.read(time.Minute, false)
	big.answer["mini-jobs"], big.answer["jobs-check.sh"] = steps, CmdResult{ExitCode: 1, Stdout: "FAIL b: no answer\n"}
	big.read(time.Minute, false)
	delete(big.answer, "mini-jobs")
	if snap, _ := big.read(time.Minute, true); len(snap.Checks.Failures) != 1 {
		t.Errorf("Refresh saw a failed check, and the next read says %+v", snap.Checks)
	}
}
