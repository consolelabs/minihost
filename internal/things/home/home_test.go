package home

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/probe"
	_ "github.com/consolelabs/minihost/internal/testenv"
	"github.com/consolelabs/minihost/internal/things"
	"github.com/consolelabs/minihost/internal/things/copies"
	"github.com/consolelabs/minihost/internal/things/found"
	"github.com/consolelabs/minihost/internal/things/use"
)

func nothing(context.Context, string, ...string) probe.CmdResult {
	return probe.CmdResult{Err: os.ErrNotExist}
}

func TestOldDaysAreFoldedOnceADay(t *testing.T) {
	env := things.Env{Home: t.TempDir(), File: os.ReadFile, Now: time.Now, Run: nothing}
	dir := UseDir(env.Home)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	at := time.Now().AddDate(0, 0, -100)
	old := filepath.Join(dir, at.Format(time.DateOnly)+".jsonl")
	row := func(from string) string {
		return `{"from":` + from + `,"at":` + from + `,"disk":{"/":[1,2,3,4]}}` + "\n"
	}
	two := row(at.Format("20060102")) + row(at.Format("20060102"))
	for _, tc := range []struct {
		today bool
		lines int
	}{{true, 2}, {false, 1}} {
		today := filepath.Join(dir, use.FileOf(time.Now()))
		os.Remove(today)
		if tc.today {
			os.WriteFile(today, nil, 0o600)
		}
		os.WriteFile(old, []byte(two), 0o600)
		if res := Sample(t.Context(), env); res.Stored || res.Error != "" {
			t.Fatalf("%+v", res)
		}
		if b, _ := os.ReadFile(old); strings.Count(string(b), "\n") != tc.lines {
			t.Errorf("today %v: %q, want %d lines", tc.today, b, tc.lines)
		}
	}
}

func TestTextStaysShort(t *testing.T) {
	now := time.Now()
	fact := func(name string, v any) things.Fact {
		return things.Fact{Name: name, Value: things.Val(v), Sure: things.Read, Source: "x", At: now}
	}
	rep := Report{At: now, Things: []things.Thing{{ID: "port:1", Kind: "port", Name: "app", Facts: []things.Fact{fact("addresses", []string{"127.0.0.1", "::1"}), fact("port", 17223)}}}}
	for i := range 20 { // p0 to p19 with 0 to 19 seconds
		name := fmt.Sprintf("p%d", i)
		rep.Things = append(rep.Things, things.Thing{ID: "program:" + name, Kind: "program", Name: name, Facts: []things.Fact{fact("cpu_time_hour", i)}})
	}
	var b strings.Builder
	rep.Print(&b)
	text := b.String()
	if !strings.Contains(text, "  app: addresses 127.0.0.1 and ::1, port 17223\n") {
		t.Errorf("list: %s", text)
	}
	if n := strings.Count(text, "\n  p"); n != 15 || !strings.Contains(text, "Use over time\n  p19: ") || strings.Contains(text, " p4: ") || !strings.HasSuffix(text, "  5 more programs, --json shows all\n") {
		t.Errorf("%d programs: %s", n, text)
	}
}

// A restore test that failed stays true until a later one passes.
func TestFailedRestoreTestKeepsItsWarning(t *testing.T) {
	const failed = "! The last test of this copy failed, 120 days ago."
	day := func(ago int) string { return time.Now().AddDate(0, 0, -ago).Format(time.DateOnly) }
	for file, want := range map[string]bool{day(120) + " FAIL\n": true, day(120) + " FAIL\n" + day(100) + " PASS\n": false} {
		env := things.Env{Run: nothing, Now: time.Now, File: func(string) ([]byte, error) { return []byte(file), nil }}
		var b strings.Builder
		Collect(t.Context(), []string{"copies"}, time.Minute, func(ctx context.Context, _ string) (things.Result, error) {
			return copies.Reader{Copies: []copies.Copy{{Place: copies.Far, Log: "log", Test: "test"}}}.Read(ctx, env)
		}).Print(&b)
		if text := b.String(); strings.Contains(text, failed) != want || !strings.Contains(text, "tested") {
			t.Errorf("%q: %s", file, text)
		}
	}
}

func TestOldFactsRaiseNoWarning(t *testing.T) {
	fact := func(name string, age time.Duration) things.Fact {
		return things.Fact{Name: name, Value: things.Val(1), Sure: things.Read, Source: "x", At: time.Now().Add(-age), MaxAge: time.Hour, Look: name + " is bad."}
	}
	rep := Collect(t.Context(), []string{"use"}, time.Minute, func(context.Context, string) (things.Result, error) {
		return things.Result{Things: []things.Thing{{ID: "volume:x", Kind: "volume", Name: "x", Facts: []things.Fact{fact("disk_free", 2*time.Hour), fact("memory_room", 0), fact("other", 2*time.Hour)}}}}, nil
	})
	var b strings.Builder
	rep.Print(&b)
	if text := b.String(); strings.Contains(text, "disk_free is bad") || !strings.Contains(text, "disk free 1 (old)") || !strings.Contains(text, "! memory_room is bad. ! other is bad.") {
		t.Error(text)
	}
}

func TestPrintCleansEveryReader(t *testing.T) {
	const bad = "a\x1b[2J\n\r\u202eb\u2028c\u200f\u009b"
	rep := Report{Things: []things.Thing{{ID: "x", Kind: "port", Name: bad, Facts: []things.Fact{{Value: things.Val(bad), Look: bad}}}}, Gaps: []things.Gap{{What: bad, Why: bad}}}
	var b strings.Builder
	rep.Print(&b)
	if text := b.String(); strings.ContainsAny(text, "\x1b\r\u202e\u2028\u200f\u009b") || strings.Count(text, "a[2Jbc") != 5 || strings.Count(text, "\n") != 4 {
		t.Errorf("%q", text)
	}
}

func TestStoreOfFound(t *testing.T) {
	p := fileStore(filepath.Join(t.TempDir(), "new", "found.json"))
	if seen, err := p.Load(); err != nil || len(seen) != 0 {
		t.Fatal(seen, err)
	}
	want := found.Seen{ID: "machine:a", First: time.Unix(1, 0).UTC()}
	if err := p.Save(map[string]found.Seen{"a": want}); err != nil {
		t.Fatal(err)
	}
	if seen, err := p.Load(); err != nil || seen["a"] != want {
		t.Fatal(seen, err)
	}
	if fi, _ := os.Stat(string(p)); fi.Mode().Perm() != 0o600 {
		t.Error(fi.Mode())
	}
	os.WriteFile(string(p), []byte("{"), 0o600)
	if _, err := p.Load(); err == nil {
		t.Error("a broken store must not look empty, or Save would lose it")
	}
}

// The app draws the made-up home of Noa. Its samples are what the real readers say to the commands and files of testdata/noa.txt.
// After a change of a reader or of that file, write them again: MINIHOST_WRITE_SAMPLES=1 go test ./internal/things/home
func TestTheHomeOfNoaIsWhatTheReadersSay(t *testing.T) {
	zone, timer := time.Local, clock
	defer func() { time.Local, clock = zone, timer }()
	time.Local = time.UTC // macOS names a Time Machine backup in the zone of the Mac
	const samples = "../../../app/Tests/MiniHostCoreTests/Fixtures/noa/"
	morning, evening := time.Date(2026, 12, 23, 7, 50, 0, 0, time.UTC), time.Date(2026, 12, 23, 21, 40, 0, 0, time.UTC)
	wrote := []string{samples + "scenes.json"} // which answers belong together, only for the app
	for _, s := range []struct {
		file, parts string // parts of noa.txt that count besides "base"
		at          time.Time
	}{
		{"ports", "", morning}, {"ports.certificate", "certificate", morning}, {"ports.evening", "evening", evening},
		{"found", "", morning}, {"found.evening", "evening", evening}, {"found.new", "evening new", evening}, {"found.power", "power", evening},
		{"inside", "", morning}, {"inside.ups", "ups", morning}, {"inside.evening", "evening ups", evening}, {"inside.power", "power ups", evening},
		{"copies", "", morning}, {"copies.evening", "evening", evening}, {"copies.none", "no-copy", morning}, {"copies.real", "real", morning}, {"use", "", morning}, {"use.gap", "gap", morning}, {"use.none", "none", morning}, {"use.first-week", "first-week", evening}, {"use.month", "month", morning}, {"use.month-off", "month month-off", morning},
		{"found.hub", "evening hub", evening}, {"found.real", "hub real", morning}, {"inside.real", "ups real", morning}, {"ports.real", "real", morning}, {"machines", "", morning}, {"machines.evening", "evening", evening}, {"machines.cluster", "cluster", morning},
	} {
		n := &noa{T: t, at: s.at, dir: t.TempDir(), says: map[string]string{}, first: "base"}
		if s.file == "found.real" { // nothing of it is new
			n.first += " " + s.parts
		}
		n.load("base " + s.parts)
		reader, _, _ := strings.Cut(s.file, ".")
		clock = func() time.Time { return s.at }
		rep := Collect(t.Context(), []string{reader}, time.Minute, n.read)
		rep.Readers[0].MS = map[string]int64{"ports": 412, "found": 8240, "inside": 1130, "copies": 6350, "use": 190, "machines": 60}[reader] // about what a Mac needs
		if err := (things.Result{Reader: reader, At: rep.At, Things: rep.Things, Gaps: rep.Gaps}).Check(); err != nil || !rep.Readers[0].OK {
			t.Errorf("%s: %+v %v", s.file, rep.Readers, err)
		}
		b, _ := json.Marshal(rep)
		b = append(bytes.ReplaceAll(b, []byte(`{"id":`), []byte("\n  {\"id\":")), '\n')
		if reader == "found" { // see noa.txt
			b = bytes.ReplaceAll(b, []byte(`"127.0.0.1"`), []byte(`"192.0.2.1"`))
		}
		b = bytes.ReplaceAll(b, []byte("127.0.0.1:"+n.tls), []byte("127.0.0.1:443"))
		path := samples + s.file + ".json"
		wrote = append(wrote, path)
		if os.Getenv("MINIHOST_WRITE_SAMPLES") != "" {
			if err := os.WriteFile(path, b, 0o644); err != nil {
				t.Fatal(err)
			}
		} else if was, _ := os.ReadFile(path); !bytes.Equal(was, b) {
			t.Errorf("%s.json is not what the reader says now, see the comment of this test:\n%s", s.file, b)
		}
	}
	there, _ := filepath.Glob(samples + "*")
	if slices.Sort(wrote); !slices.Equal(there, wrote) {
		t.Errorf("samples that no reader made: %v, want %v", there, wrote)
	}
}

// noa is the Mac of Noa at one moment.
type noa struct {
	*testing.T
	at   time.Time
	dir  string            // the home folder
	says map[string]string // "$ command" or "< file", and what it gives
	tls  string            // the port where the sites answer in this test
	used map[string][4]int64

	first string // the parts of the first run
}

func (n *noa) load(parts string) {
	text, err := os.ReadFile("testdata/noa.txt")
	if err != nil {
		n.Fatal(err)
	}
	part, key := "", ""
	for _, line := range strings.SplitAfter(string(text), "\n") {
		if name, ok := strings.CutPrefix(line, "=== "); ok {
			part, key = strings.TrimSpace(name), ""
		} else if !slices.Contains(strings.Fields(parts), part) {
			continue
		} else if strings.HasPrefix(line, "$ ") || strings.HasPrefix(line, "< ") {
			key = strings.TrimSpace(line)
			n.says[key] = ""
		} else {
			n.says[key] += line
		}
	}
}

func (n *noa) env() things.Env {
	return things.Env{Home: n.dir, Now: func() time.Time { return n.at },
		Run: func(_ context.Context, name string, args ...string) probe.CmdResult {
			if name == "/bin/sh" { // command -v
				for key := range n.says {
					if strings.HasPrefix(key, "$ "+args[3]+" ") {
						return probe.CmdResult{Stdout: "/opt/homebrew/bin/" + args[3] + "\n"}
					}
				}
				return probe.CmdResult{ExitCode: 127}
			}
			out, ok := n.says[strings.TrimSpace(strings.ReplaceAll("$ "+filepath.Base(name)+" "+strings.Join(args, " "), n.dir, "~"))]
			if strings.HasSuffix(name, "/dns-sd") { // it never ends by itself
				return probe.CmdResult{Stdout: out, ExitCode: 2, Err: context.DeadlineExceeded}
			} else if !ok {
				return probe.CmdResult{ExitCode: 2, Err: exec.ErrNotFound}
			}
			return probe.CmdResult{Stdout: strings.ReplaceAll(out, " UID ", " "+strconv.Itoa(os.Geteuid())+" ")} // ps, for our own programs
		},
		File: func(path string) ([]byte, error) {
			key := "< " + strings.Replace(path, n.dir, "~", 1)
			for k := range n.says {
				if strings.HasPrefix(k, key+"/") {
					return nil, errors.New("it is a folder")
				}
			}
			if text, ok := n.says[key]; ok {
				return []byte(text), nil
			} else if strings.HasPrefix(path, n.dir) {
				return os.ReadFile(path) // what Mini Host stored
			}
			return nil, fs.ErrNotExist
		}}
}

func (n *noa) read(ctx context.Context, name string) (things.Result, error) {
	if name == "ports" {
		n.tls = n.sites()
		n.says["< ~/Caddyfile"] = strings.Replace(n.says["< ~/Caddyfile"], "https_port 443", "https_port "+n.tls, 1)
	}
	at := n.at
	settings := n.says["< settings"]
	if n.says["$ upsc garage-ups"] == "" {
		settings = strings.Replace(settings, `"garage-ups"`, `""`, 1)
	}
	if name == "machines" {
		return n.others(ctx)
	}
	reader, err := withSettings(Reader, name, settings, n.dir)
	if err != nil {
		return things.Result{}, err
	}
	switch name {
	case "found": // earlier runs: the first one, and in the evening the one that saw the new machine
		r := reader.(*found.Reader)
		r.Own, r.Ask = []string{"192.0.2.10"}, n.router()
		now := n.says
		n.says, n.at = map[string]string{}, time.Date(2026, 12, 1, 19, 4, 11, 203846517, time.UTC)
		n.load(n.first)
		if _, err := r.Read(ctx, n.env()); err != nil {
			return things.Result{}, err
		}
		n.says, n.at = now, time.Date(2026, 12, 23, 18, 20, 7, 381552904, time.UTC)
		if at.After(n.at) {
			if _, err := r.Read(ctx, n.env()); err != nil {
				return things.Result{}, err
			}
		}
	case "use":
		n.samples(at)
	}
	n.at = at
	return reader.Read(ctx, n.env())
}

// others is the reader of the other machines, on the files that `fleet status` left.
func (n *noa) others(ctx context.Context) (things.Result, error) {
	var set config.Config
	if lab := n.says["< cluster"]; lab != "" {
		if err := json.Unmarshal([]byte(lab), &set.Things); err != nil {
			return things.Result{}, err
		}
		for _, id := range set.Things.Cluster[0].Machines { // most of them are alike
			set.Devices = append(set.Devices, config.DeviceSpec{ID: id, State: "joined", TailscaleName: id, FleetAccess: "runnerpool"})
			if key := "< ~/.local/state/minihost/fleet/" + id + ".json"; n.says[key] == "" {
				n.says[key] = strings.ReplaceAll(n.says["< node"], "NODE", id)
			}
		}
	}
	for key, text := range n.says {
		if file, ok := strings.CutPrefix(key, "< ~/.local/state/minihost/fleet/"); ok {
			path := filepath.Join(n.dir, ".local/state/minihost/fleet", file)
			if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte(text), 0o600)); err != nil {
				return things.Result{}, err
			}
		}
	}
	set.Devices = append(set.Devices, []config.DeviceSpec{
		{ID: "mini", State: "joined", TailscaleName: "studio-mini", PrimaryHost: true},
		{ID: "air", State: "joined", TailscaleName: "noas-macbook-air", SSHAlias: "air", FleetAccess: "jobs"},
		{ID: "build", State: "joined", TailscaleName: "noa-build", FleetAccess: "runnerpool"},
	}...)
	set.DeviceIsolation = []config.IsolationSpec{{From: "mini", To: "noa-osaka"}}
	return ReaderOf("machines", &set, n.dir).Read(ctx, n.env())
}

// withSettings makes a reader from settings in JSON. S is their type in the config.
func withSettings[S any](build func(string, S, string) things.Reader, name, settings, home string) (things.Reader, error) {
	var set S
	err := json.Unmarshal([]byte(settings), &set)
	return build(name, set, home), err
}

// samples is what the job `minihost things sample` does for a day, or since the time that noa.txt says. The Mac sleeps from 3 to 4 at night, or as noa.txt says.
func (n *noa) samples(until time.Time) {
	n.used = map[string][4]int64{}
	var off, on int
	if _, err := fmt.Sscan(n.says["< asleep"], &off, &on); err != nil {
		n.Fatal(err)
	}
	step := 10 * time.Minute
	n.at = until.Add(-24*time.Hour - 2*time.Minute)
	n.months(n.at)
	if first, err := time.Parse(time.RFC3339, strings.TrimSpace(n.says["< first sample"])); err == nil {
		n.at = first
	}
	for ; n.at.Before(until); n.at = n.at.Add(step) {
		if until.Sub(n.at) <= 62*time.Minute {
			step = 2 * time.Minute
		}
		ps, net, gpu := "", ",bytes_in,bytes_out,\n", ""
		for _, row := range strings.Split(strings.TrimSpace(n.says["< programs"]), "\n")[1:] {
			var name, pid string
			var from, to int
			var hour [4]int64
			if _, err := fmt.Sscan(row, &name, &pid, &from, &to, &hour[0], &hour[1], &hour[2], &hour[3]); err != nil {
				n.Fatal(row, err)
			}
			key, sum := pid+" "+name, n.used[pid+" "+name]
			if before := n.at.Add(-step).Hour(); before >= from && before < to {
				for i := range hour {
					sum[i] += hour[i] * int64(step/time.Second) / 3600
				}
			}
			n.used[key] = sum
		}
		for _, key := range slices.Sorted(maps.Keys(n.used)) {
			pid, name, _ := strings.Cut(key, " ")
			u := n.used[key]
			ps += fmt.Sprintf("%5s Sun Dec 20 08:00:01 2026 %d:%02d.00 /opt/homebrew/bin/%s\n", pid, u[0]/60, u[0]%60, name)
			net += fmt.Sprintf("%s.%s,%d,%d,\n", name, pid, u[1], u[2])
			gpu += fmt.Sprintf("+-o AGXDeviceUserClient\n    {\n      \"IOUserClientCreator\" = \"pid %s, %s\"\n      \"AppUsage\" = ({\"API\"=\"Metal\",\"accumulatedGPUTime\"=%d})\n    }\n", pid, name, u[3]*1e9)
		}
		n.says["$ env LC_ALL= LC_TIME=C LC_CTYPE=en_US.UTF-8 TZ=UTC /bin/ps -wwAo pid,lstart,time,comm"] = "  PID STARTED                      TIME COMM\n" + ps
		n.says["$ nettop -n -P -L 1 -x -J bytes_in,bytes_out"], n.says["$ ioreg -c AGXDeviceUserClient -r -d 1 -l"] = net, gpu
		if h := n.at.Hour(); h >= off && h < on {
			continue
		}
		if res := Sample(n.Context(), n.env()); !res.Stored || res.Error != "" || len(res.Gaps) > 0 {
			n.Fatalf("%+v", res)
		}
	}
}

// months writes one sum for each of the 59 days before until, as noa.txt says in GB a day. More comes in at the weekend, and a day that is off has none.
func (n *noa) months(until time.Time) {
	var odd, who, off, on string
	var more float64
	fmt.Sscan(n.says["< odd"], &odd, &who, &more)
	fmt.Sscan(n.says["< off"], &off, &on)
	for back := 59; n.says["< days"] != "" && back >= 0; back-- {
		from := until.Truncate(24*time.Hour).AddDate(0, 0, -back)
		end, day := from.AddDate(0, 0, 1), from.Format(time.DateOnly)
		if day >= off && day <= on {
			continue
		} else if end.After(until) {
			end = until
		}
		part := end.Sub(from).Hours() / 24
		if d := from.Weekday(); d == time.Saturday || d == time.Sunday {
			part *= 1.7
		}
		in, out := map[string]int64{}, map[string]int64{}
		for _, row := range strings.Split(strings.TrimSpace(n.says["< days"]), "\n")[1:] {
			var name string
			var a, b, before float64
			if _, err := fmt.Sscan(row, &name, &a, &b, &before); err != nil {
				n.Fatal(row, err)
			}
			if back > 30 { // the month before
				a, b = before*a/(a+b), before*b/(a+b)
			}
			if in[name], out[name] = int64(a*part*1e9), int64(b*part*1e9); day == odd && name == who {
				out[name] += int64(more * 1e9)
			}
		}
		sum := func(by map[string]int64) string {
			b, _ := json.Marshal(by)
			return fmt.Sprintf(`{"s":[[%d,%d]],"by":%s}`, from.Unix(), end.Unix(), b)
		}
		line := fmt.Sprintf(`{"from":%d,"at":%d,"use":{"network_in":%s,"network_out":%s},"disk":{"/System/Volumes/Data":[%[2]d,1000000000000,%[5]d,%d,0]}}`+"\n", from.Unix(), end.Unix(), sum(in), sum(out), 612e9-int64(back)*131e7, 388e9+int64(back)*131e7)
		path := filepath.Join(n.dir, ".local/state/minihost/use", day+".jsonl")
		if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte(line), 0o600)); err != nil {
			n.Fatal(err)
		}
	}
}

// sites answers TLS for each site with a certificate of 90 days that ends on its day.
func (n *noa) sites() (port string) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	var set tls.Config
	for _, row := range strings.Split(strings.TrimSpace(n.says["< certificates"]), "\n") {
		name, day, _ := strings.Cut(row, " ")
		end, err := time.Parse(time.DateOnly, day)
		c := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{Organization: []string{"Let's Encrypt"}}, DNSNames: []string{name}, NotBefore: end.AddDate(0, 0, -90), NotAfter: end}
		der, bad := x509.CreateCertificate(rand.Reader, c, c, &key.PublicKey, key)
		if err != nil || bad != nil {
			n.Fatal(err, bad)
		}
		set.Certificates = append(set.Certificates, tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key})
	}
	l, err := tls.Listen("tcp", "127.0.0.1:0", &set)
	if err != nil {
		n.Fatal(err)
	}
	n.Cleanup(func() { l.Close() })
	go func() {
		for c, err := l.Accept(); err == nil; c, err = l.Accept() {
			go func() { c.(*tls.Conn).Handshake(); c.Close() }()
		}
	}()
	return strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
}

// router answers each question on the network with the page where it describes itself.
func (n *noa) router() (ask string) {
	page := n.says["< router.xml"]
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, page) }))
	udp, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		n.Fatal(err)
	}
	n.Cleanup(func() { udp.Close(); web.Close() })
	go func() {
		for buf := make([]byte, 2048); ; {
			_, from, err := udp.ReadFrom(buf)
			if err != nil {
				return
			}
			udp.WriteTo([]byte("HTTP/1.1 200 OK\r\nLOCATION: "+web.URL+"/root.xml\r\n\r\n"), from)
		}
	}()
	return udp.LocalAddr().String()
}

// The list of what was seen stays as it is when nothing is new, and it never grows over its limit. What was not seen for longest goes.
func TestStoreOfFoundHasALimit(t *testing.T) {
	dir := t.TempDir()
	p := fileStore(filepath.Join(dir, "minihost", "found.json"))
	day := func(n int) time.Time { return time.Unix(int64(n)*86400, 0).UTC() }
	seen := map[string]found.Seen{
		found.StartKey: {ID: found.StartKey, First: day(1)},
		found.GateKey:  {ID: "machine:router", First: day(1)}, "router": {ID: "machine:router", First: day(1)},
		"attic": {ID: "machine:attic", First: day(1), Last: day(9000)}, "attic.local": {ID: "machine:attic", First: day(1)}, // the first one here, and still here
		"0a:0b": {ID: "machine:0a:0b", First: day(1)}, "said": {ID: "machine:said", First: day(1)}, "not-mine": {ID: "machine:not-mine", First: day(1)},
		"backup": {ID: "machine:backup", First: day(2), Last: day(3)}, "backup.local": {ID: "machine:backup", First: day(3)},
	}
	for i := len(seen); i < maxSeen+3; i++ {
		seen[fmt.Sprint(i)] = found.Seen{ID: "machine:" + fmt.Sprint(i), First: day(10 + i)}
	}
	told := filepath.Join(dir, "minihost-app", "told.json")
	_ = os.MkdirAll(filepath.Dir(told), 0o700)
	write := func(text string) {
		if err := os.WriteFile(told, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("{")
	if len(p.newest(seen)) != len(seen) {
		t.Error("a machine went, and nobody could tell if the person named it")
	}
	write(`{"schema_version":2,"content":{"hasLookedAround":true,"things":{"machine:said":{"isMine":true},"machine:not-mine":{"isMine":false}},"named":{"0a:0b":{"name":"TV"}}}}`)
	if err := p.Save(seen); err != nil {
		t.Fatal(err)
	}
	got, err := p.Load()
	if err != nil || len(got) != maxSeen {
		t.Errorf("%d entries, %v", len(got), err)
	}
	for _, k := range []string{found.StartKey, found.GateKey, "router", "attic", "attic.local", "0a:0b", "said", fmt.Sprint(maxSeen + 2)} {
		if _, ok := got[k]; !ok {
			t.Errorf("%s is gone", k)
		}
	}
	for _, k := range []string{"not-mine", "backup", "backup.local"} {
		if _, ok := got[k]; ok {
			t.Errorf("%s is still there", k)
		}
	}
	before, _ := os.Stat(string(p))
	if err := p.Save(got); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.Stat(string(p)); !os.SameFile(before, after) {
		t.Error("nothing was new, and the file was written")
	}
}
