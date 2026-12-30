package apps

import (
	"cmp"
	"context"
	"maps"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/consolelabs/minihost/internal/things"
	"github.com/consolelabs/minihost/internal/things/ports"
	"github.com/consolelabs/minihost/internal/things/use"
)

// mac is what all sources said, before anything is joined.
type mac struct {
	procs    map[int]*proc
	held     []ports.Held
	web      []ports.Site
	jobs     map[int]string // id of the job that has this process
	rootJobs map[int]string // label
	apple    map[int]bool   // a job of macOS has this process
	dev      map[int]string // full path of the project that this process works for
}

type proc struct {
	pid, parent, uid int
	tty              string // empty for none
	cpu              float64
	memory           int64
	start            time.Time
	title            string // what stands in place of the path; a program can write anything there
	bundle           string // the outermost app that it lies in
	name             string
}

var (
	psRe     = regexp.MustCompile(`(?m)^ *(\d+) +(\d+) +(-?\d+) +(\S+) +(\d+[.,]\d+) +(\d+) +\w+ +(\w+ +\d+ +[\d:]{8} +\d{4}) +(\S.*)$`)
	bundleRe = regexp.MustCompile(`^(/.*?\.app)/Contents/`)
	insideRe = regexp.MustCompile(`\.(app|appex|xpc)/Contents/MacOS/`)
	idRe     = regexp.MustCompile(`<key>CFBundleIdentifier</key>\s*<string>([A-Za-z0-9._-]+)</string>`)
	ofMacOS  = regexp.MustCompile(`^/(System|usr/(libexec|sbin|bin|lib)|bin|sbin|Library/(Apple|Developer/PrivateFrameworks))/`)
	tools    = regexp.MustCompile(`^/(usr/bin|bin)/`)
	shells   = regexp.MustCompile(`^(ba|z|da|k|tc|c|fi)?sh$|^login$`)
	runtimes = regexp.MustCompile(`(?i)^(node|bun|deno|python[\d.]*|ruby|php|go)$`)
	starters = regexp.MustCompile(`(?i)^(node|npm|npx|pnpm|yarn|bun|bunx|deno|python[\d.]*|uv|ruby|php|go|make|turbo)$`)
	terminal = regexp.MustCompile(`(?i)/(terminal|iterm2?|ghostty|wezterm|kitty|alacritty|warp|hyper|tabby|rio)\.app$`)
	version  = regexp.MustCompile(`^v?\d+\.\d+`)
	noName   = regexp.MustCompile(`^(bin|sbin|libexec|versions|releases|current|dist|build|release|debug|macos)$`)
	plain    = regexp.MustCompile(`(?i)^(server|agent|daemon|helper|service|app|web|main|worker|runner|run|start|core|launcher|updater|remote)$`)
	hashRe   = regexp.MustCompile(`^[0-9a-f]{12,}$`)
	known    = map[string]string{"postgres": "Postgres", "postgresql": "Postgres", "redis-server": "Redis", "mysqld": "MySQL", "nginx": "nginx", "httpd": "Apache",
		"mongod": "MongoDB", "cloudflared": "Cloudflare tunnel", "tailscaled": "Tailscale", "node": "Node.js", "php": "PHP"}
)

// simulator is one app for all the programs of a phone that Xcode plays: each of them is a copy of a whole iOS.
const simulator = "/CoreSimulator/"

func parsePS(out string, self int) map[int]*proc {
	out = out[:strings.LastIndexByte(out, '\n')+1] // half a line can hold half a number
	procs := map[int]*proc{}
	for _, m := range psRe.FindAllStringSubmatch(out, -1) {
		start, err := time.Parse("Jan 2 15:04:05 2006", strings.Join(strings.Fields(m[7]), " "))
		p := &proc{pid: int(num(m[1])), parent: int(num(m[2])), uid: int(num(m[3])), memory: num(m[6]) << 10, start: start, title: m[8]}
		// A program that is gone has only its name left, in brackets.
		if err != nil || p.pid == self || p.parent == self || strings.HasPrefix(p.title, "(") || strings.HasPrefix(p.title, "<") {
			continue
		}
		if m[4] != "??" && m[4] != "-" {
			p.tty = m[4]
		}
		p.cpu, _ = strconv.ParseFloat(strings.Replace(m[5], ",", ".", 1), 64)
		// Python lies in an app of its own, and it is still only what runs a script.
		if b := bundleRe.FindStringSubmatch(p.title); b != nil && !strings.Contains(p.title, "/Python.app/") && !strings.Contains(p.title, simulator) {
			p.bundle = b[1]
		}
		p.name = nameOf(p.title, p.bundle)
		procs[p.pid] = p
	}
	return procs
}

// nameOf never gives a folder or an argument.
func nameOf(title, bundle string) string {
	rest := title[len(bundle):]
	if own, isMain := strings.CutPrefix(rest, "/Contents/MacOS/"); bundle != "" && (!isMain && !insideRe.MatchString(rest) || isMain && !strings.ContainsAny(own, " /")) {
		return use.NameOf(rest) // a helper next to the app; a name with a space cannot be told from an argument
	}
	name := use.NameOf(title)
	if version.MatchString(name) && strings.HasPrefix(title, "/") && !strings.Contains(title, " ") { // some programs lie in a file that is named after the version
		for dir := path.Dir(title); dir != "/" && path.Dir(dir) != "/Users"; dir = path.Dir(dir) {
			if at := path.Base(dir); !version.MatchString(at) && !noName.MatchString(at) {
				return use.NameOf("/" + at)
			}
		}
	}
	return name
}

func (p *proc) isShell() bool { return shells.MatchString(p.name) }

// isSystem says that macOS brought the program. A name without a path counts when a job or a user of macOS runs it.
func (m *mac) isSystem(p *proc) bool {
	if tools.MatchString(p.title) && !m.apple[p.pid] && slices.ContainsFunc(m.held, func(h ports.Held) bool { return h.PID == p.pid }) {
		return false // a tool that waits for a connection, such as ssh with a way in: a person started it
	}
	if strings.HasPrefix(p.title, "/") {
		return ofMacOS.MatchString(p.title)
	}
	return p.isShell() || strings.HasPrefix(p.name, "sshd") || m.apple[p.pid] || p.uid != 0 && p.uid < 500 || p.uid == 0 && p.parent == 1
}

// above is the program that started p, as far as that says to which app p belongs. launchd starts everything, so it says nothing.
// A number is used again for another program: a parent that is younger is none. A new terminal session is a person who starts something.
func (m *mac) above(p *proc) *proc {
	q := m.procs[p.parent]
	if q == nil || q.pid <= 1 || q.start.After(p.start) || p.tty != "" && p.tty != q.tty {
		return nil
	}
	return q
}

func (m *mac) job(pid int) string {
	if label := m.rootJobs[pid]; label != "" {
		return "root:" + label
	}
	return m.jobs[pid]
}

// owner gives the key of the app of p: from the program itself, else from the nearest one above it. byShell says that a shell stands between.
func (m *mac) owner(p *proc) (key string, byShell bool) {
	for q, deep := p, 0; q != nil && deep < 64; q, deep = m.above(q), deep+1 {
		if q != p && (q.isShell() && q.tty != "" && m.job(q.pid) == "" || terminal.MatchString(q.bundle)) {
			break // a person started p in a terminal, so p is an app of its own
		}
		switch job := m.job(q.pid); {
		case q.bundle != "" && !ofMacOS.MatchString(q.title):
			return "bundle:" + q.bundle, byShell
		case job != "":
			return "job:" + job, byShell
		case m.dev[q.pid] != "":
			return "dev:" + m.dev[q.pid], byShell
		}
		byShell = byShell || q.isShell()
	}
	switch {
	case strings.Contains(p.title, simulator):
		return "program:simulator", false
	case m.isSystem(p):
		return macOS, false
	}
	return "program:" + p.name, false
}

// devServers finds the programs that listen for a project of the person, and what started them.
func (o Options) devServers(ctx context.Context, m *mac) []things.Gap {
	var pids []string
	for _, h := range m.held {
		p := m.procs[h.PID]
		if p == nil || p.bundle != "" || !runtimes.MatchString(h.Program) && !strings.Contains(p.title, "/go-build") || slices.Contains(pids, strconv.Itoa(h.PID)) {
			continue
		}
		// A server that an app runs for itself is a part of the app. One that a shell in the app started is a project.
		if key, byShell := m.owner(p); strings.HasPrefix(key, "job:") || strings.HasPrefix(key, "bundle:") && !byShell {
			continue
		}
		pids = append(pids, strconv.Itoa(h.PID))
	}
	if len(pids) == 0 {
		return nil
	}
	slices.Sort(pids)
	folders, err := within(ctx, quick, func(c context.Context) map[int]string {
		// lsof ends with 1 when one of the programs is gone.
		out := o.Runner.Run(c, "/usr/bin/env", "LC_ALL=", "LC_CTYPE=en_US.UTF-8", "/usr/sbin/lsof", "-nP", "-a", "-d", "cwd", "-p", strings.Join(pids, ","), "-Fpn").Stdout
		pid, in := 0, map[int]string{}
		for _, line := range strings.Split(out[:strings.LastIndexByte(out, '\n')+1], "\n") {
			if n, ok := strings.CutPrefix(line, "p"); ok {
				pid = int(num(n))
			} else if dir, ok := strings.CutPrefix(line, "n"); ok {
				in[pid] = o.project(dir)
			}
		}
		return in
	})
	if err != nil || len(folders) == 0 {
		return []things.Gap{{What: "the folders of dev servers", Why: map[bool]string{true: late, false: "It could not be read."}[err != nil]}}
	}
	m.dev = map[int]string{}
	shared := map[int]bool{}
	for _, pid := range slices.Sorted(maps.Keys(folders)) {
		p, folder := m.procs[pid], folders[pid]
		if p == nil || folder == "" {
			continue
		}
		m.dev[pid] = folder
		for q := m.above(p); q != nil && q.bundle == "" && m.job(q.pid) == "" && folders[q.pid] == ""; q = m.above(q) {
			up := m.above(q)
			if !starters.MatchString(q.name) && !(q.isShell() && up != nil && starters.MatchString(up.name)) {
				break
			}
			if was := m.dev[q.pid]; shared[q.pid] || was != "" && was != folder { // it starts the servers of two projects
				shared[q.pid], m.dev[q.pid] = true, ""
			} else {
				m.dev[q.pid] = folder
			}
		}
	}
	return nil
}

// isGuarded says that macOS would ask the person before Mini Host may look there.
func (o Options) isGuarded(dir string) bool {
	in, ok := strings.CutPrefix(dir, filepath.Clean(o.Home)+"/")
	first, _, _ := strings.Cut(in, "/")
	return strings.HasPrefix(dir, "/Volumes/") || ok && slices.Contains([]string{"Desktop", "Documents", "Downloads", "Pictures", "Movies", "Music"}, first)
}

// project is the nearest folder with a sign of a project, by a look if the sign is there. It never looks outside the home folder,
// nor at the home folder itself. In a folder that macOS guards the folder itself counts.
func (o Options) project(dir string) string {
	home := filepath.Clean(o.Home)
	in, ok := strings.CutPrefix(dir, home+"/")
	if !ok || strings.HasPrefix(in, ".") || strings.HasPrefix(in, "Library/") { // a program that is installed there is no project
		return ""
	}
	if o.isGuarded(dir) {
		if !strings.Contains(in, "/") {
			return ""
		}
		return dir
	}
	for ; dir != home && dir != "/" && dir != "."; dir = path.Dir(dir) {
		for _, sign := range []string{".git", "package.json", "go.mod", "pyproject.toml"} {
			if st, err := o.Runner.Stat(dir + "/" + sign); err == nil && st.Exists {
				return dir
			}
		}
	}
	return ""
}

// join puts each program into its app, and then the ports, jobs and web addresses.
func (o Options) join(ctx context.Context, m *mac) ([]App, []things.Gap) {
	gaps := o.devServers(ctx, m)
	rows, rowOf := map[string]*App{}, map[int]*App{}
	bundles := map[string]bool{}
	for _, p := range m.procs {
		bundles[p.bundle] = true
	}
	ids, err := within(ctx, quick, func(context.Context) map[string]string {
		out := map[string]string{}
		for b := range bundles {
			if b == "" || o.isGuarded(b) {
				continue
			}
			if text, err := o.Runner.ReadFile(b + "/Contents/Info.plist"); err == nil {
				if id := idRe.FindSubmatch(text); id != nil {
					out[b] = string(id[1])
				}
			}
		}
		return out
	})
	if err != nil {
		gaps = append(gaps, things.Gap{What: "the ids of some apps", Why: late})
	}
	cpu := map[*App]float64{}
	for _, pid := range slices.Sorted(maps.Keys(m.procs)) {
		p := m.procs[pid]
		key, _ := m.owner(p)
		one := o.row(key, ids)
		row := rows[one.ID]
		if row == nil {
			row, one.Started = &one, p.start
			rows[one.ID] = row
		}
		row.Name = min(row.Name, one.Name) // two copies of an app can have two names
		if rowOf[pid] = row; p.start.Before(row.Started) {
			row.Started = p.start
		}
		row.Memory += p.memory
		cpu[row] += p.cpu
		row.Processes = append(row.Processes, Process{pid, p.name, o.share(p.cpu), p.memory})
		if job := m.job(pid); job != "" {
			row.Jobs = append(row.Jobs, job)
		}
	}
	for _, h := range m.held {
		if row := rowOf[h.PID]; row != nil {
			row.hold(h)
		}
	}
	for _, s := range m.web {
		behind := map[*App]bool{}
		for _, pid := range s.PIDs {
			if row := rowOf[pid]; row != nil {
				behind[row] = true
			}
		}
		for row := range behind {
			if row.Sites = append(row.Sites, s.Name); len(behind) > 1 { // only one of them answers
				row.Guesses = append(row.Guesses, "sites")
			}
		}
	}
	var list []App
	small := 0
	for id, row := range rows {
		row.CPU = o.share(cpu[row])
		if row.Kind == "service" && !row.isJoined() && row.Memory < someMemory && row.CPU < someCPU {
			small++
			continue
		}
		slices.Sort(row.Jobs)
		slices.Sort(row.Sites)
		slices.Sort(row.Guesses)
		row.Guesses = slices.Compact(row.Guesses)
		slices.SortFunc(row.Ports, func(a, b Port) int { return cmp.Compare(a.Port, b.Port) })
		slices.SortFunc(row.Processes, func(a, b Process) int { return cmp.Or(cmp.Compare(b.Memory, a.Memory), cmp.Compare(a.PID, b.PID)) })
		if n := len(row.Processes); n > maxProcesses {
			row.Processes, row.More = row.Processes[:maxProcesses], n-maxProcesses
		}
		row.ID = id
		list = append(list, *row)
	}
	size := func(a, b App) int { return cmp.Or(cmp.Compare(b.Memory, a.Memory), cmp.Compare(a.ID, b.ID)) }
	if len(list) > maxApps { // one with a port, a job or an address goes last
		slices.SortFunc(list, func(a, b App) int {
			if a.isJoined() != b.isJoined() {
				return map[bool]int{true: -1, false: 1}[a.isJoined()]
			}
			return size(a, b)
		})
		small += len(list) - maxApps
		list = list[:maxApps]
	}
	slices.SortFunc(list, size)
	if small > 0 {
		gaps = append(gaps, things.Gap{What: strconv.Itoa(small) + " smaller program" + map[bool]string{true: "s"}[small > 1], Why: "They use little, so this list leaves them out."})
	}
	return list, gaps
}

func (a *App) isJoined() bool { return len(a.Ports)+len(a.Jobs)+len(a.Sites) > 0 }

// hold adds a port. A port with more than one address stands once, with the address that lets the most in.
func (a *App) hold(h ports.Held) {
	one := Port{h.Port, map[bool]string{true: "local", false: "home"}[h.ThisMac], h.Address}
	i := slices.IndexFunc(a.Ports, func(p Port) bool { return p.Port == h.Port })
	if i < 0 {
		a.Ports = append(a.Ports, one)
		return
	}
	rank := func(p Port) int {
		return map[bool]int{p.Scope == "home": 1}[true] + map[bool]int{p.Address == "*": 1}[true]
	}
	if was := a.Ports[i]; rank(one) > rank(was) || rank(one) == rank(was) && one.Address < was.Address {
		a.Ports[i] = one
	}
}

// row makes an empty app out of its key.
func (o Options) row(key string, ids map[string]string) App {
	a := App{ID: key, Kind: "service", Ports: []Port{}, Jobs: []string{}, Sites: []string{}, Guesses: []string{"name"}}
	kind, rest, _ := strings.Cut(key, ":")
	switch kind {
	case "system":
		a.Name, a.Kind, a.Guesses = "macOS", "system", []string{}
	case "bundle":
		a.Name = use.NameOf(rest + "/Contents/MacOS/")
		a.ID, a.Kind, a.Guesses = "app:"+cmp.Or(ids[rest], a.Name), "app", []string{}
	case "dev":
		a.ID, a.Folder = "dev:"+o.short(rest), o.short(rest)
		a.Name, a.Kind, a.Guesses = path.Base(rest), "dev", []string{"folder", "name"}
	case "job":
		_, label, _ := strings.Cut(rest, ":")
		parts := slices.DeleteFunc(strings.Split(label, "."), hashRe.MatchString)
		last := append([]string{label}, parts...)[len(parts)]
		if title := o.title(label, last); title != "" {
			a.Name, a.Guesses = title, []string{}
		} else if a.Name = nice(last); len(parts) > 2 && plain.MatchString(last) {
			a.Name = nice(parts[len(parts)-2]) + " " + last
		}
	default:
		if a.Name = nice(rest); rest == "simulator" {
			a.Name = "iOS Simulator"
		} else if title := o.title(rest); title != "" {
			a.Name, a.Guesses = title, []string{}
		}
	}
	return a
}

// title is what the owner calls a service in the settings.
func (o Options) title(names ...string) string {
	for _, s := range o.Titles {
		if s.Title != "" && slices.Contains(names, s.Name) {
			return s.Title
		}
	}
	return ""
}

// nice makes a name for a person: "site-chat" is Site chat, and "postgresql@17" is Postgres.
func nice(name string) string {
	name, _, _ = strings.Cut(name, "@")
	if k := known[strings.ToLower(name)]; k != "" {
		return k
	}
	r := []rune(strings.TrimSpace(strings.NewReplacer("-", " ", "_", " ").Replace(name)))
	if len(r) == 0 {
		return "A program without a name"
	}
	return string(unicode.ToUpper(r[0])) + string(r[1:])
}
