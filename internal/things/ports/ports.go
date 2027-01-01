// Package ports reads who can come in: ports, sites, certificates and the macOS firewall.
// It only looks. Its one network call is a TLS handshake with 127.0.0.1.
package ports

import (
	"context"
	"errors"
	"io/fs"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/things"
)

const (
	smallMax = 3 * time.Second // the firewall command, one file, one handshake
	admin    = "administrator"
	late     = "It did not answer in time."
	maxText  = 1 << 18 // of one file or one answer, more is not read
	Unset    = "-"     // in place of a path on a Mac without settings: then only what runs is named
	noName   = "program without a name"
	// From where a thing can be reached, from narrow to wide. 0 is not known.
	thisMac, tailnet, home, internet = 1, 2, 3, 4
)

var (
	reaches  = []string{"", "this_mac", "tailnet", "home", "internet"}
	tailnet4 = netip.MustParsePrefix("100.64.0.0/10")
	tailnet6 = netip.MustParsePrefix("fd7a:115c:a1e0::/48")
	isBox    = regexp.MustCompile(`(?i)^(orbstack|docker|com\.docker)`)
	fwState  = regexp.MustCompile(`\(State = ([012])\)`)
)

// Reader fulfils things.Reader. An empty path means that there is no such file to read.
type Reader struct {
	Caddyfile, Cloudflared string // full paths of a Caddyfile and of a config.yml of cloudflared
}

type port struct {
	id, name string
	n        int
	pids     []string     // of the programs that hold it
	ips      []netip.Addr // unspecified for "*"
	addrs    []string     // as lsof writes them
}

func (Reader) Name() string { return "ports" }

// Read asks all sources at once, then the certificates of the sites it found.
func (r Reader) Read(ctx context.Context, env things.Env) (things.Result, error) {
	ctx, cancel := context.WithTimeout(ctx, 14*time.Second)
	defer cancel()
	now, g, s := env.Now(), &gaps{}, sites{}
	lsof := listen(ctx, env)
	wall := start(ctx, smallMax, func(c context.Context) probe.CmdResult {
		return env.Run(c, "/usr/libexec/ApplicationFirewall/socketfilterfw", "--getglobalstate")
	})
	jobs := start(ctx, smallMax, func(c context.Context) probe.CmdResult { return env.Run(c, "/bin/launchctl", "list") })
	res := things.Result{Reader: r.Name(), At: now}
	list, broken := lsof(g)
	labels := parseJobs(jobs())
	places := placesOf(ctx, env, list, labels)
	for _, p := range list {
		reach := 0
		for _, ip := range p.ips {
			reach = max(reach, reachOf(ip))
		}
		// The address is read. Who can come in from outside is worked out from it.
		sure := map[bool]things.Sure{true: things.Read, false: things.Guess}[reach == thisMac]
		slices.Sort(p.addrs)
		res.Things = append(res.Things, things.Thing{ID: p.id, Kind: "port", Name: p.name, Facts: []things.Fact{
			fact("port", p.n, things.Read, "lsof", now),
			fact("reach", reaches[reach], sure, "lsof", now),
			fact("addresses", slices.Compact(p.addrs), things.Read, "lsof", now)}})
		if label := starter(p.pids, labels); label != "" {
			t := &res.Things[len(res.Things)-1]
			t.Facts = append(t.Facts, fact("started_by", label, things.Read, "launchctl list", now))
		}
		if place := starter(p.pids, places); place != "" {
			t := &res.Things[len(res.Things)-1]
			t.Facts = append(t.Facts, fact("place", place, things.Read, "lsof", now))
		}
	}
	w := wall()
	if m := fwState.FindStringSubmatch(w.Stdout); w.Err == nil && w.ExitCode == 0 && m != nil {
		res.Things = append(res.Things, things.Thing{ID: "firewall:macos", Kind: "firewall", Name: "macOS firewall",
			Facts: []things.Fact{fact("on", m[1] != "0", things.Read, "socketfilterfw", now)}})
	} else {
		g.fail("the macOS firewall", w.Err)
	}
	r.settings(ctx, env, list, labels, s, g)
	res.Things = append(res.Things, s.things(ctx, now, list, !broken, g)...)
	res.Gaps = *g
	res.Sort()
	return res, nil
}

// listen asks which programs of this user wait for a connection. The answer is not whole when broken is true.
func listen(ctx context.Context, env things.Env) func(*gaps) (list []*port, broken bool) {
	lsof := start(ctx, 5*time.Second, func(c context.Context) probe.CmdResult {
		return env.Run(c, "/usr/sbin/lsof", "-nP", "-iTCP", "-sTCP:LISTEN", "-FpcLnT")
	})
	return func(g *gaps) ([]*port, bool) {
		g.add("ports of other users and of macOS", "", "macOS shows them only to an administrator, so they have no name here.", admin)
		l := lsof()
		list, broken := parseLsof(l.Stdout[:min(len(l.Stdout), maxText)])
		if broken = broken || len(l.Stdout) > maxText || l.Err != nil || l.ExitCode != 0 && l != (probe.CmdResult{ExitCode: 1}); broken { // 1 with no text: nothing listens
			g.fail("some ports of this user", l.Err)
		}
		return list, broken
	}
}

// settings reads the sites of the web server and of the tunnel.
func (r Reader) settings(ctx context.Context, env things.Env, list []*port, labels map[string]string, s sites, g *gaps) {
	for i, path := range []string{r.Caddyfile, r.Cloudflared} {
		if path == "" || path == Unset {
			what := []string{"sites of a web server", "names of a tunnel"}[i]
			file, key := []string{"Caddyfile", "file of cloudflared"}[i], []string{"caddyfile", "cloudflared"}[i]
			why := "No " + file + " is named in the settings."
			if at := slices.IndexFunc(list, func(p *port) bool { return p.n == 443 }); i == 0 && at >= 0 {
				why = "A program holds port 443 (" + list[at].name + "), and no Caddyfile is named in the settings." // so there can be sites
			}
			why += " Add " + key + " under [things] in minihost.toml."
			if path == Unset {
				if why = seen(i, list, labels); why == "" {
					continue
				}
			}
			g.add(what, "", why, "")
			continue
		}
		f := start(ctx, smallMax, func(context.Context) probe.CmdResult {
			b, err := env.File(path)
			return probe.CmdResult{Stdout: string(b), Err: err}
		})()
		what := []string{"the Caddyfile", "the settings of the tunnel"}[i]
		if f.Err != nil {
			g.fail(what, f.Err)
		} else if len(f.Stdout) > maxText {
			g.add(what, "", "It is too large, so it is not read.", "")
		} else {
			w := &work{ctx: ctx}
			[]func(string, *gaps, *work){s.caddy, s.tunnel}[i](f.Stdout, g, w)
			w.tell(what, g)
		}
	}
}

// seen says which web server (0) or tunnel (1) runs on a Mac without settings, empty for none.
func seen(i int, list []*port, labels map[string]string) string {
	name := ""
	look := func(one string) {
		for _, known := range []string{"cloudflared", "caddy", "nginx", "httpd", "apache", "traefik", "lighttpd"}[1-i : 7-6*i] {
			if strings.Contains(strings.ToLower(one), known) && (name == "" || one < name) {
				name = one
			}
		}
	}
	for _, p := range list {
		look(p.name)
	}
	for _, label := range labels {
		look(label)
	}
	for _, p := range list {
		if i == 0 && p.n == 443 {
			name = p.name
		}
	}
	if name == "" {
		return ""
	}
	return []string{"A web server", "A tunnel"}[i] + " runs on this Mac (" + name + "), and its " + []string{"sites", "names"}[i] + " are not read."
}

// start runs work with its own time limit, also when work does not listen to its context.
func start(ctx context.Context, limit time.Duration, work func(context.Context) probe.CmdResult) func() probe.CmdResult {
	c, cancel := context.WithTimeout(ctx, limit)
	done := make(chan probe.CmdResult, 1)
	go func() { done <- work(c); cancel() }()
	return func() probe.CmdResult {
		<-c.Done()
		select { // a stopped command still gives back what it had printed
		case out := <-done:
			return out
		case <-time.After(200 * time.Millisecond):
			return probe.CmdResult{Err: context.DeadlineExceeded}
		}
	}
}

// fail never repeats the text of an error: it can hold a path or a command line.
func (g *gaps) fail(what string, err error) {
	why, right := "The answer is not understood.", ""
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		why = late
	case errors.Is(err, fs.ErrNotExist):
		why = "It is not there."
	case errors.Is(err, fs.ErrPermission):
		why, right = "This user may not read it.", "read that file"
	case err != nil:
		why = "It could not be read."
	}
	g.add(what, "", why, right)
}

func fact(name string, v any, sure things.Sure, source string, at time.Time) things.Fact {
	return things.Fact{Name: name, Value: things.Val(v), Sure: sure, Source: source, At: at, MaxAge: time.Hour}
}

// parseJobs gives the label of launchd for each running program. Nothing after a failure: then nobody knows who starts a program.
func parseJobs(out probe.CmdResult) map[string]string {
	labels := map[string]string{}
	if out.Err != nil || out.ExitCode != 0 {
		return labels
	}
	text := out.Stdout[:min(len(out.Stdout), maxText)]
	for _, line := range strings.Split(text[:strings.LastIndexByte(text, '\n')+1], "\n") { // half a line can hold half a label
		if f := strings.Split(line, "\t"); len(f) == 3 && f[0] != "-" {
			labels[f[0]] = clean(f[2])
		}
	}
	return labels
}

// placesOf tells for each program that says it belongs to macOS or Docker if its file lies there. The path itself is not told.
func placesOf(ctx context.Context, env things.Env, list []*port, labels map[string]string) map[string]string {
	var pids []string
	for _, p := range list {
		for _, pid := range p.pids {
			if !slices.Contains(pids, pid) && (strings.HasPrefix(labels[pid], "com.apple.") || isBox.MatchString(p.name)) {
				pids = append(pids, pid)
			}
		}
	}
	if len(pids) == 0 {
		return nil
	}
	// ps would give the name that a program chose for itself. The first file here is the one that macOS runs.
	args := []string{"-nP", "-a", "-d", "txt", "-p", strings.Join(pids, ","), "-Fpn"}
	out := start(ctx, smallMax, func(c context.Context) probe.CmdResult { return env.Run(c, "/usr/sbin/lsof", args...) })().Stdout
	places, pid := map[string]string{}, ""
	for _, line := range strings.Split(out[:strings.LastIndexByte(out, '\n')+1], "\n") {
		if strings.HasPrefix(line, "p") {
			pid = line[1:]
		} else if strings.HasPrefix(line, "n") && pid != "" {
			places[pid], pid = placeOf(line[1:]), ""
		}
	}
	return places
}

// placeOf knows only programs of macOS that listen themselves. A folder proves nothing: /System also holds Ruby and Tcl, and
// /usr/sbin holds httpd, and those run what somebody else wrote.
func placeOf(path string) string {
	for _, at := range [][2]string{{"/usr/libexec/rapportd", "macos"}, {"/usr/libexec/sharingd", "macos"}, {"/usr/libexec/AirPlayXPCHelper", "macos"},
		{"/System/Library/CoreServices/ControlCenter.app/", "macos"}, {"/System/Library/CoreServices/RemoteManagement/", "macos"},
		{"/Applications/Docker.app/", "docker"}, {"/Applications/OrbStack.app/", "orbstack"}} {
		if path == at[0] || strings.HasSuffix(at[0], "/") && strings.HasPrefix(path, at[0]) {
			return at[1]
		}
	}
	return ""
}

// starter is the one job that started all programs of a port. A child of a job has no label of its own, and a guess is worse than nothing.
func starter(pids []string, labels map[string]string) string {
	for _, pid := range pids {
		if labels[pid] != labels[pids[0]] {
			return ""
		}
	}
	return labels[pids[0]]
}

func parseLsof(out string) (list []*port, broken bool) {
	if end := strings.LastIndexByte(out, '\n') + 1; end != len(out) {
		out, broken = out[:end], true // half a line can hold half a port number
	}
	name, pid := "", ""
	for _, line := range strings.Split(out, "\n") {
		switch {
		case line == "" || strings.ContainsRune("LfT", rune(line[0])): // the user, the file number, the state
		case line[0] == 'p' || line[0] == 'c': // the number of the program, then its name
			if name = map[byte]string{'c': clean(line[1:])}[line[0]]; line[0] == 'p' {
				pid = line[1:]
			} else if name == "" {
				name = noName // its port is told all the same
			}
		case line[0] == 'n':
			ip, n, ok := address(line[1:])
			if broken = broken || !ok || name == ""; !ok || name == "" {
				continue
			}
			id := "port:" + strconv.Itoa(n) + ":" + name
			i := slices.IndexFunc(list, func(p *port) bool { return p.id == id })
			if i < 0 {
				i, list = len(list), append(list, &port{id: id, name: name, n: n})
			}
			list[i].pids = append(list[i].pids, pid)
			list[i].ips, list[i].addrs = append(list[i].ips, ip), append(list[i].addrs, line[1:strings.LastIndexByte(line, ':')])
		default:
			broken = true
		}
	}
	return list, broken
}

func address(s string) (netip.Addr, int, bool) {
	i := max(strings.LastIndexByte(s, ':'), 0)
	n, err := strconv.ParseUint(strings.TrimPrefix(s[i:], ":"), 10, 16)
	ip, bad := netip.ParseAddr(strings.Trim(s[:i], "[]"))
	if s[:i] == "*" {
		ip, bad = netip.IPv6Unspecified(), nil
	}
	return ip.Unmap(), int(n), err == nil && bad == nil && n > 0 && len(ip.Zone()) < 16 && hostName.MatchString(ip.Zone())
}

func reachOf(ip netip.Addr) int {
	if ip.IsLoopback() || ip.Zone() == "lo0" {
		return thisMac
	} else if tailnet4.Contains(ip) || tailnet6.Contains(ip) {
		return tailnet
	}
	return home
}

// clean makes a name from what lsof or a certificate gives: \x20 is a space.
func clean(s string) string {
	if u, err := strconv.Unquote(`"` + strings.ReplaceAll(s, `"`, `\"`) + `"`); err == nil {
		s = u
	}
	r := slices.DeleteFunc([]rune(strings.ToValidUTF8(s, "?")), func(c rune) bool { // Cf turns the direction of a text around
		return unicode.In(c, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp)
	})
	if len(r) > 80 {
		r = append(r[:80:80], []rune("...")...)
	}
	return strings.TrimSpace(string(r))
}

// gaps puts names with the same reason into one gap.
type gaps []things.Gap

func (g *gaps) add(what, name, why, right string) {
	for i, old := range *g {
		if old.Why == why && strings.HasPrefix(old.What, what) {
			if len(old.What) > 1000 {
				(*g)[i].What = strings.TrimSuffix(old.What, ", and more") + ", and more"
			} else if name != "" && !strings.HasSuffix(old.What, " "+name) {
				(*g)[i].What += ", " + name
			}
			return
		}
	}
	*g = append(*g, things.Gap{What: strings.TrimSpace(what + " " + name), Why: why, Right: right})
}
