// Package apps tells what runs on this Mac, one row for each app: its programs, ports, jobs and web addresses.
// It only looks, and it connects to nothing.
package apps

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"text/tabwriter"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/things"
	"github.com/consolelabs/minihost/internal/things/ports"
)

const (
	maxApps      = 60
	maxProcesses = 20    // of one app
	someMemory   = 100e6 // bytes, a program with no port, job or address is listed from here
	someCPU      = 0.5   // percent of the whole Mac, the same
	quick        = 2 * time.Second
	slow         = 5 * time.Second
	late         = "It did not answer in time."
	unclear      = "The answer is not understood."
	dataVolume   = "/System/Volumes/Data"
	macOS        = "system:macos"
)

// Report is the answer of `minihost apps --json`.
type Report struct {
	Schema  int          `json:"schema_version"`
	At      time.Time    `json:"at"`
	Machine Machine      `json:"machine"`
	Apps    []App        `json:"apps"`
	Gaps    []things.Gap `json:"gaps"`
}

// Machine has only the numbers that were read.
type Machine struct {
	CPU         *float64 `json:"cpu_pct,omitempty"` // of all cores together
	MemoryUsed  *int64   `json:"memory_used_bytes,omitempty"`
	MemoryTotal *int64   `json:"memory_total_bytes,omitempty"`
	Uptime      *int64   `json:"uptime_s,omitempty"`
	Disk        *int     `json:"disk_used_pct,omitempty"`
	Cores       int      `json:"cores,omitempty"`
}

// App is one row. Guesses names the parts that were worked out and not read.
type App struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Kind      string    `json:"kind"` // app, service, dev or system
	CPU       float64   `json:"cpu_pct"`
	Memory    int64     `json:"memory_bytes"`
	Started   time.Time `json:"started_at"`
	Processes []Process `json:"processes"`
	More      int       `json:"more_processes,omitempty"`
	Ports     []Port    `json:"ports"`
	Jobs      []string  `json:"jobs"`
	Sites     []string  `json:"sites"`
	Folder    string    `json:"folder,omitempty"`
	Guesses   []string  `json:"guesses"`
}

type Process struct {
	PID    int     `json:"pid"`
	Name   string  `json:"name"`
	CPU    float64 `json:"cpu_pct"`
	Memory int64   `json:"memory_bytes"`
}

type Port struct {
	Port    int    `json:"port"`
	Scope   string `json:"scope"` // local: only this Mac, home: others can come in
	Address string `json:"address"`
}

// Options is all that a look may touch. Tests give a fake runner.
type Options struct {
	Runner probe.CmdRunner
	Home   string
	Now    func() time.Time
	Cores  int
	Self   int          // the process of this command, which is no answer
	Ports  ports.Reader // where the sites are written down
	Titles []config.ServiceSpec
}

var (
	bootRe  = regexp.MustCompile(`(?m)^kern\.boottime: \{ sec = (\d+),`)
	totalRe = regexp.MustCompile(`(?m)^hw\.memsize: (\d+)$`)
	pageRe  = regexp.MustCompile(`page size of (\d+) bytes`)
	freeRe  = regexp.MustCompile(`(?m)^(?:Pages free|File-backed pages|Pages purgeable):\s+(\d+)\.`)
)

// within ends with ctx or after limit, also when f does not.
func within[T any](ctx context.Context, limit time.Duration, f func(context.Context) T) (v T, err error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	ch := make(chan T, 1)
	go func() { ch <- f(ctx) }()
	select {
	case v = <-ch:
		return v, nil
	case <-ctx.Done():
		return v, ctx.Err()
	}
}

// ask runs one command. The reason is empty when it gave a good answer, and it never repeats the text of an error.
func (o Options) ask(ctx context.Context, limit time.Duration, name string, args ...string) (out, why string) {
	res, err := within(ctx, limit, func(c context.Context) probe.CmdResult { return o.Runner.Run(c, name, args...) })
	switch err = cmp.Or(err, res.Err); {
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return "", late
	case err != nil:
		return "", "It could not be read."
	case res.ExitCode != 0:
		return "", unclear
	}
	return res.Stdout, ""
}

// Collect looks once. All sources are asked at the same time, and one that fails is a gap.
func Collect(ctx context.Context, o Options) Report {
	now := o.Now()
	rep := Report{Schema: 1, At: now.UTC().Truncate(time.Second), Machine: Machine{Cores: o.Cores}, Apps: []App{}, Gaps: []things.Gap{}}
	var m mac
	var wg sync.WaitGroup
	var mu sync.Mutex
	look := func(f func() []things.Gap) {
		wg.Go(func() {
			gaps := f()
			mu.Lock()
			rep.Gaps = append(rep.Gaps, gaps...)
			mu.Unlock()
		})
	}
	gap := func(what, why string) []things.Gap {
		if why == "" {
			return nil
		}
		return []things.Gap{{What: what, Why: why}}
	}
	look(func() []things.Gap {
		out, why := o.ask(ctx, slow, "/usr/bin/env", "LC_ALL=", "LC_TIME=C", "LC_NUMERIC=C", "LC_CTYPE=en_US.UTF-8", "TZ=UTC", "/bin/ps", "-wwAo", "pid,ppid,uid,tty,pcpu,rss,lstart,comm")
		if m.procs = parsePS(out, o.Self); len(m.procs) == 0 {
			why = cmp.Or(why, unclear)
		}
		return gap("the programs that run", why)
	})
	look(func() []things.Gap {
		type found struct {
			held []ports.Held
			web  []ports.Site
			gaps []things.Gap
		}
		env := things.Env{Run: o.Runner.Run, File: o.Runner.ReadFile, Now: o.Now, Home: o.Home}
		got, err := within(ctx, slow+time.Second, func(c context.Context) (f found) {
			f.held, f.web, f.gaps = o.Ports.Look(c, env)
			return f
		})
		if err != nil {
			return gap("ports and web addresses", late)
		}
		m.held, m.web = got.held, got.web
		return got.gaps
	})
	look(func() []things.Gap {
		out, why := o.ask(ctx, quick, "/bin/launchctl", "list")
		list := probe.ParseLaunchctlList(out)
		if len(list) == 0 {
			return gap("the jobs of this user", cmp.Or(why, unclear))
		}
		m.jobs, m.apple = map[int]string{}, map[int]bool{}
		own, all := probe.OwnPlists(o.Runner, o.Home+"/Library/LaunchAgents"), probe.OwnPlists(o.Runner, "/Library/LaunchAgents")
		for _, label := range probe.OwnLabels(o.Runner, own, all, list) {
			if pid := list[label][0]; pid > 0 {
				m.jobs[pid] = "user:" + label
			}
		}
		for label, line := range list {
			m.apple[line[0]] = m.apple[line[0]] || strings.HasPrefix(label, "com.apple.")
		}
		return nil
	})
	look(func() []things.Gap {
		type found struct {
			pids map[int]string
			all  bool
		}
		got, err := within(ctx, quick+time.Second, func(c context.Context) (f found) {
			c, cancel := context.WithTimeout(c, quick)
			defer cancel()
			labels := slices.Collect(maps.Keys(probe.OwnPlists(o.Runner, "/Library/LaunchDaemons")))
			f.pids, f.all = probe.RootPIDs(c, o.Runner, labels)
			return f
		})
		if m.rootJobs = got.pids; err != nil || !got.all {
			return gap("some jobs of the whole Mac", "launchd did not answer for each of them.")
		}
		return nil
	})
	look(func() []things.Gap {
		out, why := o.ask(ctx, quick, "/usr/sbin/sysctl", "hw.memsize", "kern.boottime")
		total, boot := totalRe.FindStringSubmatch(out), bootRe.FindStringSubmatch(out)
		if boot != nil {
			up := now.Unix() - num(boot[1])
			rep.Machine.Uptime = &up
		}
		if total != nil {
			all := num(total[1])
			rep.Machine.MemoryTotal = &all
		}
		if total == nil || boot == nil {
			why = cmp.Or(why, unclear)
		}
		return gap("the memory of this Mac and when it started", why)
	})
	var free *int64
	look(func() []things.Gap {
		out, why := o.ask(ctx, quick, "/usr/bin/vm_stat")
		size, pages := pageRe.FindStringSubmatch(out), freeRe.FindAllStringSubmatch(out, -1)
		if size == nil || len(pages) != 3 {
			return gap("the memory in use", cmp.Or(why, unclear))
		}
		free = new(int64)
		for _, p := range pages {
			*free += num(p[1]) * num(size[1])
		}
		return nil
	})
	look(func() []things.Gap {
		out, why := o.ask(ctx, quick, "/bin/df", "-k", dataVolume)
		if rep.Machine.Disk = probe.UsedPctOf(probe.CmdResult{Stdout: out}, dataVolume); rep.Machine.Disk == nil {
			why = cmp.Or(why, unclear)
		}
		return gap("the space on the disk", why)
	})
	wg.Wait()
	if total := rep.Machine.MemoryTotal; total != nil && free != nil && *free <= *total {
		used := *total - *free
		rep.Machine.MemoryUsed = &used
	}
	if len(m.procs) > 0 {
		sum := 0.0
		for _, p := range m.procs {
			sum += p.cpu
		}
		cpu := min(o.share(sum), 100)
		rep.Machine.CPU = &cpu
		apps, gaps := o.join(ctx, &m)
		rep.Apps, rep.Gaps = append(rep.Apps, apps...), append(rep.Gaps, gaps...)
	}
	slices.SortFunc(rep.Gaps, func(a, b things.Gap) int { return cmp.Or(cmp.Compare(a.What, b.What), cmp.Compare(a.Why, b.Why)) })
	return rep
}

// share is a part of all cores together. ps counts one core as 100.
func (o Options) share(pcpu float64) float64 {
	return math.Round(pcpu/float64(max(o.Cores, 1))*10) / 10
}

// short shortens a path in the home folder.
func (o Options) short(path string) string {
	return "~" + strings.TrimPrefix(path, filepath.Clean(o.Home))
}

func num(s string) int64 {
	n, _ := strconv.ParseInt(s, 10, 64)
	return n
}

// Print is the same for a person.
func (r Report) Print(w io.Writer) {
	t := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(t, "APP\tKIND\tCPU\tMEMORY\tPORTS\tWEB ADDRESSES")
	for _, a := range r.Apps {
		var open []string
		for _, p := range a.Ports {
			open = append(open, strconv.Itoa(p.Port))
		}
		fmt.Fprintf(t, "%s\t%s\t%.1f%%\t%.1f GB\t%s\t%s\n", a.Name, a.Kind, a.CPU, float64(a.Memory)/(1<<30), strings.Join(open, " "), strings.Join(a.Sites, " "))
	}
	_ = t.Flush()
	for _, g := range r.Gaps {
		fmt.Fprintf(w, "Not shown: %s. %s\n", g.What, g.Why)
	}
}
