package inside

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/consolelabs/minihost/internal/things"
)

const vmsOf = "virtual machines of " // starts every gap about a list of machines

// orbVM has only the fields we show.
type orbVM struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	Record *orbVM `json:"record"` // `orb info` puts it here, `orb list` may too
}

func (s *source) addVM(id, name, state string, sure things.Sure, source string, at time.Time, more ...things.Fact) {
	t := things.Thing{ID: "vm:" + clean(id), Kind: "vm", Name: clean(name)}
	if state = strings.ToLower(clean(state)); state == "started" {
		state = "running" // the word of UTM
	}
	if state != "" {
		t.Facts = append(t.Facts, fact("state", state, "", sure, source, at, ageNow))
	}
	t.Facts = append(t.Facts, more...)
	s.things = append(s.things, t)
}

// fileVM is a machine as the files of its manager tell it.
type fileVM struct {
	id      string
	name    string
	places  []string    // how a program can name the folder it is in
	memory  things.Fact // no name: not known
	started bool        // there is a file that is made at the start
	pid     int64       // from that file: 0 when it does not say it, -1 when it is not readable
}

// addFromFiles guesses the state: a file from the start stays behind after a
// crash, so the program that holds the machine must be there too.
func (s *source) addFromFiles(what, program string, list []fileVM) {
	alive, known := map[int64]bool{}, true // false: a program of another user, it can hold a guest of this folder too
	var held []string                      // the machine of each program, "" when it is not known
	if slices.ContainsFunc(list, func(v fileVM) bool { return v.started }) {
		var a answer
		a, known = s.get("state of the "+what, "", "/bin/ps", "-axo", "uid=,pid=,comm=")
		for _, l := range strings.Split(a.out, "\n") {
			uid, l, _ := strings.Cut(strings.TrimSpace(l), " ")
			pid, name, _ := strings.Cut(strings.TrimSpace(l), " ")
			if n, ok := number(digits, pid); ok && path.Base(strings.TrimSpace(name)) == program {
				if alive[n] = uid == strconv.Itoa(os.Geteuid()); !alive[n] {
					held = append(held, "")
				} else if slices.ContainsFunc(list, func(v fileVM) bool { return v.started && v.pid == 0 }) {
					a, _ := s.get("state of the "+what, "", "/bin/ps", "-wwo", "args=", "-p", pid)
					held = append(held, holds(strings.TrimSpace(name), strings.TrimSpace(a.out), list))
				}
			}
		}
	}
	for _, v := range list {
		state := "stopped"
		if _, there := alive[v.pid]; alive[v.pid] || v.started && v.pid == 0 && slices.Contains(held, v.id) {
			state = "running"
		} else if v.started && (!known || there || v.pid < 0 || v.pid == 0 && slices.Contains(held, "")) {
			state = ""
		}
		var more []things.Fact
		if v.memory.Name != "" {
			more = append(more, v.memory)
		}
		s.addVM(v.id, v.name, state, things.Guess, "files of "+program+", ps", s.env.Now(), more...)
	}
}

// holds finds the machine in `lume run <name> [--storage <name or folder>]`, "" when it is not clear which one it
// is. The other arguments can hold a password: nothing of them leaves this function.
func holds(program, args string, list []fileVM) (id string) {
	word := func(s, w string) bool { return s == w || strings.HasPrefix(s, w+" -") }
	first, args, _ := strings.Cut(strings.TrimPrefix(args, path.Dir(program)+"/"), " run ")
	parts := strings.Split(args, " --storage")
	if strings.Contains(first, " ") || path.Base(first) != path.Base(program) || len(parts) > 2 {
		return ""
	}
	for _, v := range list {
		in := len(parts) == 1 || slices.ContainsFunc(v.places, func(p string) bool { return word(parts[1], " "+p) || word(parts[1], "="+p) })
		if in && word(args, v.name) {
			if id != "" {
				return "" // two places have this name
			}
			id = v.id
		}
	}
	return id
}

// folders lists what is in a folder, nothing when the folder is not there.
func (s *source) folders(what, dir string) (names []string, there bool) {
	if _, err := s.open(dir); errors.Is(err, fs.ErrNotExist) || !strings.HasPrefix(dir, "/") {
		return nil, false
	}
	a, _ := s.get(what, "", "/bin/ls", "-1", dir)
	return strings.FieldsFunc(a.out, func(r rune) bool { return r == '\n' }), true
}

var lumePlace = regexp.MustCompile(`(?m)^\s*-\s*name:\s*"?([^"\n]*)"?\s*\n\s*path:\s*"?([^"\n]*?)"?\s*$`)

func readLume(s *source) {
	const what = vmsOf + "lume"
	places := [][]string{{"", "home", "~/.lume"}}
	if text, ok := s.file(what, s.env.Home+"/.config/lume/config.yaml"); ok {
		if places = lumePlace.FindAllStringSubmatch(text, -1); len(places) == 0 {
			s.gap(what, unclear, "")
		}
	}
	var list []fileVM
	for _, p := range places {
		dir := p[2]
		if rest, ok := strings.CutPrefix(dir, "~/"); ok {
			dir = s.env.Home + "/" + rest
		}
		names, there := s.folders(what, dir)
		if !there && dir != s.env.Home+"/.lume" {
			s.gap(what+" in "+clean(p[1]), "the folder is not there, maybe its disk is not connected", "")
		}
		for _, name := range names {
			text, ok := s.file(what, dir+"/"+name+"/config.json")
			if !ok {
				continue
			}
			// Only these fields: the address in sessions.json holds a password.
			var config struct{ MemorySize int64 }
			var session struct{ PID int64 }
			v := fileVM{id: "lume/" + p[1] + "/" + name, name: name, places: []string{p[1], dir}}
			good := json.Unmarshal([]byte(text), &config) == nil
			if good && config.MemorySize > 0 {
				v.memory = fact("memory", config.MemorySize, "bytes", things.Read, "config.json of lume", s.env.Now(), ageMemory)
			}
			if text, v.started = s.file(what, dir+"/"+name+"/sessions.json"); v.started {
				good = json.Unmarshal([]byte(text), &session) == nil && good
				if v.pid = session.PID; !good {
					v.pid = -1
				}
			}
			if !good {
				s.gap(what, unclear, "")
			}
			list = append(list, v)
		}
	}
	s.addFromFiles(what, "lume", list)
}

var limaMemory = regexp.MustCompile(`(?mi)^memory:\s*["']?(\d+(?:\.\d+)?)\s*([KMGT]?)i?B?["']?\s*(?:#.*)?$`)

func readLima(s *source) {
	const what = vmsOf + "lima"
	dir := s.env.Home + "/.lima"
	var list []fileVM
	names, _ := s.folders(what, dir)
	for _, name := range names {
		if strings.HasPrefix(name, "_") {
			continue // settings and disks of lima itself
		}
		text, ok := s.file(what, dir+"/"+name+"/lima.yaml")
		if !ok {
			continue
		}
		v := fileVM{id: "lima/" + name, name: name}
		if m := limaMemory.FindStringSubmatch(text); m != nil {
			n, _ := strconv.ParseFloat(m[1], 64)
			n *= map[string]float64{"": 1, "K": 1 << 10, "M": 1 << 20, "G": 1 << 30, "T": 1 << 40}[strings.ToUpper(m[2])]
			v.memory = fact("memory", int64(n), "bytes", things.Guess, "lima.yaml, the settings for all machines can change it", s.env.Now(), ageMemory)
		}
		if text, v.started = s.file(what, dir+"/"+name+"/ha.pid"); v.started {
			if v.pid, ok = number(digits, text); !ok {
				v.pid = -1
				s.gap("state of a machine of lima", unclear, "")
			}
		}
		list = append(list, v)
	}
	s.addFromFiles(what, "limactl", list)
}

func readOrb(s *source) {
	const what = vmsOf + "orbstack"
	orb, _ := s.find(what, "orb")
	if orb == "" {
		return
	}
	// `orb list` can start OrbStack, `orb status` only looks. Neither is asked when no part of it runs.
	st := s.run("/bin/ps", "-xo", "comm=")
	if st.why == "" && strings.Contains(st.out, "OrbStack") {
		st = s.run(orb, "status")
	}
	if st.code == 1 || st.code == 2 || st.why == "" && !strings.EqualFold(strings.TrimSpace(st.out), "running") {
		s.gap(what, "OrbStack does not run, and to ask for the list could start it", "Open OrbStack")
		return
	}
	if st.why != "" {
		s.gap(what, st.why, "")
		return
	}
	a, ok := s.get(what, "", orb, "list", "--format", "json")
	if !ok {
		return
	}
	var list []orbVM
	ok = json.Unmarshal([]byte(a.out), &list) == nil
	for _, v := range list {
		if v.Record != nil {
			v = *v.Record
		}
		if clean(v.Name) == "" {
			ok = false
			continue
		}
		s.addVM("orbstack/"+v.Name, v.Name, v.State, things.Read, "orb list --format json", a.at)
	}
	if !ok {
		s.gap(what, unclear, "")
	}
	if len(s.things) > 0 {
		s.gap("memory of each machine in OrbStack", "the list does not say it", "")
	}
}

var utmLine = regexp.MustCompile(`^([0-9A-Fa-f-]{36}) (\S+) +(\S.*)$`)

func readUTM(s *source) {
	const what, app = vmsOf + "UTM", "/UTM.app/Contents/"
	// `utmctl` opens UTM when it is closed, so first look if this user has it open.
	ps := s.run("/bin/ps", "-xo", "comm=")
	dir := ""
	for _, l := range strings.Split(ps.out, "\n") {
		if d, ok := strings.CutSuffix(strings.TrimSpace(l), app+"MacOS/UTM"); ok {
			dir = d
		}
	}
	if dir == "" {
		_, err := s.open("/Applications" + app + "Info.plist")
		if err == nil && ps.why == "" {
			s.gap(what, "UTM is closed, and to ask for the list would open it", "Open UTM")
		} else if err == nil {
			s.gap(what, "it is not known if UTM is open: "+ps.why, "")
		}
		return
	}
	a, ok := s.get(what, "Allow Mini Host to control UTM: System Settings, Privacy & Security, Automation", dir+app+"MacOS/utmctl", "list")
	if !ok {
		return
	}
	lines := strings.Split(strings.TrimSpace(a.out), "\n")
	ok = strings.HasPrefix(lines[0], "UUID")
	for _, l := range lines[1:] {
		if m := utmLine.FindStringSubmatch(l); m != nil {
			s.addVM("utm/"+m[1], m[3], m[2], things.Read, "utmctl list", a.at)
		} else {
			ok = false
		}
	}
	if !ok {
		s.gap(what, unclear, "")
	}
	if len(s.things) > 0 {
		s.gap("memory of each machine in UTM", "the list does not say it", "")
	}
}
