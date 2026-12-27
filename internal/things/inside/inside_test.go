package inside

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/probe"
	_ "github.com/consolelabs/minihost/internal/testenv"
	"github.com/consolelabs/minihost/internal/things"
)

var now = time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)

// fake answers a command by the start of its line, "hang" waits for the end of ctx.
type fake struct {
	cmds, files map[string]string
}

func (f fake) env() things.Env {
	return things.Env{Home: "/Users/noa", Now: func() time.Time { return now },
		File: func(p string) ([]byte, error) {
			if s, ok := f.files[p]; s == "hang" {
				select {}
			} else if s == "refused" {
				return nil, fs.ErrPermission
			} else if ok {
				return []byte(s), nil
			}
			return nil, fs.ErrNotExist
		},
		Run: func(ctx context.Context, name string, args ...string) probe.CmdResult {
			line := strings.Join(append([]string{name}, args...), " ")
			if name == "/bin/sh" { // command -v
				for c := range f.cmds {
					if p, _, _ := strings.Cut(c, " "); strings.HasSuffix(p, "/"+args[3]) {
						return probe.CmdResult{Stdout: p + "\n"}
					}
				}
				return probe.CmdResult{ExitCode: 127, Stderr: "canary-secret"}
			}
			out, ok := f.cmds[line]
			switch {
			case !ok:
				return probe.CmdResult{ExitCode: 2, Err: &exec.Error{Name: name, Err: exec.ErrNotFound}}
			case out == "hang":
				<-ctx.Done()
				return probe.CmdResult{ExitCode: 2, Err: ctx.Err()}
			case out == "fail":
				return probe.CmdResult{ExitCode: 1, Stdout: "canary-secret", Stderr: "canary-secret"}
			case out == "code 127":
				return probe.CmdResult{ExitCode: 127}
			case out == "refused":
				return probe.CmdResult{ExitCode: 2, Err: errors.New("canary-secret")}
			}
			return probe.CmdResult{Stdout: out}
		}}
}

func data(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const (
	lume, lumeT7    = "/bin/ls -1 /Users/noa/.lume", "/bin/ls -1 /Volumes/T 7/lume"
	lima, alive     = "/bin/ls -1 /Users/noa/.lima", "/bin/ps -axo uid=,pid=,comm="
	lumeArgs        = "/bin/ps -wwo args= -p 600"
	orbList         = "/Users/noa/.orbstack/bin/orb list --format json"
	orbStatus, ps   = "/Users/noa/.orbstack/bin/orb status", "/bin/ps -xo comm="
	utm             = "/Applications/UTM.app/Contents/MacOS/utmctl list"
	memsize, vmStat = "/usr/sbin/sysctl -n hw.memsize", "/usr/bin/vm_stat"
	pressure        = "/usr/bin/memory_pressure -Q"
	gpu, agx        = "/usr/sbin/ioreg -r -d 1 -c IOAccelerator", "/usr/sbin/ioreg -c AGXDeviceUserClient -r -d 1 -l"
	batt, upsSet    = "/usr/bin/pmset -g batt", "/usr/bin/pmset -g ups"
	nvGPU           = "/usr/bin/nvidia-smi --query-gpu=uuid,utilization.gpu,memory.used,memory.total,name --format=csv,noheader,nounits"
	nvApps          = "/usr/bin/nvidia-smi --query-compute-apps=gpu_uuid,pid,used_memory --format=csv,noheader,nounits"
	utmApp          = "/Applications/UTM.app/Contents/Info.plist"
)

// own puts the number of this user in an answer of ps.
func own(s string) string { return strings.ReplaceAll(s, "UID", strconv.Itoa(os.Geteuid())) }

func mac(t *testing.T) fake {
	const golden, broken = "/Users/noa/.lume/ci-golden/", "/Users/noa/.lima/alt/"
	return fake{files: map[string]string{utmApp: "x", "/Users/noa/.config/lume/config.yaml": data(t, "mac/lume.yaml"),
		"/Users/noa/.lume": "", golden + "config.json": `{"os":"macOS","memorySize":8589934592}`, golden + "sessions.json": `{"url":"vnc://:canary-secret@127.0.0.1:5901"}`,
		"/Volumes/T 7/lume": "", "/Volumes/T 7/lume/ci-golden/config.json": `{"memorySize":4294967296}`,
		"/Users/noa/.lima": "", "/Users/noa/.lima/default/lima.yaml": data(t, "mac/lima.yaml"), "/Users/noa/.lima/default/ha.pid": "501\n",
		broken + "lima.yaml": "memory: null\n", broken + "ha.pid": "77\n"}, cmds: map[string]string{
		lume: "ci-golden\ncache\n", lumeT7: "ci-golden\n", lima: "_config\nalt\ndefault\n",
		alive: own("    0     1 /sbin/launchd\n  UID    77 /usr/bin/limactl-not\n  UID   501 /opt/homebrew/bin/limactl\n  UID   600 /Applications/lume.app/Contents/MacOS/lume\n"), lumeArgs: "lume run ci-golden --vnc-password canary-secret --storage home\n", orbStatus: "Running\n", orbList: data(t, "mac/orb.json"),
		ps: "/sbin/launchd\n/Applications/OrbStack.app/Contents/MacOS/OrbStack\n/Applications/UTM.app/Contents/MacOS/UTM\n", utm: data(t, "mac/utm.txt"),
		memsize: "25769803776\n", vmStat: data(t, "mac/vm_stat.txt"), pressure: data(t, "mac/pressure.txt"),
		gpu: data(t, "mac/gpu.txt"), agx: data(t, "mac/agx.txt"), batt: data(t, "mac/ups-out.txt"), upsSet: data(t, "mac/ups-settings.txt")}}
}

// look runs the reader and prints it as one line for each thing, fact and gap.
func look(t *testing.T, r Reader, f fake) string {
	t.Helper()
	r.limit = 50 * time.Millisecond
	res, err := r.Read(context.Background(), f.env())
	if err != nil {
		t.Fatal(err)
	}
	if err := res.Check(); err != nil {
		t.Error(err)
	}
	if b, _ := json.Marshal(res); strings.Contains(string(b), "canary-secret") || strings.Contains(string(b), "@example.com") {
		t.Errorf("a secret or an address came out: %s", b)
	}
	var b strings.Builder
	for _, th := range res.Things {
		fmt.Fprintf(&b, "%s | %s | %s\n", th.ID, th.Name, th.On)
		for _, x := range th.Facts {
			fmt.Fprintf(&b, "%s %s = %s %s (%s)\n", th.ID, x.Name, x.Value, x.Unit, x.Sure)
			if x.MaxAge <= 0 || !x.At.Equal(now) {
				t.Errorf("%s %s has no age", th.ID, x.Name)
			}
			if x.Name == "memory_room" {
				fmt.Fprintf(&b, "room: %s\n", x.Source)
			}
			if x.Look != "" {
				fmt.Fprintf(&b, "%s %s look: %s\n", th.ID, x.Name, x.Look)
			}
		}
	}
	for _, g := range res.Gaps {
		fmt.Fprintf(&b, "gap %s: %s [%s]\n", g.What, g.Why, g.Right)
	}
	return b.String()
}

func want(t *testing.T, got string, lines ...string) {
	t.Helper()
	for _, l := range lines {
		no := strings.HasPrefix(l, "!")
		if strings.Contains(got, strings.TrimPrefix(l, "!")) == no {
			t.Errorf("want %q in:\n%s", l, got)
		}
	}
}

func TestMac(t *testing.T) {
	want(t, look(t, Reader{}, mac(t)),
		"vm:lume/home/ci-golden | ci-golden | machine:this\n", "vm:lume/home/ci-golden memory = 8589934592 bytes (read)",
		"vm:lume/home/ci-golden state = \"running\"  (guess)", "vm:lume/t7/ci-golden state = \"stopped\"",
		"vm:lima/default memory = 2147483648 bytes (guess)", "vm:lima/default state = \"running\"", "vm:lima/alt state = \"stopped\"", "!vm:lima/alt memory",
		"vm:orbstack/ubuntu state = \"running\"", "vm:orbstack/debian state = \"stopped\"", "gap memory of each machine in OrbStack",
		"| Máy của Hân 11 |", "55555 state = \"running\"", "| Windows for (address) |", "gap memory of each machine in UTM",
		"machine:this memory_total = 25769803776 bytes (read)", "machine:this memory_free = 40 percent (read)",
		"the memory of 2 of them is not known", "machine:this memory_room = 6553600000 bytes (guess)", // 400000 pages, less than 40 % and than 24 - 8 - 2 GiB
		"gpu:0 | Apple M4 | machine:this", "gpu:0 load = 6 percent (read)", "gpu:0 memory_used = 1226522624 bytes (read)",
		`gpu:0 program_time = {"Trình duyệt Hân":9,"WindowServer":3} seconds (guess)`,
		"ups:usb/Back-UPS ES 700G FW:871 charge = 84 percent (read)", "minutes_left = 67 minutes (guess)", "on_battery = true",
		"on_battery look: The power is out", "mac_off_at_charge = 20", "mac_off_at_minutes_left = 5", "!mac_off_after", "!InternalBattery")
}

func TestNothingFound(t *testing.T) {
	f := mac(t)
	f.files = nil
	for _, c := range []string{lume, lumeT7, lima, orbStatus, orbList, utm} {
		delete(f.cmds, c)
	}
	f.cmds[ps], f.cmds[gpu], f.cmds[batt], f.cmds[upsSet] = "/sbin/launchd\n", "", "Now drawing from 'AC Power'\n", ""
	want(t, look(t, Reader{}, f), "!gap", "!vm:", "!gpu:", "!ups:", "!memory_room", "!look:")
	// Little fits, and that is no fault of a Mac that has no virtual machine. Only macOS says that memory is short.
	const short = "memory_free look: macOS says that memory is short"
	f.cmds[memsize], f.cmds[vmStat] = "6442450944\n", strings.ReplaceAll(data(t, "mac/vm_stat.txt"), "Pages free:", "Pages free: 1.\nOld:")
	want(t, look(t, Reader{}, f), "memory_free = 40", "!memory_room", "!look:")
	f.cmds[pressure] = "free percentage: 9%"
	want(t, look(t, Reader{}, f), short)
	f.cmds[pressure], f.cmds["/usr/sbin/sysctl -n kern.memorystatus_vm_pressure_level"] = "free percentage: 40%", "2\n"
	want(t, look(t, Reader{}, f), short)
}

// One guest runs, and `old` has the session file of a run that is over.
func TestLumeTiesTheProgram(t *testing.T) {
	const golden, t7, old, run, stop = "vm:lume/home/ci-golden state", "vm:lume/t7/ci-golden state", "vm:lume/home/old state", ` = "running"`, ` = "stopped"`
	for args, w := range map[string][]string{
		"/opt/bin/lume run ci-golden --storage home":                                                        {golden + run, t7 + stop, old + stop},
		"/Applications/lume.app/Contents/MacOS/lume run ci-golden --vnc-port 1 --storage=/Volumes/T 7/lume": {golden + stop, t7 + run, old + stop},
		"lume run old --vnc-password canary-secret":                                                         {golden + stop, old + run},
		"lume run ci-golden":          {"!" + golden, "!" + t7, "!" + old}, // two places have it
		"lume run --display none old": {"!" + golden, "!" + old},
		"lume run older":              {"!" + golden, "!" + old},
		"lume serve":                  {"!" + golden, "!" + old},
	} {
		f := mac(t)
		f.cmds[lume], f.cmds[lumeArgs] = "ci-golden\nold\n", args+"\n"
		dir := strings.TrimPrefix(lume, "/bin/ls -1 ")
		f.files[dir+"/old/config.json"], f.files[dir+"/old/sessions.json"] = "{}", "{}"
		f.files["/Volumes/T 7/lume/ci-golden/sessions.json"] = "{}"
		want(t, look(t, Reader{}, f), w...)
	}
	f := mac(t) // with sudo, or when root started them, programs of another user can hold our guests
	f.cmds[alive] = strings.ReplaceAll(f.cmds[alive], own("\n  UID "), own("\n  9UID "))
	want(t, look(t, Reader{}, f), "!"+golden, "!vm:lima/default state", t7+stop, "vm:lima/alt state"+stop)
	f = mac(t) // our own program is still tied when another user has one too
	f.cmds[alive] += "9" + own("UID") + " 700 lume\n"
	want(t, look(t, Reader{}, f), golden+run)
}

// A closed OrbStack or UTM must not be asked for its list: that would open it.
func TestWakesNothing(t *testing.T) {
	for _, c := range [][2]string{{"Stopped\n", "/x/OrbStack"}, {"fail", "/x/OrbStack"}, {"Running\n", "/sbin/launchd"}} {
		f := mac(t)
		f.cmds[orbStatus], f.cmds[ps] = c[0], c[1]
		want(t, look(t, Reader{}, f), "!vm:orbstack", "!vm:utm", "gap virtual machines of orbstack: OrbStack does not run", "[Open OrbStack]", "[Open UTM]",
			"not known: the virtual machines of orbstack; not known: the virtual machines of UTM")
	}
}

func TestOneSourceBad(t *testing.T) {
	all := []string{lume, lumeT7, lima, alive, lumeArgs, orbStatus, orbList, utm, memsize, vmStat, pressure, gpu, agx, batt, upsSet}
	for _, c := range all {
		for how, why := range map[string]string{"hang": "it did not answer in time", "fail": "code 1", "refused": "it could not be started"} {
			if c == orbStatus && how == "fail" {
				continue // code 1 means stopped, see TestWakesNothing
			}
			t.Run(how+" "+c, func(t *testing.T) {
				t.Parallel()
				f := mac(t)
				f.cmds[c] = how
				got := look(t, Reader{}, f)
				if n := strings.Count(got, why); n != 1 && !(c == alive && n == 2) { // both lume and lima ask it
					t.Errorf("%d gaps say %q, want 1:\n%s", n, why, got)
				}
				if c != lima {
					want(t, got, "vm:lima/default |")
				}
			})
		}
	}
	f := mac(t)
	for _, c := range all {
		f.cmds[c] = "hang"
	}
	start := time.Now()
	want(t, look(t, Reader{}, f), "machine:this |", "!memory_room")
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("took %s", d)
	}
}

func TestBrokenOutput(t *testing.T) {
	long := strings.Repeat("ô", 300000)
	for name, c := range map[string]struct{ cmd, out, want string }{
		"orb cut":         {orbList, data(t, "mac/orb.json")[:60], "gap virtual machines of orbstack: " + unclear},
		"orb wrong type":  {orbList, `[{"name":"a","state":7},{"name":"b"}]`, "vm:orbstack/b |"},
		"orb no name":     {orbList, `[{"title":"a"}]`, "gap virtual machines of orbstack: " + unclear},
		"orb empty":       {orbList, "", "gap virtual machines of orbstack: " + unclear},
		"orb code 127":    {orbList, "code 127", "gap virtual machines of orbstack: it ended with code 127"},
		"orb too long":    {orbList, strings.Repeat("x", maxAnswer+1), "gap virtual machines of orbstack: its answer is too long"},
		"same id 1":       {orbList, `[{"name":"a"},{"name":"a"},{"name":"a#2"},{"name":"a"}]`, "vm:orbstack/a#3 |"},
		"long name":       {orbList, `[{"name":"` + long + `"}]`, "vm:orbstack/" + strings.Repeat("ô", 100)},
		"hidden signs":    {orbList, `[{"name":"a\u202eb\u200bc\u009bd\u2028e\u0007"}]`, "vm:orbstack/abc d e | abc d e |"},
		"utm cut":         {utm, data(t, "mac/utm.txt")[:70], "gap virtual machines of UTM: " + unclear},
		"memsize":         {memsize, "x", "gap memory of this machine: " + unclear},
		"vm_stat cut":     {vmStat, data(t, "mac/vm_stat.txt")[:150], "gap free memory by pages: " + unclear},
		"pressure":        {pressure, "percentage: 900%", "gap free memory by pressure: " + unclear},
		"gpu keys gone":   {gpu, `"PerformanceStatistics" = {` + long, "gap load of the GPU: macOS does not say it"},
		"agx keys gone":   {agx, "+-o AGXDeviceUserClient " + long, "gap programs that use the GPU: macOS names none"},
		"pmset":           {batt, "?", "gap UPS on USB: " + unclear},
		"ups says little": {batt, "Now drawing from 'AC Power'\n -My UPS\t\n", "gap charge of My UPS"},
		"ups 0:00":        {batt, "Now drawing from 'UPS Power'\n -A (id=1)\t9%; discharging; 0:00 remaining\n", "! minutes_left"},
		"ups row no tab":  {batt, "Now drawing from 'UPS Power'\n -APC 100%; discharging\n", "gap UPS on USB: " + unclear},
		"ups power, full": {batt, "Now drawing from 'UPS Power'\n -APC (id=1)\t100%; charged; 0:00 remaining present: true\n", "!on_battery ="},
		"ups power, AC":   {batt, "Now drawing from 'UPS Power'\n -APC (id=1)\t100%; AC attached; not charging present: true\n", "gap if APC is on battery: macOS says two different things"},
		"AC, discharging": {batt, "Now drawing from 'AC Power'\n -APC (id=1)\t50%; discharging; 1:00 remaining\n", "! minutes_left"},
		"ups not present": {batt, "Now drawing from 'AC Power'\n -APC (id=1)\t0%; charging present: false\n", "gap charge of APC"},
		"two of one name": {batt, "Now drawing from 'AC Power'\n -APC (id=2)\t9%; charging\n -APC (id=1)\t8%; charging\n", "ups:usb/APC/1 charge = 8 "},
		"gpu 900":         {gpu, strings.ReplaceAll(data(t, "mac/gpu.txt"), "%\"=6", "%\"=900"), "gap load of the GPU"},
		"ups charging":    {batt, data(t, "mac/ups-charging.txt"), "! minutes_left"},
		"ups on power":    {batt, data(t, "mac/ups-charging.txt"), "on_battery = false"},

		"little room": {pressure, "free percentage: 4%", "memory_room look: Only about 1.0 GB"},
	} {
		t.Run(name, func(t *testing.T) {
			f := mac(t)
			f.cmds[c.cmd] = c.out
			got := look(t, Reader{}, f)
			want(t, got, c.want)
			if len(got) > 10000 {
				t.Errorf("%d bytes came out", len(got))
			}
		})
	}
}

func TestNUT(t *testing.T) {
	f := mac(t)
	const cmd, clients = "/usr/local/bin/upsc noa-ups@noa-nas.local", "/usr/local/bin/upsc -c noa-ups@noa-nas.local"
	r := Reader{UPS: "noa-ups@noa-nas.local"}
	want(t, look(t, r, f), "gap UPS noa-ups: the program upsc is not found")
	f.cmds[cmd], f.cmds[clients] = data(t, "nut.txt"), "127.0.0.1\n::ffff:127.0.0.1\n::1\nfd00::9\nfd00::5\n169.254.7.5\n" // private-data: allow a made-up private address
	want(t, look(t, r, f), "ups:nut/noa-ups@noa-nas.local | Smart-UPS 1500 |", "noa-nas.local charge = 100", "noa-nas.local minutes_left = 31 minutes (guess)",
		"noa-nas.local load = 23 percent (read)", "noa-nas.local on_battery = false",
		`noa-nas.local listeners = ["127.0.0.1","169.254.7.5","::1","fd00::5","fd00::9"]  (said)`, "!hangs", "!gap which computers") // private-data: allow a made-up private address
	for out, w := range map[string][]string{
		"":                           {"noa-nas.local listeners = []  (said)", "!gap which computers"},
		"fd00::5\n203.0.113.7\n":     {`listeners = ["fd00::5"]`, "gap which computers listen to Smart-UPS 1500: 1 of them have an address outside the home", "!203.0.113"}, // private-data: allow a made-up private address
		"203.0.113.7\n2001:db8::7\n": {"!listeners =", ": 2 of them have", "!203.0.113", "!2001:db8"},
		"fd00::5\ncanary-secret\n":   {`listeners = ["fd00::5"]`, "gap which computers listen to Smart-UPS 1500: " + unclear}, // private-data: allow a made-up private address
		"canary-secret":              {"!listeners =", "gap which computers"},
		"fail":                       {"!listeners =", "gap which computers listen to Smart-UPS 1500: it ended with code 1", "noa-nas.local charge = 100"},
		"hang":                       {"!listeners =", "gap which computers listen to Smart-UPS 1500: it did not answer in time", "noa-nas.local charge = 100"},
	} {
		f.cmds[clients] = out
		want(t, look(t, r, f), w...)
	}
	f.cmds[cmd] = "battery.charge: 250\nbattery.runtime: NaN\nups.status: OB LB\nups.lo"
	want(t, look(t, r, f), "noa-nas.local on_battery = true", "gap charge of noa-ups", "gap minutes_left of noa-ups", "gap load of noa-ups", "!noa-nas.local charge", "!noa-nas.local load")
	f.cmds[cmd] = "fail"
	want(t, look(t, r, f), "gap UPS noa-ups: it ended with code 1", "!ups:nut")
	want(t, look(t, Reader{UPS: "-l"}, f), "gap UPS of Network UPS Tools")
}

func TestLinux(t *testing.T) {
	f := fake{files: map[string]string{"/proc/meminfo": "", "/proc/4242/comm": "My App\n", "/proc/4243/comm": "python3\n"}, cmds: map[string]string{}}
	want(t, look(t, Reader{}, f), "!gpu:", "!gap GPU", "!gap UPS")
	f.cmds[nvGPU], f.cmds[nvApps] = data(t, "linux/gpu.csv"), data(t, "linux/apps.csv")
	want(t, look(t, Reader{}, f), "gpu:GPU-aaaa | NVIDIA GeForce RTX 4090 |", "GPU-aaaa load = 37 percent", "GPU-aaaa memory_used = 8517582848 bytes", "GPU-aaaa memory_total = 25769803776 bytes",
		`program_memory = {"My App":6291456000,"python3":104857600} bytes (read)`, "gap some programs", "gap load of Tesla P4", "!GPU-bbbb load")
	f.cmds[nvGPU] = "GPU-aaaa, 3"
	want(t, look(t, Reader{}, f), "gap GPU: "+unclear)
	f.cmds[nvGPU] = "hang"
	want(t, look(t, Reader{}, f), "gap GPU: it did not answer in time")
}

// Files that are broken, endless or not to be read never make a machine look stopped.
func TestBadFiles(t *testing.T) {
	for name, c := range map[string][3]string{
		"pid":          {"/Users/noa/.lima/default/ha.pid", "x", "vm:lima/default"},
		"pid too long": {"/Users/noa/.lima/default/ha.pid", strings.Repeat("1", maxFile+1), "vm:lima/default"},
		"session cut":  {"/Users/noa/.lume/ci-golden/sessions.json", `{"url":"vnc://:canary-secret`, "vm:lume/home/ci-golden"},
		"config cut":   {"/Users/noa/.lume/ci-golden/config.json", `{"memorySize":8`, "vm:lume/home/ci-golden"},
		"disk gone":    {"/Users/noa/.lume/ci-golden/sessions.json", "hang", "vm:lume/home/ci-golden"},
		"not allowed":  {"/Users/noa/.lume/ci-golden/sessions.json", "refused", "vm:lume/home/ci-golden"},
	} {
		t.Run(name, func(t *testing.T) {
			f := mac(t)
			f.files[c[0]] = c[1]
			want(t, look(t, Reader{}, f), c[2]+" |", "!"+c[2]+" state", "gap ")
		})
	}
	f := mac(t)
	delete(f.files, "/Volumes/T 7/lume")
	want(t, look(t, Reader{}, f), "gap virtual machines of lume in t7: the folder is not there", "!vm:lume/t7")
	f.files["/Users/noa/.config/lume/config.yaml"] = "?"
	want(t, look(t, Reader{}, f), "gap virtual machines of lume: "+unclear)
}

// TestLive prints what the reader finds here: MINIHOST_LIVE=1 go test -v -run TestLive
func TestLive(t *testing.T) {
	if os.Getenv("MINIHOST_LIVE") == "" {
		t.Skip("reads this machine only when asked")
	}
	home, _ := os.UserHomeDir()
	env := things.Env{Run: (&probe.OSRunner{}).Run, File: os.ReadFile, Now: time.Now, Home: home}
	start := time.Now()
	res, err := Reader{UPS: os.Getenv("MINIHOST_UPS")}.Read(context.Background(), env)
	b, _ := json.MarshalIndent(res, "", "  ")
	t.Logf("%s\n%s", time.Since(start), b)
	if err = errors.Join(err, res.Check()); err != nil {
		t.Error(err)
	}
}
