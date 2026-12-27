// Package links reads the job of a port, and which program talks to which now. It only looks. A connection
// is no proof of a need: what it works out from the last reads is a guess and says how often it was seen.
package links

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/consolelabs/minihost/internal/things"
)

const (
	whole     = 35 * time.Second // the 8 commands in a row fit in
	cmdLimit  = 4 * time.Second
	maxAnswer = 4 << 20         // bytes of one command
	ageTalk   = 5 * time.Minute // our choice, KINDS.md has no row for a connection
	ageLink   = time.Hour       // as for a port
	keep      = 10              // reads in the history
	maxUses   = 2000            // of one read. This is far more than a Mac has, and all ten stay under 2 MB
	often     = 3               // of them make a guess: our choice, not measured
	fileName  = "links.json"
	again     = "which program uses which port again and again"
	silent    = "it ended with an error and said nothing"
	last10    = "the last 10 reads of lsof"
)

// Reader fulfils things.Reader. Dir is the state folder: the history is written there, and the list of `found` is read there.
type Reader struct{ Dir string }

type source struct {
	ctx context.Context
	env things.Env
	res things.Result
	all map[string][]things.Fact // by the ID of the thing
}

// row is one open port, or one end of a connection. The name is empty when the program gave none.
type row struct {
	pid         int
	name        string
	here, there netip.AddrPort
	serves      bool // the other end opened the connection
}

// use is who used which port: "program:..." and "port:...". Only this goes to the history.
type use = [2]string

func (Reader) Name() string { return "links" }

// Read runs one command after the other: the jobs are asked before and after the ports.
func (r Reader) Read(ctx context.Context, env things.Env) (things.Result, error) {
	ctx, cancel := context.WithTimeout(ctx, whole)
	defer cancel()
	s := &source{ctx, env, things.Result{Reader: r.Name(), At: env.Now()}, map[string][]things.Fact{}}
	before, why := s.jobs()
	listen, all := s.lsof("LISTEN", "which ports are open")
	open, too := s.lsof("ESTABLISHED", "which programs talk to each other")
	after, late := s.jobs()
	if why = cmp.Or(why, late); why != "" {
		s.gap("the job of each port", why, "")
	} else {
		s.jobOfPorts(listen, before, after)
	}
	uses, away := s.talks(listen, open)
	s.machines(away, filepath.Join(r.Dir, "found.json"), func(pid int) (string, bool) {
		a, was := before[pid]
		b, is := after[pid]
		if strings.HasPrefix(a, "application.") && a == b {
			a = ""
		} else if why != "" || !was || !is || a != b {
			return "", false
		}
		return a, true
	})
	s.disks()
	if all && too { // a half read would look like links that are gone
		s.guess(r.Dir, uses)
	} else {
		s.gap(again, "this read is not whole, so it does not count", "")
	}
	s.gap("links that leave no open connection of this user", "only TCP connections that are open at the moment of a read are seen, not short ones, UDP, socket files, or what programs of other users do", "")
	for id, facts := range s.all {
		kind, _, _ := strings.Cut(id, ":")
		s.res.Things = append(s.res.Things, things.Thing{ID: id, Kind: kind, Name: nameIn(id), Facts: facts})
	}
	s.res.Sort()
	return s.res, nil
}

func (s *source) gap(what, why, right string) {
	s.res.Gaps = append(s.res.Gaps, things.Gap{What: what, Why: why, Right: right})
}

// put keeps the first fact of a name. A fact that is there twice, or a thing without a name, would throw the whole answer away (Result.Check).
func (s *source) put(id, name string, v any, sure things.Sure, from string, age time.Duration) {
	if nameIn(id) == "" || slices.ContainsFunc(s.all[id], func(f things.Fact) bool { return f.Name == name }) {
		return
	}
	s.all[id] = append(s.all[id], things.Fact{Name: name, Value: things.Val(v), Sure: sure, Source: from, At: s.res.At, MaxAge: age})
}

// puts gives each thing its list, each value once and in order.
func (s *source) puts(lists map[string][]string, name string, sure things.Sure, from string, age time.Duration) {
	for id, list := range lists {
		slices.Sort(list)
		s.put(id, name, slices.Compact(list), sure, from, age)
	}
}

// nameIn gives "app" for "port:8080:app" and "program:app".
func nameIn(id string) string {
	_, name, _ := strings.Cut(strings.TrimLeft(strings.TrimPrefix(id, "port:"), "0123456789"), ":")
	return name
}

// run gives whole lines only, and why the answer is not all. No text of an error comes out.
func (s *source) run(name string, args ...string) (out, why string) {
	ctx, cancel := context.WithTimeout(s.ctx, cmdLimit)
	defer cancel()
	res := s.env.Run(ctx, name, args...)
	out = res.Stdout[:min(len(res.Stdout), maxAnswer)]
	out = out[:strings.LastIndexByte(out, '\n')+1] // half a line can hold half a number
	switch {
	case errors.Is(res.Err, context.DeadlineExceeded), errors.Is(res.Err, context.Canceled):
		why = "it did not answer in time"
	case res.Err != nil:
		why = "it could not be started"
	case res.ExitCode == 1 && res.Stdout+res.Stderr == "":
		why = silent
	case res.ExitCode != 0:
		why = "it ended with an error"
	case len(out) != len(res.Stdout):
		why = "only a part of the answer came"
	}
	return out, why
}

// lsof gives what it could read, and says if that is all.
func (s *source) lsof(state, what string) (rows []row, all bool) {
	out, why := s.run("/usr/sbin/lsof", "-nP", "-iTCP", "-sTCP:"+state, "-FpcLnT")
	if why == silent { // so lsof says that there is nothing
		return nil, true
	}
	var r row
	for line := range strings.Lines(out) {
		rest, ok := strings.TrimSuffix(line[1:], "\n"), strings.ContainsRune("LfT", rune(line[0])) // the user, the file number, the state
		switch line[0] {
		case 'p':
			pid, err := strconv.Atoi(rest)
			r, ok = row{pid: pid}, err == nil
		case 'c':
			r.name, ok = clean(rest), true
		case 'n':
			here, there, two := strings.Cut(rest, "->")
			r.here, ok = address(here)
			r.there, _ = address(there)
			if ok = ok && two == r.there.IsValid() && two == (state == "ESTABLISHED"); ok {
				rows = append(rows, r)
			}
		}
		if !ok {
			why = cmp.Or(why, unclear)
		}
	}
	if why != "" {
		s.gap(what, why, "")
	}
	return rows, why == ""
}

func address(s string) (netip.AddrPort, bool) {
	a, err := netip.ParseAddrPort(strings.Replace(s, "*:", "[::]:", 1))
	return netip.AddrPortFrom(a.Addr().Unmap(), a.Port()), err == nil && a.Port() > 0
}

// clean is the one of the reader `ports`, so that both give a port the same ID. A test compares them.
func clean(s string) string {
	if u, err := strconv.Unquote(`"` + strings.ReplaceAll(s, `"`, `\"`) + `"`); err == nil {
		s = u
	}
	r := slices.DeleteFunc([]rune(strings.ToValidUTF8(s, "?")), func(c rune) bool {
		return unicode.In(c, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp)
	})
	if len(r) > 80 {
		r = append(r[:80:80], []rune("...")...)
	}
	return strings.TrimSpace(string(r))
}

func portID(r row) string { return "port:" + strconv.Itoa(int(r.here.Port())) + ":" + r.name }

// jobs gives the job of every process at one moment: its own, or that of the nearest process above it. "" is none.
func (s *source) jobs() (of map[int]string, why string) {
	list, why := s.run("/bin/launchctl", "list")
	tree, late := s.run("/bin/ps", "-axo", "pid=,ppid=")
	label, parent, of := map[int]string{}, map[int]int{}, map[int]string{}
	for line := range strings.Lines(list) {
		f := strings.SplitN(line, "\t", 3)
		if pid, err := strconv.Atoi(f[0]); err == nil && len(f) == 3 { // "-" is a job that does not run
			label[pid] = clean(f[2])
		}
	}
	for line := range strings.Lines(tree) {
		var pid, up int
		if n, _ := fmt.Sscan(line, &pid, &up); n == 2 {
			parent[pid] = up
		}
	}
	for pid := range parent {
		up := pid
		for i := 0; i < 64 && up > 1 && label[up] == ""; i++ { // a number that is used again can make a ring
			up = parent[up]
		}
		of[pid] = label[up]
	}
	return of, cmp.Or(why, late)
}

// jobOfPorts believes only what was the same before and after lsof: else the number can be of another process.
func (s *source) jobOfPorts(listen []row, before, after map[int]string) {
	labels := map[string]string{}
	for _, r := range listen {
		id := portID(r)
		a, was := before[r.pid]
		b, is := after[r.pid]
		if old, twice := labels[id]; !was || !is || a != b || twice && old != a {
			a = "?"
		}
		labels[id] = a
	}
	for id, label := range labels { // an app that somebody opened is no job, its label "application..." is new each time
		if label == "?" && nameIn(id) != "" {
			s.gap("the job of "+id, "its process changed during the read, or two jobs have this port", "")
		} else if label != "" && nameIn(id) != "" && !strings.HasPrefix(label, "application.") { // the reader `ports` tells of a port without a name
			s.put(id, "job", label, things.Read, "launchctl list, ps, lsof", ageLink)
		}
	}
}

// talks gives who uses which port now, and the connections that leave this Mac.
func (s *source) talks(listen, open []row) (uses []use, away []row) {
	listens, own, ends := map[string]bool{}, map[netip.Addr]bool{}, map[[2]netip.AddrPort]row{}
	for _, r := range listen {
		listens[portID(r)] = true
	}
	for _, r := range open {
		own[r.here.Addr()] = true
		if e := [2]netip.AddrPort{r.here, r.there}; !listens[portID(ends[e])] { // a helper can hold the same connection
			ends[e] = r
		}
	}
	talks, unnamed := map[string][]string{}, map[uint16]bool{}
	for _, r := range open {
		o := ends[[2]netip.AddrPort{r.there, r.here}]
		// A listener with this port but another name is a new owner of it, so the name must fit too.
		me, serves, served := "program:"+r.name, listens[portID(r)], listens[portID(o)]
		switch {
		case !own[r.there.Addr()] && !r.there.Addr().IsLoopback():
			r.serves = serves
			away = append(away, r)
		case r.name == "" && o.name != "", o.name != "" && o.pid == r.pid: // the other end tells it, or it talks to itself
		case o.name == "":
			unnamed[map[bool]netip.AddrPort{true: r.here, false: r.there}[serves].Port()] = true
			if !serves {
				s.unread(me)
			}
		case served && !serves:
			talks[me] = append(talks[me], portID(o))
			s.all[portID(o)] = s.all[portID(o)] // a link leads to a thing that is there
			uses = append(uses, use{me, portID(o)})
		case served == serves: // nobody knows who needs whom
			talks[me] = append(talks[me], "program:"+o.name)
		}
	}
	s.puts(talks, "talks_to", things.Read, "lsof -iTCP -sTCP:ESTABLISHED", ageTalk)
	if ports := slices.Sorted(maps.Keys(unnamed)); len(ports) > 0 {
		s.gap(fmt.Sprintf("who is at the other end of connections of %d ports, such as %d", len(ports), ports[:min(len(ports), 20)]), "it is a program of another user or of macOS, or it gave no name", "administrator")
	}
	return uses, away
}

// unread says that a program or a job uses something and this reader does not know what. Without it a view could say that it needs nothing.
func (s *source) unread(id string) {
	s.put(id, "uses_unread", true, things.Read, "lsof -iTCP -sTCP:ESTABLISHED", ageTalk)
}

// A disk of another machine, as mount prints it: "//noa@garage-box.local/photos on /Volumes/photos (smbfs, nodev)" and "192.0.2.12:/photos on ... (nfs)".
// The parts: the user, the host and the rest of smbfs, the host and the rest of nfs, the folder, the kind.
var diskLine = regexp.MustCompile(`^(?://(?:([^/]*)@)?([^/@]+)/(.*)|(\S+):/(.*)) on (/.*) \((smbfs|nfs)[,)]`)
var otherDisk = regexp.MustCompile(` \((smbfs|nfs|afpfs|webdav|cifs|ftp)[,)]`)

// macFUSE holds disks over SSH and disks of this Mac, and its line does not say which.
var fuseDisk = regexp.MustCompile(` \((macfuse|osxfuse|fuse[\w.-]*)[,)]`)
var mountedBy, sameFolder = regexp.MustCompile(`, mounted by ([^,]+?)(?:,[^()]*)?\)\s*$`), regexp.MustCompile(`-\d+$`)
var lastNumber = regexp.MustCompile(`(^|\.)\d+$`) // "12" is no name: some programs read it as an address
var plainHost = regexp.MustCompile(`^[a-z0-9_]([a-z0-9_-]*[a-z0-9_])?(\.[a-z0-9_]([a-z0-9_-]*[a-z0-9_])?)*$`)

const unclear = "a part of the answer could not be understood"

// disks reads which disks of other machines are open here. mount asks only this Mac, and no name of a user comes out.
func (s *source) disks() {
	out, why := s.run("/sbin/mount")
	for line := range strings.Lines(out) {
		m := diskLine.FindStringSubmatch(line)
		if m == nil {
			if fuseDisk.MatchString(line) {
				why = cmp.Or(why, "a disk of macFUSE does not say which machine it is on")
			} else if otherDisk.MatchString(line) {
				why = cmp.Or(why, unclear)
			}
			continue
		}
		to, ok := diskHost(cmp.Or(m[2], m[4]), map[string]string{"smbfs": "445", "nfs": "2049"}[m[7]])
		if !ok || strings.Contains(m[3]+m[5], "@") { // a password with "/" in it looks like a host and a folder
			why = cmp.Or(why, unclear)
			continue
		}
		// The folder of a person, and what is in it, is private. So is a disk with the name of its user.
		folder, share := strings.ToLower(m[6])+"/", clean(filepath.Base(m[6]))
		user, _, _ := strings.Cut(m[1][strings.LastIndexByte(m[1], ';')+1:], ":")
		user, err := url.PathUnescape(user)
		user, _, _ = strings.Cut(user, "@")
		isUser := func(name string) bool { // macOS adds a number when the folder is taken
			return strings.EqualFold(share, name) || strings.EqualFold(sameFolder.ReplaceAllString(share, ""), name)
		}
		by := mountedBy.FindStringSubmatch(line)
		if err != nil || share == "" || share == "/" || strings.Contains(folder, "/users/") || isUser(user) || by != nil && isUser(clean(by[1])) {
			share = "on " + to
		}
		s.res.Things = append(s.res.Things, things.Thing{ID: "mount:" + to + "/" + share, Kind: "mount", Name: share, Needs: []string{"port:" + to},
			Facts: []things.Fact{{Name: "leads_to", Value: things.Val([]string{to}), Sure: things.Read, Source: "mount", At: s.res.At, MaxAge: ageLink}}})
	}
	// Two folders can show the same disk.
	s.res.Sort()
	s.res.Things = slices.CompactFunc(s.res.Things, func(a, b things.Thing) bool { return a.ID == b.ID })
	if why != "" {
		s.gap("which disks of other machines are open here", why, "")
	}
}

// diskHost gives "host:port", and only for a plain name or address: all else can hold a user name or a password.
func diskHost(text, port string) (string, bool) {
	host, err := url.PathUnescape(text)
	name, isService := strings.CutSuffix(strings.TrimSuffix(host, "."), "._smb._tcp.local")
	if isService { // the name that the machine shows. Its host name has no spaces
		host = strings.ReplaceAll(name, " ", "-") + ".local"
	}
	if h, p, bad := net.SplitHostPort(host); bad == nil {
		n, bad := strconv.ParseUint(p, 10, 16)
		if host, port = h, p; bad != nil || n == 0 {
			return "", false
		}
	}
	host = strings.ToLower(strings.TrimSuffix(strings.Trim(host, "[]"), "."))
	ip, bad := netip.ParseAddr(host)
	isAddress := bad == nil && (ip.Zone() == "" || plainHost.MatchString(ip.Zone()))
	return net.JoinHostPort(host, port), err == nil && len(host) < 254 && (isAddress || plainHost.MatchString(host) && !lastNumber.MatchString(host))
}

// tailnet4 are the addresses of the VPN, as in the reader `ports`. Those of IPv6 are private ones.
var tailnet4 = netip.MustParsePrefix("100.64.0.0/10")

// atHome says that an address is not of the internet: it is of a home network, of the VPN, or of this cable.
func atHome(ip netip.Addr) bool {
	return ip.IsPrivate() || ip.IsLinkLocalUnicast() || tailnet4.Contains(ip)
}

var arpLine = regexp.MustCompile(`(?m)\(([\d.]+)\) at ([0-9a-f:]+) on `)

// machines keeps only the ends that `found` knows as things at home. All other addresses are dropped here.
// job gives the job of a process, empty when it has none. It is false when nobody could read it, or when it changed during the read.
func (s *source) machines(away []row, list string, job func(pid int) (string, bool)) {
	known := map[string]struct{ ID string }{}
	if len(away) == 0 {
		return
	} else if b, err := s.env.File(list); err != nil || json.Unmarshal(b, &known) != nil {
		s.gap("which programs talk to other machines at home", "no earlier run left a list of the things at home that can be read", "Run `minihost things` again")
		return
	}
	out, why := s.run("/usr/sbin/arp", "-an")
	near := map[string]string{} // address to ID, empty for a neighbour that `found` does not know
	for _, m := range arpLine.FindAllStringSubmatch(out, -1) {
		var hw [6]byte
		if n, _ := fmt.Sscanf(m[2]+" ", "%x:%x:%x:%x:%x:%x ", &hw[0], &hw[1], &hw[2], &hw[3], &hw[4], &hw[5]); n == 6 {
			near[m[1]] = known[net.HardwareAddr(hw[:]).String()].ID
		}
	}
	talks, opened, ssh, unknown := map[string][]string{}, map[string][]string{}, map[string][]string{}, why != ""
	lost := false
	for _, r := range away {
		id, neighbour := near[r.there.Addr().String()]
		label := ""
		if !r.serves && r.there.Port() == 22 {
			name, ok := job(r.pid)
			label, lost = name, lost || !ok
		}
		if nameIn(id) != "" && r.name != "" {
			talks[id] = append(talks[id], "program:"+r.name)
			if !r.serves {
				opened[id] = append(opened[id], "program:"+r.name)
			}
			if label != "" {
				ssh[id] = append(ssh[id], label)
			}
		} else if neighbour || r.there.Addr().Is6() || atHome(r.there.Addr()) || why != "" {
			unknown = true
			if !r.serves && r.name != "" {
				s.unread("program:" + r.name)
			}
			if label != "" { // the service that runs it needs that end too
				s.unread("job:" + label)
			}
		}
	}
	const from = "lsof, arp -an, earlier runs of Mini Host"
	s.puts(talks, "talks_to", things.Guess, from, ageTalk)
	s.puts(opened, "opened_by", things.Guess, from, ageTalk) // the programs of this Mac that asked for the connection
	s.puts(ssh, "ssh_jobs", things.Guess, from+", launchctl list, ps", ageTalk)
	if lost {
		s.gap("the job of a connection over SSH", "launchctl or ps did not tell it, or it changed during the read", "")
	}
	if unknown {
		s.gap("one or both ends of some connections to other machines", cmp.Or(why, "they use IPv6, the VPN or another network, or give no name, so nobody can say which thing at home it is"), "")
	}
}

// guess adds this read to the history, and tells what was seen often.
func (s *source) guess(dir string, now []use) {
	reads, err := remember(s.ctx, dir, now)
	if err != nil {
		s.gap(again, "the history of the last reads could not be read or written", "Let Mini Host use its own folder")
		reads = nil // this read is not in the file
	} else if len(reads) < keep {
		s.gap(again, fmt.Sprintf("it takes %d whole reads to say it, and there are %d", keep, len(reads)), "")
		reads = nil
	}
	count, needs, usedBy := map[use]int{}, map[string]map[string]string{}, map[string][]string{}
	for _, u := range slices.Concat(reads...) {
		count[u]++
	}
	for u, n := range count {
		if seen := fmt.Sprintf("seen %d of %d times", min(n, keep), keep); n >= often {
			if needs[u[0]] == nil {
				needs[u[0]] = map[string]string{}
			}
			needs[u[0]][u[1]] = seen
			usedBy[u[1]] = append(usedBy[u[1]], nameIn(u[0])+" "+seen)
		}
	}
	for id, v := range needs { // an object, so the text in Terminal leaves it out and never says "needs"
		s.put(id, "needs_guess", v, things.Guess, last10, ageLink)
	}
	s.puts(usedBy, "used_by", things.Guess, last10, ageLink)
}

// remember adds one read and gives the last ones. The lock is on the folder, so there is only one file.
func remember(ctx context.Context, dir string, now []use) (reads [][]use, err error) {
	_ = os.MkdirAll(dir, 0o700) // when it fails, the next line says so
	lock, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	defer lock.Close()
	for syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		if time.Sleep(20 * time.Millisecond); ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	b, _ := os.ReadFile(filepath.Join(dir, fileName))
	broken := json.Unmarshal(b, &reads) != nil
	for _, u := range slices.Concat(reads...) {
		broken = broken || !strings.HasPrefix(u[0], "program:") || !strings.HasPrefix(u[1], "port:") || nameIn(u[0]) == "" || nameIn(u[1]) == ""
	}
	if broken { // or not there, or not to be read: ten reads are soon there again
		reads = nil
	}
	now = append([]use{}, now...) // [] and not null for a read with no link
	slices.SortFunc(now, func(a, b use) int { return slices.Compare(a[:], b[:]) })
	now = slices.Compact(now)
	reads = append(reads, now[:min(maxUses, len(now))])[max(0, len(reads)+1-keep):]
	f, err := os.CreateTemp(dir, "links-*.new") // mode 0600
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name()) // gone already when all went well
	if err = json.NewEncoder(f).Encode(reads); err == nil {
		err = os.Rename(f.Name(), filepath.Join(dir, fileName))
	}
	return reads, errors.Join(err, f.Close())
}
