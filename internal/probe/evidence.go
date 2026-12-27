package probe

import (
	"context"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/consolelabs/minihost/internal/jobnames"
)

// Evidence says what a job or a service really is. It holds only names: no arguments, no values of the environment, no paths.
// The contract also has "images". No reader of Mini Host may ask Docker, so it is not sent.
type Evidence struct {
	// App is the bundle id of the app that the job belongs to. The id of Mini Host stands there only when nothing else is known.
	App string `json:"app,omitempty"`
	// AppName is the name of that app in Applications.
	AppName string `json:"app_name,omitempty"`
	// Programs are the names of what really runs, the best one first.
	Programs []string `json:"programs,omitempty"`
}

const (
	maxPrograms   = 5
	psLimit       = 3 * time.Second
	hostStarterID = "so.console.minihost"
)

// How a program is looked at that only starts something else.
const (
	wraps    = iota + 1 // its first word is the next program
	packages            // its first word is a package, which it fetches and starts
	runs                // its first word is a script
	dashes              // the next program stands behind --, any other form of it starts none
	hides               // it says nothing about the job
)

// opener is a program that only starts something else. The flags in alone have no value, the ones in valued take the next word.
// Any other flag may take a value or not, and that value can be a secret.
type opener struct {
	name          *regexp.Regexp
	how           int
	alone, valued *regexp.Regexp
}

var (
	none    = regexp.MustCompile(`^$`)
	shells  = regexp.MustCompile(`^(ba|z|da|fi)?sh$`)
	pythons = regexp.MustCompile(`^[Pp]ython[0-9.]*$`)
	openers = []opener{
		{shells, runs, regexp.MustCompile(`^(-[aefhiklmnptuvxBHP]+|--(login|noprofile|norc|posix))$`), regexp.MustCompile(`^-[eux]*o$`)},
		{pythons, runs, regexp.MustCompile(`^-[bBdEhiIOPqsSuvx]+$`), regexp.MustCompile(`^-[WX]$`)},
		{regexp.MustCompile(`^node[0-9]*$`), runs, regexp.MustCompile(`^--(enable-source-maps|no-warnings|no-deprecation|trace-warnings|expose-gc)$`), regexp.MustCompile(`^(-r|-C|--(require|import|loader|conditions))$`)},
		{regexp.MustCompile(`^bun$`), runs, regexp.MustCompile(`^(run|--(bun|silent|smol|watch|hot))$`), none},
		{regexp.MustCompile(`^ruby$`), runs, regexp.MustCompile(`^-[wWvS]+$`), regexp.MustCompile(`^-[IrC]$`)},
		{regexp.MustCompile(`^java$`), runs, regexp.MustCompile(`^(-jar|-Xm[nsx][0-9]+[kmgKMG]?)$`), regexp.MustCompile(`^(-cp|-classpath|--class-path)$`)},
		{regexp.MustCompile(`^env$`), wraps, regexp.MustCompile(`(?s)^(-i|-|[A-Za-z_]\w*=.*)$`), regexp.MustCompile(`^-[uPC]$`)},
		{regexp.MustCompile(`^uv$`), wraps, regexp.MustCompile(`^(tool|run|-q|--(quiet|frozen|locked|offline|no-sync|no-project))$`), regexp.MustCompile(`^(-p|--(project|directory|python|with|group|extra|env-file))$`)},
		{regexp.MustCompile(`^(npx|bunx|uvx)$`), packages, regexp.MustCompile(`^(-y|-q|--(yes|quiet|bun))$`), none},
		{regexp.MustCompile(`^(caffeinate|nohup)$`), wraps, regexp.MustCompile(`^-[disum]+$`), regexp.MustCompile(`^-[tw]$`)},
		{regexp.MustCompile(`^g?timeout$`), wraps, regexp.MustCompile(`^([0-9.]+[smhd]?|-[fpv]|--(foreground|preserve-status|verbose))$`), regexp.MustCompile(`^(-[ks]|--(kill-after|signal))$`)},
		{regexp.MustCompile(`^perl[0-9.]*$`), runs, regexp.MustCompile(`^-[wT]+$`), regexp.MustCompile(`^-I$`)},
		{regexp.MustCompile(`^osascript$`), runs, none, regexp.MustCompile(`^-[ls]$`)},
		{regexp.MustCompile(`^deno$`), runs, regexp.MustCompile(`^(run|serve|-[Aq]|--(quiet|watch|no-prompt|allow-[a-z]+(=.*)?))$`), none},
		{regexp.MustCompile(`^op$`), dashes, none, none},
		{regexp.MustCompile(`^(ssh|sudo|login|sleep|cat|tee)$`), hides, none, none},
	}
	scriptFile     = regexp.MustCompile(`[^/]\.(py|sh|bash|zsh|js|mjs|cjs|ts|mts|tsx|rb|jar|pl|scpt|applescript)$`)
	packageVersion = regexp.MustCompile(`@([~^]?v?[0-9][0-9.]*([-+][\w.]+)?|latest|next|beta)$`)
	inBin          = regexp.MustCompile(`(^|/)(\.?bin|sbin|libexec)/[^/]+$`)
	inPackage      = regexp.MustCompile(`^.*/(?:node_modules|site-packages)/((?:@[^/]+/)?[^/.][^/]*)/`)
	module         = regexp.MustCompile(`^([A-Za-z_]\w*)(\.\w+)*$`)
	webServer      = regexp.MustCompile(`^(uvicorn|gunicorn|hypercorn|granian)$`)
	webApp         = regexp.MustCompile(`^([A-Za-z_]\w*)(\.\w+)*:[A-Za-z_]\w*$`)
	goodName       = regexp.MustCompile(`^(@[\w.-]+/)?\w[\w.-]{0,63}$`)
	secretName     = regexp.MustCompile(`^(sk[-_]|gh[opsur]_|github_pat_|glpat-|xox[a-z]-|hf_|tskey-|whsec_|AKIA|eyJ)|[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-|[A-Za-z0-9]{32}`)
	longPart       = regexp.MustCompile(`[A-Za-z0-9]{16,}`)
	bundleID       = regexp.MustCompile(`<key>CFBundleIdentifier</key>\s*<string>([^<]+)</string>`)
)

// safeName lets only a name through that does not look like a secret. It is the last wall: the callers take a word only from a place where a name stands.
func safeName(s string) bool {
	if !goodName.MatchString(s) || secretName.MatchString(s) {
		return false
	}
	return !slices.ContainsFunc(longPart.FindAllString(s, -1), func(p string) bool { return strings.ContainsAny(p, "0123456789") })
}

func openerOf(name string) *opener {
	if i := slices.IndexFunc(openers, func(o opener) bool { return o.name.MatchString(name) }); i >= 0 {
		return &openers[i]
	}
	return nil
}

// word gives the place of the first word that is no flag, or of the module behind -m. It is -1 when nobody can tell it from a value.
// The words are exact in a plist. In ps a space inside of a value looks like the end of the word.
func (o *opener) word(args []string, isExact bool) (at int, isModule bool) {
	isSure := true
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "-m" && o.name == pythons && isSure:
			return i + 1, true
		case o.alone.MatchString(a):
		case o.valued.MatchString(a):
			i++
			isSure = isSure && isExact
		case strings.HasPrefix(a, "-"):
			isSure = isSure && isExact && strings.HasPrefix(a, "--") && strings.Contains(a, "=")
		case isSure && !strings.Contains(a, "://") && (isExact && (o.how != runs || strings.Contains(a, "/")) || o.how == runs && scriptFile.MatchString(a) || inBin.MatchString(a) || inPackage.MatchString(a)):
			return i, false
		default:
			return -1, false
		}
	}
	return -1, false
}

// fileName is the last part of a path, or the name of the package that the file belongs to.
func fileName(path string) string {
	if m := inPackage.FindStringSubmatch(path); m != nil {
		return m[1]
	}
	return filepath.Base(path)
}

// script names what an opener runs. A web server for Python only starts its app.
func (o *opener) script(args []string, isExact bool) (names []string, path string) {
	at, isModule := o.word(args, isExact)
	if at < 0 || at >= len(args) {
		return nil, ""
	}
	name := fileName(args[at])
	if isModule {
		m := module.FindStringSubmatch(args[at])
		if m == nil {
			return nil, ""
		}
		return withWebApp(m[1], args[at+1:]), ""
	}
	return withWebApp(name, args[at+1:]), args[at]
}

// withWebApp gives the app in place of its web server. Only the first word can be the app: a later one can be a value.
func withWebApp(name string, rest []string) []string {
	if !webServer.MatchString(name) {
		return []string{name}
	}
	if len(rest) > 0 {
		if m := webApp.FindStringSubmatch(rest[0]); m != nil {
			return []string{m[1]}
		}
	}
	return nil
}

// isStarter knows a signed starter of our own: by its folder, or because it has the label of its job as its name.
func isStarter(path, label string) bool {
	return strings.Contains(path, "/libexec/jobs/") || strings.Contains(path, "/libexec/mini-root/") || label != "" && filepath.Base(path) == label
}

// inPlist names what launchd starts, and the path of its file.
func inPlist(r CmdRunner, m PlistMeta) (names []string, path string) {
	args := slices.Clone(m.ProgramArguments)
	if m.Program != "" {
		args = append([]string{m.Program}, args[min(1, len(args)):]...)
	}
	if len(args) > 0 && isStarter(args[0], m.Label) {
		if sr, ok := r.(SymlinkReader); ok {
			if to, err := sr.Readlink(args[0]); err == nil {
				args[0] = to
			}
		}
		if isStarter(args[0], m.Label) { // the signed starter takes an absolute path first
			// A tool of ours in mini-root that has no label as its name can take any path, so its argument says nothing.
			path = args[0]
			isTool := strings.Contains(path, "/libexec/mini-root/") && strings.Count(filepath.Base(path), ".") < 2
			if len(args) == 1 || isTool || !strings.HasPrefix(args[1], "/") {
				return nil, path
			}
			args = args[1:]
		}
	}
	for range 8 { // an opener can start an opener
		if len(args) == 0 {
			break
		}
		o := openerOf(filepath.Base(args[0]))
		if o == nil {
			return withWebApp(fileName(args[0]), args[1:]), args[0]
		}
		if o.how == runs {
			return o.script(args[1:], true)
		}
		at, _ := o.word(args[1:], true)
		if o.how == dashes {
			if at = slices.Index(args, "--"); at == len(args)-1 {
				at = -1
			}
		}
		if o.how == hides || at < 0 {
			break
		}
		args = args[1+at:]
		if o.how == packages {
			name := packageVersion.ReplaceAllString(args[0], "")
			if strings.LastIndexByte(name, '@') > 0 { // no version, so it can be a login
				return nil, ""
			}
			return []string{name}, ""
		}
	}
	return nil, ""
}

type process struct {
	parent int
	name   string // of the file that runs, not of its first argument
	words  []string
}

// EvidenceReader reads the process list once, for all jobs. NewEvidenceReader starts that read, so it costs no time beside slower ones.
type EvidenceReader struct {
	r        CmdRunner
	home     string
	read     chan struct{} // closed when the next two are there
	list     map[int]process
	children map[int][]int
	appNames func() map[string]string
	// known has the programs of each job that runs, by jobProcess, from this read or an earlier one. A nil list: that process was not its own.
	known map[string][]string
}

func NewEvidenceReader(ctx context.Context, r CmdRunner, home string) *EvidenceReader {
	return newEvidence(r, home, func(e *EvidenceReader) { e.readProcesses(ctx) })
}

func newEvidence(r CmdRunner, home string, read func(*EvidenceReader)) *EvidenceReader {
	e := &EvidenceReader{r: r, home: home, read: make(chan struct{})}
	e.appNames = sync.OnceValue(e.readAppNames)
	go func() { defer close(e.read); read(e) }()
	return e
}

func (e *EvidenceReader) readProcesses(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, psLimit)
	defer cancel()
	res := e.r.Run(ctx, "/bin/ps", "-axww", "-o", "pid=PID", "-o", "ppid=PPID", "-o", "ucomm=UCOMM", "-o", "command=COMMAND")
	if res.Err == nil && res.ExitCode == 0 {
		e.list, e.children = parseProcesses(res.Stdout)
	}
}

// newJobEvidence is for the jobs that run now, by process with the label of each. The list of all processes is read only when one of them is new.
func newJobEvidence(ctx context.Context, r CmdRunner, home string, k *keeper, running map[int]string) *EvidenceReader {
	return newEvidence(r, home, func(e *EvidenceReader) {
		hasAll := func(known map[string][]string) bool {
			for pid, label := range running {
				if _, ok := known[jobProcess(label, pid)]; !ok {
					return false
				}
			}
			return true
		}
		e.known = ask(k, keptPrograms, "programs", hasAll, func() map[string][]string {
			known := map[string][]string{}
			if e.readProcesses(ctx); len(e.list) == 0 {
				return known // nobody knows, so nothing is kept
			}
			for pid, label := range running {
				var names []string
				if e.list[pid].parent == 1 {
					names = append([]string{}, e.below(pid, label)...)
				}
				known[jobProcess(label, pid)] = names
			}
			return known
		})
	})
}

func jobProcess(label string, pid int) string { return label + " " + strconv.Itoa(pid) }

// Wait returns when the process list was read, so that no program outlives the answer.
func (e *EvidenceReader) Wait() { <-e.read }

// parseProcesses takes the columns from the head. A name can hold a space, so a row that does not fit them is left out.
func parseProcesses(out string) (map[int]process, map[int][]int) {
	head, rows, _ := strings.Cut(out, "\n")
	nameAt, wordsAt := strings.Index(head, "UCOMM"), strings.Index(head, "COMMAND")
	if nameAt < 1 || wordsAt < nameAt {
		return nil, nil
	}
	list, children := map[int]process{}, map[int][]int{}
	for row := range strings.Lines(rows) {
		if len(row) <= wordsAt || row[nameAt-1] != ' ' || row[wordsAt-1] != ' ' {
			continue
		}
		ids := strings.Fields(row[:nameAt])
		if len(ids) != 2 {
			continue
		}
		pid, err := strconv.Atoi(ids[0])
		parent, err2 := strconv.Atoi(ids[1])
		if err != nil || err2 != nil {
			continue
		}
		p := process{parent, strings.TrimSpace(row[nameAt:wordsAt]), strings.Fields(row[wordsAt:])}
		if len(p.name) >= 15 { // macOS keeps 16 letters of it, Linux 15
			// Only from the program itself: a path in an argument can start with the same letters.
			if file := filepath.Base(append(p.words, "")[0]); strings.HasPrefix(file, p.name) {
				p.name = file
			}
		}
		list[pid], children[parent] = p, append(children[parent], pid)
	}
	return list, children
}

// names looks at one process. The script of a shell is only its last name: what the shell starts says more.
func (p process) names(label string) (names []string, isShell bool) {
	if isStarter(append(p.words, "")[0], label) {
		return nil, false
	}
	o := openerOf(p.name)
	if o == nil {
		return withWebApp(p.name, p.words[min(1, len(p.words)):]), false
	}
	if o.how != runs {
		return nil, false
	}
	for i, w := range p.words {
		// Only the first word is the program. It can hold a space when it is a path, so a later word may only be the rest of that path.
		if i > 0 && (strings.HasPrefix(w, "-") || strings.HasPrefix(w, "/") || !strings.HasPrefix(p.words[0], "/")) {
			break
		}
		if i > 0 && !strings.Contains(w, "/") {
			continue
		}
		if o.name.MatchString(strings.TrimPrefix(filepath.Base(w), "-")) {
			names, _ = o.script(p.words[i+1:], false)
			break
		}
	}
	return names, o.name == shells
}

// below names what runs in the tree of a process, from the top down.
func (e *EvidenceReader) below(pid int, label string) []string {
	var names, scripts []string
	seen, next := map[int]bool{}, []int{pid}
	for len(next) > 0 && len(names) < maxPrograms {
		pid, next = next[0], next[1:]
		if seen[pid] {
			continue
		}
		seen[pid] = true
		got, isShell := e.list[pid].names(label)
		if isShell {
			scripts = addNames(scripts, got)
		} else {
			names = addNames(names, got)
		}
		next = append(next, e.children[pid]...)
	}
	return addNames(names, scripts)
}

func addNames(to, more []string) []string {
	for _, n := range more {
		if safeName(n) && !slices.Contains(to, n) && len(to) < maxPrograms {
			to = append(to, n)
		}
	}
	return to
}

// Job is what is known about a job of launchd. A job that runs is looked up by its number. launchd is the parent of each job,
// so a number from an earlier read that belongs to something else now does not count.
func (e *EvidenceReader) Job(m PlistMeta, isRunning bool, pid int) *Evidence {
	return e.evidence(m, isRunning, func(p process) bool { return p.parent == 1 }, pid)
}

// Service is what is known about the process that holds a port, and about the job that the port belongs to. Without a process pid is 0.
func (e *EvidenceReader) Service(m PlistMeta, pid int) *Evidence {
	return e.evidence(m, pid > 0, func(process) bool { return true }, pid)
}

func (e *EvidenceReader) evidence(m PlistMeta, isRunning bool, fits func(process) bool, pid int) *Evidence {
	planned, path := inPlist(e.r, m)
	ev := Evidence{Programs: addNames(nil, planned)}
	ev.App, ev.AppName = e.app(m.AssociatedBundleIdentifiers, path)
	if isRunning {
		e.Wait()
		live, isKnown := e.known[jobProcess(m.Label, pid)]
		if p, ok := e.list[pid]; !isKnown && ok && fits(p) {
			live = append([]string{}, e.below(pid, m.Label)...)
		}
		if live == nil {
			ev.Programs = nil // nobody knows what runs, and the plist can have changed since the start
		} else if len(live) > 0 {
			ev.Programs = live
		}
	}
	if ev.App == "" && ev.AppName == "" && len(ev.Programs) == 0 {
		return nil
	}
	return &ev
}

// app finds the app of a job: the one that its plist names, else the one whose folder holds the program. The id of Mini Host
// stands in the plist of each job that it starts, so it counts last.
func (e *EvidenceReader) app(ids []string, path string) (id, name string) {
	isHost := func(id string) bool { return jobnames.SameApp(id, hostStarterID) }
	ids = slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return !safeName(id) })
	if i := slices.IndexFunc(ids, func(id string) bool { return !isHost(id) }); i >= 0 {
		id, name = ids[i], e.appNames()[ids[i]]
	} else if at := strings.Index(path, ".app/"); at > 0 && filepath.Base(path[:at]) != "Python" { // Python itself is an app on macOS
		if id, name = e.bundleOf(path[:at+4]), filepath.Base(path[:at]); !safeName(id) {
			id = ""
		}
	}
	if !safeName(name) {
		name = ""
	}
	if id == "" && name == "" && len(ids) > 0 {
		id = ids[0]
	}
	return id, name
}

// shortcut: reads an Info.plist that is text, a binary one needs a parser when an app with one gets a job.
func (e *EvidenceReader) bundleOf(app string) string {
	b, _ := e.r.ReadFile(filepath.Join(app, "Contents", "Info.plist"))
	if m := bundleID.FindSubmatch(b); m != nil {
		return string(m[1])
	}
	return ""
}

func (e *EvidenceReader) readAppNames() map[string]string {
	names := map[string]string{}
	for _, dir := range []string{"/Applications", filepath.Join(e.home, "Applications")} {
		list, _ := e.r.ReadDir(dir)
		for _, f := range list {
			if name, ok := strings.CutSuffix(f.Name(), ".app"); ok {
				if id := e.bundleOf(filepath.Join(dir, f.Name())); id != "" && names[id] == "" {
					names[id] = name
				}
			}
		}
	}
	return names
}
