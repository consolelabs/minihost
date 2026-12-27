package fleet

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/probe"
)

// nodeSays is all that `node status` may tell. The owner agreed to jobs, load and the start disk on 22 December 2026,
// to the three after the jobs on 24 December 2026, and to the use of processor and network on 26 December 2026. The ssh key does not stop a wider answer, this list does:
// a new line here needs a new yes of the owner.
var nodeSays = strings.Fields(`
	schema_version checked_at cli_version errors
	load load.load1 load.cores disks disks.mount disks.used_pct
	jobs jobs.label jobs.running jobs.last_exit_code jobs.last_exit_text jobs.state jobs.restarted_after_exit
	jobs.packaging jobs.associated_bundle_id jobs.start_mode jobs.run_count jobs.next_run
	last_backup last_backup.value last_backup.why
	memory_free_percent memory_free_percent.value memory_free_percent.why
	virtual_machines virtual_machines.value virtual_machines.why
	use use.off use.as_of use.why use.value
	use.value.hour use.value.hour.cpu_ms use.value.hour.cpu_ms.used use.value.hour.cpu_ms.measured_percent use.value.hour.network_in use.value.hour.network_in.used use.value.hour.network_in.measured_percent use.value.hour.network_out use.value.hour.network_out.used use.value.hour.network_out.measured_percent use.value.hour.programs use.value.hour.programs.name use.value.hour.programs.cpu_ms use.value.hour.programs.network_in use.value.hour.programs.network_out
	use.value.day use.value.day.cpu_ms use.value.day.cpu_ms.used use.value.day.cpu_ms.measured_percent use.value.day.network_in use.value.day.network_in.used use.value.day.network_in.measured_percent use.value.day.network_out use.value.day.network_out.used use.value.day.network_out.measured_percent use.value.day.programs use.value.day.programs.name use.value.day.programs.cpu_ms use.value.day.programs.network_in use.value.day.programs.network_out
	use.value.week use.value.week.cpu_ms use.value.week.cpu_ms.used use.value.week.cpu_ms.measured_percent use.value.week.network_in use.value.week.network_in.used use.value.week.network_in.measured_percent use.value.week.network_out use.value.week.network_out.used use.value.week.network_out.measured_percent use.value.week.programs use.value.week.programs.name use.value.week.programs.cpu_ms use.value.week.programs.network_in use.value.week.programs.network_out
	use.value.month use.value.month.cpu_ms use.value.month.cpu_ms.used use.value.month.cpu_ms.measured_percent use.value.month.network_in use.value.month.network_in.used use.value.month.network_in.measured_percent use.value.month.network_out use.value.month.network_out.used use.value.month.network_out.measured_percent use.value.month.programs use.value.month.programs.name use.value.month.programs.cpu_ms use.value.month.programs.network_in use.value.month.programs.network_out
	use.value.days use.value.days.day use.value.days.cpu_ms use.value.days.cpu_ms.used use.value.days.cpu_ms.measured_percent use.value.days.network_in use.value.days.network_in.used use.value.days.network_in.measured_percent use.value.days.network_out use.value.days.network_out.used use.value.days.network_out.measured_percent`)

// fields gives the names in the JSON of a type, also those of the types in it.
func fields(t *testing.T, of reflect.Type, prefix string) (out []string) {
	for of.Kind() == reflect.Pointer || of.Kind() == reflect.Slice {
		of = of.Elem()
	}
	if k := of.Kind(); k == reflect.Map || k == reflect.Interface {
		t.Errorf("%s can hold anything", prefix)
	} else if k != reflect.Struct {
		return nil
	}
	for i := range of.NumField() {
		f := of.Field(i)
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if f.Anonymous && name == "" {
			out = append(out, fields(t, f.Type, prefix)...)
		} else if name != "-" {
			if name == "" {
				name = f.Name
			}
			out = append(append(out, prefix+name), fields(t, f.Type, prefix+name+".")...)
		}
	}
	return out
}

func TestNodeStatusTellsNothingElse(t *testing.T) {
	got := fields(t, reflect.TypeFor[NodeStatus](), "")
	slices.Sort(got)
	want := slices.Sorted(slices.Values(nodeSays))
	if !slices.Equal(got, want) {
		t.Errorf("node status tells other things than the owner agreed to\ngot  %v\nwant %v", got, want)
	}
}

// laptop answers like the laptop of Noa. A command that is not in cmds is not on it.
type laptop struct {
	nodeStubRunner
	cmds map[string]probe.CmdResult
	slow string        // ends when it is stopped
	deaf string        // does not even end then
	end  chan struct{} // lets the deaf one go
}

func (r *laptop) Run(ctx context.Context, name string, args ...string) probe.CmdResult {
	line := name + " " + strings.Join(args, " ")
	if r.slow != "" && strings.HasPrefix(line, r.slow) {
		<-ctx.Done()
		return probe.CmdResult{ExitCode: 2, Err: ctx.Err()}
	} else if r.deaf != "" && strings.HasPrefix(line, r.deaf) {
		<-r.end
	} else if res, ok := r.cmds[line]; ok {
		return res
	}
	return r.nodeStubRunner.Run(ctx, name, args...)
}

const (
	tmDisks = "/usr/bin/tmutil destinationinfo"
	tmLast  = "/usr/bin/tmutil latestbackup"
	free    = "/usr/bin/memory_pressure -Q"
)

func noasLaptop(home string) *laptop {
	return &laptop{nodeStubRunner: nodeStubRunner{home: home}, cmds: map[string]probe.CmdResult{
		tmDisks: {Stdout: "Name          : Backup\nKind          : Local\nID            : 1\n"},
		tmLast:  {Stdout: "/Volumes/.timemachine/1/2026-12-21-220000.backup/2026-12-21-220000.backup\n"},
		free:    {Stdout: "System-wide memory free percentage: 41%\n"},
	}}
}

// asked runs `node status` there and gives the three facts as the main Mac gets them.
func asked(t *testing.T, r *laptop, limit time.Duration) (string, int) {
	t.Helper()
	ns, code := CollectNodeStatus(t.Context(), NodeStatusOptions{Runner: r, Home: r.home, Version: "v", CoreCount: 10, Now: now, Timeout: limit})
	raw, err := json.Marshal(ns)
	must(t, err)
	got, err := decodeAirAnswer(raw)
	must(t, err)
	if len(got.Jobs) != 5 || got.Load == nil || len(got.Disks) != 1 {
		t.Errorf("it cost the jobs, the load or the disk: %s", raw)
	}
	raw, err = json.Marshal(got.Allowed)
	must(t, err)
	return string(raw), code
}

func TestLaptopTellsThreeFacts(t *testing.T) {
	backup := time.Date(2026, 12, 21, 22, 0, 0, 0, time.Local)
	good := `{"last_backup":{"value":"` + stamp(backup) + `"},"memory_free_percent":{"value":41},"virtual_machines":{"value":`
	vm := func(home string) {
		must(t, os.MkdirAll(home+"/.lima/dev", 0o700))
		must(t, os.WriteFile(home+"/.lima/dev/lima.yaml", []byte("memory: 4GiB\nenv: {TOKEN: canary}\n"), 0o600))
	}
	for name, tc := range map[string]struct {
		change func(*laptop)
		want   string
	}{
		"all three, no machine": {func(*laptop) {}, good + `[]}}`},
		"one machine": {func(r *laptop) {
			vm(r.home)
			r.cmds["/bin/ls -1 "+r.home+"/.lima"] = probe.CmdResult{Stdout: "_config\ndev\n"}
		}, good + `["dev"]}}`},
		"no list of machines": {func(r *laptop) {
			vm(r.home)
			r.cmds["/bin/ls -1 "+r.home+"/.lima"] = probe.CmdResult{ExitCode: 1, Stderr: "canary: Operation not permitted"}
		}, `"virtual_machines":{"why":"A program for virtual machines could not be asked"}`},
		"U9 no right": {func(r *laptop) {
			r.cmds[tmLast] = probe.CmdResult{ExitCode: 80, Stderr: "canary: latestbackup requires Full Disk Access privileges."}
		}, `{"last_backup":{"why":"macOS shows it only to a program with Full Disk Access"},"memory_free_percent":{"value":41}`},
		"no Time Machine": {func(r *laptop) {
			r.cmds[tmDisks] = probe.CmdResult{ExitCode: 1, Stderr: "tmutil: No destinations configured."}
		}, `{"last_backup":{"why":"Time Machine has no disk to save to"}`},
		"no backup named": {func(r *laptop) {
			r.cmds[tmLast] = probe.CmdResult{ExitCode: 1, Stdout: "/Volumes/canary/x", Stderr: "canary"}
		},
			`{"last_backup":{"why":"macOS named no backup.`},
		"no word on memory": {func(r *laptop) { r.cmds[free] = probe.CmdResult{Stdout: "canary"} }, `"memory_free_percent":{"why":"`},
	} {
		t.Run(name, func(t *testing.T) {
			r := noasLaptop(t.TempDir())
			tc.change(r)
			if got, code := asked(t, r, 0); code != 0 || !strings.Contains(got, tc.want) || strings.Contains(got, "canary") {
				t.Errorf("exit %d\ngot  %s\nwant %s", code, got, tc.want)
			}
		})
	}
}

// A disk that sleeps makes tmutil hang. The jobs and the other two facts must come anyway, with exit 0.
func TestSlowBackupCostsOnlyItself(t *testing.T) {
	r := noasLaptop(t.TempDir())
	r.slow = "/usr/bin/tmutil"
	got, code := asked(t, r, time.Second)
	if code != 0 || !strings.Contains(got, `"last_backup":{"why":"`) || !strings.Contains(got, `"value":41`) || !strings.Contains(got, `"value":[]`) {
		t.Errorf("exit %d, %s", code, got)
	}
}

// A command that hangs in the kernel does not end when it is stopped. That may not cost the whole answer.
func TestReadThatDoesNotEndIsLeftBehind(t *testing.T) {
	for deaf, want := range map[string]string{free: `"memory_free_percent":{"why":"It did not answer in time"}`, "/bin/ps": `"virtual_machines":{"why":"It did not answer in time"}`} {
		r := noasLaptop(t.TempDir())
		r.deaf, r.end = deaf, make(chan struct{})
		must(t, os.MkdirAll(r.home+"/.lima/dev", 0o700))
		start := time.Now()
		got, code := asked(t, r, time.Second)
		if took := time.Since(start); code != 0 || took > 900*time.Millisecond || !strings.Contains(got, want) || !strings.Contains(got, `"last_backup":{"value"`) {
			t.Errorf("exit %d after %s, %s", code, took, got)
		}
		close(r.end)
	}
}

func TestLaptopAnswerIsChecked(t *testing.T) {
	const wrong = `{"why":"` + badFact + `"}`
	for more, want := range map[string]string{
		``: `{}`, // an older helper
		`,"last_backup":{"value":"yesterday"},"memory_free_percent":{"value":101}`:  `{"last_backup":` + wrong + `,"memory_free_percent":` + wrong + `}`,
		`,"last_backup":{"value":""},"memory_free_percent":{"value":-1}`:            `{"last_backup":` + wrong + `,"memory_free_percent":` + wrong + `}`,
		`,"memory_free_percent":{},"virtual_machines":{"value":[" "]}`:              `{"memory_free_percent":` + wrong + `,"virtual_machines":` + wrong + `}`,
		`,"memory_free_percent":{"value":41.5},"virtual_machines":"dev"`:            `{"memory_free_percent":` + wrong + `,"virtual_machines":` + wrong + `}`,
		`,"virtual_machines":{"value":["a\n b"],"why":"x\ny"}`:                      `{"virtual_machines":{"value":["a b"],"why":"x y"}}`,
		`,"virtual_machines":{"value":["a"` + strings.Repeat(`,"a"`, maxVMs) + `]}`: `{"virtual_machines":` + wrong + `}`,
	} {
		ns, err := decodeAirAnswer([]byte(strings.TrimSuffix(sampleAirJSON(), "}") + more + "}"))
		must(t, err)
		if raw, _ := json.Marshal(ns.Allowed); string(raw) != want {
			t.Errorf("%.80s\ngot  %s\nwant %s", more, raw, want)
		}
	}
}

// The three facts go through ssh, the saved file and `--last`, and stay when the laptop sleeps.
func TestThreeFactsAreSaved(t *testing.T) {
	const said = `"last_backup":{"value":"2026-12-21T22:00:00Z"},"memory_free_percent":{"value":41},"virtual_machines":{"value":["dev"]}`
	m := newMac(t)
	cfg, ao, _ := airEnv(t, m, "https://127.0.0.1:9", 200, "ok", strings.TrimSuffix(sampleAirJSON(), "}")+","+said+"}")
	fleetRun(t, m, cfg, func(o *Options) { o.NodeID = "air"; o.Air = ao })
	rep, _ := fleetRun(t, m, cfg, func(o *Options) { o.Last = true })
	if raw, _ := json.Marshal(node(t, rep, "air").Allowed); string(raw) != "{"+said+"}" {
		t.Errorf("%s", raw)
	}
}
