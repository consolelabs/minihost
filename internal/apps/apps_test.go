package apps

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/probe"
	_ "github.com/consolelabs/minihost/internal/testenv"
	"github.com/consolelabs/minihost/internal/things"
	"github.com/consolelabs/minihost/internal/things/ports"
)

const homeDir = "/Users/noa"

// fakeMac answers from testdata. broken names a command that fails, hang one that never ends.
type fakeMac struct {
	probe.CmdRunner // nil: nothing else may be asked
	t               *testing.T
	broken, hang    string
	change          func(command, out string) string
}

func (f fakeMac) Run(_ context.Context, name string, args ...string) probe.CmdResult {
	if err := probe.CheckReadOnlyCmd("", false, name, args); err != nil {
		f.t.Errorf("%s changes something: %v", name, err)
	}
	line := name + " " + strings.Join(args, " ")
	what, out := "", ""
	switch {
	case strings.Contains(line, "/bin/ps "):
		what, out = "ps", f.data("ps.txt")
	case strings.Contains(line, "lsof -nP -iTCP"):
		what, out = "lsof", f.data("lsof.txt")
	case strings.Contains(line, "-d cwd"):
		what = "cwd"
		if !strings.Contains(line, " -p 722,730,743 ") {
			f.t.Errorf("lsof is asked for more than the servers: %s", line)
		}
		out = f.data("cwd.txt")
	case line == "/bin/launchctl list":
		what, out = "launchctl", f.data("launchctl.txt")
	case strings.Contains(line, "sysctl hw.memsize kern.boottime"):
		what, out = "sysctl", "hw.memsize: 68719476736\nkern.boottime: { sec = 1798000000, usec = 1 } Tue Dec 22 08:00:00 2026\n"
	case name == "/usr/bin/vm_stat":
		what, out = "vm_stat", f.data("vm_stat.txt")
	case strings.HasPrefix(line, "/bin/df -k"):
		what, out = "df", "Filesystem 1024-blocks Used Available Capacity iused ifree %iused Mounted on\n/dev/disk3s5 1000 700 120 86% 1 1 0% /System/Volumes/Data\n"
	default:
		f.t.Errorf("nobody expects %s", line)
	}
	if what != "" && f.hang == what {
		select {} // does not listen to its context
	} else if what != "" && f.broken == what {
		return probe.CmdResult{ExitCode: 2, Err: errors.New("SECRET " + line)}
	} else if f.change != nil {
		out = f.change(what, out)
	}
	return probe.CmdResult{Stdout: out}
}

func (f fakeMac) data(name string) string {
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		f.t.Error(err)
	}
	return string(b)
}

func (f fakeMac) ReadFile(path string) ([]byte, error) {
	if strings.Contains(path, "/Downloads/") {
		f.t.Errorf("nobody may read %s", path)
	}
	switch path {
	case "/caddy", "/tunnel":
		if f.broken == "files" {
			return nil, fs.ErrPermission
		}
		return []byte(f.data(map[string]string{"/caddy": "Caddyfile", "/tunnel": "config.yml"}[path])), nil
	case "/Applications/Photo Box.app/Contents/Info.plist":
		return []byte("<plist><dict><key>CFBundleIdentifier</key>\n\t<string>com.example.photobox</string></dict></plist>"), nil
	}
	return nil, fs.ErrNotExist
}

func (fakeMac) ReadDir(dir string) ([]fs.DirEntry, error) {
	if dir != "/Library/LaunchDaemons" {
		return nil, fs.ErrNotExist
	}
	return []fs.DirEntry{file("so.console.watchkeeper.plist"), file("com.noa.off.plist")}, nil
}

func (f fakeMac) Stat(path string) (probe.PathStat, error) {
	if !strings.HasPrefix(path, homeDir+"/") || strings.HasPrefix(path, homeDir+"/Documents") || filepath.Dir(path) == homeDir {
		f.t.Errorf("nobody may look at %s", path)
	}
	return probe.PathStat{Exists: path == homeDir+"/Code/storefront/package.json"}, nil
}

func (f fakeMac) ReadJob(_ context.Context, target string) (probe.JobFacts, error) {
	if f.broken == "root" {
		return probe.JobFacts{}, errors.New("SECRET")
	} else if target == "system/so.console.watchkeeper" {
		return probe.JobFacts{Runs: 1, PID: 530}, nil
	}
	return probe.JobFacts{}, probe.ErrJobNotLoaded
}

type file string

func (f file) Name() string             { return string(f) }
func (file) IsDir() bool                { return false }
func (file) Type() fs.FileMode          { return 0 }
func (file) Info() (fs.FileInfo, error) { return nil, fs.ErrNotExist }

func look(t *testing.T, f fakeMac) Report {
	t.Helper()
	f.t = t
	rep := Collect(context.Background(), Options{Runner: f, Home: homeDir, Cores: 14, Self: 990, Ports: ports.Reader{Caddyfile: "/caddy", Cloudflared: "/tunnel"},
		Now: func() time.Time { return time.Date(2026, 12, 23, 7, 50, 0, 5, time.UTC) }, Titles: []config.ServiceSpec{{Name: "watchkeeper", Title: "Night watch"}}})
	seen := map[string]bool{}
	for _, a := range rep.Apps {
		if seen[a.ID] || a.ID == "" || a.Name == "" || !slices.Contains([]string{"app", "service", "dev", "system"}, a.Kind) || a.Started.IsZero() || len(a.Processes) == 0 {
			t.Errorf("a row that no view can show: %+v", a)
		}
		seen[a.ID] = true
	}
	text, err := json.Marshal(rep)
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"SECRET", "/Users", "/opt", "/Applications", "null"} {
		if strings.Contains(string(text), private) {
			t.Errorf("%q came out: %s", private, text)
		}
	}
	// Noa stands in the labels of the jobs and in the web addresses, and nowhere else.
	if rest := strings.NewReplacer("com.noa.", "", ".noa.home", "").Replace(string(text)); strings.Contains(rest, "noa") {
		t.Errorf("the name of the user came out: %s", rest)
	}
	return rep
}

// lines gives one line for each app.
func lines(rep Report) (out []string) {
	for _, a := range rep.Apps {
		var names, open []string
		for _, p := range a.Processes {
			names = append(names, p.Name)
		}
		for _, p := range a.Ports {
			open = append(open, fmt.Sprintf("%d %s %s", p.Port, p.Scope, p.Address))
		}
		out = append(out, fmt.Sprintf("%s = %s, %s: %s; ports [%s], jobs %v, sites %v, folder %q, guesses %v", a.ID, a.Name, a.Kind, strings.Join(names, ", "), strings.Join(open, ", "), a.Jobs, a.Sites, a.Folder, a.Guesses))
	}
	return out
}

func TestEachProgramStandsInItsApp(t *testing.T) {
	rep := look(t, fakeMac{})
	want := []string{
		`program:ollama = Ollama, service: ollama; ports [11434 home *], jobs [], sites [], folder "", guesses [name]`,
		// The whole tree of a job, also behind a second shell.
		`job:user:com.noa.photos = Photos, service: photos-server, photos-worker, thumbnailer, bash, bash; ports [2342 local 127.0.0.1], jobs [user:com.noa.photos], sites [photos.noa.home pictures.example.com], folder "", guesses [name]`,
		`dev:~/Code/storefront = storefront, dev: next-server, npm, esbuild, sh; ports [3000 local 127.0.0.1], jobs [], sites [shop.noa.home], folder "~/Code/storefront", guesses [folder name]`,
		// Helpers in the bundle, one that launchd started, and a program that lies elsewhere.
		`app:com.example.photobox = Photo Box, app: Photo Box, Photo Box Helper, sync, Import, exiftool; ports [], jobs [user:com.example.photobox.import], sites [], folder "", guesses []`,
		// The app runs one server itself. A shell in it started the other one, and that is a project.
		`app:Editor = Editor, app: Editor, node, zsh; ports [4001 local 127.0.0.1], jobs [], sites [], folder "", guesses []`,
		`system:macos = macOS, system: WindowServer, Terminal, launchd, cfprefsd, sshd-session, less, zsh, zsh, autofsd, login, login; ports [7000 local 127.0.0.1], jobs [], sites [], folder "", guesses []`,
		// Its file is named after its version, and a person started it in iTerm.
		`program:bigtool = Bigtool, service: bigtool; ports [], jobs [], sites [], folder "", guesses [name]`,
		// Its parent is younger: the number was used again.
		`program:older-than-its-parent = Older than its parent, service: older-than-its-parent; ports [], jobs [], sites [], folder "", guesses [name]`,
		`program:opened-by-iterm = Opened by iterm, service: opened-by-iterm; ports [], jobs [], sites [], folder "", guesses [name]`,
		// It has a terminal of its own in the editor, also without a shell.
		`program:monitor = Monitor, service: monitor; ports [], jobs [], sites [], folder "", guesses [name]`,
		`app:iTerm = iTerm, app: iTerm2; ports [], jobs [], sites [], folder "", guesses []`,
		// macOS would ask the person before its id can be read.
		`app:Trial = Trial, app: Trial; ports [], jobs [], sites [], folder "", guesses []`,
		`dev:~/Documents/shop = shop, dev: node; ports [4000 local 127.0.0.1], jobs [], sites [], folder "~/Documents/shop", guesses [folder name]`,
		`job:user:homebrew.mxcl.postgresql@17 = Postgres, service: postgres, postgres; ports [5432 local 127.0.0.1], jobs [user:homebrew.mxcl.postgresql@17], sites [], folder "", guesses [name]`,
		`job:user:homebrew.mxcl.caddy = Caddy, service: caddy; ports [443 home *, 2019 local 127.0.0.1], jobs [user:homebrew.mxcl.caddy], sites [], folder "", guesses [name]`,
		// It listens, and it works outside the home folder.
		`program:Python = Python, service: Python; ports [8000 home 192.0.2.7], jobs [], sites [], folder "", guesses [name]`,
		`job:root:so.console.watchkeeper = Night watch, service: watchkeeper; ports [], jobs [root:so.console.watchkeeper], sites [], folder "", guesses []`,
		// launchd is the parent of an orphan, and no app.
		`program:redis-server = Redis, service: redis-server; ports [6379 home *], jobs [], sites [], folder "", guesses [name]`,
		// A tool of macOS, but the port is from a person.
		`program:ssh = Ssh, service: ssh; ports [8022 local 127.0.0.1], jobs [], sites [], folder "", guesses [name]`,
	}
	if got := lines(rep); !slices.Equal(got, want) {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	photos := rep.Apps[1]
	if photos.CPU != 4 || photos.Memory != 1906<<20 || photos.Processes[0].CPU != 3 || photos.Started.Format(time.RFC3339) != "2026-12-22T08:01:00Z" {
		t.Errorf("%+v", photos)
	}
	m, _ := json.Marshal(rep.Machine)
	if string(m) != `{"cpu_pct":12.1,"memory_used_bytes":58561396736,"memory_total_bytes":68719476736,"uptime_s":12200,"disk_used_pct":88,"cores":14}` {
		t.Errorf("machine: %s", m)
	}
	var gaps []string
	for _, g := range rep.Gaps {
		gaps = append(gaps, g.What)
	}
	if got := strings.Join(gaps, "; "); got != "1 smaller program; ports of other users and of macOS; what answers behind off.example.com" {
		t.Errorf("gaps: %s", got)
	}
}

func TestTheAnswerIsStable(t *testing.T) {
	first, _ := json.Marshal(look(t, fakeMac{}))
	for range 20 {
		if next, _ := json.Marshal(look(t, fakeMac{})); !bytes.Equal(first, next) {
			t.Fatalf("got:\n%s\nthen:\n%s", first, next)
		}
	}
}

// A source that fails costs only what it knows.
func TestAFailedSourceIsAGap(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ gap, gone string }{
		"ps":        {"the programs that run", `"processes"`},
		"lsof":      {"some ports of this user", `"port":`},
		"launchctl": {"the jobs of this user", `"user:com.noa.photos"`},
		"root":      {"some jobs of the whole Mac", `"root:`},
		"files":     {"the Caddyfile", `"photos.noa.home"`},
		"cwd":       {"the folders of dev servers", `"folder":`},
		"sysctl":    {"the memory of this Mac and when it started", `"uptime_s"`},
		"vm_stat":   {"the memory in use", `"memory_used_bytes"`},
		"df":        {"the space on the disk", `"disk_used_pct"`},
	} {
		for _, f := range []fakeMac{{broken: name}, {hang: name}} {
			if f.hang == "root" || f.hang == "files" {
				continue // only commands hang here
			}
			t.Run(fmt.Sprintf("%s broken=%v", name, f.broken != ""), func(t *testing.T) {
				t.Parallel()
				rep := look(t, f)
				text, _ := json.Marshal(rep)
				if strings.Contains(string(text), c.gone) || !strings.Contains(string(text), `"what":"`+c.gap+`"`) {
					t.Errorf("%s", text)
				}
				if want := name != "ps"; len(rep.Apps) > 5 != want || !strings.Contains(string(text), `"cores":14`) {
					t.Errorf("%d apps", len(rep.Apps))
				}
			})
		}
	}
}

func TestTwoAppsBehindOneAddressAreAGuess(t *testing.T) {
	rep := look(t, fakeMac{change: func(what, out string) string {
		if what == "lsof" {
			out += "p520\nccaddy\nf9\nn[::1]:2342\nTST=LISTEN\n"
		}
		return out
	}})
	for _, a := range rep.Apps {
		if strings.HasSuffix(a.ID, "caddy") || a.Name == "Photos" {
			if !slices.Contains(a.Sites, "photos.noa.home") || !slices.Contains(a.Guesses, "sites") {
				t.Errorf("%+v", a)
			}
		}
	}
}

func TestALongListSaysWhatItLeavesOut(t *testing.T) {
	rep := look(t, fakeMac{change: func(what, out string) string {
		if what == "ps" {
			for i := range 100 {
				out += fmt.Sprintf("%d 1 501 ?? 0.0 900000 Tue Dec 22 10:00:00 2026     /opt/homebrew/bin/tool-%d\n", 2000+i, i)
			}
			for i := range 30 {
				out += fmt.Sprintf("%d 600 501 ?? 0.0 100 Tue Dec 22 10:00:00 2026     /opt/homebrew/bin/part\n", 3000+i)
			}
		}
		return out
	}})
	text := strings.Join(lines(rep), "\n")
	if len(rep.Apps) != maxApps || !strings.Contains(text, "program:redis-server") {
		t.Errorf("%d apps, and the small one with a port stays:\n%s", len(rep.Apps), text)
	}
	if !slices.ContainsFunc(rep.Gaps, func(g things.Gap) bool { return g.What == "60 smaller programs" }) {
		t.Errorf("%+v", rep.Gaps)
	}
	for _, a := range rep.Apps {
		if a.ID == "app:com.example.photobox" && (len(a.Processes) != maxProcesses || a.More != 15) {
			t.Errorf("%d and %d more", len(a.Processes), a.More)
		}
	}
}

func TestTheProjectOfAServer(t *testing.T) {
	o := Options{Runner: fakeMac{t: t}, Home: homeDir}
	for dir, want := range map[string]string{
		homeDir + "/Code/storefront/app/api": homeDir + "/Code/storefront",
		homeDir + "/Code/notes":              "",
		homeDir:                              "",
		"/opt/elsewhere":                     "",
		homeDir + "-2/Code/storefront":       "",
		homeDir + "/.local/share/tool":       "",
		homeDir + "/Library/Tool":            "",
		homeDir + "/Documents/shop":          homeDir + "/Documents/shop", // macOS would ask the person
		homeDir + "/Documents":               "",
	} {
		if got := o.project(dir); got != want {
			t.Errorf("%s: %q, want %q", dir, got, want)
		}
	}
}

func TestNames(t *testing.T) {
	for key, want := range map[string]string{
		"job:user:com.noa.site-chat": "Site chat", "job:user:com.noa.photos.server": "Photos server", "job:user:com.example.tool.0123456789abcdef": "Tool",
		"job:user:homebrew.mxcl.redis": "Redis", "job:root:0123456789abcdef": "0123456789abcdef", "program:simulator": "iOS Simulator", "program:": "A program without a name",
	} {
		if got := (Options{}).row(key, nil).Name; got != want {
			t.Errorf("%s: %q, want %q", key, got, want)
		}
	}
}

// The app is written against this sample, so it has the same fields and the same order.
func TestTheSampleOfTheApp(t *testing.T) {
	b, err := os.ReadFile("../../app/Tests/MiniHostCoreTests/Fixtures/apps.json")
	if err != nil {
		t.Fatal(err)
	}
	var rep Report
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&rep); err != nil {
		t.Fatal(err)
	}
	again, _ := json.Marshal(rep)
	var flat bytes.Buffer
	if err := json.Compact(&flat, b); err != nil || flat.String() != string(again) {
		t.Errorf("the command would write it in another way:\n%s\n%s", flat.String(), again)
	}
	if len(rep.Apps) != 9 || !slices.IsSortedFunc(rep.Apps, func(a, b App) int { return int(b.Memory - a.Memory) }) {
		t.Errorf("%d apps, the biggest first", len(rep.Apps))
	}
	for _, a := range rep.Apps {
		memory := int64(0)
		for _, p := range a.Processes {
			memory += p.Memory
		}
		if memory != a.Memory {
			t.Errorf("%s: its programs have %d of %d", a.Name, memory, a.Memory)
		}
	}
}
