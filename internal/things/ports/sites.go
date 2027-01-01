package ports

import (
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/gate"
	"github.com/consolelabs/minihost/internal/things"
)

const (
	day        = 24 * time.Hour
	lookDays   = 14
	maxSites   = 500
	maxLeads   = 100    // of one site
	maxWork    = 500000 // steps for one file: its words, what snippets and routes add, and each site with each place it leads to
	notName    = "A name or an address there is a variable or is not understood."
	noHost     = "It gives only a port or an address, so there is no host name to show."
	mayMake    = "Caddy makes it when somebody asks, or a part of the settings is not read. Asking could change something."
	tooMany    = "There are more than this reader shows."
	tooMuch    = "It asks for more work than this reader does. Some sites, or where they lead, can be missing."
	nobody     = "No program of this user listens on that port. It is off, or it belongs to another user."
	brokenFile = "It is cut, not understood, or in another file. Some sites can be missing."
)

var (
	hostName = regexp.MustCompile(`^[\p{L}\p{M}\p{N}*_.:-]{0,253}$`)
	notPut   = regexp.MustCompile(`^(import|invoke) `)
	mayAsk   = regexp.MustCompile(`^(on_demand|import|\{)`) // a variable can hold any setting
	anyValue = regexp.MustCompile(`\{\$`)
	network  = regexp.MustCompile(`^tcp[46]?/`)
	usual    = map[string]int{"http": 80, "h2c": 80, "https": 443, "ssh": 22, "rdp": 3389, "smb": 445}
)

type site struct {
	from   []string // the files that name it
	reach  int
	leads  []string // host and port
	tls    int      // port on 127.0.0.1 for the certificate, 0 for none
	noCert string   // why there is no certificate
	cert   []things.Fact
}

type sites map[string]*site

// work counts the steps for one file.
type work struct {
	ctx   context.Context
	steps int
}

// more is false when the reader has to stop.
func (w *work) more() bool {
	w.steps++
	return w.steps <= maxWork && w.ctx.Err() == nil
}

func (w *work) tell(what string, g *gaps) {
	if w.ctx.Err() != nil {
		g.add(what, "", late, "")
	} else if w.steps > maxWork {
		g.add(what, "", tooMuch, "")
	}
}

// split keeps the kind, host and port of an address, never a login or a path.
func split(a, scheme string) (string, int, bool) {
	if before, after, ok := strings.Cut(a, "://"); ok {
		scheme, a = before, after
	}
	u, err := url.Parse("x://" + a)
	if err != nil || u.User == nil && strings.Contains(a, "@") { // a password with a slash looks like a port
		return "", 0, false
	}
	n := usual[scheme]
	if u.Port() != "" {
		_, n, _ = address("*:" + u.Port())
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	return host, n, n > 0 && hostName.MatchString(host)
}

func (s sites) get(host, from string, reach int, g *gaps) *site {
	name, _, ok := split(host, "https")
	if _, err := netip.ParseAddr(name); err == nil || ok && name == "" {
		return nil // an address is no host name
	}
	if !ok {
		g.add("a part of the "+from, "", notName, "")
		return nil
	}
	if s[name] == nil && len(s) >= maxSites {
		g.add("some sites", "", tooMany, "")
		return nil
	} else if s[name] == nil {
		s[name] = &site{}
	}
	x := s[name]
	if x.reach = max(x.reach, reach); !slices.Contains(x.from, from) {
		x.from = append(x.from, from)
	}
	return x
}

// lead notes where a site goes.
func (s sites) lead(host, to string, g *gaps) {
	x := s[strings.ToLower(host)]
	if x == nil || to == "" {
		return
	} else if len(x.leads) >= maxLeads {
		g.add("where a site leads:", host, tooMany, "")
		return
	}
	h, n, ok := split(to, "http")
	lead := net.JoinHostPort(cmp.Or(h, "localhost"), strconv.Itoa(n))
	if strings.HasPrefix(to, "unix") {
		lead = "a socket file"
	} else if !ok {
		g.add("where a site leads:", host, notName, "")
		return
	}
	if !slices.Contains(x.leads, lead) {
		x.leads = append(x.leads, lead)
	}
}

// A word of a Caddyfile: a quoted text, a note, the end of a line, or anything up to a space.
var caddyWord = regexp.MustCompile("\\\\\r?\n|\"(?:\\\\.|[^\"\\\\])*\"|`[^`]*`|#[^\n]*|\n|[^\\s]+")

// node is one line of a Caddyfile with the block that it opens.
type node struct {
	words []string // never empty, the settings for all sites have the word ""
	block bool
	kids  []*node
}

var longText = regexp.MustCompile(`^<<([\w-]+)$`) // it goes from <<END to the next END

// caddyTree puts the snippets in their place. It stops where the text is cut or broken, for what
// comes after that can look like a site and is none. An import that is not found stays in the tree.
// Only a closed snippet "(x)" or route "&(x)" is put in place, so none can hold itself. Parts gets all of them.
// A route may stand below its site: then it comes from the parts of an earlier call.
func caddyTree(text string, parts map[string]*node, todo *work) (root *node, broken bool) {
	root = &node{block: true}
	stack, line, ok := []*node{root}, &node{}, true
	for text += "\n"; ; {
		at := caddyWord.FindStringIndex(text)
		if at == nil {
			return root, len(stack) > 1
		}
		if !todo.more() {
			return root, true
		}
		w, rest := text[at[0]:at[1]], text[at[1]:]
		if m := longText.FindStringSubmatch(w); m != nil && strings.HasPrefix(strings.TrimPrefix(rest, "\r"), "\n") {
			if _, rest, ok = strings.Cut(rest, m[1]); !ok {
				return root, true
			}
		}
		text = rest
		if (w[0] == '"' || w[0] == '`') && (len(w) == 1 || w[len(w)-1] != w[0]) || w == "}" && len(stack) == 1 {
			return root, true
		}
		if w[0] == '#' || w[0] == '\\' && w[len(w)-1] == '\n' || w == "\n" && len(stack) == 1 && len(line.words) > 0 && strings.HasSuffix(line.words[len(line.words)-1], ",") {
			continue // the names of a site go on in the next line
		}
		if w != "\n" && w != "{" && w != "}" {
			line.words = append(line.words, strings.Trim(w, "\"`"))
			continue
		}
		top := stack[len(stack)-1]
		if line.block = w == "{"; line.block {
			line.words, stack = append(line.words, ""), append(stack, line)
		}
		ask := append(slices.Clone(line.words), "", "")
		part := parts[map[string]string{"import": "(", "invoke": "&("}[ask[0]]+ask[1]+")"]
		if part != nil {
			top.kids = append(top.kids, part.kids...)
			todo.steps += count(part.kids)
		}
		if len(line.words) > 0 && (part == nil || line.block) {
			top.kids = append(top.kids, line)
		}
		if len(stack) > 100 {
			return root, true
		}
		if w == "}" {
			if len(stack) == 2 {
				parts[top.words[0]] = top
			}
			stack = stack[:len(stack)-1]
		}
		line = &node{}
	}
}

// count gives the words and the lines.
func count(kids []*node) int {
	n := len(kids)
	for _, k := range kids {
		n += len(k.words) + count(k.kids)
	}
	return n
}

// find looks for a line at any depth.
func find(kids []*node, line *regexp.Regexp) bool {
	return slices.ContainsFunc(kids, func(k *node) bool { return line.MatchString(strings.Join(k.words, " ")) || find(k.kids, line) })
}

// caddy reads the sites of a Caddyfile. Values from the environment are not looked up.
func (s sites) caddy(text string, g *gaps, w *work) {
	text = strings.TrimPrefix(text, "\ufeff") // the byte order mark of some editors
	parts := map[string]*node{}
	_, broken := caddyTree(text, parts, w)
	if broken && !strings.HasSuffix(text, "\n") { // half a line can hold half an address
		text = text[:strings.LastIndexByte(text, '\n')+1]
	}
	maps.DeleteFunc(parts, func(name string, _ *node) bool { return strings.HasPrefix(name, "(") }) // Caddy wants them above
	root, more := caddyTree(text, parts, w)
	broken = broken || more
	if len(root.kids) > 0 && !root.kids[0].block && root.kids[0].words[0] != "import" { // a file with one site may leave out the braces
		root.kids = []*node{{root.kids[0].words, true, root.kids[1:]}}
	}
	if i := slices.IndexFunc(root.kids, func(k *node) bool { return !k.block && k.words[0] != "import" }); i >= 0 {
		root.kids, broken = root.kids[:i], true
	}
	if broken || find(root.kids, notPut) {
		g.add("a part of the Caddyfile", "", brokenFile, "")
	}
	all := map[string][]string{} // settings for all sites
	for _, k := range root.kids {
		if k.words[0] == "" {
			for _, o := range k.kids {
				all[o.words[0]] = o.words[1:]
			}
		} else if k.block && k.words[0][0] != '(' && !strings.HasPrefix(k.words[0], "&(") {
			s.block(strings.FieldsFunc(strings.Join(k.words, ","), func(c rune) bool { return c == ',' }), k.kids, all, broken, g, w)
		}
	}
}

// block reads one site block with all its names.
func (s sites) block(names []string, kids []*node, all map[string][]string, broken bool, g *gaps, w *work) {
	bind := all["default_bind"]
	for _, k := range kids {
		if k.words[0] == "bind" {
			bind = k.words[1:]
		}
	}
	here, known, noCert := len(bind) == 0, true, ""
	reach, away := map[bool]int{true: home}[here], "The site does not listen on 127.0.0.1, and only that address is asked."
	for _, b := range bind {
		b = strings.Replace(network.ReplaceAllString(b, ""), "localhost", "127.0.0.1", 1)
		ip, _, ok := address(b + ":1")
		if known = known && (ok || b == ""); ok {
			reach, here = max(reach, reachOf(ip)), here || ip.IsUnspecified() || ip.String() == "127.0.0.1"
		}
	}
	if !known {
		reach, away = 0, notName
	}
	if broken || find(kids, mayAsk) || slices.ContainsFunc(kids, func(k *node) bool { return k.words[0] == "tls" && find([]*node{k}, anyValue) }) {
		noCert = mayMake
	} else if !here {
		noCert = away
	}
	add := func(host string, tls int) {
		x := s.get(host, "Caddyfile", reach, g)
		if x != nil && !known {
			g.add("where a site listens:", host, notName, "")
		}
		if x != nil && tls > 0 && x.noCert != mayMake && (x.tls == 0 || x.noCert != "" || noCert == mayMake) {
			x.tls, x.noCert = tls, noCert
		}
	}
	number := func(word string, usual int) int {
		_, n, _ := address("*:" + strings.Join(all[word], ""))
		return cmp.Or(n, usual)
	}
	own, wide, matchers := []string{}, map[string]int{}, map[string][]string{} // names, patterns with their port for TLS
	for _, a := range names {
		if !w.more() {
			break
		}
		host, n, ok := split(a, "https")
		if _, bad := netip.ParseAddr(host); ok && (host == "" || bad == nil) {
			g.add("sites of the Caddyfile with no name, on port", strconv.Itoa(n), noHost, "")
		}
		if n == 80 || n == number("http_port", 80) || strings.HasPrefix(a, "http://") || host == "" && n != 443 {
			n = 0 // no TLS there
		} else if n == 443 && !strings.HasSuffix(a, ":443") {
			n = number("https_port", 443)
		}
		if !ok {
			g.add("a part of the Caddyfile", "", notName, "")
			continue
		} else if host == "" || strings.Contains(host, "*") {
			wide[host] = n
		}
		if add(host, n); s[host] != nil {
			own = append(own, host)
		}
	}
	var walk func([]*node, []string)
	walk = func(kids []*node, hosts []string) {
		for _, k := range kids { // a rule may stand above its matcher
			for _, m := range append(k.kids, &node{words: append(k.words[1:], "")}) {
				if k.words[0] == "" || k.words[0][0] != '@' || m.words[0] != "host" {
					continue
				}
				matchers[k.words[0]] = append(matchers[k.words[0]], m.words[1:]...)
				for _, h := range m.words[1:] {
					if !w.more() {
						return
					}
					_, rest, _ := strings.Cut(strings.ToLower(h), ".")
					for _, name := range []string{"", "*." + rest} { // "" holds every name
						if n, ok := wide[name]; ok && h != "" {
							add(h, n)
						}
					}
				}
			}
		}
		for _, k := range kids {
			at, args := hosts, k.words[1:]
			if len(args) > 0 && args[0] != "" && strings.ContainsRune("*/@", rune(args[0][0])) {
				if m := matchers[args[0]]; m != nil {
					at = m
				}
				args = args[1:]
			}
			if slices.Contains([]string{"reverse_proxy", "php_fastcgi", "forward_auth", "to"}, k.words[0]) {
				for _, h := range at {
					for _, to := range args {
						if !w.more() {
							return
						}
						s.lead(h, to, g)
					}
				}
			}
			if k.words[0] == "dynamic" { // Caddy asks for these targets while it runs
				for _, h := range at {
					s.lead(h, "{dynamic}", g)
				}
			}
			if !strings.HasPrefix(k.words[0], "@") {
				walk(k.kids, at)
			}
		}
	}
	walk(kids, own)
}

// tunnel reads the list "ingress" of a config.yml of cloudflared, in the usual block form.
func (s sites) tunnel(text string, g *gaps, w *work) {
	var rules [][2]string // host name and service
	in, has, broken, dash := false, false, false, -1
	for _, line := range strings.Split(text, "\n") {
		if !w.more() {
			break
		}
		body := strings.TrimLeft(line, " \t")
		at := len(line) - len(body)
		body, _, _ = strings.Cut(strings.TrimSpace(body), " #")
		if body == "" || body[0] == '#' {
			continue
		}
		if at == 0 && body[0] != '-' {
			key, val, _ := strings.Cut(body, ":")
			in = strings.Trim(key, `"'`) == "ingress"
			has, broken = has || in, broken || in && val != ""
			continue
		}
		if in && body[0] == '-' && (dash < 0 || dash == at) {
			rules, dash, body = append(rules, [2]string{}), at, strings.TrimSpace(body[1:])
			broken = broken || strings.HasPrefix(body, "{")
		}
		key, val, _ := strings.Cut(body, ":")
		if i := slices.Index([]string{"hostname", "service"}, strings.Trim(key, `"'`)); in && i >= 0 && len(rules) > 0 {
			val = strings.TrimSpace(val)
			broken = broken || val == "" || strings.ContainsRune(">|&*!", rune(val[0])) // the value is on another line
			rules[len(rules)-1][i] = strings.Trim(val, `"'`)
		}
	}
	if !has {
		g.add("the sites of the tunnel", "", "The settings on this Mac have no list of sites. Cloudflare can keep that list.", "a Cloudflare token that can only read")
	}
	for _, r := range rules {
		broken = broken || r[0] != "" && r[1] == "" // the name itself can be cut
		if r[0] == "" && strings.Contains(r[1], "://") {
			g.add("sites of the tunnel with no name", "", noHost, "")
		}
		if r[0] != "" && r[1] != "" && s.get(r[0], "settings of the tunnel", internet, g) != nil && regexp.MustCompile("://|^unix").MatchString(r[1]) {
			s.lead(r[0], r[1], g) // the others, like http_status:404, lead nowhere
		}
	}
	if broken {
		g.add("a part of the settings of the tunnel", "", brokenFile, "")
	}
}

func (s sites) things(ctx context.Context, now time.Time, list []*port, all bool, g *gaps) (out []things.Thing) {
	wg, slots := sync.WaitGroup{}, make(chan struct{}, 50) // a Mac gives a program few open connections
	for name, x := range s {
		slots <- struct{}{}
		wg.Go(func() { x.cert, x.noCert = certificate(ctx, name, x, now); <-slots })
	}
	wg.Wait()
	for _, name := range slices.Sorted(maps.Keys(s)) {
		x, t := s[name], things.Thing{ID: "site:" + name, Kind: "site", Name: name}
		from := strings.Join(x.from, " and ")
		if x.reach > 0 {
			t.Facts = append(t.Facts, fact("reach", reaches[x.reach], things.Guess, from+", nobody tried from outside", now))
		}
		if len(x.leads) > 0 {
			t.Facts = append(t.Facts, fact("leads_to", x.leads, things.Read, from, now))
		}
		for _, to := range x.leads {
			ids, seen := needs(to, list)
			t.Needs = append(t.Needs, ids...)
			if all && !seen {
				g.add("what answers behind", name, nobody, admin)
			}
		}
		slices.Sort(t.Needs)
		t.Needs = slices.Compact(t.Needs)
		if t.Facts = append(t.Facts, x.cert...); x.noCert != "" && !s.readsZone(name) {
			g.add("the certificate of", name, x.noCert, "")
		}
		out = append(out, t)
	}
	return out
}

// readsZone: "*.a.b" is only a pattern, and the certificate of a site in a.b was read.
func (s sites) readsZone(name string) bool {
	zone, isWild := strings.CutPrefix(name, "*")
	for other, x := range s {
		if isWild && other != name && len(x.cert) > 0 && strings.HasSuffix("."+other, zone) {
			return true
		}
	}
	return false
}

// needs gives the IDs of the ports behind an address, and false when a port of this Mac was not seen.
func needs(to string, list []*port) (ids []string, seen bool) {
	num, local, is, err := behind(to)
	for _, p := range list {
		if strconv.Itoa(p.n) == num && slices.ContainsFunc(p.ips, is) {
			ids = append(ids, p.id)
		}
	}
	if ids != nil || err != nil { // an error is a socket file
		return ids, true
	} else if local {
		return []string{"port:" + num}, false
	}
	return []string{"port:" + to}, true // on another machine, or on another address of this Mac
}

// behind takes an address apart. local says that it is this Mac, and is that a program with this address answers there.
func behind(to string) (num string, local bool, is func(netip.Addr) bool, err error) {
	host, num, err := net.SplitHostPort(to)
	want, _ := netip.ParseAddr(host)
	local = want.IsLoopback() || want.IsUnspecified() || host == "localhost"
	return num, local, func(ip netip.Addr) bool { return ip == want || local && (ip.IsLoopback() || ip.IsUnspecified()) }, err
}

// certificate does one handshake with this Mac and hangs up. Nothing is asked for and nothing is read.
func certificate(ctx context.Context, host string, x *site, now time.Time) ([]things.Fact, string) {
	switch {
	case x.tls == 0 && x.reach == internet:
		return nil, "Cloudflare holds the certificate that visitors see. It is not on this Mac."
	case x.tls == 0 || x.noCert != "":
		return nil, x.noCert
	case strings.ContainsFunc(host, func(c rune) bool { return c == '*' || c > 127 }):
		return nil, "This reader can ask only for one full name in English letters."
	}
	ctx, cancel := context.WithTimeout(ctx, smallMax)
	defer cancel()
	// Not verified on purpose: a certificate that ended or that is home made is told too.
	d := tls.Dialer{NetDialer: gate.Dialer(config.InUse()), Config: &tls.Config{ServerName: host, InsecureSkipVerify: true}}
	c, err := d.DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(x.tls)))
	if errors.Is(err, syscall.ECONNREFUSED) {
		return nil, "Nothing answers on its port on this Mac."
	} else if err != nil && ctx.Err() != nil {
		return nil, late
	} else if err != nil {
		return nil, "This Mac did not give a certificate for the name."
	}
	defer c.Close()
	leaf := c.(*tls.Conn).ConnectionState().PeerCertificates[0]
	if leaf.VerifyHostname(host) != nil {
		return nil, "This Mac answers with a certificate for another name."
	}
	left, life := leaf.NotAfter.Sub(now), leaf.NotAfter.Sub(leaf.NotBefore)
	days := int(left / day)
	f := fact("days_left", days, things.Read, fmt.Sprintf("TLS handshake with 127.0.0.1:%d", x.tls), now)
	f.Unit, f.MaxAge = "days", day
	when := fmt.Sprintf("ends in %d days", days)
	if days < 2 {
		when = map[bool]string{true: "has ended", false: "ends in less than 2 days"}[left <= 0]
	}
	if days <= lookDays && (life > 2*lookDays*day || left < life/4) { // some live only a few days: not always a look
		f.Look = "The certificate of " + host + " " + when + ". Check the program that renews it."
	}
	issuer := fact("issuer", clean(append(leaf.Issuer.Organization, leaf.Issuer.CommonName)[0]), things.Read, f.Source, now)
	if issuer.MaxAge = day; string(issuer.Value) == `""` || strings.Contains(string(issuer.Value), "@") { // empty, or it names a person
		return []things.Fact{f}, ""
	}
	return []things.Fact{f, issuer}, ""
}
