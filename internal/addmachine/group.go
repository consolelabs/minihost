package addmachine

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// maxProcesses is how many programs of one app are named. The sums count all of them.
const maxProcesses = 20

var (
	// bundleRe finds the app that a program of a Mac belongs to: the outermost one in a folder Applications.
	bundleRe = regexp.MustCompile(`/Applications/(?:[^/]+/)*?([^/]+)\.app/`)
	// ownRe is a path that did not come with macOS.
	ownRe = regexp.MustCompile(`^/(opt|usr/local|Users|Applications|Library/(Application Support|PrivilegedHelperTools))/`)
	// toolRe is a program that runs the code of somebody, so its name says little.
	toolRe = regexp.MustCompile(`^(node|bun|deno|python[0-9.]*|Python|ruby|php|java)$`)
)

// group puts the programs together that belong to one app, one job or one server, and gives each group its ports. What came with the
// system stands in one group. Without the words that a program was started with some names are only a guess.
func group(kind string, procs []proc, jobs []job, ports []listener) []App {
	byPID, jobOf, listens := map[int]proc{}, map[int]job{}, map[int]bool{}
	for _, p := range procs {
		byPID[p.pid] = p
	}
	for _, j := range jobs {
		if j.pid > 0 {
			jobOf[j.pid] = j
		}
	}
	for _, l := range ports {
		listens[l.pid] = true
	}
	system := App{ID: "app:system", Name: map[string]string{"mac": "macOS", "linux": "Linux"}[kind], Kind: "system"}

	home := func(p proc) App {
		if m := bundleRe.FindStringSubmatch(p.path); m != nil {
			return App{ID: "app:" + m[1], Name: m[1], Kind: "app"}
		}
		at := p
		for range 40 { // the parents, up to the first program of the system
			if j, ok := jobOf[at.pid]; ok {
				a := App{ID: "app:" + j.Name, Name: strings.TrimSuffix(j.Name, ".service"), Kind: "service", Jobs: []string{j.ID}}
				if !j.isShown {
					a.Kind, a.Jobs = "system", nil
				}
				return a
			}
			if m := bundleRe.FindStringSubmatch(at.path); m != nil {
				return App{ID: "app:" + m[1], Name: m[1], Kind: "app"}
			}
			isTool := toolRe.MatchString(at.name())
			if listens[at.pid] && (isTool || kind == "mac" && ownRe.MatchString(at.path)) {
				a := App{ID: fmt.Sprintf("app:%s:%d", at.name(), lowest(ports, at.pid)), Name: at.name(), Kind: "service"}
				if isTool {
					a.Kind, a.Guesses = "dev", []string{"name"}
				}
				return a
			}
			up, ok := byPID[at.parent]
			if !ok || at.parent <= 1 {
				break
			}
			at = up
		}
		if name := p.name(); toolRe.MatchString(name) {
			return App{ID: "app:" + name, Name: name, Kind: "dev", Guesses: []string{"name"}}
		} else if kind == "mac" && ownRe.MatchString(p.path) {
			return App{ID: "app:" + name, Name: name, Kind: "service"}
		}
		return system
	}

	apps, order := map[string]*App{}, []string{}
	add := func(a App) *App {
		if apps[a.ID] == nil {
			apps[a.ID], order = &a, append(order, a.ID)
		}
		return apps[a.ID]
	}
	for _, p := range procs {
		a := add(home(p))
		a.Memory += p.memory
		if p.cpu != nil {
			sum := *p.cpu
			if a.CPUPct != nil {
				sum += *a.CPUPct
			}
			a.CPUPct = ptr(round1(sum))
		}
		a.Processes = append(a.Processes, Process{PID: p.pid, Name: p.name(), CPUPct: p.cpu, Memory: p.memory})
	}
	for _, l := range ports {
		a := system
		if p, ok := byPID[l.pid]; ok {
			a = home(p)
		}
		to := add(a)
		// One program often waits for IPv4 and IPv6. The one that more machines reach is shown.
		if i := slices.IndexFunc(to.Ports, func(p Port) bool { return p.Port == l.Port.Port }); i < 0 {
			to.Ports = append(to.Ports, l.Port)
		} else if l.Scope == "home" {
			to.Ports[i] = l.Port
		}
	}

	list := []App{}
	for _, id := range order {
		a := *apps[id]
		slices.SortStableFunc(a.Processes, func(x, y Process) int { return int(min(max(y.Memory-x.Memory, -1), 1)) })
		a.Processes = append([]Process{}, a.Processes[:min(len(a.Processes), maxProcesses)]...)
		slices.SortFunc(a.Ports, func(x, y Port) int { return x.Port - y.Port })
		a.Ports, a.Jobs = append([]Port{}, a.Ports...), append([]string{}, a.Jobs...)
		a.Sites, a.Guesses = []string{}, append([]string{}, a.Guesses...)
		list = append(list, a)
	}
	slices.SortStableFunc(list, func(x, y App) int { return int(min(max(y.Memory-x.Memory, -1), 1)) })
	return list
}

func lowest(ports []listener, pid int) int {
	low := 1 << 16
	for _, l := range ports {
		if l.pid == pid {
			low = min(low, l.Port.Port)
		}
	}
	return low
}
