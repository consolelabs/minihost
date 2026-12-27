package found

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/things"
)

func looks(r things.Result) (all []string) {
	for _, x := range r.Things {
		for _, f := range x.Facts {
			if f.Look != "" {
				all = append(all, x.ID+": "+f.Look)
			}
		}
	}
	return all
}

func firstSeen(r things.Result) map[string]string {
	all := map[string]string{}
	for _, x := range r.Things {
		all[x.ID], _ = fact(x, "first_seen")
	}
	return all
}

func answer(host string, ips ...string) (out string) {
	for _, ip := range ips {
		out += " 0:07:05.230  Add  40000002      17  " + host + ".   " + ip + "   120\n"
	}
	return out
}

// Each row is a home that did not change between two runs: nothing is new, and
// everything keeps its ID and its time.
func TestKnownThingsAreNotNew(t *testing.T) {
	t.Parallel()
	const kho = "dns-sd -G v4 kho.local"
	const secondCard = "? (192.0.2.21) at 0:11:32:a:b:d on en0 ifscope [ethernet]\n"
	silent := func(h home) { h["dns-sd -B _smb._tcp local."], h["dns-sd -B _http._tcp local."] = head, head }
	for name, c := range map[string]struct {
		first, second func(home)
		things        int
	}{
		"address is slow":    {func(home) {}, func(h home) { h[kho] = "HANG" }, 9},
		"arp comes later":    {func(h home) { h["arp -an"] = "MISSING" }, func(home) {}, 9},
		"address was slow":   {func(h home) { h[kho] = head }, func(home) {}, 9},
		"no right at first":  {func(h home) { h["dns-sd -B _services._dns-sd._udp local."] = head }, func(home) {}, 9},
		"lookup was slow":    {func(h home) { h["dns-sd -L HP LaserJet _ipp._tcp local."] = "HANG" }, func(home) {}, 9},
		"name goes away":     {func(home) {}, silent, 9},
		"two cards, no name": {func(h home) { h["arp -an"] += secondCard; h[kho] += answer("kho.local", "192.0.2.21") }, func(h home) { h["arp -an"] += secondCard; silent(h) }, 10},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			one, two, m := load(t), load(t), &memory{}
			c.first(one)
			c.second(two)
			a, _ := read(t, &Reader{Store: m}, one, now)
			b, _ := read(t, &Reader{Store: m}, two, now.Add(48*time.Hour))
			if l := looks(b); len(l) > 0 || len(b.Things) != c.things {
				t.Errorf("%d things, want %d. New: %q", len(b.Things), c.things, l)
			}
			after := firstSeen(b)
			for id, was := range firstSeen(a) {
				if is, ok := after[id]; name != "address was slow" && (!ok || is != was) {
					t.Errorf("%s: first seen %q, was %q", id, is, was)
				}
			}
		})
	}
}

func TestOneAnswerDoesNotJoinTheHome(t *testing.T) {
	t.Parallel()
	h, m := load(t), &memory{}
	a, _ := read(t, &Reader{Store: m}, h, now)
	k := "dns-sd -G v4 bridge.local"
	good := h[k]
	h[k] += answer("bridge.local", router, "192.0.2.10", "192.0.2.20", "192.0.2.30", "192.0.2.44")
	b, _ := read(t, &Reader{Store: m}, h, now.Add(48*time.Hour))
	if !strings.Contains(gaps(b), "the address of bridge.local: it answers with addresses of other machines") {
		t.Error(gaps(b))
	}
	h[k] = good
	c, _ := read(t, &Reader{Store: m}, h, now.Add(96*time.Hour))
	for _, r := range []things.Result{b, c} {
		if len(r.Things) != len(a.Things) || len(looks(r)) > 0 {
			t.Errorf("%d things, want %d. New: %q", len(r.Things), len(a.Things), looks(r))
		}
		for id, seen := range firstSeen(r) {
			if id != "machine:192.0.2.44" && !strings.HasPrefix(seen, "2026-12-24") { // that one says no name and made up its hardware address
				t.Errorf("%s: first seen %q", id, seen)
			}
		}
	}
}

// A false answer that is small enough to pass must not stay in the store.
func TestAFalseAnswerIsForgotten(t *testing.T) {
	t.Parallel()
	h, m := load(t), &memory{}
	a, _ := read(t, &Reader{Store: m}, h, now)
	k, good, arp := "dns-sd -G v4 bridge.local", h["dns-sd -G v4 bridge.local"], h["arp -an"]
	h["arp -an"] = arp + "? (192.0.2.60) at 24:a:c4:0:0:60 on en0 ifscope [ethernet]\n" // new, and bridge.local says it is itself
	h[k] = answer("bridge.local", "192.0.2.60")
	read(t, &Reader{Store: m}, h, now.Add(time.Hour))
	h[k] = good
	c, _ := read(t, &Reader{Store: m}, h, now.Add(2*time.Hour))
	h["dns-sd -B _hap._tcp local."], h["dns-sd -B _ssh._tcp local."] = head, head // bridge.local is away
	d, _ := read(t, &Reader{Store: m}, h, now.Add(3*time.Hour))
	if len(c.Things) != len(a.Things)+1 || firstSeen(c)["machine:bridge.local"] != firstSeen(a)["machine:bridge.local"] {
		t.Errorf("%d things: %v", len(c.Things), firstSeen(c))
	}
	for _, r := range []things.Result{c, d} {
		if got := firstSeen(r)["machine:24:0a:c4:00:00:60"]; !strings.HasPrefix(got, "2026-12-24T09") {
			t.Errorf("the other one: %v", firstSeen(r))
		}
	}
}

// A name that never says its machine must not stop the question about others.
func TestSilentNameDoesNotHideWhatIsNew(t *testing.T) {
	t.Parallel()
	h, m := load(t), &memory{}
	h["dns-sd -L HP LaserJet _ipp._tcp local."] = head
	read(t, &Reader{Store: m}, h, now)
	h["arp -an"] += "? (192.0.2.60) at 24:a:c4:0:0:60 on en0 ifscope [ethernet]\n"
	res, _ := read(t, &Reader{Store: m}, h, now.Add(48*time.Hour))
	if l := looks(res); len(l) != 1 || !strings.HasPrefix(l[0], "machine:24:0a:c4:00:00:60: ") {
		t.Errorf("%q", l)
	}
}

// Without a run that had all its sources nothing can be told as new. That may not be silent.
func TestNoNameEverHidesNothing(t *testing.T) {
	t.Parallel()
	h, m := load(t), &memory{}
	const gap = "which machines are new here: no run so far"
	types := "dns-sd -B _services._dns-sd._udp local."
	names := h[types]
	h[types] = head
	read(t, &Reader{Store: m}, h, now)
	h["arp -an"] += "? (192.0.2.60) at 24:a:c4:0:0:60 on en0 ifscope [ethernet]\n"
	res, _ := read(t, &Reader{Store: m}, h, now.Add(48*time.Hour))
	if l := looks(res); len(l) == 0 && !strings.Contains(gaps(res), gap) {
		t.Errorf("a new machine, and nothing says so:\n%s", gaps(res))
	}
	h[types] = names
	if res, _ = read(t, &Reader{Store: m}, h, now.Add(49*time.Hour)); strings.Contains(gaps(res), gap) {
		t.Errorf("this run had all:\n%s", gaps(res))
	}
}

// The printer was silent in the first run and spoke later. Then another machine takes its name.
func TestNameThatSpokeGivesNoEarlyDate(t *testing.T) {
	t.Parallel()
	h, m := load(t), &memory{}
	const lookup = "dns-sd -L HP LaserJet _ipp._tcp local."
	good := h[lookup]
	h[lookup] = head
	read(t, &Reader{Store: m}, h, now)
	h[lookup] = good
	if res, _ := read(t, &Reader{Store: m}, h, now.Add(48*time.Hour)); len(looks(res)) > 0 {
		t.Errorf("the printer was there at the start: %q", looks(res))
	}
	h[lookup] = strings.ReplaceAll(good, "printer.local", "noa-other.local")
	h["dns-sd -G v4 noa-other.local"] = answer("noa-other.local", "192.0.2.60")
	h["arp -an"] += "? (192.0.2.60) at 24:a:c4:0:0:60 on en0 ifscope [ethernet]\n"
	res, _ := read(t, &Reader{Store: m}, h, now.Add(96*time.Hour))
	if l := looks(res); len(l) != 1 || !strings.HasPrefix(l[0], "machine:24:0a:c4:00:00:60: ") {
		t.Errorf("%q", l)
	}
}

// The printer never said its machine. Two days later a new machine has its name: it can be the printer or not.
func TestNameThatNeverSpokeGivesAGuess(t *testing.T) {
	t.Parallel()
	h, m := load(t), &memory{}
	const lookup = "dns-sd -L HP LaserJet _ipp._tcp local."
	good := h[lookup]
	h[lookup] = head
	read(t, &Reader{Store: m}, h, now)
	h[lookup] = strings.ReplaceAll(good, "printer.local", "noa-other.local")
	h["dns-sd -G v4 noa-other.local"] = answer("noa-other.local", "192.0.2.60")
	h["arp -an"] += "? (192.0.2.60) at 24:a:c4:0:0:60 on en0 ifscope [ethernet]\n"
	for i := range 2 { // the store keeps the doubt
		_, by := read(t, &Reader{Store: m}, h, now.Add(time.Duration(48+i)*time.Hour))
		_, new := fact(by["HP LaserJet"], "first_seen")
		if _, nas := fact(by["Kho ảnh & phim"], "first_seen"); new != things.Guess || nas != things.Read {
			t.Errorf("run %d: the new one is %q, the NAS is %q", i, new, nas)
		}
	}
}

func TestFloodOfNames(t *testing.T) {
	t.Parallel()
	var flood strings.Builder
	for i := range 50000 {
		fmt.Fprintf(&flood, " 0:07:05.230  Add        3  17 %-20s %-20s n%d\n", "local.", "_smb._tcp.", i)
	}
	began := time.Now()
	if got := parseBrowse(context.Background(), flood.String()); len(got) != 50000 || time.Since(began) > 30*time.Second { // a square of the names would take minutes; -race on a busy runner takes 6 s
		t.Errorf("%d names in %s", len(got), time.Since(began))
	}
	over, cancel := context.WithCancel(context.Background())
	cancel()
	if got := parseBrowse(over, flood.String()); len(got) != 0 {
		t.Errorf("%d names after the time was over", len(got))
	}
}

// bridge.local says once that it is the NAS. Later its address is slow: it is not the NAS then.
func TestAJoinDoesNotReplaceWhatIsKnown(t *testing.T) {
	t.Parallel()
	h, m := load(t), &memory{}
	a, _ := read(t, &Reader{Store: m}, h, now)
	for i, ip := range [][]string{{"192.0.2.20"}, nil} {
		h["dns-sd -G v4 bridge.local"] = head + answer("bridge.local", ip...)
		b, _ := read(t, &Reader{Store: m}, h, now.Add(time.Duration(i+1)*time.Hour))
		if i == 1 && (len(b.Things) != len(a.Things) || firstSeen(b)["machine:bridge.local"] == "") {
			t.Errorf("%d things: %v", len(b.Things), firstSeen(b))
		}
	}
}

func TestSharedInnerAddress(t *testing.T) {
	t.Parallel()
	h := load(t) // 203.0.113.17 is Docker, 203.0.113.64 is what each Mac with virtual machines has
	h["dns-sd -G v4 bridge.local"] += answer("bridge.local", "203.0.113.17", "203.0.113.64")
	h["dns-sd -G v4 printer.local"] += answer("printer.local", "203.0.113.17", "203.0.113.64")
	res, by := read(t, &Reader{}, h, now)
	if len(res.Things) != 9 || by["HP LaserJet"].Kind != "printer" {
		t.Errorf("%d things, want 9", len(res.Things))
	}
}

func TestKnownNameOnNewHardware(t *testing.T) {
	t.Parallel()
	h, m := load(t), &memory{}
	read(t, &Reader{Store: m}, h, now)
	h["arp -an"] += "? (192.0.2.60) at 24:a:c4:0:0:60 on en0 ifscope [ethernet]\n" // the NAS is still there
	h["dns-sd -G v4 kho.local"] = answer("kho.local", "192.0.2.60")
	res, _ := read(t, &Reader{Store: m}, h, now.Add(48*time.Hour))
	if l := looks(res); len(l) != 1 || !strings.HasPrefix(l[0], "machine:24:0a:c4:00:00:60: A name that you know") {
		t.Errorf("%q", l)
	}
}

func TestTextOfOthers(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"\u200b\u200e\u061c\u2028\ufeff": "",
		"N\u200fA\u200bS\x7f\x00":        "NAS",
		"someone@\nexample.com":          "",
	} {
		if got := clean(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	for _, host := range []string{"a\u202eb", "a\x7fb", "a\xffb", strings.Repeat("Ｗ", 60)} {
		if got, _ := parseLookup(" 0:07:05.4  a._smb._tcp.local. can be reached at " + host + ".local.:80 (interface 4)\n"); got != "" {
			t.Errorf("host %q", got)
		}
	}
	add := " 0:07:05.230  Add        3  17 local.               _smb._tcp.           "
	for _, forged := range []string{"x\n0 Rmv 0 17 . . NAS", "x\n 0:00:00.000 Rmv 0 17 . . NAS"} {
		if got := parseBrowse(context.Background(), head+add+"NAS\n"+add+forged+"\n"); !slices.Contains(got, "NAS") {
			t.Errorf("%q removed another name: %q", forged, got)
		}
	}
}

func TestOutputThatIsCutOrTooLong(t *testing.T) {
	t.Parallel()
	h := load(t)
	h["arp -an"] = "PART" + strings.Join(strings.SplitAfter(h["arp -an"], "\n")[:3], "")
	if res, _ := read(t, &Reader{}, h, now); !strings.Contains(gaps(res), "arp did not finish in time") {
		t.Error(gaps(res))
	}
	h = load(t)
	h["arp -an"] += strings.Repeat("rubbish\n", 1<<20)
	if res, _ := read(t, &Reader{}, h, now); len(res.Things) != 9 || !strings.Contains(gaps(res), "the end of what arp printed") {
		t.Errorf("%d things\n%s", len(res.Things), gaps(res))
	}
}
