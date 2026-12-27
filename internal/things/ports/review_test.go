package ports

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"crypto/x509/pkix"

	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/things"
)

// Each row is a find of the first review: a file, what has to be in the result, and what may not be there.
func TestReviewSites(t *testing.T) {
	t.Parallel()
	live := serve(t, "a.b", at.Add(-day), at.Add(80*day), pkix.Name{CommonName: "Issuer"}) // answers when it is asked
	const noAsk, asks, cut = "gap the certificate of a.b: " + mayMake, "days_left", "gap a part of the Caddyfile: " + brokenFile
	const page = " respond <<HTML\n  <style>body{\n  }\n  }\n  x {\n  </style>\n  HTML 503\n"
	no := func(s ...string) []string { return s }
	for name, c := range map[string]struct {
		caddy, tunnel string
		want, never   []string
	}{
		"import not found":            {"a.b" + live + " {\n import lazy.caddy\n}\n", "", no(noAsk, cut), no(asks)},
		"import not found in tls":     {"a.b" + live + " {\n tls internal {\n  import lazy.caddy\n }\n}\n", "", no(noAsk), no(asks)},
		"import not found in snippet": {"(s) {\n import lazy.caddy\n}\na.b" + live + " {\n import s\n}\n", "", no(noAsk), no(asks)},
		"on demand in a snippet":      {"(s) {\n tls {\n  on_demand\n }\n}\na.b" + live + " {\n import s\n}\n", "", no(noAsk), no(asks, cut)},
		"on demand by a variable":     {"a.b" + live + " {\n tls {\n  {$MODE}\n }\n}\n", "", no(noAsk), no(asks)},
		"on demand below a note":      {"a.b" + live + " {\n # ends with \\\n tls {\n  on_demand\n }\n}\n", "", no(noAsk), no(asks, cut)},
		"on demand and again without": {"a.b" + live + " {\n tls {\n  on_demand\n }\n}\na.b" + live + " {\n}\n", "", no(noAsk), no(asks)},
		"on demand, not here":         {"a.b" + live + " {\n bind 203.0.113.1\n tls {\n  on_demand\n }\n}\na.b" + live + " {\n}\n", "", no(noAsk), no(asks)},
		"cut file":                    {"a.b" + live + " {\n tls {\n", "", no(noAsk, cut), no(asks)},
		"other sites in a file":       {"import sites/*\na.b" + live + " {\n}\n", "", no(asks, cut), no("gap the certificate")},
		"long text": {"http://a.x.org {\n handle /down {\n" + page + " }\n handle /api/* {\n reverse_proxy localhost:3000\n }\n basic_auth /admin/* {\n }\n handle {\n reverse_proxy localhost:4000\n }\n}\n", "",
			no(`site:a.x.org leads_to=["localhost:3000","localhost:4000"] read`), no("site:handle", "site:basic_auth", cut)},
		"long text with no end": {"http://a.x.org {\n" + strings.ReplaceAll(page, "HTML 503", "") + " }\n handle {\n }\n}\n", "", no("site:a.x.org", cut), no("site:handle", "site:x ")},
		"one } too many":        {"http://a.x.org {\n}\n}\nhandle {\n reverse_proxy :1\n}\n", "", no("site:a.x.org", cut), no("site:handle")},
		"quote with no end":     {"http://a.x.org {\n respond \"x\n}\nhandle {\n}\n", "", no(cut), no("site:handle")},
		"wildcard serves files": {"http://*.x.org {\n root * /srv\n file_server\n}\nhttp://a.x.org {\n reverse_proxy localhost:1\n}\n", "", no("site:*.x.org reach", "site:a.x.org reach"), nil},
		"no name":               {":8080 {\n reverse_proxy localhost:3000\n}\nhttp://203.0.113.1:81 {\n}\n", "", no("gap sites of the Caddyfile with no name, on port 8080, 81: "), no("site:")},
		"no name in the tunnel": {"", "ingress:\n - service: http://localhost:3000\n", no("gap sites of the tunnel with no name: "), no("site:")},
		"bind localhost":        {"a.b" + live + " {\n bind localhost\n}\n", "", no(asks, `reach="this_mac" guess`), nil},
		"bind with a network":   {"a.b" + live + " {\n bind tcp4/0.0.0.0\n}\n", "", no(asks, `reach="home" guess`), nil},
		"bind to a variable":    {"a.b" + live + " {\n bind {$IP} 127.0.0.1\n}\n", "", no(asks, "gap where a site listens: a.b: "), no("site:a.b reach")},
		"only a variable":       {"a.b" + live + " {\n bind {$IP}\n}\n", "", no("gap the certificate of a.b: " + notName), no(asks, "does not listen")},
		"settings for all":      {"{\n default_bind 127.0.0.1\n https_port " + live[1:] + "\n}\na.b {\n}\n", "", no(asks, `reach="this_mac" guess`), nil},
		"a route with a name":   {"&(app) {\n reverse_proxy localhost:1\n}\nhttp://a.b {\n invoke app\n}\n", "", no(`leads_to=["localhost:1"]`), no("a part of")},
		"quoted key":            {"", "\"ingress\":\n - \"hostname\": a.b\n   'service': ssh://h.x\n", no(`leads_to=["h.x:22"]`), no("no list")},
		"service on more lines": {"", "ingress:\n - hostname: a.b\n   service: >-\n    http://h.x\n", no("gap a part of the settings of the tunnel: "), nil},
		"password with a slash": {"http://a.b {\n reverse_proxy http://anna:12/SECRET@localhost:1\n}\n", "", no("gap where a site leads: a.b: "), no("leads_to", ":12")},
		"asked by name":         {"http://a.b {\n reverse_proxy localhost:1 {\n  dynamic a noa-spare.lan 80\n }\n}\n", "", no(`leads_to=["localhost:1"]`, "gap where a site leads: a.b: "), nil},
		// The second review.
		"a route calls itself":      {"&(app) {\n @old path /old/*\n route @old {\n  invoke app\n }\n reverse_proxy localhost:1\n}\nhttp://a.b {\n invoke app\n}\n", "", no(`leads_to=["localhost:1"]`, cut), nil},
		"a snippet takes itself":    {"(s) {\n handle {\n  import s\n }\n}\nhttp://a.b {\n}\n", "", no("site:a.b reach", cut), nil},
		"and is used":               {"(s) {\n handle {\n  import s\n }\n}\na.b" + live + " {\n import s\n}\n", "", no(noAsk, cut), no(asks)},
		"two routes in a ring":      {"&(x) {\n route {\n  invoke y\n }\n}\n&(y) {\n route {\n  invoke x\n }\n}\nhttp://a.b {\n invoke x\n}\n", "", no("site:a.b reach", cut), nil},
		"a route below its site":    {"http://a.b {\n invoke app\n}\n&(app) {\n reverse_proxy localhost:1\n}\n", "", no(`leads_to=["localhost:1"]`), no(cut)},
		"snippet with a block":      {"(s) {\n {block}\n}\nhttp://a.b {\n import s {\n  reverse_proxy localhost:1\n }\n}\n", "", no(`leads_to=["localhost:1"]`, cut), nil},
		"tls holds a variable":      {"a.b" + live + " {\n tls {$MODE}\n}\n", "", no(noAsk), no(asks)},
		"tls with a variable in it": {"a.b" + live + " {\n tls {\n  issuer {$MODE}\n }\n}\n", "", no(noAsk), no(asks)},
		"snippets that double":      {double() + "http://a.b {\n import s39\n}\n", "", no(cut), nil},
		"byte order mark":           {"\ufeffhttp://a.b {\n reverse_proxy localhost:1\n}\n", "", no(`site:a.b leads_to=["localhost:1"]`), no("a part of")},
		"very deep blocks":          {"http://a.b {\n" + strings.Repeat("h {\n", maxText/6) + strings.Repeat("}\n", maxText/10), "", no(cut), nil},
		"file is too big":           {"http://a.b {\n}\n" + strings.Repeat("#", maxText), "", no("gap the Caddyfile: It is too large"), no("site:")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := answers{wall: probe.CmdResult{Stdout: isOn}, files: map[string]string{"c": c.caddy, "t": c.tunnel}}
			r := Reader{"c", "t"}
			if c.tunnel == "" {
				r.Cloudflared = ""
			}
			has(t, read(t, r, h), c.want, c.never)
		})
	}
}

// double gives 40 snippets that each take the one before two times: 2^40 lines when nobody stops it.
func double() string {
	s := "(s0) {\n x\n}\n"
	for i := 1; i < 40; i++ {
		s += fmt.Sprintf("(s%d) {\n handle {\n  import s%d\n }\n handle {\n  import s%d\n }\n}\n", i, i-1, i-1)
	}
	return s
}

func hosts(n int) string {
	list := make([]string, n)
	for i := range list {
		list[i] = fmt.Sprintf("http://a%d.b", i)
	}
	return strings.Join(list, ", ")
}

// ending is a context that ends after some looks at it, so that no test needs a clock.
type ending struct {
	context.Context
	left int
}

func (e *ending) Err() error {
	if e.left--; e.left < 0 {
		return context.Canceled
	}
	return nil
}

// The reader stops at the next step when its context ends: in the words of a file, and between sites and targets.
func TestReviewStopsWithItsContext(t *testing.T) {
	text := hosts(500) + " {\n reverse_proxy" + strings.Repeat(" h", 500) + "\n}\n"
	for _, left := range []int{0, 100, 100000} {
		w, g := &work{ctx: &ending{context.Background(), left}}, &gaps{}
		sites{}.caddy(text, g, w)
		if w.tell("x", g); w.steps > left+10 || (*g)[len(*g)-1].Why != late {
			t.Errorf("%d steps after an end at %d: %v", w.steps, left, *g)
		}
	}
	w, g := &work{ctx: &ending{context.Background(), 5}}, &gaps{}
	if (sites{}).tunnel("ingress:\n"+strings.Repeat(" - hostname: a.b\n   service: http://h\n", 100), g, w); w.steps != 6 {
		t.Errorf("tunnel: %d steps", w.steps)
	}
}

// A file at the size limit may not make the reader slow, whatever is in it. Steps are counted, for seconds depend on the load.
func TestReviewLargeFiles(t *testing.T) {
	t.Parallel()
	many := func(line string) string {
		var b strings.Builder
		for i := 0; b.Len() < maxText-200; i++ {
			fmt.Fprintf(&b, line, i)
		}
		return b.String()
	}
	stops := []string{"both", "many hosts, targets and imports", "and fewer of each", "many targets and imports", "many hosts and targets"}
	for name, text := range map[string]string{
		"sites":                           many("a%d.b:1 {\n}\n"),
		"names":                           strings.TrimSuffix(many("a%d.b:1, "), ", ") + " {\n}\n",
		"leads":                           "http://a.b {\n" + many("reverse_proxy h%d\n") + "}\n",
		"parts":                           many("(s%d) {\n}\n"),
		"import":                          "(s) {\n x\n}\nhttp://a.b {\n" + many("import s #%d\n") + "}\n",
		"both":                            strings.TrimSuffix(many("http://a%d.b, ")[:maxText/2], ", ") + " {\n reverse_proxy " + many("h%d ")[:maxText/3] + "\n}\n",
		"many hosts, targets and imports": "(s) {\n reverse_proxy" + strings.Repeat(" h", 550) + "\n}\n" + hosts(500) + " {\n" + strings.Repeat(" import s\n", 550) + "}\n",
		"and fewer of each":               "(s) {\n reverse_proxy" + strings.Repeat(" h", 200) + "\n}\n" + hosts(500) + " {\n" + strings.Repeat(" import s\n", 200) + "}\n",
		"many targets and imports":        "(s) {\n reverse_proxy" + strings.Repeat(" h", 5000) + "\n}\nhttp://a.b {\n" + strings.Repeat(" import s\n", 10000) + "}\n",
		"many hosts and targets":          hosts(500) + " {\n reverse_proxy" + strings.Repeat(" h", 5000) + "\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, g := &work{ctx: context.Background()}, &gaps{}
			sites{}.caddy(text, g, w)
			w.tell("x", g)
			stopped := slices.ContainsFunc(*g, func(o things.Gap) bool { return o.Why == tooMuch })
			if w.steps < len(text)/50 || w.steps > maxWork+20000 || stopped != slices.Contains(stops, name) {
				t.Errorf("%d steps, stopped %v", w.steps, stopped)
			}
		})
	}
}

func has(t *testing.T, got string, want, never []string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Errorf("not there: %q in\n%s", w, got)
		}
	}
	for _, w := range never {
		if strings.Contains(got, w) {
			t.Errorf("may not be there: %q in\n%s", w, got)
		}
	}
}

func TestReviewPorts(t *testing.T) {
	t.Parallel()
	for addr, want := range map[string]string{
		"127.0.0.1": `"this_mac" read`, "[::ffff:127.0.0.1]": `"this_mac" read`, "[fe80::1%lo0]": `"this_mac" read`,
		"*": `"home" guess`, "192.0.2.64": `"home" guess`, "203.0.113.9": `"home" guess`, "[2001:db8::1]": `"home" guess`,
		"[fe80::1%en0]": `"home" guess`, tail4 + "9": `"tailnet" guess`, "[::ffff:" + tail4 + "1]": `"tailnet" guess`,
	} {
		got := read(t, Reader{}, answers{lsof: probe.CmdResult{Stdout: "p1\nca\nn" + addr + ":80\n"}, wall: probe.CmdResult{Stdout: isOn}})
		has(t, got, []string{"reach=" + want, "port=80 read", "addresses=[\"" + addr + "\"] read"}, []string{"gap some"})
	}
	dirty := "p1\nca\\x1b[31m\\x00\u202eb\u2028\u200fc\\xe2\\x80\\xae\nn*:80\nn[fe80::1%\u202eX]:81\nn[fe80::1%" + strings.Repeat("z", 99) + "]:82\n"
	got := read(t, Reader{}, answers{lsof: probe.CmdResult{Stdout: dirty}, wall: probe.CmdResult{Stdout: isOn}})
	has(t, got, []string{"port:80:a[31mbc port=80", "gap some"}, []string{"\u202e", "\u2028", "\u200f", "\x1b", "zz", ":81"})

	big := "p1\nca\nn*:80\n" + strings.Repeat("f1\n", maxText/3) + "n*:81\n"
	got = read(t, Reader{}, answers{lsof: probe.CmdResult{Stdout: big}, wall: probe.CmdResult{Stdout: isOn}})
	has(t, got, []string{"port:80:a", "gap some"}, []string{"port:81"})
}

func TestReviewLongGap(t *testing.T) {
	g := &gaps{}
	for i := range 1000 {
		g.add("x of", fmt.Sprintf("n%d.example.org", i), "y", "")
	}
	if w := (*g)[0].What; len(w) > 1100 || !strings.HasSuffix(w, ", and more") {
		t.Errorf("%d letters: %s", len(w), w)
	}
}
