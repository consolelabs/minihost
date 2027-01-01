package addmachine

import (
	"cmp"
	"math"
	"net/netip"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// proc is one program that runs there. Only a Mac tells its path.
type proc struct {
	pid, parent int
	cpu         *float64 // percent of one processor
	memory      int64
	path        string
}

// parse reads the answer of the script, without its first line. It is nil when the part about the machine is not there.
// Each part that is missing or has another form leaves only its own numbers out.
func parse(kind, body string) *Answer {
	parts := sections(body, "== ")
	machine := fields(parts["machine"])
	if len(machine) == 0 {
		return nil
	}
	a := &Answer{Numbers: &Numbers{}}
	n := a.Numbers
	if c, err := strconv.Atoi(machine["cores"]); err == nil && c > 0 {
		n.Cores = &c
	}
	var jobs []job
	var procs []proc
	var ports []listener
	if kind == "mac" {
		a.OS = machine["os"]
		readMac(n, machine, parts)
		procs, jobs, ports = macProcs(parts["processes"]), macJobs(parts["jobs"]), macPorts(parts["ports"])
		a.gap("Ports of the system and of other users", "Only an administrator can see which program opened them.")
	} else {
		a.OS = strings.Trim(strings.TrimPrefix(firstWith(parts["machine"], "PRETTY_NAME="), "PRETTY_NAME="), `"'`)
		work := readLinux(n, machine, parts)
		procs, jobs, ports = linuxProcs(parts["processes"], work), linuxJobs(parts["services and timers"]), linuxPorts(parts["ports"])
		if strings.TrimSpace(parts["services and timers"]) == "" {
			a.gap("Jobs", "This Linux has no systemd that answers.")
		}
		if len(ports) == 0 { // the SSH server itself waits on one
			a.gap("Ports", "The program ss is not there.")
		} else if slices.ContainsFunc(ports, func(l listener) bool { return l.pid == 0 }) {
			a.gap("Programs behind some ports", "Only an administrator can see which program of another user opened a port.")
		}
	}
	a.Disks = disks(kind, parts["disks"])
	for _, d := range a.Disks {
		if d.Mount == "/" {
			n.DiskUsedPct = &d.UsedPct
		}
	}
	if len(procs) == 0 {
		a.gap("Programs", "The list of programs could not be read.")
	}
	for _, j := range jobs {
		if j.isShown {
			a.Jobs = append(a.Jobs, j.Job)
		}
	}
	a.Apps = group(kind, procs, jobs, ports)
	return a
}

func (a *Answer) gap(what, why string) { a.Gaps = append(a.Gaps, Gap{What: what, Why: why}) }

// sections cuts a text at each line that starts with mark. The rest of that line is the name.
func sections(text, mark string) map[string]string {
	parts := map[string]string{}
	for _, part := range strings.Split("\n"+text, "\n"+mark)[1:] {
		name, body, _ := strings.Cut(part, "\n")
		parts[name] = body
	}
	return parts
}

// fields reads lines such as "cores 10" or "MemTotal: 10 kB".
func fields(text string) map[string]string {
	set := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		if key, value, ok := strings.Cut(strings.TrimSpace(line), " "); ok {
			set[strings.TrimSuffix(key, ":")] = strings.TrimSpace(value)
		}
	}
	return set
}

func firstWith(text, start string) string {
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, start) {
			return line
		}
	}
	return ""
}

// number reads the first number of a text, so "123." and "10 kB" too.
func number(text string) (int64, bool) {
	end := 0
	for end < len(text) && text[end] >= '0' && text[end] <= '9' {
		end++
	}
	n, err := strconv.ParseInt(text[:end], 10, 64)
	return n, err == nil
}

func round1(f float64) float64 { return math.Round(f*10) / 10 }

var (
	bootRe = regexp.MustCompile(`sec = ([0-9]+)`)
	idleRe = regexp.MustCompile(`([0-9.]+)% idle`)
	pageRe = regexp.MustCompile(`page size of ([0-9]+) bytes`)
)

func readMac(n *Numbers, machine, parts map[string]string) {
	if m := bootRe.FindStringSubmatch(machine["boot"]); m != nil {
		boot, _ := number(m[1])
		if now, ok := number(machine["now"]); ok && now > boot {
			n.UptimeS = ptr(now - boot)
		}
	}
	// top counts twice, and only its second line is about now.
	if all := idleRe.FindAllStringSubmatch(parts["cpu"], -1); len(all) == 2 {
		if idle, err := strconv.ParseFloat(all[1][1], 64); err == nil && idle <= 100 {
			n.CPUPct = ptr(round1(100 - idle))
		}
	}
	total, ok := number(machine["memory"])
	if !ok || total == 0 {
		return
	}
	n.MemoryTotal = &total
	// Free is what macOS can give away at once: free pages, copies of files, and what programs marked as not needed.
	page := pageRe.FindStringSubmatch(parts["memory"])
	free := int64(0)
	for _, name := range []string{"Pages free:", "File-backed pages:", "Pages purgeable:"} {
		pages, ok := number(strings.TrimSpace(strings.TrimPrefix(firstWith(parts["memory"], name), name)))
		if !ok || page == nil {
			return
		}
		size, _ := number(page[1])
		free += pages * size
	}
	if free < total {
		n.MemoryUsed = ptr(total - free)
	}
}

// readLinux also gives the share of one processor that each program took between the two counts.
func readLinux(n *Numbers, machine, parts map[string]string) map[int]float64 {
	if up, ok := number(machine["uptime"]); ok {
		n.UptimeS = &up
	}
	memory := fields(parts["memory"])
	if total, ok := number(memory["MemTotal"]); ok && total > 0 {
		n.MemoryTotal = ptr(total * 1024)
		if free, ok := number(memory["MemAvailable"]); ok && free <= total {
			n.MemoryUsed = ptr((total - free) * 1024)
		}
	}
	first, later, ok := strings.Cut(parts["cpu"], "-- later\n")
	if !ok {
		return nil
	}
	all1, idle1, ok1 := ticks(first)
	all2, idle2, ok2 := ticks(later)
	all := float64(all2 - all1)
	if !ok1 || !ok2 || all <= 0 || idle2 < idle1 {
		return nil
	}
	n.CPUPct = ptr(round1(100 * (1 - float64(idle2-idle1)/all)))
	if n.Cores == nil {
		return nil
	}
	before, share := fields(first), map[int]float64{}
	for pid, text := range fields(later) {
		id, err := strconv.Atoi(pid)
		then, ok1 := number(before[pid])
		now, ok2 := number(text)
		if err == nil && ok1 && ok2 && now >= then {
			share[id] = round1(100 * float64(now-then) / all * float64(*n.Cores))
		}
	}
	return share
}

// ticks reads the line "cpu" of /proc/stat: all time so far, and the part with nothing to do. The last two of its ten numbers are in the first two already.
func ticks(text string) (all, idle int64, ok bool) {
	words := strings.Fields(firstWith(text, "cpu "))
	if len(words) < 6 {
		return 0, 0, false
	}
	for i, w := range words[1:min(len(words), 9)] {
		t, ok := number(w)
		if !ok {
			return 0, 0, false
		}
		all += t
		if i == 3 || i == 4 { // idle, and waiting for a disk
			idle += t
		}
	}
	return all, idle, true
}

func ptr[T any](v T) *T { return &v }

// disks reads "blocks used free 52% /mount". On a Mac all volumes share the space of their disk, so what is not free is used.
func disks(kind, text string) (list []Disk) {
	for _, line := range strings.Split(text, "\n") {
		w := strings.Fields(line)
		if len(w) < 5 {
			continue
		}
		all, ok1 := number(w[0])
		used, ok2 := number(w[1])
		free, ok3 := number(w[2])
		mount := strings.Join(w[4:], " ")
		isOnce := !slices.ContainsFunc(list, func(d Disk) bool { return d.Mount == mount })
		if !ok1 || !ok2 || !ok3 || all == 0 || used+free == 0 || !isOnce || kind == "linux" && strings.HasPrefix(mount, "/snap/") {
			continue
		}
		if kind == "mac" {
			used = max(all-free, 0)
		}
		list = append(list, Disk{Mount: mount, UsedPct: int(math.Ceil(100 * float64(used) / float64(used+free)))})
	}
	return list
}

// job is a job with what only the grouping needs.
type job struct {
	Job
	pid      int
	isShown  bool // the others came with the system
	isFailed bool
}

// macJobs reads the jobs of the user: "-- label", then the lines of launchctl.
func macJobs(text string) (list []job) {
	for _, part := range strings.Split("\n"+text, "\n-- ")[1:] {
		label, body, _ := strings.Cut(part, "\n")
		set := map[string]string{}
		for _, line := range strings.Split(body, "\n") {
			if key, value, ok := strings.Cut(strings.TrimSpace(line), " = "); ok {
				set[key] = value
			}
		}
		j := job{Job: Job{ID: "user:" + label, Name: label, State: "waiting"}, isShown: true}
		pid, isRunning := number(set["pid"])
		exit, err := strconv.Atoi(strings.SplitN(set["last exit code"], ":", 2)[0])
		if err == nil {
			j.LastExitCode = &exit
		}
		switch {
		case isRunning || set["state"] == "running":
			j.State, j.pid = "running", int(pid)
		case err == nil && exit != 0:
			j.State = "failed"
		case err == nil:
			j.State = "ok"
		case strings.Contains(body, "<key>Start"):
			j.State = "scheduled"
		}
		list = append(list, j)
	}
	return list
}

// linuxJobs reads the services: one block for each, with lines such as "Id=x.service".
// The ones from /etc/systemd/system are of the owner. The others came with the system and count as jobs only when they failed.
func linuxJobs(text string) (list []job) {
	for _, block := range strings.Split(text, "\n\n") {
		set := map[string]string{}
		for _, line := range strings.Split(block, "\n") {
			if key, value, ok := strings.Cut(line, "="); ok {
				set[key] = value
			}
		}
		id := set["Id"]
		if !strings.HasSuffix(id, ".service") {
			continue
		}
		pid, _ := number(set["MainPID"])
		j := job{Job: Job{ID: "system:" + id, Name: id, State: "waiting"}, pid: int(pid)}
		at := set["ExecMainStartTimestamp"]
		hasRun := at != "" && at != "n/a"
		hasTimer := strings.Contains(set["TriggeredBy"], ".timer")
		switch set["ActiveState"] {
		case "failed":
			j.State = "failed"
		case "active", "activating", "reloading", "deactivating":
			j.State = "running"
			if set["SubState"] == "exited" {
				j.State = "ok"
			}
		default:
			if hasRun && set["Result"] == "success" && (hasTimer || set["Type"] == "oneshot") {
				j.State = "ok"
			} else if hasTimer {
				j.State = "scheduled"
			}
		}
		if exit, err := strconv.Atoi(set["ExecMainStatus"]); err == nil && hasRun && (j.State == "ok" || j.State == "failed") {
			j.LastExitCode = &exit
		}
		j.isShown = strings.HasPrefix(set["FragmentPath"], "/etc/systemd/system/") || j.State == "failed"
		list = append(list, j)
	}
	return list
}

// listener is a port that a program waits on. pid is 0 when only an administrator can see the program.
type listener struct {
	pid int
	Port
}

func newListener(pid int, at string) (listener, bool) {
	i := strings.LastIndex(at, ":")
	if i < 0 {
		return listener{}, false
	}
	port, err := strconv.ParseUint(at[i+1:], 10, 16)
	host, _, _ := strings.Cut(strings.Trim(at[:i], "[]"), "%") // systemd-resolved: 127.0.0.53%lo
	if host == "*" {
		host = "0.0.0.0"
	}
	ip, err2 := netip.ParseAddr(host)
	if err != nil || err2 != nil || port == 0 {
		return listener{}, false
	}
	scope := "home"
	if ip.Unmap().IsLoopback() {
		scope = "local"
	}
	return listener{pid, Port{Port: int(port), Scope: scope, Address: ip.Unmap().String()}}, true
}

// macPorts reads the lines of lsof -Fpn: "p123", then "n*:3000" for each port.
func macPorts(text string) (list []listener) {
	pid := 0
	for _, line := range strings.Split(text, "\n") {
		if rest, ok := strings.CutPrefix(line, "p"); ok {
			pid, _ = strconv.Atoi(rest)
		} else if rest, ok := strings.CutPrefix(line, "n"); ok {
			if l, ok := newListener(pid, rest); ok {
				list = append(list, l)
			}
		}
	}
	return list
}

var pidRe = regexp.MustCompile(`pid=([0-9]+)`)

// linuxPorts reads lines such as `127.0.0.1:3000 users:(("node",pid=12,fd=20))`.
func linuxPorts(text string) (list []listener) {
	for _, line := range strings.Split(text, "\n") {
		at, users, _ := strings.Cut(line, " ")
		pid := 0
		if m := pidRe.FindStringSubmatch(users); m != nil {
			pid, _ = strconv.Atoi(m[1])
		}
		if l, ok := newListener(pid, at); ok {
			list = append(list, l)
		}
	}
	return list
}

// macProcs reads "pid parent cpu memory path". The path can have spaces.
func macProcs(text string) (list []proc) {
	for _, line := range strings.Split(text, "\n") {
		w := strings.Fields(line)
		if len(w) < 5 {
			continue
		}
		pid, err1 := strconv.Atoi(w[0])
		parent, err2 := strconv.Atoi(w[1])
		memory, err3 := strconv.ParseInt(w[3], 10, 64)
		if err1 != nil || err2 != nil || err3 != nil {
			continue
		}
		p := proc{pid: pid, parent: parent, memory: memory * 1024, path: strings.Join(w[4:], " ")}
		if cpu, err := strconv.ParseFloat(w[2], 64); err == nil {
			p.cpu = &cpu
		}
		list = append(list, p)
	}
	return list
}

// linuxProcs reads "pid parent memory name". The threads of the kernel use no memory and are left out.
func linuxProcs(text string, work map[int]float64) (list []proc) {
	for _, line := range strings.Split(text, "\n") {
		w := strings.Fields(line)
		if len(w) < 4 {
			continue
		}
		pid, err1 := strconv.Atoi(w[0])
		parent, err2 := strconv.Atoi(w[1])
		memory, err3 := strconv.ParseInt(w[2], 10, 64)
		if err1 != nil || err2 != nil || err3 != nil || memory == 0 {
			continue
		}
		p := proc{pid: pid, parent: parent, memory: memory * 1024, path: strings.Join(w[3:], " ")}
		if cpu, ok := work[pid]; ok {
			p.cpu = &cpu
		}
		list = append(list, p)
	}
	return list
}

// name is the program without its folder. Some programs write what they do behind a colon, which can be anything, so it is cut.
func (p proc) name() string {
	name, _, _ := strings.Cut(p.path, ": ")
	return cmp.Or(strings.TrimPrefix(path.Base(name), "-"), "?")
}
