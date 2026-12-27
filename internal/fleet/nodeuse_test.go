package fleet

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/probe"
)

// busyLaptop runs programs whose counters grow with each look.
type busyLaptop struct {
	*laptop
	mu     sync.Mutex
	looks  [2]int // of ps and of nettop, which run side by side
	asked  []string
	power  string
	titles []string
}

func (r *busyLaptop) Run(ctx context.Context, name string, args ...string) probe.CmdResult {
	line := name + " " + strings.Join(args, " ")
	r.mu.Lock()
	r.asked = append(r.asked, line)
	tool := 0
	if name == "/usr/bin/nettop" {
		tool = 1
	}
	n := r.looks[tool]
	if tool == 1 || name == "/usr/bin/env" {
		r.looks[tool]++
	}
	r.mu.Unlock()
	switch {
	case r.slow != "" && strings.HasPrefix(line, r.slow):
	case name == "/usr/bin/env":
		var out strings.Builder
		for i, title := range r.titles {
			fmt.Fprintf(&out, "%d Mon Dec 21 08:00:00 2026 0:%02d.00 %s\n", 50+i, 1+n*2, title)
		}
		return probe.CmdResult{Stdout: out.String()}
	case name == "/usr/bin/nettop":
		return probe.CmdResult{Stdout: fmt.Sprintf(",bytes_in,bytes_out,\nphotos.50,%d,%d,\n", 1000*(n+1), 10*(n+1))}
	case name == "/usr/bin/pmset" && r.deaf == "":
		return probe.CmdResult{Stdout: "Now drawing from '" + r.power + "'\n"}
	}
	return r.laptop.Run(ctx, name, args...)
}

func (r *busyLaptop) count(tool string) (n int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, l := range r.asked {
		if strings.HasPrefix(l, tool) {
			n++
		}
	}
	return n
}

func newBusy(t *testing.T, measure bool) *busyLaptop {
	t.Helper()
	at := filepath.Join(t.TempDir(), "noa")
	must(t, os.MkdirAll(stateDir(at), 0o700))
	if measure {
		must(t, os.WriteFile(measureFile(at), nil, 0o600))
		must(t, os.Chtimes(measureFile(at), time.Unix(1, 0), time.Unix(1, 0)))
	}
	return &busyLaptop{laptop: noasLaptop(at), power: "AC Power", titles: []string{"/usr/bin/photos"}}
}

// told runs node status there at this time and gives what the main Mac understands.
func (r *busyLaptop) told(t *testing.T, at time.Time) *Use {
	t.Helper()
	ns, code := CollectNodeStatus(t.Context(), NodeStatusOptions{Runner: r, Home: r.home, CoreCount: 10, Now: at})
	raw, err := json.MarshalIndent(ns, "", "  ")
	must(t, err)
	got, err := decodeAirAnswer(raw)
	must(t, err)
	if code != 0 || len(got.Jobs) != 5 || got.Load == nil || len(got.Disks) != 1 {
		t.Errorf("exit %d, the sample cost the jobs, the load or the disk: %s", code, raw)
	}
	return got.Use
}

func TestUseIsMeasuredOnlyWithTheMarker(t *testing.T) {
	r := newBusy(t, false)
	if u := r.told(t, now); u == nil || !u.Off || u.Value != nil || r.count("/usr/bin/nettop") != 0 {
		t.Errorf("%+v, asked %q", u, r.asked)
	}
	if _, err := os.Stat(filepath.Join(stateDir(r.home), "use")); !errors.Is(err, fs.ErrNotExist) {
		t.Error("it made the folder")
	}
}

func TestUseOfTheLaptop(t *testing.T) {
	r := newBusy(t, true)
	if u := r.told(t, now); u.Value != nil || u.Why != useNothing {
		t.Errorf("the first look has nothing to compare: %+v", u)
	}
	r.told(t, now.Add(5*time.Minute))
	u := r.told(t, now.Add(10*time.Minute))
	if u.Value == nil {
		t.Fatalf("%+v", u)
	}
	for name, got := range map[string]UseRange{"hour": u.Value.Hour, "day": u.Value.Day, "week": u.Value.Week, "month": u.Value.Month} {
		if got.CPU == nil || got.CPU.Used != 4000 || got.In.Used != 2000 || got.Out.Used != 20 || len(got.Programs) != 1 || got.Programs[0] != (UseProgram{"photos", 4000, 2000, 20}) {
			t.Errorf("%s: %+v", name, got)
		}
	}
	if m := u.Value.Hour.CPU.Measured; m < 16.6 || m > 16.7 {
		t.Errorf("10 of 60 minutes are %v %%", m)
	}
	if d := u.Value.Days; len(d) != 1 || d[0].Day != now.Local().Format(time.DateOnly) || d[0].CPU.Used != 4000 || d[0].CPU.Measured != 0.6 {
		t.Errorf("days: %+v", d)
	}
	if r.count("/usr/sbin/ioreg") != 0 || r.count("/bin/df -kl") != 0 || r.count("/sbin/mount") != 0 {
		t.Errorf("more than the yes of the owner was asked: %q", r.asked)
	}
}

// Battery: a sample each 15 minutes at most, but never so late that the time between two does not count.
func TestPaceOfTheSamples(t *testing.T) {
	const m = time.Minute
	for _, tc := range []struct {
		power string
		since time.Duration
		want  int
	}{
		{"AC Power", 3 * m, 0}, {"AC Power", 4 * m, 1}, {"AC Power", 5 * m, 1},
		{"Battery Power", 5 * m, 0}, {"Battery Power", 13*m + 59*time.Second, 0}, {"Battery Power", 14 * m, 1}, {"Battery Power", 15 * m, 1},
		{"", 10 * m, 0}, {"AC Power", -m, 1},
	} {
		r := newBusy(t, true)
		r.power = tc.power
		must(t, os.Chtimes(measureFile(r.home), now.Add(-tc.since), now.Add(-tc.since)))
		if r.told(t, now); r.count("/usr/bin/nettop") != tc.want {
			t.Errorf("%q after %s: %d samples", tc.power, tc.since, r.count("/usr/bin/nettop"))
		}
	}
	// A day on battery, asked every 5 minutes and up to 9 seconds late: the time counts, with at most 5 samples an hour.
	r := newBusy(t, true)
	r.power = "Battery Power"
	var u *Use
	for i := range 25 {
		u = r.told(t, now.Add(time.Duration(i)*5*m-time.Duration(i%4)*3*time.Second))
	}
	if n := r.count("/usr/bin/nettop"); n != 9 || u.Value == nil || u.Value.Hour.CPU.Measured != 100 {
		t.Errorf("%d samples in 2 hours, %+v", n, u)
	}
}

// Whatever hangs, the jobs come, at most 1.5 s later.
func TestSlowSampleCostsOnlyItself(t *testing.T) {
	for _, slow := range []string{"/usr/bin/nettop", "/usr/bin/env", "/usr/bin/pmset"} {
		r := newBusy(t, true)
		r.slow = slow
		must(t, os.Chtimes(measureFile(r.home), now.Add(-10*time.Minute), now.Add(-10*time.Minute)))
		start := time.Now()
		u := r.told(t, now)
		if took := time.Since(start); u.Value != nil || u.Why == "" || took > 1800*time.Millisecond {
			t.Errorf("%s: %s, %+v", slow, took, u)
		}
	}
	// A command that does not even end when it is stopped.
	r := newBusy(t, true)
	r.power, r.deaf, r.end = "", "/usr/bin/pmset", make(chan struct{})
	defer close(r.end)
	must(t, os.Chtimes(measureFile(r.home), now.Add(-10*time.Minute), now.Add(-10*time.Minute)))
	start := time.Now()
	if u := r.told(t, now); u.Why != useLate || time.Since(start) > 1800*time.Millisecond {
		t.Errorf("%s, %+v", time.Since(start), u)
	}
	r = newBusy(t, true)
	r.told(t, now)
	r.slow = "/usr/bin/nettop"
	if u := r.told(t, now.Add(5*time.Minute)); u.Value == nil || u.Value.Hour.CPU == nil || u.Value.Hour.In != nil {
		t.Errorf("without nettop the processor is still measured: %+v", u)
	}
}

func TestNamesThatLeaveTheLaptop(t *testing.T) {
	for in, want := range map[string]string{
		"photos": "photos", "Noa": "user", "noa.sync": "user.sync", "noah": "noah", "198.51.100.5": "address", "peer-198.51.100.5": "peer-address", "fe80::1": "address",
		"/Users/noa/bin/x": "x", "a\x1b[2K\u202eb\n": "a[2Kb", "": "unnamed program", "//": "unnamed program", strings.Repeat("é", 200): strings.Repeat("é", 64), "python@3.12": "python@3.12",
		"noa-noa": "user-user", "noa noa noa.noa": "user user user.user", "peer-fe80::1": "peer-address", "peer-fe80::1%en0": "peer-address", "x[2001:db8:0:0:0:0:0:1]:443": "x[address]:443",
		"::ffff:198.51.100.5": "address", "via-::ffff:198.51.100.5": "via-address", "worker:3": "worker:3", "noa::noa": "useraddressuser",
	} {
		if got := programName(in, personIn("/Users/noa")); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
	r := newBusy(t, true)
	r.titles = []string{"/Users/noa/canary/photos --token canary", "noa", "198.51.100.5:443", "canary@example.com"}
	r.told(t, now)
	raw, _ := json.Marshal(r.told(t, now.Add(5*time.Minute)))
	if s := string(raw); !strings.Contains(s, `"photos"`) || !strings.Contains(s, `"name":"address","cpu_ms":4000`) || strings.Contains(s, "canary") || strings.Contains(s, "noa") || strings.Contains(s, "198.51") {
		t.Errorf("%s", s)
	}
}

// No word of a folder with a space is kept, also not in the store.
func TestAFolderWithASpaceLeavesNoWord(t *testing.T) {
	r := newBusy(t, true)
	r.titles = []string{"/Users/noa/Canary Acme/tool", "/Volumes/Canary Disk/bin/tool", "./Canary Two/tool", "/Users/noa/My Canary  Old/a b/tool", "/Users/noa/Canary\u00a0Acme/tool", "/Users/noa/Canary\u3000Acme/tool", "/Users/noa/Canary\tAcme/tool", "\u00a0/Users/noa/Canary Acme/tool", "\u3000./Canary Acme/tool", "/Applications/Foo Bar.app/Contents/MacOS/Foo Bar",
		"/Library/Application Support/Maker/maker-helper", "/usr/bin/node /Users/noa/canary", "npm exec canary/x", "/opt/x/bin/tool --key canary"}
	r.told(t, now)
	got := map[string]bool{}
	for _, p := range r.told(t, now.Add(5*time.Minute)).Value.Hour.Programs {
		got[p.Name] = true
	}
	want := map[string]bool{"unnamed program": true, "Foo Bar": true, "maker-helper": true, "node": true, "npm": true, "tool": true}
	if !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	files, _ := filepath.Glob(filepath.Join(stateDir(r.home), "use", "*"))
	for _, f := range files {
		if b, err := os.ReadFile(f); err != nil || strings.Contains(strings.ToLower(string(b)), "canary") {
			t.Errorf("%s keeps the folder, %v", f, err)
		}
	}
	if len(files) == 0 {
		t.Error("nothing was stored, so this proves nothing")
	}
}

func TestSizeOfTheSummary(t *testing.T) {
	// The largest that programs with hostile names can make.
	const huge = 1 << 60
	c := &UseCount{huge, 99.9}
	var list []UseProgram
	for range usePrograms {
		list = append(list, UseProgram{strings.Repeat("\U0001F600", useNameMax), huge, huge, huge})
	}
	big := UseRange{UseTotals{c, c, c}, list}
	s := &UseSummary{Hour: big, Day: big, Week: big, Month: big}
	for range useMonth {
		s.Days = append(s.Days, UseDay{"2026-12-22", big.UseTotals})
	}
	if printed(s) <= useMaxBytes {
		t.Fatalf("only %d bytes, so this test proves nothing", printed(s))
	}
	s.shrink()
	raw, err := json.MarshalIndent(s, "    ", "  ")
	must(t, err)
	if got := readUse(json.RawMessage(`{"value":` + string(raw) + `}`)); got.Value == nil || len(raw) < useMaxBytes*9/10 || got.Value.Hour.CPU == nil || len(got.Value.Days) != useMonth {
		t.Errorf("%d bytes, %q", len(raw), got.Why)
	}
	r := newBusy(t, true)
	r.titles = nil
	for i := range 300 {
		r.titles = append(r.titles, fmt.Sprintf("p%03d", i))
	}
	// With short names all 40 are there, and the last by name too, because it used all of the network.
	r.titles[0] = "/usr/bin/zz"
	r.told(t, now)
	if got := r.told(t, now.Add(5*time.Minute)).Value.Hour.Programs; len(got) != usePrograms || got[0].Name != "zz" || got[0].In == 0 {
		t.Errorf("%d programs, %+v", len(got), got)
	}
}

const saidUse = `"use":{"value":{"hour":{"cpu_ms":{"used":5,"measured_percent":50},"programs":[{"name":"/x/photos","cpu_ms":5,"network_in":0,"network_out":0}]},"day":{"programs":[]},"week":{"programs":[]},"month":{"programs":[]},"days":[]}}`

func airSays(more string) string { return strings.TrimSuffix(sampleAirJSON(), "}") + "," + more + "}" }

func TestUseOfAnotherMacIsChecked(t *testing.T) {
	for in, want := range map[string]string{
		`"x":1`:      `null`, // an older CLI
		`"use":null`: `null`,
		`"use":7`:    `{"why":"` + useUnknown + `"}`,
		`"use":{}`:   `{"why":"` + useUnknown + `"}`,
		`"use":{"off":true,"why":"x","value":{"days":[]}}`:                         `{"off":true,"why":"` + useOff + `"}`,
		strings.Replace(saidUse, `"used":5`, `"used":-5`, 1):                       `{"why":"` + useUnknown + `"}`,
		strings.Replace(saidUse, `"days":[]`, `"days":[{"day":"x"}]`, 1):           `{"why":"` + useUnknown + `"}`,
		strings.Replace(saidUse, `/x/photos`, strings.Repeat("x", useMaxBytes), 1): `{"why":"` + useUnknown + `"}`,
	} {
		ns, err := decodeAirAnswer([]byte(airSays(in)))
		must(t, err)
		if raw, _ := json.Marshal(ns.Use); string(raw) != want {
			t.Errorf("%.90s\ngot  %s\nwant %s", in, raw, want)
		}
	}
	ns, err := decodeAirAnswer([]byte(airSays(saidUse)))
	must(t, err)
	if got := ns.Use.Value.Hour.Programs[0].Name; got != "photos" {
		t.Errorf("name %q", got)
	}
}

// oldNodeStatus is what the Mini read before this change: it knows no use, and must take the new answer.
func TestOldMiniIgnoresTheUse(t *testing.T) {
	var old struct {
		SchemaVersion int               `json:"schema_version"`
		Jobs          []json.RawMessage `json:"jobs"`
	}
	r := newBusy(t, true)
	r.told(t, now)
	ns, _ := CollectNodeStatus(t.Context(), NodeStatusOptions{Runner: r, Home: r.home, Now: now.Add(5 * time.Minute)})
	raw, _ := json.Marshal(ns)
	if ns.Use.Value == nil || json.Unmarshal(raw, &old) != nil || old.SchemaVersion != 1 || len(old.Jobs) != 5 || len(raw) > airMaxBytes {
		t.Errorf("%s", raw)
	}
}

func TestLastGoodUseIsKept(t *testing.T) {
	m := newMac(t)
	read := func(says string, at time.Time) *Use {
		cfg, ao, _ := airEnv(t, m, "https://127.0.0.1:9", 200, "ok", says)
		rep, _ := fleetRun(t, m, cfg, func(o *Options) { o.NodeID, o.Air, o.Now = "air", ao, at })
		if n := node(t, rep, "air"); n.State != Up || len(rep.Groups) != 1 || len(rep.Errors) != 0 {
			t.Errorf("the use cost the rest: %+v %q", n, rep.Errors)
		}
		rep, _ = fleetRun(t, m, cfg, func(o *Options) { o.NodeID, o.Last = "air", true })
		return node(t, rep, "air").Use
	}
	if u := read(sampleAirJSON(), now); u == nil || u.Value != nil || u.Why != useNotYet {
		t.Errorf("older CLI there: %+v", u)
	}
	if u := read(airSays(saidUse), now); u.Value == nil || u.AsOf != stamp(now) || u.Why != "" {
		t.Errorf("%+v", u)
	}
	later := now.Add(time.Hour)
	for says, why := range map[string]string{sampleAirJSON(): useNotYet, airSays(`"use":{"why":"late"}`): "late"} {
		if u := read(says, later); u.Value == nil || u.AsOf != stamp(now) || u.Why != why {
			t.Errorf("%+v", u)
		}
	}
	if u := read(airSays(`"use":{"off":true}`), later); u.Value != nil || !u.Off {
		t.Errorf("turned off, so the numbers go: %+v", u)
	}
}

// A use that the access does not give is dropped, and a line says so.
func TestUseWithoutTheRightIsDropped(t *testing.T) {
	dropped := func(t *testing.T, rep *Report, id string) {
		t.Helper()
		if n := node(t, rep, id); n.Use != nil || strings.Join(rep.Errors, "|") != id+": "+useExtra {
			t.Errorf("use %+v, errors %q", n.Use, rep.Errors)
		}
	}
	t.Run("runnerpool", func(t *testing.T) {
		m := newMac(t)
		hub, _ := newAuthHub(t, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`[{"name":"build-mini","state":"ready","connected":true,"last_seen":"2026-12-22T07:01:52Z",` + saidUse + `}]`))
		})
		writeHubFiles(t, m.home, []byte(testHubToken), 0o600, certPEM(t, hub))
		rep, _ := fleetRun(t, m, hubConfig(t, hub.URL), func(o *Options) { o.NodeID = "build-mini" })
		dropped(t, rep, "build-mini")
	})
	t.Run("a file from before the access changed", func(t *testing.T) {
		m := newMac(t)
		cfg, ao, _ := airEnv(t, m, "https://127.0.0.1:9", 200, "ok", airSays(saidUse))
		fleetRun(t, m, cfg, func(o *Options) { o.NodeID, o.Air = "air", ao })
		for i := range cfg.Devices {
			if cfg.Devices[i].ID == "air" {
				cfg.Devices[i].FleetAccess = "runnerpool"
			}
		}
		rep, _ := fleetRun(t, m, cfg, func(o *Options) { o.NodeID, o.Last = "air", true })
		dropped(t, rep, "air")
	})
	if res, err := decodeLiveness([]byte(`{"host_id":"g","alive":true,"last_heard":"2026-12-22T07:01:46Z","answered_at":"2026-12-22T07:02:00Z",`+saidUse+`}`), "g"); err != nil || !res.extraUse {
		t.Errorf("liveness: %+v %v", res, err)
	}
}

func TestMeasureOnAndOff(t *testing.T) {
	cfg, _, opts, remote, called := pushFixture(t, "not signed, and never looked at", false)
	run := func(measure string, apply bool) *PushResult {
		o := opts
		o.Measure, o.Apply = measure, apply
		res, code, err := Push(t.Context(), cfg, o)
		if err != nil || code != 0 || res.Applied != apply || res.Measure != measure {
			t.Fatalf("%s: exit %d, %v, %+v", measure, code, err, res)
		}
		return res
	}
	run("on", false)
	if _, err := os.Stat(called); err == nil {
		t.Error("the dry run called ssh")
	}
	run("on", true)
	fi, err := os.Stat(measureFile(remote))
	must(t, err)
	if fi.Mode().Perm()&0o077 != 0 || time.Since(fi.ModTime()) < useOnBattery {
		t.Errorf("%s %s", fi.Mode(), fi.ModTime())
	}
	must(t, os.MkdirAll(filepath.Join(stateDir(remote), "use"), 0o700))
	must(t, os.Chtimes(measureFile(remote), now, now))
	run("on", true)
	if fi, _ := os.Stat(measureFile(remote)); !fi.ModTime().Equal(now) {
		t.Error("a second on forgot the last sample")
	}
	res := run("off", true)
	if es, _ := os.ReadDir(stateDir(remote)); len(es) != 1 || es[0].Name() != "use" || !strings.Contains(strings.Join(res.Steps, " "), "rm -r ~/.local/state/minihost/use") {
		t.Errorf("%v %q", es, res.Steps)
	}
	run("off", true) // twice is no fault
	if _, err := os.Stat(filepath.Join(remote, ".local", "bin")); err == nil {
		t.Error("it copied the CLI")
	}
	for id, code := range map[string]int{"build-mini": 3, "work-gateway": 3, "mini": 3, "air": 2} {
		o := opts
		o.NodeID, o.Measure, o.Apply = id, map[bool]string{true: "maybe", false: "on"}[id == "air"], true
		if _, got, err := Push(t.Context(), cfg, o); err == nil || got != code {
			t.Errorf("%s: exit %d", id, got)
		}
	}
}
