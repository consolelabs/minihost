package copies

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/probe"
	_ "github.com/consolelabs/minihost/internal/testenv"
	"github.com/consolelabs/minihost/internal/things"
)

const logPath, testPath = "/Users/noa/Library/Logs/restic.log", "/Users/noa/tests.md"

var now = time.Date(2026, 12, 24, 0, 7, 0, 0, time.FixedZone("CET", 3600))

// The Mac of the tests stands at +01:00, whatever zone the test runs in.
func TestMain(m *testing.M) {
	time.Local = now.Location()
	os.Exit(m.Run())
}

func data(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// home is a fake Mac. A test changes one answer; hang names what never answers.
type home struct {
	cmds  map[string]probe.CmdResult
	files map[string]string
	hang  string
	mu    sync.Mutex
	left  map[string]time.Duration // time that each command got
}

func goodHome(t *testing.T) *home {
	return &home{
		cmds: map[string]probe.CmdResult{
			"/usr/bin/tmutil destinationinfo":           {Stdout: data(t, "destinationinfo.txt")},
			"/usr/bin/tmutil latestbackup":              {Stdout: data(t, "latestbackup.txt")},
			"/opt/homebrew/bin/brew outdated --json=v2": {Stdout: data(t, "brew.json")},
			"/usr/sbin/softwareupdate -l --no-scan":     {Stdout: data(t, "softwareupdate.txt")},
			"/usr/bin/sw_vers -productVersion":          {Stdout: "27.3\n"},
		},
		files: map[string]string{logPath: data(t, "restic.log"), testPath: data(t, "tests.md")},
		left:  map[string]time.Duration{},
	}
}

func (h *home) env() things.Env {
	return things.Env{Home: "/Users/noa", Now: func() time.Time { return now },
		Run: func(ctx context.Context, name string, args ...string) probe.CmdResult {
			key := name + " " + strings.Join(args, " ")
			end, _ := ctx.Deadline()
			h.mu.Lock()
			h.left[key] = time.Until(end)
			h.mu.Unlock()
			if h.hang != "" && strings.Contains(key, h.hang) {
				select {} // does not even listen to ctx
			}
			if r, ok := h.cmds[key]; ok {
				return r
			}
			return probe.CmdResult{ExitCode: 2, Err: fs.ErrNotExist}
		},
		File: func(path string) ([]byte, error) {
			if h.hang != "" && strings.Contains(path, h.hang) {
				select {}
			}
			if s, ok := h.files[path]; ok {
				return []byte(s), nil
			}
			return nil, &fs.PathError{Op: "open", Path: path, Err: fs.ErrNotExist}
		}}
}

var reader = Reader{This: "machine:mini", Copies: []Copy{{Place: Far, Log: logPath, Test: testPath}}}

func read(t *testing.T, r Reader, h *home) things.Result {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	if h.hang != "" {
		ctx, cancel = context.WithTimeout(context.Background(), 200*time.Millisecond)
	}
	defer cancel()
	res, err := r.Read(ctx, h.env())
	if err != nil {
		t.Fatal(err)
	}
	if err := res.Check(); err != nil {
		t.Fatal(err)
	}
	return res
}

// flat is "id name" to "value sure", easy to compare.
func flat(res things.Result) map[string]string {
	m := map[string]string{}
	for _, t := range res.Things {
		for _, f := range t.Facts {
			m[t.ID+" "+f.Name] = string(f.Value) + " " + string(f.Sure)
		}
	}
	return m
}

func looks(res things.Result) (all string) {
	for _, t := range res.Things {
		for _, f := range t.Facts {
			if f.Look != "" {
				all += f.Name + ": " + f.Look + "\n"
			}
		}
	}
	return all
}

func gaps(res things.Result) (all string) {
	for _, g := range res.Gaps {
		all += g.What + ": " + g.Why + " [" + g.Right + "]\n"
	}
	return all
}

func TestGood(t *testing.T) {
	h := goodHome(t)
	res := read(t, reader, h)
	want := map[string]string{
		"copy:machine:mini:itself machine":   `"machine:mini" told`,
		"copy:machine:mini:itself place":     `"itself" guess`,
		"copy:machine:mini:itself last_good": `"2026-12-23T10:22:21+01:00" read`,
		"copy:machine:mini:far machine":      `"machine:mini" told`,
		"copy:machine:mini:far place":        `"far" told`,
		"copy:machine:mini:far last_good":    `"2026-12-23T04:04:12+01:00" read`,
		"copy:machine:mini:far tested":       `true read`,
	}
	for _, u := range [][4]string{
		{"brew:age", "1.3.2", "1.4.0", "read_first"}, {"brew:caddy", "2.11.3", "2.11.4", "safe"},
		{"brew:ffmpeg", "8.0_1", "8.0_2", "safe"}, {"cask:docker-desktop", "4.50.0,209931", "4.50.0,210443", "safe"},
		{"macos:macOS Tahoe 27.4-26E12", "27.3", "27.4", "restart"},
	} {
		want["update:"+u[0]+" from"], want["update:"+u[0]+" to"] = `"`+u[1]+`" read`, `"`+u[2]+`" read`
		want["update:"+u[0]+" group"] = `"` + u[3] + `" guess`
	}
	tools := "update:macos:Command Line Tools for Xcode 27.1-27.1 "
	want[tools+"to"], want[tools+"group"] = `"27.1" read`, `"read_first" guess`
	if got := flat(res); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
	if looks(res) != "" {
		t.Errorf("nothing needs a look: %s", looks(res))
	}
	if g := gaps(res); !strings.Contains(g, "Pinned in Homebrew: 1:") || len(res.Gaps) != 5 {
		t.Errorf("want the pinned one, the images and the age of both lists: %s", g)
	}
	for _, th := range res.Things {
		for _, f := range th.Facts {
			if f.MaxAge != map[bool]time.Duration{true: 90 * day, false: day}[f.Name == "tested"] {
				t.Errorf("%s: max age %s", f.Name, f.MaxAge)
			}
		}
	}
	if b, _ := json.Marshal(res); strings.Contains(string(b), "/Users/") || strings.Contains(string(b), "Volumes") {
		t.Errorf("a path names a person or a disk: %s", b)
	}
	if len(h.left) != 5 {
		t.Errorf("commands: %v", h.left)
	}
	for _, chain := range [][]string{{"tmutil destinationinfo", "tmutil latestbackup"}, {"brew outdated"}, {"softwareupdate", "sw_vers"}} {
		sum := time.Duration(0)
		for key, d := range h.left {
			for _, part := range chain {
				if strings.Contains(key, part) {
					sum += d
				}
			}
		}
		if sum <= 0 || sum >= 40*time.Second {
			t.Errorf("%v may take %s, the reader has 40s", chain, sum)
		}
	}
}

func TestNothingFound(t *testing.T) {
	h := goodHome(t)
	h.cmds["/usr/bin/tmutil destinationinfo"] = probe.CmdResult{Stderr: "tmutil: No destinations configured.\n", ExitCode: 1}
	h.cmds["/opt/homebrew/bin/brew outdated --json=v2"] = probe.CmdResult{Stdout: `{"formulae":[],"casks":[]}`}
	h.cmds["/usr/sbin/softwareupdate -l --no-scan"] = probe.CmdResult{Stderr: "No new software available.\n"}
	if res := read(t, Reader{}, h); len(res.Things) != 0 || len(res.Gaps) != 5 {
		t.Errorf("things %v, gaps %s", res.Things, gaps(res))
	}
}

// One source is broken at a time. All others must stay.
func TestOneSourceFails(t *testing.T) {
	const tm, last = "/usr/bin/tmutil destinationinfo", "/usr/bin/tmutil latestbackup"
	const brew, mac = "/opt/homebrew/bin/brew outdated --json=v2", "/usr/sbin/softwareupdate -l --no-scan"
	secret := "smb://an:hunter2@nas an@example.com"
	for _, c := range []struct {
		name, cmd string
		res       probe.CmdResult
		gone      string // facts that start so are gone, no others
		gap       string
	}{
		{"tmutil fails", tm, probe.CmdResult{ExitCode: 1, Stderr: secret}, "copy:machine:mini:itself", "Time Machine: It ended with error 1 []"},
		{"tmutil is cut", tm, probe.CmdResult{Stdout: "====\nName   : t"}, "copy:machine:mini:itself", "Time Machine: The answer was cut or broken []"},
		{"no full disk access", last, probe.CmdResult{ExitCode: 80, Stderr: "tmutil: latestbackup requires Full Disk Access privileges."},
			"copy:machine:mini:itself last_good", "Full Disk Access [Full Disk Access]"},
		{"no backup yet", last, probe.CmdResult{Stdout: "\n"}, "copy:machine:mini:itself last_good", "macOS named no backup"},
		{"backup is not done", last, probe.CmdResult{Stdout: "/V/2026-12-23-102221.inprogress"}, "copy:machine:mini:itself last_good", "macOS named no backup"},
		{"backup in the future", last, probe.CmdResult{Stdout: "/V/2027-12-23-102221.backup"}, "copy:machine:mini:itself last_good", "cannot be right"},
		{"no brew", brew, probe.CmdResult{ExitCode: 2, Err: fs.ErrNotExist}, "update:brew,update:cask", "Homebrew: The program is not on this Mac"},
		{"brew is refused", brew, probe.CmdResult{ExitCode: 2, Err: errors.New(secret)}, "update:brew,update:cask", "Homebrew: The program could not be started"},
		{"brew is cut", brew, probe.CmdResult{Stdout: data(t, "brew.json")[:200]}, "update:brew,update:cask", "Homebrew: The answer was cut or broken"},
		{"brew says something else", brew, probe.CmdResult{Stdout: "{}"}, "update:brew,update:cask", "Homebrew: The answer was cut or broken"},
		{"macOS is cut", mac, probe.CmdResult{Stdout: "Finding\n* Label: macOS Tahoe 27.4-26E12\n\tTit"}, "update:macos", "macOS updates that could not be read: 1"},
		{"macOS says nothing", mac, probe.CmdResult{}, "update:macos", "Updates of macOS: The answer was cut"},
		{"macOS says too much", mac, probe.CmdResult{Stdout: data(t, "softwareupdate.txt") + strings.Repeat("x", 5<<20)}, "update:macos", "Updates of macOS: The answer is too big"},
		{"half a version", "/usr/bin/sw_vers -productVersion", probe.CmdResult{ExitCode: 1, Stdout: "27\n"}, "update:macos:macOS Tahoe 27.4-26E12 from", "Version of macOS now"},
		{"no version", "/usr/bin/sw_vers -productVersion", probe.CmdResult{ExitCode: 1}, "update:macos:macOS Tahoe 27.4-26E12 from", "Version of macOS now"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := goodHome(t)
			want := flat(read(t, reader, h))
			for key := range want {
				for _, p := range strings.Split(c.gone, ",") {
					if strings.HasPrefix(key, p) {
						delete(want, key)
					}
				}
			}
			h.cmds[c.cmd] = c.res
			res := read(t, reader, h)
			if got := flat(res); !reflect.DeepEqual(got, want) {
				t.Errorf("got  %v\nwant %v", got, want)
			}
			if !strings.Contains(gaps(res), c.gap) {
				t.Errorf("no gap %q in: %s", c.gap, gaps(res))
			}
			if b, _ := json.Marshal(res); strings.Contains(string(b), "hunter2") || strings.Contains(string(b), "example.com") {
				t.Errorf("a secret came through: %s", b)
			}
		})
	}
}

func TestHangCostsOnlyItself(t *testing.T) {
	for hang, gone := range map[string]string{"destinationinfo": "itself place", "latestbackup": "itself last_good",
		"brew": "brew:age to", "softwareupdate": "27.4-26E12 to", "sw_vers": "27.4-26E12 from", "restic.log": "far last_good", "tests.md": "far tested"} {
		h := goodHome(t)
		h.hang = hang
		start := time.Now()
		res := read(t, reader, h)
		if took := time.Since(start); took > 5*time.Second {
			t.Errorf("%s: took %s", hang, took)
		}
		all := []string{"itself place", "itself last_good", "brew:age to", "27.4-26E12 to", "27.4-26E12 from", "far place", "far last_good", "far tested"}
		for _, fact := range all {
			has := false
			for key := range flat(res) {
				has = has || strings.HasSuffix(key, fact)
			}
			own := fact == gone || hang == "destinationinfo" && fact == "itself last_good" || hang == "softwareupdate" && fact == "27.4-26E12 from"
			// Both files of one copy share the short time of this test.
			if hang == "restic.log" && fact == "far tested" {
				continue
			}
			if has == own {
				t.Errorf("%s hangs: %s there=%v", hang, fact, has)
			}
		}
		if g := gaps(res); !strings.Contains(g, "not answer in time") {
			t.Errorf("%s hangs and no gap says so: %s", hang, gaps(res))
		}
	}
}

func TestReadLog(t *testing.T) {
	ok := "[2026-12-20T04:00:00+0100] OK snapshot=ab added=1 MiB duration=9s backup_rc=0 pre_failed=0\n"
	for _, c := range []struct{ name, log, good, look, gap string }{
		{"old", ok, "2026-12-20T04:00:00+01:00", "last_good: The last good copy is 3 days old. Check", ""},
		{"json, and a try does not count", data(t, "restic.json"), "2026-12-21T01:02:03Z", "complete: The last copy left something out", ""},
		{"stale dump", strings.Replace(ok, "pre_failed=0", "pre_failed=1", 1), "2026-12-20T04:00:00+01:00", "complete:", ""},
		{"failed after a good one", ok + "[2026-12-23T04:00:00+0100] restic backup FAILED rc=1 after 3s\n", "2026-12-20T04:00:00+01:00", "last_failed: The last backup failed 20 hours ago.", ""},
		{"never good", "[2026-12-23T23:00:00+0100] FAIL: /Volumes/x not mounted\n", "", "last_failed: The last backup failed less than 2 hours ago.", ""},
		{"very long line", ok + strings.Repeat("ổ", 3<<20) + "\n" + strings.Replace(ok, "12-20", "12-23", 1), "2026-12-23T04:00:00+01:00", "", ""},
		{"cut at the end", ok + "[2026-12-23T04:00:00+0100] OK snapshot=cd added=1 M", "2026-12-20T04:00:00+01:00", "last_good:", ""},
		{"ahead", ok + strings.Replace(ok, "2026", "2027", 1), "2026-12-20T04:00:00+01:00", "last_good:", "ahead of the clock"},
		{"too big", ok + strings.Repeat("x", 65<<20), "", "", "Log of the backup restic: The file is too big"},
		{"empty", "", "", "", "No line in it says that a backup ended"},
		{"not a log", "\x00\xff{{{\n[[[]\n", "", "", "No line in it says that a backup ended"},
	} {
		h := goodHome(t)
		h.files[logPath] = c.log
		res := read(t, reader, h)
		got := strings.Trim(strings.TrimSuffix(flat(res)["copy:machine:mini:far last_good"], " read"), `"`)
		if got != c.good || !strings.Contains(looks(res), c.look) || c.look == "" && looks(res) != "" {
			t.Errorf("%s: got %q, looks %q", c.name, got, looks(res))
		}
		if !strings.Contains(gaps(res), c.gap) || c.gap == "" && len(res.Gaps) != 5 {
			t.Errorf("%s: gaps %s", c.name, gaps(res))
		}
	}
}

func TestReadTest(t *testing.T) {
	for text, want := range map[string]string{
		"2026-12-01 PASS\n2026-12-02 FAIL": "false read", "2026-12-02 FAIL\n2026-12-02 PASS": "false read",
		"2026-12-02 PASS\n2026-12-02 FAIL": "false read", "2026-12-01 FAIL\n2026-12-03 PASS": "true read",
		// The newest row counts, also when a person wrote more than one word.
		"2026-12-01 PASS\n2026-12-20 FAIL: wrong key":                          "false read",
		"2026-12-01 PASS\n| 2026-12-20 | One file | **FAIL** | |":              "false read",
		"2026-12-01 PASS\n| 2026-12-20 | One file | FAIL (wrong key) | |":      "false read",
		"2026-12-01 PASS\n- 2026-12-20 FAIL":                                   "false read",
		"2026-12-01 PASS\n**2026-12-20** FAILED":                               "false read",
		"2026-12-01 PASS\n2026-12-20T10:00 FAIL":                               "false read",
		"2026-12-01 FAIL\n| 2026-12-20 | One file | **PASS** | |":              "true read",
		"2026-12-20 PASS\n| 2026-12-01 | One file | did not open | |":          "true read",
		"2026-12-01 PASS\n| 2027-02-01 | planned | | |":                        "true read",
		"| PASS | it opened |\n| 2026-12-01 | One file | PASS |":               "true read",
		"2026-12-20 FAIL\n2026-12-20 did not finish":                           "false read",
		"2026-12-01 PASS\n| 2026-12-20 | One file | did not open | |":          "",
		"2026-12-01 PASS\n| 2026-12-20 | One file | PASS | FAIL on a folder |": "",
		"2026-12-01 PASS\n| 2026-12-20 | One file | PASS (one of three) | |":   "",
		"2026-12-20 PASS\n2026-12-20 did not finish":                           "",
		"2026-12-01 PASS\n2026-12-20":                                          "",
		"2026-12-01 PASS\n| 20 Dec 2026 | One file | FAIL | |":                 "",
		"2026-12-01 PASS\n20/12/2026 FAIL":                                     "",
		"2026-12-01 PASS\n2027-12-20 FAIL":                                     "",
		"2027-01-01 PASS":                                                      "", "| 2026-12-01 | a PASS in a text | |": "", "": "",
	} {
		h := goodHome(t)
		h.files[testPath] = text
		res := read(t, reader, h)
		if got := flat(res)["copy:machine:mini:far tested"]; got != want || (want == "") != strings.Contains(gaps(res), "Test of the backup") {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}

func TestTwoToolsAndEmpty(t *testing.T) {
	h := goodHome(t)
	h.files["/old"] = "[2026-12-01T04:00:00+0100] OK snapshot=ab added=1 duration=9s backup_rc=0 pre_failed=0"
	r := Reader{This: "machine:mini", Copies: []Copy{{Place: Itself, Name: "Ổ cứng", Log: "/old"}, {Machine: "machine:nas", Place: Far, Log: "/gone"}, {Place: "moon"}}}
	res := read(t, r, h)
	got := flat(res)
	if !strings.Contains(got["copy:machine:mini:itself last_good"], "12-23T10:22:21") || !strings.Contains(got["copy:machine:mini:itself ổ_cứng_last_good"], "12-01") {
		t.Errorf("the old one is hidden: %v", got)
	}
	if !strings.Contains(looks(res), "ổ_cứng_last_good: The last good copy is 22 days old") || !strings.Contains(gaps(res), "not itself, home or far") {
		t.Errorf("looks %s gaps %s", looks(res), gaps(res))
	}
	machines := []things.Thing{{ID: "machine:mini"}, {ID: "machine:nas"}}
	want := []Empty{{"machine:mini", Home, things.Told}, {"machine:mini", Far, things.Told}, {"machine:nas", Itself, things.Guess}, {"machine:nas", Home, things.Guess}}
	if e := r.Empty(res, machines); !reflect.DeepEqual(e, want) {
		t.Errorf("empty: %v", e)
	}
	h.cmds["/usr/bin/tmutil destinationinfo"] = probe.CmdResult{ExitCode: 1}
	want = []Empty{{"machine:mini", Itself, things.Guess}, {"machine:mini", Home, things.Guess}, {"machine:mini", Far, things.Told}}
	r.Copies = r.Copies[1:]
	if e := r.Empty(read(t, r, h), machines[:1]); !reflect.DeepEqual(e, want) {
		t.Errorf("Time Machine was not read: %v", e)
	}
	// Without a job in the settings nobody looked at home or far away.
	h.cmds["/usr/bin/tmutil destinationinfo"] = probe.CmdResult{Stderr: "tmutil: No destinations configured.\n", ExitCode: 1}
	r.Copies = nil
	res = read(t, r, h)
	want = []Empty{{"machine:mini", Itself, things.Told}, {"machine:mini", Home, things.Guess}, {"machine:mini", Far, things.Guess}}
	if e := r.Empty(res, machines[:1]); !reflect.DeepEqual(e, want) || !strings.Contains(gaps(res), "Other backup jobs: None is named in the settings. Add [[things.restic]] to minihost.toml") {
		t.Errorf("no job is named: %v %s", e, gaps(res))
	}
}

// NR-18: without a log of the laptop its places are "Not read", never "None".
func TestNoCopyOfTheLaptopIsNotRead(t *testing.T) {
	h, laptop := goodHome(t), []things.Thing{{ID: "machine:laptop"}}
	r := Reader{Copies: []Copy{{Place: Far, Log: logPath}}}
	res := read(t, r, h)
	want := []Empty{{"machine:laptop", Itself, things.Guess}, {"machine:laptop", Home, things.Guess}, {"machine:laptop", Far, things.Guess}}
	if e := r.Empty(res, laptop); !reflect.DeepEqual(e, want) || !strings.Contains(gaps(res), "Copies that other machines make by themselves") {
		t.Errorf("empty %v, gaps %s", e, gaps(res))
	}
	r.Copies = append(r.Copies, Copy{Machine: "machine:laptop", Place: Home, Log: logPath})
	res = read(t, r, h)
	if got := flat(res); got["copy:machine:laptop:home last_good"] == "" || got["copy:machine:this:home last_good"] != "" || got["copy:machine:this:far last_good"] == "" {
		t.Errorf("the copy stands at the wrong machine: %v", got)
	}
	if e := r.Empty(res, laptop); !reflect.DeepEqual(e, []Empty{want[0], want[2]}) {
		t.Errorf("empty: %v", e)
	}
}

func TestTwoPlacesOfTimeMachine(t *testing.T) {
	h := goodHome(t)
	h.cmds["/usr/bin/tmutil destinationinfo"] = probe.CmdResult{Stdout: "Kind          : Network\nURL           : smb://an@nas/tm\n====\nKind          : Local\n"}
	res := read(t, reader, h)
	got := flat(res)
	if got["copy:machine:mini:home place"] != `"home" guess` || got["copy:machine:mini:itself last_good"] != "" || !strings.Contains(gaps(res), "more than one place") {
		t.Errorf("%v %s", got, gaps(res))
	}
}

func TestGroup(t *testing.T) {
	for v, want := range map[string]string{
		"1.3.2 1.3.3": "safe", "1.3.2 1.4.0": "read_first", "1.3.2 2.0.0": "read_first", "1.9 1.10": "safe", "1.4 1.4.1": "safe",
		"1.4.9 1.5": "read_first", "8 9": "read_first", "1.4.0 1.4.0_1": "safe", "1.4.0_2 1.4.1": "safe", "1.4_1 2.0_1": "read_first",
		"1.4 1.3": "read_first", "1.4.1 1.4": "read_first", "1.10 1.9": "read_first", "3.5b 3.5a": "read_first", "1.3 1.3.0": "safe",
		"3,5.6 3,9.0": "read_first", "3,5.6 3,5.7": "safe", "3.5a 3.5b": "safe", "latest 2.0": "read_first", "HEAD-abc 1.0": "read_first", " 1.0": "read_first", "1.2.3 1.2.4-beta1": "read_first",
	} {
		from, to, _ := strings.Cut(v, " ")
		if got := group(from, to); got != want {
			t.Errorf("%q: %s, want %s", v, got, want)
		}
	}
}

// A broken brew entry is counted, the good ones stay.
func TestBrokenBrewEntry(t *testing.T) {
	h := goodHome(t)
	h.cmds["/opt/homebrew/bin/brew outdated --json=v2"] = probe.CmdResult{Stdout: `{"formulae":[{"name":7},{"name":"a","current_version":""},{"name":"b","installed_versions":[],"current_version":"2"},{"name":"b","current_version":"2"}],"casks":null}`}
	res := read(t, reader, h)
	if got := flat(res); got["update:brew:b to"] != `"2" read` || got["update:brew:b from"] != "" || !strings.Contains(gaps(res), "could not be read: 3") {
		t.Errorf("%v %s", got, gaps(res))
	}
}

// What a tool or a person wrote is cleaned before it is shown.
func TestCleanText(t *testing.T) {
	h := goodHome(t)
	long := strings.Repeat("ổ", 5000)
	h.cmds["/opt/homebrew/bin/brew outdated --json=v2"] = probe.CmdResult{Stdout: `{"formulae":[{"name":"a\u001b[31m\u202eb\n","installed_versions":["1.0\u0007"],"current_version":"1.1\u200f"},
		{"name":"` + long + `","current_version":"2"},{"name":"\u202e","current_version":"2"}],"casks":[]}`}
	h.cmds["/usr/sbin/softwareupdate -l --no-scan"] = probe.CmdResult{Stdout: "* Label: x\u202e\x1b-1\r\n\tTitle: 27.4, Version: 27.4\x07, Size: 1KiB\r\n"}
	h.files["/a\u202e\x1bb"] = h.files[logPath]
	res := read(t, Reader{This: "machine:mini", Copies: []Copy{{Place: Far, Name: "re\u202estic\x1b", Log: "/a\u202e\x1bb"}}}, h)
	got := flat(res)
	if got["update:brew:a[31mb to"] != `"1.1" read` || got["update:brew:a[31mb group"] != `"safe" guess` || got["update:macos:x-1 to"] != `"27.4" read` {
		t.Errorf("%v", got)
	}
	for _, th := range res.Things {
		text := th.ID + th.Name
		for _, f := range th.Facts {
			var v any
			_ = json.Unmarshal(f.Value, &v)
			text += f.Name + f.Source + fmt.Sprint(v)
		}
		if strings.ContainsAny(text, "\u202e\u200f\x1b\x07\n\r") || len([]rune(th.Name)) > 100 || th.Name == "" {
			t.Errorf("not clean: %q", text)
		}
	}
	if !strings.Contains(gaps(res), "Homebrew entries that could not be read: 1") {
		t.Errorf("the entry without a name is not counted: %s", gaps(res))
	}
}

// The time in the name of a backup is the time on the wall, also when the caller has a clock in UTC.
func TestClockInUTC(t *testing.T) {
	h := goodHome(t)
	env := h.env()
	env.Now = func() time.Time { return now.UTC() }
	res, err := reader.Read(context.Background(), env)
	if got := flat(res)["copy:machine:mini:itself last_good"]; err != nil || got != `"2026-12-23T10:22:21+01:00" read` {
		t.Errorf("%s %v", got, err)
	}
}

func TestDiskNamedLikeAnAnswer(t *testing.T) {
	h := goodHome(t)
	h.cmds["/usr/bin/tmutil destinationinfo"] = probe.CmdResult{Stdout: "Name          : No destinations configured\nKind          : Local\n"}
	if got := flat(read(t, reader, h)); got["copy:machine:mini:itself last_good"] == "" {
		t.Errorf("Time Machine is gone: %v", got)
	}
}

func TestThreeJobsWithOneName(t *testing.T) {
	h := goodHome(t)
	c := reader.Copies[0]
	res := read(t, Reader{Copies: []Copy{c, c, c}}, h)
	seen := map[string]int{}
	for _, f := range res.Things[0].Facts {
		seen[f.Name]++
	}
	if seen["last_good"] != 1 || seen["restic_last_good"] != 1 || seen["restic_2_last_good"] != 1 {
		t.Errorf("%v", seen)
	}
}

// Without settings, what is not on this Mac is not missing: no Homebrew and no containers give no gap.
func TestWhatIsNotHereIsNoGap(t *testing.T) {
	home := t.TempDir()
	env := things.Env{Home: home, Now: func() time.Time { return now }, File: os.ReadFile, Run: func(context.Context, string, ...string) probe.CmdResult {
		return probe.CmdResult{ExitCode: 2, Err: fs.ErrNotExist}
	}}
	read := func(r Reader) string {
		res, _ := r.Read(t.Context(), env)
		return gaps(res)
	}
	got := read(Reader{NoSettings: true})
	for _, word := range []string{"Homebrew", "container", "minihost.toml"} {
		if strings.Contains(got, word) {
			t.Errorf("%s in:\n%s", word, got)
		}
	}
	if err := os.Mkdir(filepath.Join(home, ".orbstack"), 0o700); err != nil {
		t.Fatal(err)
	}
	if got = read(Reader{NoSettings: true}); !strings.Contains(got, "New versions of container images") {
		t.Error(got)
	}
}
