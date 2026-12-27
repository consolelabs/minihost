package machines

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/fleet"
	"github.com/consolelabs/minihost/internal/probe"
	_ "github.com/consolelabs/minihost/internal/testenv"
	"github.com/consolelabs/minihost/internal/things"
)

// The home of Noa: this Mac, a laptop, a build Mac that another team shares, and a rented server.
var (
	now  = time.Date(2026, 12, 24, 10, 5, 0, 0, time.UTC)
	home = &config.Config{
		Devices: []config.DeviceSpec{
			{ID: "mini", State: "joined", TailscaleName: "noa-mini", PrimaryHost: true},
			{ID: "air", State: "joined", TailscaleName: "noa-air", SSHAlias: "air", FleetAccess: "jobs"},
			{ID: "build", State: "joined", TailscaleName: "noa-build", FleetAccess: "runnerpool"},
		},
		DeviceIsolation: []config.IsolationSpec{{From: "mini", To: "noa-far"}},
	}
)

func ago(d time.Duration) string { return now.Add(-d).Format(time.RFC3339) }

const (
	disk   = `"load":{"load1":1.9,"cores":10},"disks":[{"mount":"/","used_pct":74}]`
	more   = `,"last_backup":{"value":"2026-12-21T22:00:00Z"},"memory_free_percent":{"value":41},"virtual_machines":{"value":["dev"]}`
	rows   = disk + more
	runner = `"runner":{"state":"busy","connected":true,"last_contact":"2026-12-24T10:03:00Z","disk":"normal","running_jobs":2}`
)

// saved is the file of one machine as `fleet status` writes it.
func saved(id, state, reason, readAt, asOf, rest string) string {
	return fmt.Sprintf(`{"schema_version":1,"id":%q,"state":%q,"reason":%q,"read_at":%q,"as_of":%q%s}`, id, state, reason, readAt, asOf, rest)
}

func answer(s string) string { return `,"answer":{` + s + `}` }

// look runs the reader on a home with these files. It fails when the reader asks more than the names.
func look(t *testing.T, dir string, files ...string) things.Result {
	t.Helper()
	folder := filepath.Join(dir, ".local/state/minihost/fleet")
	err := os.MkdirAll(folder, 0o700)
	for i := 0; i < len(files); i += 2 {
		err = errors.Join(err, os.WriteFile(filepath.Join(folder, files[i]+".json"), []byte(files[i+1]), 0o600))
	}
	res, readErr := Reader{home}.Read(t.Context(), things.Env{Run: names(t), Now: func() time.Time { return now }, Home: dir})
	if err := errors.Join(err, readErr, res.Check()); err != nil {
		t.Fatal(err)
	}
	return res
}

func names(t *testing.T) func(context.Context, string, ...string) probe.CmdResult {
	return func(_ context.Context, name string, args ...string) probe.CmdResult {
		if name == "/usr/bin/ssh" && args[0] == "-G" {
			return probe.CmdResult{Stdout: "hostname noa-air\n"}
		} else if !strings.HasSuffix(strings.ToLower(name), "/tailscale") || !slices.Contains(args, "status") {
			t.Errorf("it ran %s %v", name, args)
		}
		return probe.CmdResult{Stdout: `{"BackendState":"Running","Self":{"DNSName":"noa-mini.example.ts.net."}}`}
	}
}

// say writes the facts of a thing in one line: name=value, "@" and the age when it is not now, "!" for a look.
func say(res things.Result, id string) string {
	var out []string
	i := slices.IndexFunc(res.Things, func(th things.Thing) bool { return th.ID == id })
	for _, f := range res.Things[i].Facts {
		s := f.Name + "=" + strings.Trim(string(f.Value), `"`) + "@" + now.Sub(f.At).String()
		if f.Look != "" {
			s += "!"
		}
		if f.Old(now) {
			s += " old"
		}
		if f.Name != "tailscale_name" {
			out = append(out, strings.Replace(s, "@0s", "", 1))
		}
	}
	return strings.Join(out, ", ")
}

func gaps(res things.Result) (out string) {
	for _, g := range res.Gaps {
		out += g.What + ": " + g.Why + "\n"
	}
	return out
}

const air, build, far = "machine:air", "machine:build", "machine:noa-far"

var last, hour, three = ago(time.Minute), ago(time.Hour), ago(3 * time.Hour)

// The moves between the states are tested in internal/fleet with a fake ssh, Hub and Watchkeeper.
// Here stands what comes out of the file that each move leaves.
func TestFiles(t *testing.T) {
	const oldRows = "cores=10@3h0m0s, disk_used=74@3h0m0s old, last_backup=2026-12-21T22:00:00Z@3h0m0s, load=1.9@3h0m0s old, " +
		"memory_free=41@3h0m0s old, "
	const oldVMs = ", virtual_machines=[\"dev\"]@3h0m0s old"
	const good = "cores=10@1m0s, disk_used=74@1m0s, last_backup=2026-12-21T22:00:00Z@1m0s, load=1.9@1m0s, memory_free=41@1m0s, state=up@1m0s, virtual_machines=[\"dev\"]@1m0s"
	const runs = "runner_disk=normal@1m0s, runner_state=busy@1m0s, running_jobs=2@1m0s, state=up@1m0s"
	kept := func(state, reason string) string { return saved("air", state, reason, last, three, answer(rows)) }
	up := func(answers string) string { return saved("air", "up", "", last, last, answer(answers)) }
	hub := func(answers string) string { return saved("build", "up", "", last, last, answer(answers)) }
	server := func(reason, readAt, heard, rest string) string {
		return saved("noa-far", "isolated", reason, readAt, heard, rest)
	}
	const yes, no = `,"alive":true`, `,"alive":false`
	for _, tc := range []struct{ id, name, file, want, gap string }{
		{air, "NR-01 away", kept("away", "hub_not_connected"), oldRows + "reason=hub_not_connected@1m0s, state=away@1m0s" + oldVMs, ""},
		{air, "NR-02 silence only", kept("old", "hub_silent"), oldRows + "reason=hub_silent@1m0s, state=old@1m0s" + oldVMs, ""},
		{air, "NR-03 falls asleep in a read", kept("away", "no_new_contact"), oldRows + "reason=no_new_contact@1m0s, state=away@1m0s" + oldVMs, ""},
		{air, "NR-04 awake but silent", kept("old", "awake_no_answer"), oldRows + "reason=awake_no_answer@1m0s, state=old@1m0s" + oldVMs, ""},
		{air, "NR-05 key", kept("refused", "key_refused"), oldRows + "reason=key_refused@1m0s, state=refused@1m0s!" + oldVMs, ""},
		{air, "NR-05 host key", kept("refused", "host_key_changed"), oldRows + "reason=host_key_changed@1m0s, state=refused@1m0s!" + oldVMs, ""},
		{air, "NR-05 then good, NR-06 slow but whole", up(rows), good, ""},
		{air, "NR-06 half an answer", kept("old", "no_answer"), oldRows + "reason=no_answer@1m0s, state=old@1m0s" + oldVMs, ""},
		{air, "NR-08 older helper", up(`"load":{"load1":1.9,"cores":10}`), "cores=10@1m0s, load=1.9@1m0s, state=up@1m0s", "The disk of Air: The helper on the laptop is older"},
		{air, "NR-09 other version", kept("refused", "schema_differs"), oldRows + "reason=schema_differs@1m0s, state=refused@1m0s!" + oldVMs, ""},
		{air, "NR-09 unknown field", up(rows + `,"secret":"x"`), good, ""},
		{air, "NR-12 clock is wrong", up(rows + `,"clock_off_s":10800`), good, "The clock of Air: It is 180 minutes ahead of"},
		{air, "NR-15 broken file", up(rows)[:90], "state=unread", "The state of Air: There is no saved answer"},
		{air, "never answered", saved("air", "old", "no_answer", last, "", ""), "reason=no_answer@1m0s, state=old@1m0s", "All but the state of Air: It never"},
		{air, "time of tomorrow", saved("air", "up", "", ago(-24*time.Hour), last, answer(rows)), "", "The saved answer of Air: Its time is ahead"},
		{far, "up", server("", last, ago(2*time.Minute), yes), "alive=true@2m0s", ""},
		{far, "NR-13 down", server("", last, hour, no), "alive=false@1h0m0s!", ""},
		{far, "down, asked long ago", server("", hour, three, no), "alive=false@3h0m0s old", ""},
		{far, "heard 300 years ago", server("", last, "1700-01-01T00:00:00Z", yes), "alive=true@2562047h47m16.854775807s old", ""},
		{far, "never heard", server("", last, "", no), "alive=false@1m0s!", "The last sign of life of Far: Watchkeeper never heard it"},
		{far, "time of tomorrow, rented", server("", ago(-24*time.Hour), last, yes), "", "The saved answer of Far: Its time is ahead of the clock of this Mac, so the word of Watchkeeper"},
		{far, "NR-14 silent", server("no_answer", last, hour, yes), "alive=true@1h0m0s old", "News of Far: Watchkeeper did not answer"},
		{far, "NR-14 refused", server("watch_key_refused", last, hour, yes), "alive=true@1h0m0s old", "News of Far: Watchkeeper refused the key"},
		{far, "NR-15 broken", `{"schema_ver`, "", "The state of Far: There is no saved answer"},
		{far, "NR-16 only alive", server("", last, last, yes+answer(rows+","+runner)), "alive=true@1m0s", ""},
		{build, "NR-16 only the runner", hub(rows + `,"groups":[{"id":"x","rows":[{"name":"secret.job"}]}],` + runner), runs, ""},
		{build, "gone runner", hub(strings.Replace(runner, "true", "false", 1)), strings.Replace(runs, "busy", "offline", 1), ""},
		{build, "no word", hub(`"runner":{"state":"unknown","connected":true,"disk":"unknown"}`), "state=up@1m0s", "The number of running jobs of Build: The Hub did not say it"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// One bad answer costs only itself: the build Mac has all its facts next to it.
			res := look(t, t.TempDir(), "air", up(rows), "noa-far", server("", last, last, yes), "build", hub(runner), strings.TrimPrefix(tc.id, prefix), tc.file)
			if got := say(res, tc.id); got != tc.want || tc.id != build && say(res, build) != runs {
				t.Errorf("got  %s\nwant %s\nnext to it %s", got, tc.want, say(res, build))
			}
			if g := gaps(res); strings.Contains(fmt.Sprint(res), "secret") || !strings.Contains(g, tc.gap) || (tc.gap == "") != (g == "") {
				t.Errorf("gaps %q, want %q", g, tc.gap)
			}
		})
	}
}

// The three facts of 24 December 2026: what the laptop does not say is a gap, never 0 and never "None".
func TestThreeFacts(t *testing.T) {
	const base = "cores=10@1m0s, disk_used=74@1m0s, load=1.9@1m0s, "
	for _, tc := range []struct{ name, more, want, gap string }{
		{"older helper", "", base + "state=up@1m0s", "The last backup of Air: " + older + "\nThe free memory of Air: " + older + "\nThe virtual machines of Air: " + older + "\n"},
		{"it could not read them", `,"last_backup":{"why":"no right"},"memory_free_percent":{"why":"no word"},"virtual_machines":{"why":"no list"}`,
			base + "state=up@1m0s", "The last backup of Air: no right\nThe free memory of Air: no word\nThe virtual machines of Air: no list\n"},
		{"none and nothing free", `,"last_backup":{"value":"2026-12-24T10:04:00Z"},"memory_free_percent":{"value":0},"virtual_machines":{"value":[]}`,
			"cores=10@1m0s, disk_used=74@1m0s, last_backup=2026-12-24T10:04:00Z@1m0s, load=1.9@1m0s, memory_free=0@1m0s, state=up@1m0s, virtual_machines=[]@1m0s", ""},
		{"part of the list", strings.Replace(more, `["dev"]`, `["dev"],"why":"not all"`, 1),
			"cores=10@1m0s, disk_used=74@1m0s, last_backup=2026-12-21T22:00:00Z@1m0s, load=1.9@1m0s, memory_free=41@1m0s, state=up@1m0s, virtual_machines=[\"dev\"]@1m0s", "The virtual machines of Air: not all\n"},
		{"backup of tomorrow", strings.Replace(more, "12-21", "12-25", 1),
			base + "memory_free=41@1m0s, state=up@1m0s, virtual_machines=[\"dev\"]@1m0s", "The last backup of Air: Its time is ahead of the clock of this Mac\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := look(t, t.TempDir(), "air", saved("air", "up", "", last, last, answer(disk+tc.more)), "build", saved("build", "up", "", last, last, answer(runner)),
				"noa-far", saved("noa-far", "isolated", "", last, last, `,"alive":true`))
			if got, g := say(res, air), gaps(res); got != tc.want || g != tc.gap {
				t.Errorf("got  %s\nwant %s\ngaps %q\nwant %q", got, tc.want, g, tc.gap)
			}
		})
	}
}

// NR-07: another read holds the lock. A second `fleet status` gives what is saved, and so does the reader.
func TestTwoReadsAtOnce(t *testing.T) {
	dir := t.TempDir()
	look(t, dir, "air", saved("air", "up", "", last, last, answer(rows)))
	f, err := os.OpenFile(filepath.Join(dir, ".local/state/minihost/fleet/air.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	// With a read this node would be refused: there is no key and no known host in this home.
	rep, _, err := fleet.Status(t.Context(), home, fleet.Options{Runner: asks{env: things.Env{Run: names(t)}}, Home: dir, NodeID: "air", Now: now})
	if got := say(look(t, dir), air); err != nil || rep.Nodes[0].State != fleet.Up || *rep.Nodes[0].ReadAt != last || !strings.Contains(got, ", state=up@1m0s") {
		t.Fatalf("%v, %+v, %s", err, rep.Nodes, got)
	}
}

func TestNamesThatCannotBeChecked(t *testing.T) {
	env := things.Env{Now: func() time.Time { return now }, Home: t.TempDir(), Run: func(context.Context, string, ...string) probe.CmdResult {
		return probe.CmdResult{Err: os.ErrNotExist}
	}}
	if res, err := (Reader{home}).Read(t.Context(), env); err != nil || len(res.Things) != 0 || !strings.HasPrefix(gaps(res), "Other machines: ") {
		t.Error(res, err)
	}
}

// The names come from the ids, so a laptop and a server can have the same. The gaps are found by name, so each name gets its id.
func TestTwoWithOneName(t *testing.T) {
	cfg := &config.Config{Devices: []config.DeviceSpec{home.Devices[0], home.Devices[1]}, DeviceIsolation: home.DeviceIsolation}
	cfg.Devices[1].ID = "far"
	dir := t.TempDir()
	look(t, dir, "far", saved("far", "up", "", last, last, answer(rows)), "noa-far", saved("noa-far", "isolated", "", last, "", `,"alive":false`))
	res, err := (Reader{cfg}).Read(t.Context(), things.Env{Run: names(t), Now: func() time.Time { return now }, Home: dir})
	var got string
	for _, th := range res.Things {
		got += th.Name + ", "
	}
	if g := gaps(res); err != nil || got != "Far (far), Far (noa-far), " || !strings.Contains(g, "The last sign of life of Far (noa-far): ") {
		t.Errorf("%v, %s\n%s", err, got, g)
	}
}

func TestIDsOfMiniHost(t *testing.T) {
	cfg := &config.Config{Devices: []config.DeviceSpec{home.Devices[0], {ID: "this", State: "joined", TailscaleName: "noa-x"}, {ID: "gateway", State: "joined", TailscaleName: "noa-y"}}}
	res, err := (Reader{cfg}).Read(t.Context(), things.Env{Run: names(t), Now: func() time.Time { return now }, Home: t.TempDir()})
	if g := gaps(res); err != nil || len(res.Things) != 0 || !strings.Contains(g, "All of This: Mini Host uses the id this") || !strings.Contains(g, "uses the id gateway") {
		t.Error(err, res)
	}
}

// onNet is a thing as the reader found makes it, heard some time ago.
func onNet(id, hosts string, heard time.Duration) things.Thing {
	f := func(name, v string) things.Fact {
		return things.Fact{Name: name, Value: things.Val(v), Sure: things.Said, Source: "dns-sd", At: now.Add(-heard), MaxAge: 5 * time.Minute}
	}
	return things.Thing{ID: id, Kind: "machine", Name: "x", Facts: []things.Fact{f("host_name", hosts), f("address", "192.0.2.7")}}
}

func TestLink(t *testing.T) {
	const this = "machine:this"
	base := func(more ...things.Thing) []things.Thing {
		res := look(t, t.TempDir(), "air", saved("air", "away", "hub_not_connected", last, ago(3*time.Minute), answer(rows)))
		return append(res.Things, more...)
	}
	ids := func(all []things.Thing) (out string) {
		for _, th := range all {
			out += th.ID + " "
		}
		return out
	}
	alone := ids(base())
	uses := things.Thing{ID: "port:1", On: "machine:noa-a.local", Needs: []string{"machine:noa-a.local"}, Facts: []things.Fact{{Name: "machine", Value: things.Val("machine:noa-a.local")}}}
	// NR-11: 74% of 10:02 stays, 60% of 09:00 is not shown.
	seen := onNet("machine:noa-a.local", "Noa-Air.local, noa-other.local", time.Minute)
	seen.Facts = append(seen.Facts, things.Fact{Name: "disk_used", Value: things.Val(60), At: now.Add(-65 * time.Minute)})
	all := Link(base(seen, uses), this, now)
	if ids(all) != alone+"port:1 " || all[0].ID != air {
		t.Fatalf("one name, one thing: %s", ids(all))
	}
	fact := func(name string) things.Fact { return all[0].Facts[index(all[0], name)] }
	if fact("same_machine").Sure != things.Guess || text(all[0], "address") == "" || string(fact("disk_used").Value) != "74" {
		t.Errorf("%+v", all[0])
	}
	if text(all[0], "state") != "away" || !strings.HasPrefix(fact("state").Look, "Two answers disagree") {
		t.Errorf("NR-10: %+v", fact("state"))
	}
	if port := all[len(all)-1]; text(port, "machine") != air || port.On != air || port.Needs[0] != air {
		t.Errorf("a link leads nowhere: %+v", port)
	}
	silent := look(t, t.TempDir(), "air", saved("air", "away", "hub_silent", last, three, answer(rows))).Things
	if all = Link(append(silent, onNet("machine:noa-a.local", "noa-air.local", 0)), this, now); text(all[0], "address") == "" || fact("state").Look != "" {
		t.Error("the Hub said nothing, so it does not disagree")
	}
	all = Link(base(onNet("machine:noa-a.local", "noa-air.local", 10*time.Minute)), this, now)
	if fact("state").Look != "" {
		t.Error("heard 10 minutes ago is no second answer")
	}
	for name, more := range map[string][]things.Thing{
		"NR-17 same name twice": {onNet("machine:noa-a.local", "noa-air.local", 0), onNet("machine:noa-b.local", "noa-air.lan", 0)},
		"another name":          {onNet("machine:noa-a.local", "noa-air-2.local", 0)},
		"this Mac":              {onNet(this, "noa-air.local", 0)},
		"two names of ours":     {onNet("machine:noa-a.local", "noa-air.local, noa-build.local", 0)},
		"the rented server":     {onNet("machine:noa-a.local", "noa-far.local", 0)},
	} {
		if got, want := ids(Link(base(more...), this, now)), alone+ids(more); got != want {
			t.Errorf("%s: got %s, want %s", name, got, want)
		}
	}
}
