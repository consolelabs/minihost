package found

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/probe"
	_ "github.com/consolelabs/minihost/internal/testenv"
	"github.com/consolelabs/minihost/internal/things"
)

var now = time.Date(2026, 12, 24, 8, 0, 0, 0, time.UTC)

const head = "Browsing for x\nDATE: ---Thu 24 Dec 2026---\n 0:07:05.229  ...STARTING...\n"

// home is a fake network. A key is the command without its folder.
type home map[string]string

// router is a private address: the reader asks no other one. The sample has a made-up address in its place.
var router = strings.TrimSuffix("192.168.0.0/16", "0.0/16") + "1.1"

func load(t *testing.T) home {
	t.Helper()
	b, err := os.ReadFile("testdata/home.txt")
	if err != nil {
		t.Fatal(err)
	}
	h := home{}
	for _, part := range strings.Split(strings.NewReplacer("gateway: 192.0.2.1\n", "gateway: "+router+"\n", "(192.0.2.1)", "("+router+")").Replace(string(b)), "$ ")[1:] {
		cmd, out, _ := strings.Cut(part, "\n")
		h[cmd] = out
	}
	return h
}

// run answers as the real runner does: dns-sd is always ended by its time limit.
func (h home) run(ctx context.Context, name string, args ...string) probe.CmdResult {
	cmd := name[strings.LastIndex(name, "/")+1:] + " " + strings.Join(args, " ")
	out, ok := h[cmd]
	switch {
	case out == "HANG":
		<-ctx.Done()
		return probe.CmdResult{ExitCode: 2, Err: ctx.Err()}
	case out == "MISSING":
		return probe.CmdResult{ExitCode: 2, Err: errors.New("exec: /Users/noa/secret not found")}
	case strings.HasPrefix(out, "PART"):
		return probe.CmdResult{Stdout: out[4:], ExitCode: 2, Err: context.DeadlineExceeded}
	case out == "FAIL":
		return probe.CmdResult{ExitCode: 1, Stderr: "secret"}
	case strings.HasPrefix(cmd, "dns-sd"):
		if !ok {
			out = head
		}
		return probe.CmdResult{Stdout: out, ExitCode: 2, Err: context.DeadlineExceeded}
	}
	return probe.CmdResult{Stdout: out}
}

type memory struct {
	seen      map[string]Seen
	load      error
	save      error
	saveCalls int
}

func (m *memory) Load() (map[string]Seen, error) { return m.seen, m.load }
func (m *memory) Save(s map[string]Seen) error {
	m.saveCalls++
	if m.save == nil {
		m.seen = s
	}
	return m.save
}

func read(t *testing.T, r *Reader, h home, at time.Time) (things.Result, map[string]things.Thing) {
	t.Helper()
	if r.Ask == "" {
		r.Ask = "127.0.0.1:0" // cannot be sent, so no test waits for it
	}
	res, err := r.Read(context.Background(), things.Env{Run: h.run, Now: func() time.Time { return at }})
	if err != nil {
		t.Fatal(err)
	}
	if err := res.Check(); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(res)
	for _, bad := range []string{"secret", "someone@example.com", "SERIAL"} {
		if strings.Contains(string(b), bad) {
			t.Errorf("%q is in the result: %s", bad, b)
		}
	}
	byName := map[string]things.Thing{}
	for _, x := range res.Things {
		byName[x.Name] = x
	}
	return res, byName
}

func fact(x things.Thing, name string) (v string, sure things.Sure) {
	for _, f := range x.Facts {
		if f.Name == name {
			return strings.Trim(string(f.Value), `"`), f.Sure
		}
	}
	return "", ""
}

func gaps(r things.Result) (all string) {
	for _, g := range r.Gaps {
		all += g.What + ": " + g.Why + " (" + g.Right + ")\n"
	}
	return all
}

func TestHome(t *testing.T) {
	t.Parallel()
	res, by := read(t, &Reader{Ask: "127.0.0.1:9"}, load(t), now) // nobody answers there
	if len(res.Things) != 9 {
		t.Errorf("%d things, want 9", len(res.Things))
	}
	for _, w := range []struct {
		name, id, kind string
		kindSure       things.Sure
		fact, value    string
		sure           things.Sure
	}{
		{"Phòng khách Mac mini", "machine:1c:f6:4c:00:00:10", "computer", things.Said, "model", "Mac16,10", things.Said},
		{"Phòng khách Mac mini", "machine:1c:f6:4c:00:00:10", "computer", things.Said, "address", "192.0.2.10", things.Read},
		{"Phòng khách Mac mini", "machine:1c:f6:4c:00:00:10", "computer", things.Said, "this_mac", "true", things.Read},
		{"Kho ảnh & phim", "machine:00:11:32:0a:0b:0c", "nas", things.Said, "model", "DS920+", things.Said},
		{"Kho ảnh & phim", "machine:00:11:32:0a:0b:0c", "nas", things.Said, "services", "smb, http", things.Said},
		{"Living Room TV", "machine:tv-1.local", "tv", things.Said, "model", "Chromecast HD", things.Said},
		{"HP LaserJet", "machine:printer.local", "printer", things.Said, "known", "true", things.Said},
		{"A Linux computer", "machine:b8:27:eb:01:02:03", "machine", things.Guess, "maker", "Raspberry Pi", things.Guess},
		{"The router", "machine:74:ac:b9:00:00:01", "router", things.Read, "maker", "Ubiquiti", things.Guess},
		{"bridge", "machine:bridge.local", "machine", things.Guess, "services", "ssh, hap", things.Said},
	} {
		x := by[w.name]
		kind, sure := fact(x, "kind")
		if x.ID != w.id || x.Kind != w.kind || kind != w.kind || sure != w.kindSure {
			t.Errorf("%s: got %q %q %q", w.name, x.ID, x.Kind, sure)
		}
		if v, sure := fact(x, w.fact); v != w.value || sure != w.sure {
			t.Errorf("%s %s: got %q %q", w.name, w.fact, v, sure)
		}
	}
	for _, x := range res.Things { // a phone with a made-up address, and the owner of a mail address
		if v, _ := fact(x, "maker"); v != "" && x.ID == "machine:192.0.2.44" {
			t.Errorf("a made-up address has the maker %q", v)
		}
		if v, _ := fact(x, "known"); x.Kind == "machine" && v != "" {
			t.Errorf("%s is known without a word from it", x.ID)
		}
		if v, _ := fact(x, "first_seen"); v != "" {
			t.Errorf("%s has a first_seen without a store", x.ID)
		}
	}
	if !strings.Contains(gaps(res), "the name of the router: it did not say its name (the account") {
		t.Error(gaps(res))
	}
}

func TestSourcesThatFail(t *testing.T) {
	t.Parallel()
	types := "dns-sd -B _services._dns-sd._udp local."
	for name, c := range map[string]struct {
		cmd, out, gap string
		things        int
	}{
		"no arp":           {"arp -an", "MISSING", "things that do not say their name: arp could not be started", 7},
		"arp fails":        {"arp -an", "FAIL", "arp stopped with an error", 7},
		"arp hangs":        {"arp -an", "HANG", "arp gave no answer in time", 7},
		"no route":         {"route -n get default", "FAIL", "the router: route stopped", 9},
		"route with a VPN": {"route -n get default", "    gateway: link#24\n  interface: utun4\n", "with a VPN", 9},
		"list hangs":       {types, "HANG", "the list of service types: dns-sd gave no answer", 9},
		"one type fails":   {"dns-sd -B _smb._tcp local.", "FAIL", "who offers smb: dns-sd stopped", 9},
		"lookup is silent": {"dns-sd -L HP LaserJet _ipp._tcp local.", head, "the machine or the address of 1 names", 8},
		"address hangs":    {"dns-sd -G v4 printer.local", "HANG", "the machine or the address of 1 names", 9},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := load(t)
			h[c.cmd] = c.out
			began := time.Now()
			res, _ := read(t, &Reader{}, h, now)
			if len(res.Things) != c.things || !strings.Contains(gaps(res), c.gap) {
				t.Errorf("%d things, want %d. Gaps:\n%s", len(res.Things), c.things, gaps(res))
			}
			if d := time.Since(began); d > 9*time.Second {
				t.Errorf("took %s", d)
			}
		})
	}
}

func TestNothingFoundAndEverythingGone(t *testing.T) {
	t.Parallel()
	res, _ := read(t, &Reader{Store: &memory{}}, home{"route -n get default": "FAIL"}, now)
	if len(res.Things) != 0 || !strings.Contains(gaps(res), "holds the answers back (Local Network") {
		t.Errorf("%v\n%s", res.Things, gaps(res))
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	h := home{"arp -an": "HANG", "route -n get default": "HANG", "dns-sd -B _services._dns-sd._udp local.": "HANG"}
	res, err := (&Reader{}).Read(ctx, things.Env{Run: h.run, Now: func() time.Time { return now }})
	if err != nil || res.Check() != nil || len(res.Things) != 0 || len(res.Gaps) != 3 {
		t.Errorf("%v %v", err, gaps(res))
	}
}

func TestBrokenOutput(t *testing.T) {
	t.Parallel()
	add := " 0:07:05.230  Add        3  17 local.               _smb._tcp.           "
	long := strings.Repeat("x", 1<<20)
	got := parseBrowse(context.Background(), head+add+"Máy của bà  2\n"+add+"gone\n"+strings.Replace(add, "Add", "Rmv", 1)+"gone\n"+add+long+"\nrubbish\n\x00\xff\n"+add+"cut of")
	if !slices.Equal(got, []string{"Máy của bà  2"}) {
		t.Errorf("%q", got)
	}
	if h, _ := parseLookup(" 0:07:05.4  a._smb._tcp.local. can be reached at tracker.example.com.:80 (interface 4)\n"); h != "" {
		t.Errorf("a question for %q would leave the home", h)
	}
	if a := parseARP("? (192.0.2.2) at (incomplete) on en0\n? (192.0.2.999) at 0:1:2:3:4:5 on en0\n? (224.0.0.251) at 1:0:5e:0:0:fb on en0\n? (1.2.3.4) at 0:1:2 on en0\n? (192.0.2.3) at 0:1:2:3:4:5 on en"); len(a) != 0 {
		t.Errorf("%d from broken lines", len(a))
	}
	if v := clean("Mail someone@example.com\x1b[2J\u202e " + strings.Repeat("ả", 200)); strings.ContainsAny(v, "@\x1b\u202e") || len([]rune(v)) > 80 {
		t.Errorf("%q", v)
	}
}

func TestSleepingMacStaysItself(t *testing.T) {
	t.Parallel()
	h := home{"arp -an": "? (203.0.113.2) at 0:11:32:1:1:1 on en0\n? (203.0.113.3) at 0:11:32:1:1:1 on en0\n", "route -n get default": "FAIL"}
	boxes := []*box{{hosts: []string{"noa-a.local"}, ips: []string{"203.0.113.2"}}, {hosts: []string{"noa-b.local"}, ips: []string{"203.0.113.3"}}}
	if got, _ := join(boxes, parseARP(h["arp -an"]), gateway{}, nil); len(got) != 2 || got[0].keys[0] != "noa-a.local" || got[1].keys[0] != "noa-b.local" {
		t.Errorf("%d machines", len(got))
	}
}

func TestIDsAndFirstSeen(t *testing.T) {
	t.Parallel()
	h, m := load(t), &memory{}
	first, _ := read(t, &Reader{Store: m}, h, now)
	for _, x := range first.Things {
		for _, f := range x.Facts {
			if f.Look != "" {
				t.Errorf("%s is new in the first run", x.ID)
			}
		}
	}
	ids := func(r things.Result) (all []string) {
		for _, x := range r.Things {
			all = append(all, x.ID)
		}
		return all
	}
	b, _ := json.Marshal(m.seen) // as a file would keep it
	m.seen = nil
	if err := json.Unmarshal(b, &m.seen); err != nil {
		t.Fatal(err)
	}

	// Every address changes, and one more thing comes.
	later := now.Add(48 * time.Hour)
	for k, v := range h {
		h[k] = strings.ReplaceAll(v, "192.0.2.", "203.0.113.")
	}
	h["arp -an"] += "? (203.0.113.99) at 24:a:c4:1:2:3 on en0 ifscope [ethernet]\n"
	second, _ := read(t, &Reader{Store: m}, h, later)
	// A made up address is no ID, so the one without a name goes by its address of today.
	fresh := slices.DeleteFunc(ids(second), func(id string) bool { return slices.Contains(ids(first), id) || id == "machine:203.0.113.44" })
	if !slices.Equal(fresh, []string{"machine:24:0a:c4:01:02:03"}) || len(second.Things) != len(first.Things)+1 {
		t.Errorf("new IDs: %v", fresh)
	}
	for _, x := range second.Things {
		if x.ID == "machine:203.0.113.44" {
			if v, _ := fact(x, "first_seen"); v != "" || !strings.Contains(gaps(second), "if 1 thing is new here: it says") {
				t.Errorf("nobody knows when it came: %s", v)
			}
			continue
		}
		want, look := now, false
		if x.ID == "machine:24:0a:c4:01:02:03" {
			want, look = later, true
		}
		f := x.Facts[slices.IndexFunc(x.Facts, func(f things.Fact) bool { return f.Name == "first_seen" })]
		if string(f.Value) != string(things.Val(want)) || (f.Look != "") != look {
			t.Errorf("%s: %s %q", x.ID, f.Value, f.Look)
		}
	}

	// Without arp the ones with a name and the router keep their ID.
	h["arp -an"] = "MISSING"
	third, _ := read(t, &Reader{Store: m}, h, later)
	for _, id := range ids(third) { // the one without a name is not there without arp
		if !slices.Contains(ids(first), id) {
			t.Errorf("%s is a new ID in a run without arp", id)
		}
	}
}

// macOS 27.3 hides hardware addresses: this Mac is found by its own addresses or by its name.
func TestHiddenHardwareAddresses(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		own  []string
		host string
		hide bool // of all, not only of this Mac
	}{
		"by address": {[]string{"192.0.2.10"}, "FAIL", false},
		"by name":    {nil, "Mac-mini\n", false},
		"by both":    {[]string{"192.0.2.10"}, "Mac-mini\n", false},
		"all hidden": {[]string{"192.0.2.10"}, "Mac-mini\n", true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := load(t)
			h["scutil --get LocalHostName"] = c.host
			const masked = "2:0:0:0:0:0"
			h["arp -an"] = strings.NewReplacer("1c:f6:4c:0:0:10", masked, " permanent", "").Replace(h["arp -an"])
			if c.hide {
				h["arp -an"] = regexp.MustCompile(` at [0-9a-f]+:[0-9a-f:]+ on en0`).ReplaceAllString(h["arp -an"], " at "+masked+" on en0")
			}
			m := &memory{seen: map[string]Seen{ // from a version that took the masked address for an ID
				"start": {ID: "start", First: now}, "02:00:00:00:00:00": {ID: "machine:02:00:00:00:00:00", First: now}, "mac-mini.local": {ID: "machine:02:00:00:00:00:00", First: now},
			}}
			res, _ := read(t, &Reader{Own: c.own, Store: m}, h, now)
			mine := ""
			for _, x := range res.Things {
				if hw, err := net.ParseMAC(strings.TrimPrefix(x.ID, "machine:")); err == nil && hw[0]&2 != 0 {
					t.Errorf("%s is no ID", x.ID)
				}
				if v, _ := fact(x, "this_mac"); v == "true" {
					model, _ := fact(x, "model")
					mine += x.ID + " " + x.Kind + " " + model + "|"
				}
			}
			if mine != "machine:mac-mini.local computer Mac16,10|" {
				t.Errorf("this Mac: %s", mine)
			}
			if !c.hide && !slices.ContainsFunc(res.Things, func(x things.Thing) bool { return x.ID == "machine:00:11:32:0a:0b:0c" }) {
				t.Error("the NAS lost its ID")
			}
		})
	}
}

func TestStoreFails(t *testing.T) {
	t.Parallel()
	bad := &memory{load: errors.New("secret")}
	res, _ := read(t, &Reader{Store: bad}, load(t), now)
	if bad.saveCalls != 0 || !strings.Contains(gaps(res), "earlier runs could not be read") {
		t.Errorf("%d saves over a list that was not read\n%s", bad.saveCalls, gaps(res))
	}
	res, _ = read(t, &Reader{Store: &memory{save: errors.New("secret")}}, load(t), now)
	if !strings.Contains(gaps(res), "could not be written") {
		t.Error(gaps(res))
	}
}

func TestRouterThatSharesAPrinter(t *testing.T) {
	t.Parallel()
	h := load(t)
	h["dns-sd -G v4 printer.local"] = strings.Replace(h["dns-sd -G v4 printer.local"], "192.0.2.51", router+" ", 1)
	res, _ := read(t, &Reader{}, h, now)
	if i := slices.IndexFunc(res.Things, func(x things.Thing) bool { return x.ID == "machine:74:ac:b9:00:00:01" }); i < 0 || res.Things[i].Kind != "router" {
		t.Errorf("%+v", res.Things)
	}
}

// fakeRouter answers the one question, first with a page that is not its own.
func fakeRouter(t *testing.T, page string) string {
	t.Helper()
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, page) }))
	udp, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	wg.Add(1)
	t.Cleanup(func() { udp.Close(); wg.Wait(); web.Close() })
	go func() {
		defer wg.Done()
		buf := make([]byte, 2048)
		n, from, err := udp.ReadFrom(buf)
		if err != nil || !strings.HasPrefix(string(buf[:n]), "M-SEARCH * HTTP/1.1\r\n") {
			return
		}
		for _, at := range []string{"http://192.0.2.1/evil.xml", "file:///etc/passwd", web.URL + "/root.xml"} {
			udp.WriteTo([]byte("HTTP/1.1 200 OK\r\nCACHE-CONTROL: max-age=100\r\nLocation: "+at+"\r\n\r\n"), from)
		}
	}()
	return udp.LocalAddr().String()
}

func TestRouterSaysItsName(t *testing.T) {
	t.Parallel()
	good, err := os.ReadFile("testdata/router.xml")
	if err != nil {
		t.Fatal(err)
	}
	h := home{"route -n get default": "   route to: default\n    gateway: 127.0.0.1\n  interface: lo0\n"}
	res, by := read(t, &Reader{Ask: fakeRouter(t, string(good))}, h, now)
	x := by["Nhà mình FRITZ!Box"]
	if model, sure := fact(x, "model"); x.Kind != "router" || model != "FRITZ!Box 7590" || sure != things.Said {
		t.Errorf("%+v\n%s", x, gaps(res))
	}
	for _, page := range []string{string(good[:len(good)/2]), strings.ReplaceAll(string(good), "InternetGatewayDevice", "MediaServer")} {
		res, by = read(t, &Reader{Ask: fakeRouter(t, page)}, h, now)
		if by["The router"].Kind != "router" || !strings.Contains(gaps(res), "did not say its name") {
			t.Errorf("%+v\n%s", res.Things, gaps(res))
		}
	}
}

func TestOneDeviceThatAnswersTwiceIsOne(t *testing.T) {
	t.Parallel()
	offer := func(host, ip, kind, name string, txt map[string]string) *box {
		return &box{hosts: []string{host + ".local"}, ips: []string{ip}, svcs: []service{{kind, name, txt}}}
	}
	sony, cast := map[string]string{"manufacturer": "Sony", "model": "X90"}, map[string]string{"fn": "Living room TV", "md": "BRAVIA", "manufacturer": "Sony"}
	for name, c := range map[string]struct {
		b    *box
		want int
	}{
		"one address":                 {offer("b", "192.0.2.5", "_googlecast", "x", map[string]string{"fn": "living room tv"}), 1},
		"one maker":                   {offer("b", "192.0.2.6", "_googlecast", "x", cast), 1},
		"no maker":                    {offer("b", "192.0.2.6", "_googlecast", "x", map[string]string{"fn": "Living room TV"}), 2},
		"another name":                {offer("b", "192.0.2.5", "_googlecast", "Bedroom TV", sony), 2},
		"two TVs with a factory name": {offer("b", "192.0.2.6", "_airplay", "Living room TV", sony), 2},
		"a computer":                  {offer("b", "192.0.2.5", "_ssh", "Living room TV", sony), 2},
		"a group of speakers":         {offer("b", "192.0.2.5", "_googlecast", "x", map[string]string{"fn": "Living room TV", "md": "Google Cast Group"}), 2},
	} {
		if got, _ := join([]*box{offer("a", "192.0.2.5", "_airplay", "Living room TV", sony), c.b}, nil, gateway{}, nil); len(got) != c.want {
			t.Errorf("%s: %d things, want %d", name, len(got), c.want)
		}
	}
	// A TV and a sound bar of one maker, each with its own hardware address.
	card := func(ip, mac string) *box { return &box{ips: []string{ip}, table: []string{ip}, macs: []string{mac}} }
	names := []*box{offer("a", "192.0.2.5", "_airplay", "Living room TV", sony), offer("b", "192.0.2.6", "_googlecast", "x", cast)}
	if got, _ := join(names, []*box{card("192.0.2.5", "00:00:5e:00:53:01"), card("192.0.2.6", "00:00:5e:00:53:02")}, gateway{}, nil); len(got) != 2 {
		t.Errorf("two hardware addresses: %d things, want 2", len(got))
	}
	a, b := offer("a", "192.0.2.5", "_airplay", "Living room TV", sony), offer("b", "192.0.2.5", "_googlecast", "x", cast)
	if a.macs, b.macs = []string{"00:00:5e:00:53:01"}, []string{"00:00:5e:00:53:02"}; twice(a, b) {
		t.Error("two hardware addresses that had one address are one thing")
	}
}

func TestATVIsATV(t *testing.T) {
	t.Parallel()
	for want, all := range map[string][]service{
		"tv":         {{"_airplay", "a", map[string]string{"model": "Smart TV Q60"}}, {"_airplay", "a", map[string]string{"manufacturer": "TVs of Noa TV"}}, {"_hap", "a", map[string]string{"ci": "31"}}, {"_hap", "a", map[string]string{"ci": "1", "md": "SmartTV"}}},
		"machine":    {{"_airplay", "a", map[string]string{"model": "CCTV-9"}}, {"_airplay", "Under the TV", map[string]string{"model": "AVR"}}},
		"smart_home": {{"_hap", "a", map[string]string{"ci": "9", "md": "Thermostat"}}},
	} {
		for _, v := range all {
			if got := (&box{svcs: []service{v}}).thing(now); got.Kind != want {
				t.Errorf("%v is a %s, want %s", v.txt, got.Kind, want)
			}
		}
	}
}

// When a machine was seen last is written once a day, so that the store does not change with each read.
func TestTheLastDayOfAMachineIsKept(t *testing.T) {
	h, m := load(t), &memory{}
	r := &Reader{Store: m}
	last := func(at time.Time) (all map[time.Time]int) {
		read(t, r, h, at)
		all = map[time.Time]int{}
		for k, v := range m.seen {
			if k != StartKey && k != GateKey && v.ID != StartKey {
				all[v.Last]++
			}
		}
		return all
	}
	for _, c := range []struct{ at, want time.Time }{{now, now}, {now.Add(23 * time.Hour), now}, {now.Add(25 * time.Hour), now.Add(25 * time.Hour)}} {
		if got := last(c.at); len(got) != 1 || got[c.want] == 0 {
			t.Errorf("at %s: %v, want only %s", c.at, got, c.want)
		}
	}
}
