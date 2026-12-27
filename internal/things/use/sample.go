// Package use keeps how much every program used, so that a report can look back.
// Sample looks once and stores it, Fold makes old days small, Reader reports.
package use

import (
	"cmp"
	"context"
	"fmt"
	"hash/crc32"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/things"
)

// What is counted for each program.
const (
	CPU = "cpu_time"    // milliseconds
	In  = "network_in"  // bytes, home and internet together
	Out = "network_out" // bytes
	GPU = "gpu_time"    // looks like nanoseconds, Apple does not say it

	load = "gpu_load" // stored next to them: sum of percent and number of samples
)

// maxStep is the longest time between two samples that still counts as measured, in seconds.
// shortcut: a sleep shorter than this is not seen, read the wake times when that matters.
const maxStep = 20 * 60 // the app takes one every 15 minutes on battery, and a late one still counts

const maxOutput = 16 << 20 // bytes of one command, a busy Mac prints less than 1 MB

// ps gets a fixed language and time zone: both change how it writes the start time.
// nettop gets -n: else it looks up the name of each address, which nobody reads here, and that takes 5 seconds.
var sources = []struct {
	what, tool string
	limit      time.Duration
	cmd        []string
	parse      func(*reading, string) int // how many rows it understood
}{
	{"Processor time of each program", "ps", 5 * time.Second, []string{"/usr/bin/env", "LC_ALL=", "LC_TIME=C", "LC_CTYPE=en_US.UTF-8", "TZ=UTC", "/bin/ps", "-wwAo", "pid,lstart,time,comm"}, (*reading).ps},
	{"Network use of each program", "nettop", 3 * time.Second, []string{"/usr/bin/nettop", "-n", "-P", "-L", "1", "-x", "-J", "bytes_in,bytes_out"}, (*reading).nettop},
	{"GPU time of each program", "ioreg", 5 * time.Second, []string{"/usr/sbin/ioreg", "-c", "AGXDeviceUserClient", "-r", "-d", "1", "-l"}, (*reading).gpuTime},
	{"Load of the GPU", "ioreg", 5 * time.Second, []string{"/usr/sbin/ioreg", "-r", "-d", "1", "-c", "IOAccelerator"}, (*reading).gpuLoad},
	{"Space on the disks", "df", 5 * time.Second, []string{"/bin/df", "-kl"}, (*reading).df},
	{"Which disks can only be read", "mount", 5 * time.Second, []string{"/sbin/mount"}, (*reading).mounts}, // after df
}

type proc struct {
	name       string
	pid, start int64 // both, because a pid is used again for another program
}

// reading is what one look found. A counter that is not in it was not read.
type reading struct {
	at     int64
	procs  map[int64]proc
	counts map[string]map[proc]int64
	load   []int64
	disk   map[string][5]int64
}

// Sample looks once and adds it to the store in dir. A source that fails is a gap;
// an error means that not all was stored. The app calls it every 5 minutes.
func Sample(ctx context.Context, env things.Env, dir string) ([]things.Gap, error) {
	s, err := open(env, dir)
	if err != nil {
		return nil, err
	}
	defer s.lock.Close()
	now := env.Now()
	r := &reading{at: now.Unix(), procs: map[int64]proc{}, counts: map[string]map[proc]int64{}, disk: map[string][5]int64{}}
	res := make([]probe.CmdResult, len(sources))
	var wg sync.WaitGroup
	for i, src := range sources {
		wg.Go(func() {
			c, stop := context.WithTimeout(ctx, src.limit)
			defer stop()
			var err error
			if res[i], err = within(c, func() probe.CmdResult { return env.Run(c, src.cmd[0], src.cmd[1:]...) }); err != nil {
				res[i].Err = err
			}
		})
	}
	wg.Wait()
	var gaps []things.Gap
	for i, src := range sources {
		why, out := "", res[i].Stdout
		// A last line without an end can hold half a number.
		if out = out[:strings.LastIndexByte(out, '\n')+1]; res[i].Err == context.DeadlineExceeded || res[i].Err == context.Canceled {
			why = "did not answer in time"
		} else if res[i].Err != nil {
			why = "could not be started"
		} else if res[i].ExitCode != 0 {
			why = fmt.Sprintf("ended with error %d", res[i].ExitCode)
		} else if len(out) > maxOutput {
			why = "printed too much"
		} else if src.parse(r, out) == 0 {
			why = "gave nothing that Mini Host understands"
		} else if len(r.procs) == 0 && i < 3 {
			why = "gives only numbers of programs, and ps did not say which programs they are"
		} else {
			continue
		}
		gaps = append(gaps, things.Gap{What: src.what, Why: src.tool + " " + why})
	}
	if len(gaps) == len(sources) {
		return gaps, cmp.Or(ctx.Err(), ErrNothing)
	}
	return gaps, s.add(r, now)
}

// within ends with ctx, also when f does not.
func within[T any](ctx context.Context, f func() T) (none T, err error) {
	ch := make(chan T, 1)
	go func() { ch <- f() }()
	select {
	case v := <-ch:
		return v, nil
	case <-ctx.Done():
		return none, ctx.Err()
	}
}

func (r *reading) count(m, pid, v string) {
	if p, ok := r.procs[num(pid)]; ok {
		if r.counts[m] == nil {
			r.counts[m] = map[proc]int64{}
		}
		r.counts[m][p] += num(v)
	}
}

var (
	psRe      = regexp.MustCompile(`(?m)^ *(\d+) +\S+ +(\w+ +\d+ +[\d:]{8} +\d{4}) +(?:(\d+)-)?([\d:]+)(?:\.(\d\d))? +(\S.*)$`)
	nettopRe  = regexp.MustCompile(`(?m)\.(\d+),(\d{1,18}),(\d{1,18}),\r?$`)
	gpuPidRe  = regexp.MustCompile(`"IOUserClientCreator" = "pid (\d+),`)
	gpuTimeRe = regexp.MustCompile(`"accumulatedGPUTime"=(\d{1,18})[,}]`)
	gpuLoadRe = regexp.MustCompile(`"Device Utilization %"=(\d{1,3})[,}]`)
	dfRe      = regexp.MustCompile(`(?m)^/dev/\S+ +(\d+) +(\d+) +(\d+) +\d+% +(?:\S+ +\S+ +\S+%? +)?(/.*)$`)
	mountRe   = regexp.MustCompile(`(?m)^\S+ on (/.*) \(([^()]*)\)$`)
	// The folder of an app names its program, with spaces, and before anything a program can write behind it.
	appRe     = regexp.MustCompile(`^/(?:.*?/)??([^/]+)\.(?:app|appex|xpc)/Contents/MacOS/`)
	versionRe = regexp.MustCompile(`@\d+(\.\d+)?$`) // python@3.12 is no address
	mailRe    = regexp.MustCompile(`[^\s/@]+@[^\s/@]+\.[A-Za-z]{2,}`)
	homeRe    = regexp.MustCompile(`^/Users/[^/]+/`)
)

func (r *reading) ps(out string) int {
	r.counts[CPU] = map[proc]int64{}
	for _, m := range psRe.FindAllStringSubmatch(out, -1) {
		start, err := time.Parse("Jan 2 15:04:05 2006", strings.Join(strings.Fields(m[2]), " "))
		sec := int64(0)
		for _, part := range strings.Split(m[4], ":") {
			sec = sec*60 + num(part)
		}
		if err == nil && !ended(m[6]) {
			p := proc{program(m[6]), num(m[1]), start.Unix()}
			r.procs[p.pid], r.counts[CPU][p] = p, (num(m[3])*86400+sec)*1000+num(m[5])*10
		}
	}
	return len(r.procs)
}

// ended says that ps shows a program that is gone: only its name is left, in brackets.
func ended(name string) bool { return strings.HasPrefix(name, "(") }

// program makes a name of what ps prints. A program can write anything over its name: arguments,
// users, addresses, keys. So only the first word is taken, without its folders.
// shortcut: a tool in a folder with a space gets the name of that folder, ask for its real path when that matters.
func program(title string) string {
	if m := appRe.FindStringSubmatch(title); m != nil {
		title = m[1]
	} else {
		words := strings.Fields(strings.ReplaceAll(title, "/Application Support/", "/"))
		title = append(words, "")[0]
		if at := path.Base(title); strings.Contains(at, "@") && !versionRe.MatchString(at) {
			title = "address"
		}
		title, _, _ = strings.Cut(strings.ReplaceAll(title, ":", "="), "=")
		title = strings.TrimLeft(path.Base(title), "-./")
	}
	return cmp.Or(clean(title), "unnamed program")
}

// clean leaves out what a person cannot see: control bytes, marks that turn the text around, line ends.
func clean(s string) string {
	s = strings.Map(func(c rune) rune {
		if unicode.In(c, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp) {
			return -1
		}
		return c
	}, mailRe.ReplaceAllString(strings.ToValidUTF8(s, "?"), "address"))
	if c := []rune(s); len(c) > 64 {
		s = string(c[:64])
	}
	return strings.TrimSpace(s)
}

func (r *reading) nettop(out string) int {
	rows := nettopRe.FindAllStringSubmatch(out, -1)
	if !strings.Contains(out, ",bytes_in,bytes_out,") {
		return 0 // the columns are not the ones we know
	}
	for _, m := range rows {
		r.count(In, m[1], m[2])
		r.count(Out, m[1], m[3])
	}
	return len(rows)
}

func (r *reading) gpuTime(out string) (rows int) {
	for _, block := range strings.Split(out, "+-o ") {
		used := gpuTimeRe.FindAllStringSubmatch(block, -1)
		if pid := gpuPidRe.FindAllStringSubmatch(block, -1); len(pid) == 1 {
			for _, m := range used {
				r.count(GPU, pid[0][1], m[1])
			}
			rows += len(used)
		}
	}
	return rows
}

func (r *reading) gpuLoad(out string) int {
	if m := gpuLoadRe.FindStringSubmatch(out); m != nil {
		r.load = []int64{num(m[1])}
	}
	return len(r.load)
}

func (r *reading) df(out string) int {
	for _, m := range dfRe.FindAllStringSubmatch(out, -1) {
		// The small system volumes share the space of the Data volume.
		if num(m[1]) > 0 && (m[4] == dataVolume || !strings.HasPrefix(m[4], "/System/Volumes/")) {
			r.disk[diskID(m[4])] = [5]int64{r.at, num(m[1]) << 10, num(m[2]) << 10, num(m[3]) << 10}
		}
	}
	return len(r.disk)
}

func diskID(at string) string {
	if homeRe.MatchString(at) || clean(at) != at { // the number keeps two of them apart
		return fmt.Sprintf("~%08x/%s", crc32.ChecksumIEEE([]byte(at)), clean(path.Base(at)))
	}
	return at
}

// mounts marks the disks that can only be read, and leaves out the parts that macOS mounts for itself.
func (r *reading) mounts(out string) int {
	rows := mountRe.FindAllStringSubmatch(out, -1)
	for _, m := range rows {
		id, readOnly := diskID(m[1]), strings.Contains(m[2], ", read-only")
		if d, there := r.disk[id]; there && strings.HasPrefix(m[1], "/private/var/run/") && (readOnly || strings.Contains(m[2], ", nobrowse")) {
			delete(r.disk, id)
		} else if there && readOnly {
			d[4] = 1
			r.disk[id] = d
		}
	}
	return len(rows)
}

func num(s string) int64 {
	n, _ := strconv.ParseInt(s, 10, 64) // the patterns let only digits through
	return n
}
