package use

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/probe"
	_ "github.com/consolelabs/minihost/internal/testenv"
	"github.com/consolelabs/minihost/internal/things"
)

var cet = time.FixedZone("CET", 3600)

// mac is a pretended Mac. A test changes what its commands print.
type mac struct {
	now time.Time
	out [6]string // in the order of sources
	bad map[int]func(context.Context) probe.CmdResult
	env things.Env
	dir string
}

func newMac(t *testing.T) *mac {
	m := &mac{now: time.Date(2026, 12, 24, 10, 0, 0, 0, cet), dir: filepath.Join(t.TempDir(), "use"), bad: map[int]func(context.Context) probe.CmdResult{}}
	for i, f := range []string{"ps", "nettop", "gpu", "load", "df", "mount"} {
		b, err := os.ReadFile("testdata/" + f + ".txt")
		if err != nil {
			t.Fatal(err)
		}
		m.out[i] = string(b)
	}
	known := slices.Clone(sources) // a late goroutine can still read it while a test changes the limit
	m.env = things.Env{Now: func() time.Time { return m.now }, File: os.ReadFile, Run: func(ctx context.Context, name string, args ...string) probe.CmdResult {
		for i, s := range known {
			if reflect.DeepEqual(s.cmd, append([]string{name}, args...)) {
				if m.bad[i] != nil {
					return m.bad[i](ctx)
				}
				return probe.CmdResult{Stdout: m.out[i]}
			}
		}
		return probe.CmdResult{Err: errors.New("not a command of this reader")}
	}}
	return m
}

func (m *mac) sample(t *testing.T) []things.Gap {
	t.Helper()
	gaps, err := Sample(context.Background(), m.env, m.dir)
	if err != nil {
		t.Fatal(err)
	}
	return gaps
}

// one makes a Mac with one program that started long ago, or at start.
func (m *mac) one(cpu, in, out int64, start time.Time) {
	m.out[0] = fmt.Sprintf("  PID STARTED TIME COMM\n 7 %s %d:%02d.00 /usr/bin/tool\n", start.UTC().Format("Mon Jan _2 15:04:05 2006"), cpu/60, cpu%60)
	m.out[1] = fmt.Sprintf(",bytes_in,bytes_out,\ntool.7,%d,%d,\n", in, out)
}

func (m *mac) history(t *testing.T, from, to time.Time) Report {
	t.Helper()
	r, err := History(m.env, m.dir, from, to)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (m *mac) read(t *testing.T) (map[string]things.Fact, things.Result) {
	t.Helper()
	res, err := Reader{m.dir}.Read(context.Background(), m.env)
	if err = errors.Join(err, res.Check()); err != nil {
		t.Fatal(err)
	}
	facts := map[string]things.Fact{}
	for _, th := range res.Things {
		for _, f := range th.Facts {
			facts[th.ID+" "+f.Name] = f
		}
	}
	return facts, res
}

func TestGoodCase(t *testing.T) {
	m := newMac(t)
	if gaps := m.sample(t); len(gaps) > 0 {
		t.Fatal(gaps)
	}
	m.now = m.now.Add(5 * time.Minute)
	for _, r := range []string{"0:10.00|0:40.00", "0:20.00|0:21.50", ",1000,2000,|,1500,2700,", "=1000}|=2000001000}"} {
		a, b, _ := strings.Cut(r, "|")
		for i := range m.out {
			m.out[i] = strings.ReplaceAll(m.out[i], a, b)
		}
	}
	m.sample(t)
	if last, _ := os.ReadFile(filepath.Join(m.dir, stateName)); strings.Contains(string(last), `"908@`) {
		t.Error("the last line of ps was cut, its name cannot be trusted")
	}
	facts, res := m.read(t)
	for name, want := range map[string]string{
		"program:Google Chrome cpu_time_hour":    "30",
		"program:Google Chrome network_in_day":   "500",
		"program:Google Chrome network_out_hour": "700",
		"program:Google Chrome gpu_time_hour":    "2",
		"program:Trình phát nhạc cpu_time_day":   "1.5",
		"use:hour cpu_time_measured":             "8.3",
		"use:hour gpu_load":                      "6",
		"volume:/System/Volumes/Data disk_free":  "30720000000",
		"volume:/Volumes/Phim ảnh 2 disk_used":   "921600000000",
	} {
		if got := string(facts[name].Value); got != want {
			t.Errorf("%s = %q, want %s", name, got, want)
		}
	}
	if facts["program:Google Chrome gpu_time_hour"].Sure != things.Guess || facts["use:hour cpu_time"].Sure != things.Read {
		t.Error("the unit of GPU time is a guess, processor time is read")
	}
	if look := facts["volume:/System/Volumes/Data disk_free"].Look; !strings.Contains(look, "only 6 % free") {
		t.Error("a full disk needs a look:", look)
	}
	all, _ := json.Marshal(res)
	for _, no := range []string{"verysecret", "person", "noa", "192.0.2.7", "ttys", "Cut", "/System/Volumes/VM", "devfs", "program:launchd"} {
		if strings.Contains(string(all), no) {
			t.Errorf("%q is in the result", no)
		}
	}
}

func TestProgramNamesHoldNoSecret(t *testing.T) {
	m := newMac(t)
	r := &reading{procs: map[int64]proc{}, counts: map[string]map[proc]int64{}}
	r.ps(m.out[0])
	for pid, want := range map[int64]string{900: "Google Chrome", 901: "Trình phát nhạc", 902: "sshd", 903: "worker", 904: "postgres", 905: "mail", 906: "address", 907: "zsh"} {
		if got := r.procs[pid].name; got != want {
			t.Errorf("%d = %q, want %q", pid, got, want)
		}
	}
	for title, want := range map[string]string{
		"npm config set //npm.pkg.github.com/:_authToken=ghp_FAKE1234": "npm",
		"npm exec mytool FAKETOKEN":                                    "npm",
		"npm token revoke FAKEtoken99":                                 "npm",
		"TOKEN=abc":                                                    "TOKEN",
		"/usr/local/bin/npm exec mytool FAKETOKEN":                     "npm",
		"/usr/bin/tool --key a/FAKETOKEN":                              "tool",
		"/usr/bin/node /Users/noa/FAKETOKEN":                           "node",
		"https://person:FAKETOKEN@example.com":                         "address",
		"https://example.com/FAKETOKEN":                                "https",
		"person:FAKETOKEN@host":                                        "address",
		"person@ttys001 FAKETOKEN":                                     "address",
		"/opt/homebrew/opt/python@3.12/bin/python@3.12":                "python@3.12",
		"/Library/Application Support/Maker/maker-helper":              "maker-helper",
		"/Applications/Foo - Bar.app/Contents/MacOS/Bar":               "Foo - Bar",
		"/Applications/Foo Bar.app/Contents/MacOS/Foo Bar FAKETOKEN":   "Foo Bar",
		"/Applications/A.app/Contents/Frameworks/A Helper (GPU).app/Contents/MacOS/A Helper (GPU)": "A Helper (GPU)",
		"/x/a\x1b[2J\x07b": "a[2Jb",
		"/x/\u202egpj.exe": "gpj.exe",
		"\u200b\u202e":     "unnamed program",
		"=FAKETOKEN":       "unnamed program",
		"/":                "unnamed program",
	} {
		if got := program(title); got != want {
			t.Errorf("%q = %q, want %q", title, got, want)
		}
	}
	if long := program(strings.Repeat("ả", 1<<20)); len([]rune(long)) != 64 {
		t.Error("a long name is not cut")
	}
}

// A title with a secret goes the whole way: not in the store, not in the result.
func TestSecretInATitleGoesNowhere(t *testing.T) {
	m := newMac(t)
	m.sample(t)
	m.now = m.now.Add(5 * time.Minute)
	m.out[0] += "\n 990 Thu Dec 24 09:01:00 2026   0:03.00 npm exec mytool FAKETOKEN\n"
	m.sample(t)
	facts, res := m.read(t)
	if got := string(facts["program:npm cpu_time_hour"].Value); got != "3" {
		t.Errorf("npm used %q", got)
	}
	day, _ := os.ReadFile(filepath.Join(m.dir, "2026-12-24"+ext))
	if all, _ := json.Marshal(res); strings.Contains(string(all)+string(day), "FAKETOKEN") {
		t.Error("the token is stored or shown")
	}
}

// What macOS mounts for itself is no disk, and a disk that nobody can write to is never too full.
func TestDisksThatMacOSMounts(t *testing.T) {
	m := newMac(t)
	const inner = "/private/var/run/com.apple.security.cryptexd/mnt/"
	m.out[4], m.out[5] = "", ""
	for i, d := range []string{inner + "ios|apfs, local, read-only, nobrowse", inner + "ro|apfs, local, read-only", inner + "hidden|apfs, local, nobrowse",
		"/private/var/run/mine|apfs, local", "/nix|apfs, local, nobrowse", "/Volumes/Setup (1)|hfs, local, read-only"} {
		at, how, _ := strings.Cut(d, "|")
		m.out[4] += fmt.Sprintf("/dev/disk%d 100 99 1 99%% %s\n", i, at)
		m.out[5] += fmt.Sprintf("/dev/disk%d on %s (%s)\n", i, at, how)
	}
	if gaps := m.sample(t); len(gaps) > 0 {
		t.Fatal(gaps)
	}
	_, res := m.read(t)
	got := ""
	for _, th := range res.Things {
		if th.Kind == "volume" {
			look := slices.ContainsFunc(th.Facts, func(f things.Fact) bool { return f.Look != "" })
			got += fmt.Sprintf("%s %v|", strings.TrimPrefix(th.ID, "volume:"), look)
		}
	}
	if got != "/Volumes/Setup (1) false|/nix true|/private/var/run/mine true|" {
		t.Errorf("disks: %s", got)
	}
}

func TestDiskThatIsGone(t *testing.T) {
	m := newMac(t)
	df := m.out[4]
	for _, out := range []string{"/dev/disk8 100 99 1 99% /Volumes/Gone\n" + df, df, ""} { // at last df fails: the disks from before stay
		m.now, m.out[4] = m.now.Add(5*time.Minute), out
		m.sample(t)
	}
	facts, _ := m.read(t)
	if _, there := facts["volume:/Volumes/Gone disk_free"]; there || facts["volume:/System/Volumes/Data disk_free"].Value == nil {
		t.Errorf("gone is there: %v", there)
	}
}

func TestStoredOnlyWithALine(t *testing.T) {
	for name, c := range map[string]struct {
		works int
		want  error
	}{"mount alone": {5, ErrNothing}, "the first counters alone": {0, ErrNothing}, "df alone": {4, nil}} {
		m := newMac(t)
		for i := range m.out {
			m.out[i] = map[bool]string{true: m.out[i]}[i == c.works]
		}
		_, err := Sample(context.Background(), m.env, m.dir)
		if days, _ := filepath.Glob(filepath.Join(m.dir, "*"+ext)); err != c.want || len(days) > 0 != (c.want == nil) {
			t.Errorf("%s: %v, files %q", name, err, days)
		}
	}
}

func TestEndedProgramsAreLeftOut(t *testing.T) {
	m := newMac(t)
	row := func(s int) string {
		return fmt.Sprintf(" PID STARTED TIME COMM\n 7 Wed Dec 23 08:00:01 2026 0:%02d.00 (bash)\n 8 Wed Dec 23 08:00:01 2026 0:%02d.00 /bin/zsh\n", s, s)
	}
	m.out[0] = row(10)
	m.sample(t)
	m.now, m.out[0] = m.now.Add(time.Minute), row(20)
	m.sample(t)
	facts, _ := m.read(t)
	if _, there := facts["program:(bash) cpu_time_hour"]; there || string(facts["program:zsh cpu_time_hour"].Value) != "10" {
		t.Errorf("%v", facts)
	}
}

func TestDisksKeepApart(t *testing.T) {
	m := newMac(t)
	long := strings.Repeat("ả", 300)
	m.out[4] = ""
	for i, at := range []string{"/Users/noa/mount", "/Users/me/mount", "/Volumes/" + long + "1", "/Volumes/" + long + "2", "/Volumes/a\u202e\x1bb", "/Volumes/plain"} { // private-data: allow a made-up account
		m.out[4] += fmt.Sprintf("/dev/disk%d 100 50 50 50%% %s\n", i, at)
	}
	m.sample(t)
	_, res := m.read(t)
	names := ""
	for _, th := range res.Things {
		if th.Kind == "volume" {
			names += "|" + th.Name
			if strings.ContainsAny(th.ID+th.Name, "\u202e\x1b") || strings.Contains(th.ID, "noa") || len([]rune(th.ID)) > 100 {
				t.Errorf("not clean: %q", th.ID)
			}
		}
	}
	if strings.Count(names, "|") != 6 || strings.Count(names, "|mount") != 2 || !strings.Contains(names, "|ab") {
		t.Errorf("disks: %s", names)
	}
}

func TestStrangeFilesAndErrors(t *testing.T) {
	m := newMac(t)
	for range 21 {
		m.sample(t)
		m.now = m.now.AddDate(0, 0, 1)
	}
	big := filepath.Join(m.dir, "strange.bin")
	_ = os.WriteFile(big, nil, 0o600)
	_ = os.Truncate(big, 60<<20)
	m.sample(t)
	if days, _, _ := (&store{env: m.env, dir: m.dir}).files(); len(days) != 22 {
		t.Errorf("a strange file made history go: %d days left", len(days))
	}
	m.env.File = func(p string) ([]byte, error) { return nil, &fs.PathError{Op: "open", Path: p, Err: fs.ErrPermission} }
	_, err := Sample(context.Background(), m.env, m.dir)
	if !errors.Is(err, fs.ErrPermission) || strings.Contains(err.Error(), m.dir) {
		t.Errorf("counters that cannot be read: %v", err)
	}
	if _, err = History(m.env, m.dir, m.now, m.now.Add(time.Hour)); !errors.Is(err, fs.ErrPermission) || strings.Contains(err.Error(), m.dir) {
		t.Errorf("history that cannot be read: %v", err)
	}
	m.env.File = os.ReadFile
	_ = os.Mkdir(filepath.Join(m.dir, stateName+".new"), 0o700)
	if _, err = Sample(context.Background(), m.env, m.dir); err == nil || strings.Contains(err.Error(), m.dir) {
		t.Errorf("store that cannot be written: %v", err)
	}
	if _, broken := parse(make([]byte, maxFile+1)); broken != 1 {
		t.Error("a file larger than the whole store is read")
	}
}

func TestCounters(t *testing.T) {
	old := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	type look struct {
		after    time.Duration
		cpu, net int64
		start    time.Duration // after 10:00, 0 means long ago
	}
	for name, c := range map[string]struct {
		looks    []look
		cpu, net int64
		percent  float64
	}{
		"there before the first sample": {[]look{{0, 500, 900, 0}}, -1, -1, 0},
		"only the difference":           {[]look{{0, 500, 900, 0}, {5, 510, 950, 0}, {10, 530, 960, 0}}, 30000, 60, 16.6},
		"started again":                 {[]look{{0, 500, 900, 0}, {5, 8, 40, 3}}, 8000, 40, 8.3},
		"same pid, but it was there":    {[]look{{0, 500, 900, 0}, {5, 800, 990, -60}}, 0, 0, 8.3},
		"counter went back":             {[]look{{0, 500, 900, 0}, {5, 510, 100, 0}, {10, 511, 130, 0}}, 11000, 30, 16.6},
		"a gap is not filled":           {[]look{{0, 500, 900, 0}, {30, 700, 5000, 0}, {35, 701, 5001, 0}}, 1000, 1, 8.3},
		"the clock went back":           {[]look{{20, 500, 900, 0}, {10, 501, 901, 0}, {15, 503, 903, 0}}, 2000, 2, 8.3},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMac(t)
			ten := m.now
			for _, l := range c.looks {
				start := old
				if l.start != 0 {
					start = ten.Add(l.start * time.Minute)
				}
				m.now = ten.Add(l.after * time.Minute)
				m.one(l.cpu, l.net, 0, start)
				m.sample(t)
			}
			r := m.history(t, ten, ten.Add(time.Hour))
			if c.cpu < 0 {
				if len(r.Use) != 0 {
					t.Fatal("something was counted at the first sample")
				}
				return
			}
			if r.Use[CPU].Sum != c.cpu || r.Use[In].Sum != c.net || r.Use[CPU].Percent != c.percent {
				t.Errorf("got %d ms, %d bytes, %v %%", r.Use[CPU].Sum, r.Use[In].Sum, r.Use[CPU].Percent)
			}
		})
	}
}

func TestSourcesThatFail(t *testing.T) {
	m1 := newMac(t)
	hang := func(ctx context.Context) probe.CmdResult { select {} } // does not even look at ctx
	for name, c := range map[string]struct {
		source int
		run    func(context.Context) probe.CmdResult
		out    string
		gap    string
		gone   string
	}{
		"nettop hangs":        {1, hang, "", "nettop did not answer in time", In},
		"nettop is missing":   {1, func(context.Context) probe.CmdResult { return probe.CmdResult{ExitCode: 2, Err: fs.ErrNotExist} }, "", "nettop could not be started", In},
		"ioreg fails":         {2, func(context.Context) probe.CmdResult { return probe.CmdResult{ExitCode: 1, Stderr: "verysecret"} }, "", "ioreg ended with error 1", GPU},
		"nothing found":       {2, nil, "", "ioreg gave nothing that Mini Host understands", GPU},
		"other columns":       {1, nil, ",bytes_out,bytes_in,\ntool.900,1,2,\n", "nettop gave nothing", In},
		"one very long line":  {1, nil, strings.Repeat("x", 4<<20), "nettop gave nothing", In},
		"ps is broken":        {0, nil, "\x00\xff broken\n", "ps gave nothing", CPU},
		"no ps, so no names":  {0, nil, "", "ps did not say which programs they are", In},
		"far too much":        {1, nil, m1.out[1] + "\n" + strings.Repeat("x\n", 9<<20), "nettop printed too much", In},
		"no disk in the list": {4, nil, "Filesystem\n", "df gave nothing", ""},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMac(t)
			if name == "nettop hangs" {
				defer func(l time.Duration) { sources[1].limit = l }(sources[1].limit)
				sources[1].limit = 20 * time.Millisecond
			}
			if m.out[c.source] = c.out; c.run != nil {
				m.bad[c.source] = c.run
			}
			m.sample(t)
			m.now = m.now.Add(time.Minute)
			gaps := fmt.Sprint(m.sample(t))
			if !strings.Contains(gaps, c.gap) || strings.Contains(gaps, "verysecret") {
				t.Errorf("gaps: %s", gaps)
			}
			facts, res := m.read(t)
			if _, there := facts["use:hour "+c.gone]; there {
				t.Errorf("%s was not read, but it is there", c.gone)
			}
			if len(res.Things) == 0 {
				t.Error("the other sources are lost")
			}
		})
	}
}

func TestOneSourceComesBack(t *testing.T) {
	m := newMac(t)
	m.one(100, 100, 0, m.now.Add(-time.Hour))
	m.sample(t)
	m.now, m.bad[1] = m.now.Add(5*time.Minute), func(context.Context) probe.CmdResult { return probe.CmdResult{ExitCode: 1} }
	m.one(110, 300, 0, m.now.Add(-65*time.Minute))
	m.sample(t)
	m.now, m.bad = m.now.Add(5*time.Minute), nil
	m.one(120, 400, 0, m.now.Add(-70*time.Minute))
	m.sample(t)
	if u := m.history(t, m.now.Add(-10*time.Minute), m.now).Use; u[In].Sum != 300 || u[In].Percent != 100 || u[CPU].Sum != 20000 {
		t.Errorf("%+v", u)
	}
}

func TestNothingAndBrokenStore(t *testing.T) {
	m := newMac(t)
	if _, res := m.read(t); len(res.Things) != 0 || len(res.Gaps) != 2 || !strings.Contains(res.Gaps[0].Why, "no sample") || !strings.Contains(res.Gaps[0].Right, "`minihost things sample`") {
		t.Errorf("empty store: %+v", res)
	}
	m.env.File = func(string) ([]byte, error) { return nil, fs.ErrPermission }
	if _, res := m.read(t); len(res.Things) != 0 || res.Gaps[0].Right == "" {
		t.Errorf("closed store: %+v", res)
	}
	m.env.File = func(string) ([]byte, error) { select {} }
	ctx, stop := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer stop()
	if res, err := (Reader{m.dir}).Read(ctx, m.env); err != nil || res.Check() != nil || len(res.Gaps) != 2 {
		t.Errorf("disk that hangs: %+v %v", res, err)
	}
	m.env.File = os.ReadFile
	start := m.now.Add(-9 * time.Hour)
	for i := int64(0); i < 4; i++ {
		m.one(100+i*10, i, i, start)
		m.sample(t)
		if i == 2 { // the power goes in the middle of the last line
			f := filepath.Join(m.dir, "2026-12-24"+ext)
			fi, _ := os.Stat(f)
			if err := os.Truncate(f, fi.Size()-20); err != nil {
				t.Fatal(err)
			}
		}
		m.now = m.now.Add(time.Minute)
	}
	if r := m.history(t, m.now.Add(-time.Hour), m.now); r.Broken != 1 || r.Use[CPU].Sum != 20000 {
		t.Errorf("a cut costs more than one line: %d broken, %d ms", r.Broken, r.Use[CPU].Sum)
	}
	for _, bad := range []string{"null", `{"from":1,"at":2,"use":{"cpu_time":null,"network_in":{"s":[],"by":null}}}`, "[]", "{"} {
		_ = os.WriteFile(filepath.Join(m.dir, "2026-12-24"+ext), []byte(bad+"\n"), 0o600)
		_ = os.WriteFile(filepath.Join(m.dir, stateName), []byte(bad), 0o600)
		m.read(t)
		m.history(t, time.Unix(1, 0).In(cet).AddDate(56, 0, 0), m.now)
		m.sample(t)
	}
}

func TestHoursAndGaps(t *testing.T) {
	m := newMac(t)
	m.now = time.Date(2026, 12, 24, 8, 58, 0, 0, cet)
	start, cpu := m.now, int64(0)
	for ; m.now.Hour() < 13; m.now = m.now.Add(4 * time.Minute) {
		if m.now.Hour() == 11 { // it sleeps
			cpu += 1000
			continue
		}
		m.one(cpu, 0, 0, start.Add(-time.Hour))
		m.sample(t)
		if cpu += 4; m.now.Hour() == 10 {
			cpu += 4
		} else if m.now.Hour() == 12 {
			cpu++
		}
	}
	noon := time.Date(2026, 12, 24, 12, 0, 0, 0, cet)
	u := m.history(t, noon.Add(-3*time.Hour), noon.Add(time.Hour)).Use[CPU]
	if u.Best.From.Hour() != 9 || u.Best.Used != 60000 || u.Worst.From.Hour() != 10 || len(u.Gaps) != 2 {
		t.Fatalf("best %+v worst %+v gaps %v", u.Best, u.Worst, u.Gaps)
	}
	if g := u.Gaps[0]; g[0].Format("15:04") != "10:58" || g[1].Format("15:04") != "12:02" || u.Percent > 75 {
		t.Errorf("gap %v, %v %%", g, u.Percent)
	}
	m.now = noon.Add(time.Hour)
	if _, res := m.read(t); !strings.Contains(fmt.Sprint(res.Gaps), "Processor time from 24 Dec 10:58 to 24 Dec 12:02") {
		t.Errorf("the gap is not told: %v", res.Gaps)
	}
}

func TestFoldKeepsTheSums(t *testing.T) {
	m := newMac(t)
	first := time.Date(2026, 9, 1, 0, 0, 0, 0, cet)
	cpu := int64(0)
	for _, days := range []int{0, 86, 91} {
		for m.now = first.AddDate(0, 0, days); m.now.Before(first.AddDate(0, 0, days+1)); m.now = m.now.Add(10 * time.Minute) {
			m.one(cpu, cpu*1000, cpu, first.AddDate(0, 0, -1))
			m.sample(t)
			cpu += 7
		}
	}
	lines := func(day string) int {
		b, _ := os.ReadFile(filepath.Join(m.dir, day+ext))
		ls, _ := parse(b)
		return len(ls)
	}
	end := first.AddDate(0, 0, 100)
	before := m.history(t, first, end)
	raw := lines("2026-09-01")
	m.now = first.AddDate(0, 0, 92)
	// A crash in the middle leaves a half new file next to the old one.
	_ = os.WriteFile(filepath.Join(m.dir, "2026-09-01"+ext+".new"), []byte(`{"from":`), 0o600)
	for range 2 {
		if err := Fold(m.env, m.dir); err != nil {
			t.Fatal(err)
		}
	}
	if a, b, c := lines("2026-09-01"), lines("2026-11-26"), lines("2026-12-01"); a != 1 || b != 24 || c < raw-1 {
		t.Errorf("lines: day %d, hours %d, all %d of %d", a, b, c, raw)
	}
	after := m.history(t, first, end)
	for _, k := range []string{CPU, In, Out} {
		if after.Use[k].Sum != before.Use[k].Sum || after.Use[k].Percent != before.Use[k].Percent || !reflect.DeepEqual(after.Use[k].Gaps, before.Use[k].Gaps) {
			t.Errorf("%s: %d is now %d", k, before.Use[k].Sum, after.Use[k].Sum)
		}
	}
	// Half of a day that has only one sum left: no part of it is made up.
	if u := m.history(t, first.Add(12*time.Hour), first.AddDate(0, 0, 1)).Use; len(u) != 0 {
		t.Errorf("half a day: %+v", u)
	}
}

func TestStoreStaysSmallAndPrivate(t *testing.T) {
	m := newMac(t)
	m.one(1, 1, 1, m.now.Add(-time.Hour))
	m.sample(t)
	by := map[string]int64{}
	for i := range 40 {
		by[strings.Repeat("long name ", 60)+fmt.Sprint(i)] = int64(i + 1)
	}
	total := int64(0)
	for d := range 9 { // more than 50 MB
		var b strings.Builder
		at := time.Date(2026, 12, 15+d, 0, 0, 0, 0, cet).Unix()
		raw, _ := json.Marshal(by)
		for i := range int64(240) {
			fmt.Fprintf(&b, `{"from":%d,"at":%d,"use":{"cpu_time":{"s":[[%d,%d]],"by":%s}}}`+"\n", at+i*60, at+i*60+60, at+i*60, at+i*60+60, raw)
			total += 40 * 41 / 2
		}
		_ = os.WriteFile(filepath.Join(m.dir, time.Unix(at, 0).In(cet).Format(time.DateOnly)+oldExt), []byte(b.String()), 0o600)
	}
	s := &store{env: m.env, dir: m.dir}
	if _, size, _ := s.files(); size < 50<<20 {
		t.Fatalf("the test store has only %d bytes", size)
	}
	m.now = m.now.Add(time.Minute)
	m.sample(t)
	days, size, _ := s.files()
	if size > maxStore || len(days) != 10 {
		t.Errorf("%d bytes, %d days", size, len(days))
	}
	if got := m.history(t, m.now.AddDate(0, 0, -20), m.now).Use[CPU].Sum; got != total {
		t.Errorf("the sum was %d and is %d", total, got)
	}
	if err := s.squeeze(30000); err != nil {
		t.Fatal(err)
	}
	if left, size, _ := s.files(); size > 30000 || len(left) == 0 || left[len(left)-1] != "2026-12-24"+ext {
		t.Errorf("%d bytes, days %v", size, left)
	}
	es, _ := os.ReadDir(m.dir)
	for _, e := range es {
		if fi, _ := e.Info(); fi.Mode().Perm() != 0o600 {
			t.Errorf("%s has mode %v", e.Name(), fi.Mode())
		}
	}
	if fi, _ := os.Stat(m.dir); fi.Mode().Perm() != 0o700 {
		t.Errorf("the folder has mode %v", fi.Mode())
	}
	_ = os.Chmod(m.dir, 0o755)
	if _, err := Sample(context.Background(), m.env, m.dir); err == nil {
		t.Error("an open folder was used")
	}
}

func TestTwoSamplesAtOnce(t *testing.T) {
	m := newMac(t)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := Sample(context.Background(), m.env, m.dir); err != nil && !errors.Is(err, ErrBusy) {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if r := m.history(t, m.now.Add(-time.Hour), m.now); r.Broken != 0 {
		t.Error("two samples wrote into each other")
	}
}
