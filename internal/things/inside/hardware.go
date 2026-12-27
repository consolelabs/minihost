package inside

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/consolelabs/minihost/internal/things"
)

const (
	lowRoom = int64(2) << 30 // less is too little for one more machine; our choice
	lowFree = 10             // percent; our choice
	digits  = `^\s*(\d+)\s*$`
)

// memory is what the guess about the free room needs. No source: free is not known.
type memory struct {
	total, free int64
	source      []string
	at          time.Time
	isShort     bool // macOS says so
}

func (m *memory) lower(free int64, source string) {
	if len(m.source) == 0 || free < m.free {
		m.free = free
	}
	m.source = append(m.source, source)
}

func readMemory(s *source) (m memory) {
	if a, ok := s.get("memory of this machine", "", "/usr/sbin/sysctl", "-n", "hw.memsize"); ok {
		m.total, ok = number(digits, a.out)
		m.at = a.at
		s.put(&s.facts, ok && m.total > 0, "memory of this machine", unclear,
			fact("memory_total", m.total, "bytes", things.Read, "sysctl hw.memsize", a.at, ageMemory))
	}
	if a, ok := s.get("free memory by pages", "", "/usr/bin/vm_stat"); ok {
		size, ok := number(`page size of (\d+) bytes`, a.out)
		var pages int64
		for _, name := range []string{"Pages free", "File-backed pages", "Pages purgeable"} {
			n, found := number(`(?m)^`+name+`:\s+(\d+)\.`, a.out)
			pages, ok = pages+n, ok && found
		}
		if ok {
			m.lower(pages*size, "vm_stat (free, file-backed and purgeable pages)")
		} else {
			s.gap("free memory by pages", unclear, "")
		}
	}
	if n, ok := readPressure(s); ok {
		m.lower(m.total/100*n, "memory_pressure -Q")
		level, _ := number(digits, s.run("/usr/sbin/sysctl", "-n", "kern.memorystatus_vm_pressure_level").out) // 1 is normal, 2 a warning, 4 critical
		m.isShort = n < lowFree || level > 1
	}
	return m
}

func readPressure(s *source) (n int64, ok bool) {
	a, ok := s.get("free memory by pressure", "", "/usr/bin/memory_pressure", "-Q")
	if ok {
		n, ok = number(`free percentage: (\d+)%`, a.out)
		ok = ok && n <= 100
		s.put(&s.facts, ok, "free memory by pressure", unclear, fact("memory_free", n, "percent", things.Read, "memory_pressure -Q", a.at, ageMemory))
	}
	return n, ok
}

// room guesses how much memory one more machine could get: the lowest of what is
// free now and of all memory minus what the machines that run may take. Without any machine nobody asks for one more.
func room(m memory, res things.Result) (things.Fact, bool) {
	if m.total <= 0 || len(m.source) == 0 {
		return things.Fact{}, false
	}
	left, unknown, vms := m.total, 0, 0
	for _, t := range res.Things {
		var state string
		var takes int64
		for _, f := range t.Facts {
			if f.Name == "state" {
				_ = json.Unmarshal(f.Value, &state)
			} else if f.Name == "memory" {
				_ = json.Unmarshal(f.Value, &takes)
			}
		}
		if t.Kind == "vm" {
			vms++
		}
		if t.Kind != "vm" || state == "stopped" || state == "broken" {
			continue
		}
		if left -= takes; takes == 0 {
			unknown++
		}
	}
	if vms == 0 {
		return things.Fact{}, false
	}
	source := "worked out: the lowest of " + strings.Join(m.source, ", ") + ", and all memory minus the machines that run"
	if unknown > 0 {
		source += fmt.Sprintf("; the memory of %d of them is not known, so it can be less", unknown)
	}
	for _, g := range res.Gaps {
		if strings.HasPrefix(g.What, vmsOf) {
			source += "; not known: the " + g.What
		}
	}
	n := max(0, min(left, m.free))
	f := fact("memory_room", n, "bytes", things.Guess, source, m.at, ageMemory)
	if n < lowRoom {
		f.Look = fmt.Sprintf("Only about %.1f GB of memory is free, so close something before you start one more virtual machine.", float64(n)/(1<<30))
	}
	return f, true
}

var (
	gpuModel   = regexp.MustCompile(`"model" = <?"([^"]+)"`)
	gpuTime    = regexp.MustCompile(`"accumulatedGPUTime"=(\d+)`)
	gpuCreator = regexp.MustCompile(`"IOUserClientCreator" = "pid \d+, ([^"]+)"`)
)

func readAppleGPU(s *source) {
	const what = "programs that use the GPU"
	a, _ := s.get("GPU", "", "/usr/sbin/ioreg", "-r", "-d", "1", "-c", "IOAccelerator")
	for _, block := range strings.Split(a.out, "+-o ") {
		if a.why != "" || !strings.Contains(block, `"PerformanceStatistics"`) {
			continue
		}
		t := things.Thing{ID: fmt.Sprintf("gpu:%d", len(s.things)), Kind: "gpu", Name: "GPU"}
		if m := gpuModel.FindStringSubmatch(block); m != nil {
			t.Name = clean(m[1])
		}
		for _, f := range [][3]string{{"load", "percent", "Device Utilization %"}, {"memory_used", "bytes", "In use system memory"}} {
			n, ok := number(`"`+f[2]+`"=(\d+)`, block)
			ok = ok && (f[1] != "percent" || n <= 100)
			s.put(&t.Facts, ok, f[0]+" of the GPU", "macOS does not say it in the way we know",
				fact(f[0], n, f[1], things.Read, "ioreg -c IOAccelerator", a.at, ageNow))
		}
		s.things = append(s.things, t)
	}
	if len(s.things) != 1 { // with two GPUs the list does not say which one a program uses
		return
	}
	a, ok := s.get(what, "", "/usr/sbin/ioreg", "-c", "AGXDeviceUserClient", "-r", "-d", "1", "-l")
	sum := map[string]float64{}
	for _, block := range strings.Split(a.out, "+-o ") {
		who := gpuCreator.FindStringSubmatch(block)
		for _, m := range gpuTime.FindAllStringSubmatch(block, -1) {
			if ns, err := strconv.ParseFloat(m[1], 64); err == nil && ns > 0 && who != nil {
				sum[clean(who[1])] += ns / 1e9
			}
		}
	}
	if ok { // a guess: Apple does not document the key, and that it counts nanoseconds is not confirmed
		s.put(&s.things[0].Facts, len(sum) > 0, what, "macOS names none in the way we know", fact("program_time", sum, "seconds", things.Guess,
			"ioreg -c AGXDeviceUserClient, time since each program opened the GPU", a.at, ageNow))
	}
}

func readNVIDIA(s *source) {
	const what, format = "programs that use the GPU", "--format=csv,noheader,nounits"
	smi, _ := s.find("GPU", "nvidia-smi")
	if smi == "" {
		return
	}
	a := s.run(smi, "--query-gpu=uuid,utilization.gpu,memory.used,memory.total,name", format)
	if strings.Contains(a.out, "No devices were found") {
		return
	}
	if a.why != "" {
		s.gap("GPU", a.why, "")
		return
	}
	at := map[string]int{}
	for _, l := range strings.Split(strings.TrimSpace(a.out), "\n") {
		c := strings.SplitN(l, ", ", 5)
		if len(c) != 5 || !strings.HasPrefix(c[0], "GPU-") || clean(c[4]) == "" {
			s.gap("GPU", unclear, "")
			continue
		}
		t := things.Thing{ID: "gpu:" + clean(c[0]), Kind: "gpu", Name: clean(c[4])}
		for i, f := range []struct {
			name, unit string
			times      int64
		}{{"load", "percent", 1}, {"memory_used", "bytes", 1 << 20}, {"memory_total", "bytes", 1 << 20}} {
			n, ok := number(digits, c[i+1])
			ok = ok && (i > 0 || n <= 100)
			s.put(&t.Facts, ok, f.name+" of "+t.Name, "the card or its driver does not say it",
				fact(f.name, n*f.times, f.unit, things.Read, "nvidia-smi --query-gpu", a.at, ageNow))
		}
		at[c[0]] = len(s.things)
		s.things = append(s.things, t)
	}
	a = s.run(smi, "--query-compute-apps=gpu_uuid,pid,used_memory", format)
	if a.why != "" {
		s.gap(what, a.why, "")
		return
	}
	use, hidden := map[int]map[string]int64{}, false
	for _, l := range strings.Split(strings.TrimSpace(a.out), "\n") {
		if c := strings.SplitN(l, ", ", 3); len(c) == 3 {
			i, known := at[c[0]]
			mem, ok := number(digits, c[2])
			if name := s.programName(c[1]); known && ok && name != "" {
				if use[i] == nil {
					use[i] = map[string]int64{}
				}
				use[i][name] += mem << 20
				continue
			}
		}
		hidden = hidden || l != ""
	}
	if hidden {
		s.gap("some "+what, "their name or their memory is not shown", "")
	}
	for i, m := range use {
		s.things[i].Facts = append(s.things[i].Facts, fact("program_memory", m, "bytes", things.Read, "nvidia-smi --query-compute-apps", a.at, ageNow))
	}
}

// programName asks the system for the short name. The name in the list of the
// card can be a full command line, which can hold private words.
func (s *source) programName(pid string) string {
	n, ok := number(digits, pid)
	b, err := s.open(fmt.Sprintf("/proc/%d/comm", n))
	if !ok || err != nil {
		return ""
	}
	return clean(string(b))
}
