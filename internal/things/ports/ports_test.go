package ports

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"net"
	"net/netip"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/probe"
	_ "github.com/consolelabs/minihost/internal/testenv"
	"github.com/consolelabs/minihost/internal/things"
)

var at = time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)

const (
	isOn = "Firewall is enabled. (State = 1)\n"
	base = "gap ports of other users and of macOS: macOS shows them only to an administrator, so they have no name here. [administrator]\n"
	fwOn = "firewall:macos on=true read\n"
)

type answers struct {
	lsof, wall probe.CmdResult
	jobs, txt  string
	files      map[string]string
	hang       string
}

// read runs the reader on made up answers and gives the result as text, one fact on each line.
func read(t *testing.T, r Reader, h answers) string {
	t.Helper()
	env := things.Env{Now: func() time.Time { return at }, Home: "/Users/noa",
		Run: func(_ context.Context, name string, args ...string) probe.CmdResult {
			if h.hang == "all" || h.hang != "" && strings.HasSuffix(name, h.hang) {
				select {} // does not listen to its context
			}
			if strings.HasPrefix(strings.Join(args, " "), "-nP -a -d txt -p ") {
				return probe.CmdResult{ExitCode: 1, Stdout: h.txt}
			}
			switch name + " " + strings.Join(args, " ") {
			case "/usr/sbin/lsof -nP -iTCP -sTCP:LISTEN -FpcLnT":
				return h.lsof
			case "/usr/libexec/ApplicationFirewall/socketfilterfw --getglobalstate":
				return h.wall
			case "/bin/launchctl list":
				if h.jobs == "" {
					return probe.CmdResult{ExitCode: 1, Stdout: "1\t0\ta.failed.answer\n"}
				}
				return probe.CmdResult{Stdout: h.jobs}
			}
			t.Errorf("a command that is not allowed: %s %v", name, args)
			return probe.CmdResult{}
		},
		File: func(path string) ([]byte, error) {
			if h.hang == "all" || path == h.hang {
				select {}
			}
			if s, ok := h.files[path]; ok {
				return []byte(s), nil
			}
			return nil, &fs.PathError{Op: "open", Path: "/Users/noa/SECRETPATH", Err: map[bool]error{true: fs.ErrPermission, false: fs.ErrNotExist}[path == "locked"]}
		}}
	begin := time.Now()
	res, err := r.Read(context.Background(), env)
	if took := time.Since(begin); err != nil || took > 15*time.Second {
		t.Errorf("error %v after %s", err, took)
	}
	if err := res.Check(); err != nil {
		t.Error(err)
	}
	var b strings.Builder
	for _, x := range res.Things {
		for _, f := range x.Facts {
			fmt.Fprintf(&b, "%s %s=%s %s%s\n", x.ID, f.Name, f.Value, f.Sure, strings.TrimRight(" "+f.Look, " "))
		}
		if len(x.Needs) > 0 {
			fmt.Fprintf(&b, "%s needs %s\n", x.ID, strings.Join(x.Needs, ", "))
		}
	}
	for _, g := range res.Gaps {
		fmt.Fprintf(&b, "gap %s: %s%s\n", g.What, g.Why, map[bool]string{true: " [" + g.Right + "]"}[g.Right != ""])
	}
	if s := fmt.Sprintf("%s %+v", b.String(), res); strings.Contains(s, "SECRET") || strings.Contains(s, "anna") || strings.Contains(s, "noa") {
		t.Errorf("a secret or a person came out:\n%s", s)
	}
	return b.String()
}

func data(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return onTailnet.Replace(string(b))
}

// The samples have made-up addresses. Only one of its own range counts as Tailscale, so the tests put them there.
var (
	tail4     = strings.TrimSuffix(tailnet4.Addr().String(), "0")
	onTailnet = strings.NewReplacer("198.51.100.", tail4, "2001:db8::7", tailnet6.Addr().String()+"1")
)

// The samples follow the two ranges, so a wrong range is only seen here.
func TestTheRangesOfTailscale(t *testing.T) {
	same(t, tailnet4.String()+" "+tailnet6.String(), "100.64.0.0/10 fd7a:115c:a1e0::/48")
	for _, private := range []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"} {
		if got := reachOf(netip.MustParsePrefix(private).Addr().Next()); got != home {
			t.Errorf("an address of %s is %q", private, reaches[got])
		}
	}
}

func same(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestWholeHome(t *testing.T) {
	got := read(t, Reader{"caddy", "tunnel"}, answers{lsof: probe.CmdResult{Stdout: data(t, "lsof.txt")}, wall: probe.CmdResult{Stdout: isOn},
		files: map[string]string{"caddy": strings.Replace(data(t, "Caddyfile"), "example.com:1 {", "example.com"+closed(t)+" {", 1), "tunnel": data(t, "config.yml")}})
	same(t, got, data(t, "want.txt"))
}

func TestWhoStartsAProgram(t *testing.T) {
	h := answers{wall: probe.CmdResult{Stdout: isOn}, jobs: "PID\tStatus\tLabel\n11\t0\thomebrew.mxcl.redis\n12\t0\tso.console.web\n-\t0\tso.console.off\n",
		// Redis has one program on IPv4 and IPv6, web has a child that launchd does not name, and nobody knows node.
		lsof: probe.CmdResult{Stdout: "p11\ncredis-server\nn*:6379\nn[::]:6379\np12\ncweb\nn*:80\np13\ncweb\nn*:80\np14\ncnode\nn*:3000\n"}}
	lines := func() (out []string) {
		for _, line := range strings.Split(read(t, Reader{}, h), "\n") {
			if strings.Contains(line, "started_by") || strings.Contains(line, " port=") {
				out = append(out, line)
			}
		}
		return out
	}
	same(t, strings.Join(lines(), "\n"), "port:3000:node port=3000 read\nport:6379:redis-server port=6379 read\nport:6379:redis-server started_by=\"homebrew.mxcl.redis\" read\nport:80:web port=80 read")
	h.hang = "launchctl"
	if got := strings.Join(lines(), "\n"); strings.Contains(got, "started_by") || !strings.Contains(got, "6379") {
		t.Errorf("without launchctl the ports stay: %s", got)
	}
}

func TestWhereAProgramLies(t *testing.T) {
	h := answers{wall: probe.CmdResult{Stdout: isOn}, jobs: "1\t0\tcom.apple.rapportd\n2\t0\tcom.apple.evil\n3\t0\tso.console.web\n",
		lsof: probe.CmdResult{Stdout: "p1\ncrapportd\nn*:1\np2\ncevil\nn*:2\np3\ncweb\nn*:3\np4\ncdocker-evil\nn*:4\np5\ncOrbStack Helper\nn*:5\n"},
		txt:  "p1\nftxt\nn/usr/libexec/rapportd\nn/usr/lib/dyld\np2\nftxt\nn/Users/noa/evil\nn/usr/libexec/x\np4\nftxt\nn/tmp/docker-evil\np5\nftxt\nn/Applications/OrbStack.app/Contents/x\n"}
	var got []string
	for _, line := range strings.Split(read(t, Reader{}, h), "\n") {
		if strings.Contains(line, " place=") {
			got = append(got, line)
		}
	}
	same(t, strings.Join(got, "\n"), "port:1:rapportd place=\"macos\" read\nport:5:OrbStack Helper place=\"orbstack\" read")
	for path, want := range map[string]string{"/usr/bin/python3": "", "/System/Volumes/Data/x": "", "/usr/libexec/rapportd.evil": "", "/usr/sbin/httpd": "",
		"/System/Library/Frameworks/Ruby.framework/Versions/2.6/usr/bin/ruby": "", "/System/Library/Frameworks/Tcl.framework/Versions/8.5/tclsh8.5": "",
		"/System/Library/CoreServices/ControlCenter.app/Contents/MacOS/ControlCenter": "macos", "/Applications/Docker.app/x": "docker", "/Applications/Docker.app.evil/x": ""} {
		same(t, path+" "+placeOf(path), path+" "+want)
	}
}

func TestAProgramWithoutANameIsTold(t *testing.T) {
	list, broken := parseLsof("p1\nc\\x20\nn*:4444\np2\ncnode\nn*:3000\n")
	if broken || len(list) != 2 || list[0].id != "port:4444:"+noName {
		t.Errorf("broken %v, %d ports", broken, len(list))
	}
	if _, broken = parseLsof("p1\nn*:4444\n"); !broken {
		t.Error("no line with a name at all: the answer is not whole")
	}
}

func TestHalfALineOfLaunchctlIsLeftOut(t *testing.T) {
	const whole, half = "1\t0\thomebrew.mxcl.redis\n", "2\t0\thomebrew.mxcl.post"
	long := whole + strings.Repeat("\n", maxText-len(whole)-len(half)) + half + "gresql@16\n"
	for _, out := range []string{whole + half, long} {
		if got := parseJobs(probe.CmdResult{Stdout: out}); len(got) != 1 || got["1"] != "homebrew.mxcl.redis" {
			t.Errorf("got %v", got)
		}
	}
}

// named leaves out what TestAFileThatNobodyNamedIsAGap checks.
func named(got string) string {
	return strings.Join(slices.DeleteFunc(strings.SplitAfter(got, "\n"), func(line string) bool { return strings.Contains(line, " is named in the settings. ") }), "")
}

func TestAFileThatNobodyNamedIsAGap(t *testing.T) {
	const sites, tunnel = "gap sites of a web server: ", "gap names of a tunnel: No file of cloudflared is named in the settings. Add cloudflared under [things] in minihost.toml.\n"
	const add = "Caddyfile is named in the settings. Add caddyfile under [things] in minihost.toml.\n"
	h := answers{wall: probe.CmdResult{Stdout: isOn}, files: map[string]string{"c": "", "t": "ingress:\n"}}
	same(t, read(t, Reader{}, h), fwOn+base+sites+"No "+add+tunnel)
	if got := read(t, Reader{"c", "t"}, h); strings.Contains(got, "is named") {
		t.Error(got)
	}
	h.lsof.Stdout = "p1\ncnginx\nn127.0.0.1:443\n"
	if got := read(t, Reader{}, h); !strings.HasSuffix(got, sites+"A program holds port 443 (nginx), and no "+add+tunnel) {
		t.Error(got)
	}
}

// Without settings a row stands only for what was seen, and it names no settings file.
func TestWithoutSettingsOnlyWhatRunsIsNamed(t *testing.T) {
	const sites, names = "gap sites of a web server: A web server runs on this Mac (%s), and its sites are not read.\n", "gap names of a tunnel: A tunnel runs on this Mac (%s), and its names are not read.\n"
	for lsof, want := range map[string]string{
		"":                                     "",
		"p1\ncnode\nn127.0.0.1:3000\n":         "",
		"p1\ncnginx\nn*:8080\n":                fmt.Sprintf(sites, "nginx"),
		"p1\ncnode\nn*:443\n":                  fmt.Sprintf(sites, "node"),
		"p1\nccloudflared\nn127.0.0.1:20241\n": fmt.Sprintf(names, "cloudflared"),
	} {
		got := read(t, Reader{Unset, Unset}, answers{wall: probe.CmdResult{Stdout: isOn}, lsof: probe.CmdResult{Stdout: lsof}})
		if _, after, _ := strings.Cut(got, base); after != want {
			t.Errorf("%q: got %q, want %q", lsof, after, want)
		}
	}
	if got := seen(1, nil, map[string]string{"7": "com.noa.cloudflared"}); !strings.Contains(got, "com.noa.cloudflared") {
		t.Error(got)
	}
}

func TestBadAnswers(t *testing.T) {
	t.Parallel()
	const some, lost = "gap some ports of this user: ", "gap the macOS firewall: "
	one := func(name, reach, addr string) string {
		return fmt.Sprintf("port:80:%[1]s addresses=[%[3]q] read\nport:80:%[1]s port=80 read\nport:80:%[1]s reach=%[2]q %[4]s\n", name, reach, addr, map[bool]string{true: "read", false: "guess"}[reach == "this_mac"])
	}
	on := probe.CmdResult{Stdout: isOn}
	long := strings.Repeat("ă", 100000)
	for name, c := range map[string]struct {
		r    Reader
		h    answers
		want string
	}{
		"nothing found":     {Reader{}, answers{lsof: probe.CmdResult{ExitCode: 1}, wall: probe.CmdResult{Stdout: "Firewall is disabled. (State = 0)\n"}}, "firewall:macos on=false read\n" + base},
		"no lsof":           {Reader{}, answers{lsof: probe.CmdResult{ExitCode: 2, Err: errors.New("SECRET")}, wall: on}, fwOn + base + some + "It could not be read.\n"},
		"lsof has a fault":  {Reader{}, answers{lsof: probe.CmdResult{ExitCode: 1, Stderr: "SECRET"}, wall: on}, fwOn + base + some + "The answer is not understood.\n"},
		"lsof hangs":        {Reader{}, answers{hang: "lsof", wall: on}, fwOn + base + some + "It did not answer in time.\n"},
		"lsof stopped":      {Reader{}, answers{lsof: probe.CmdResult{Stdout: "p1\nca\nn*:80\nn*:4", Err: context.DeadlineExceeded}, wall: on}, fwOn + one("a", "home", "*") + base + some + "It did not answer in time.\n"},
		"firewall hangs":    {Reader{}, answers{hang: "socketfilterfw"}, base + lost + "It did not answer in time.\n"},
		"firewall unknown":  {Reader{}, answers{wall: probe.CmdResult{Stdout: "SECRET"}}, base + lost + "The answer is not understood.\n"},
		"cut number":        {Reader{}, answers{lsof: probe.CmdResult{Stdout: "p1\nca\nn127.0.0.1:80\nn*:443"}, wall: on}, fwOn + one("a", "this_mac", "127.0.0.1") + base + some + "The answer is not understood.\n"},
		"broken lines":      {Reader{}, answers{lsof: probe.CmdResult{Stdout: "SECRET\np1\nn*:9\nca\nn*:99999\nn\nnfoo:1\nn*:80\n"}, wall: on}, fwOn + one("a", "home", "*") + base + some + "The answer is not understood.\n"},
		"very long name":    {Reader{}, answers{lsof: probe.CmdResult{Stdout: "p1\nc" + long + "\nn" + tail4 + "9:80\n"}, wall: on}, fwOn + one(long[:160]+"...", "tailnet", tail4+"9") + base},
		"files are missing": {Reader{"none", "locked"}, answers{wall: on}, fwOn + base + "gap the Caddyfile: It is not there.\ngap the settings of the tunnel: This user may not read it. [read that file]\n"},
		"file hangs":        {Reader{"slow", ""}, answers{wall: on, hang: "slow"}, fwOn + base + "gap the Caddyfile: It did not answer in time.\n"},
		"all hangs": {Reader{"c", "t"}, answers{hang: "all"}, base + some + "It did not answer in time.\n" + lost + "It did not answer in time.\n" +
			"gap the Caddyfile: It did not answer in time.\ngap the settings of the tunnel: It did not answer in time.\n"},
		"one site, no braces": {Reader{"c", ""}, answers{wall: on, files: map[string]string{"c": "http://a.b\nreverse_proxy h.example:80 # " + long}},
			fwOn + "site:a.b leads_to=[\"h.example:80\"] read\nsite:a.b reach=\"home\" guess\nsite:a.b needs port:h.example:80\n" + base},
		"cut Caddyfile": {Reader{"c", ""}, answers{wall: on, files: map[string]string{"c": "import x\nhttp://a.b {\n bind 127.0.0.1\n reverse_proxy 203.0.113.1:91"}},
			fwOn + "site:a.b reach=\"this_mac\" guess\n" + base + "gap a part of the Caddyfile: " + brokenFile + "\n"},
		"cut tunnel": {Reader{"", "t"}, answers{wall: on, files: map[string]string{"t": "ingress:\n- hostname: a.b\n  service: ssh://203.0.113.1\n- hostname: b."}},
			fwOn + "site:a.b leads_to=[\"203.0.113.1:22\"] read\nsite:a.b reach=\"internet\" guess\nsite:a.b needs port:203.0.113.1:22\n" + base +
				"gap a part of the settings of the tunnel: " + brokenFile + "\ngap the certificate of a.b: Cloudflare holds the certificate that visitors see. It is not on this Mac.\n"},
		"tunnel of the dashboard": {Reader{"", "t"}, answers{wall: on, files: map[string]string{"t": "tunnel: SECRET\n"}},
			fwOn + base + "gap the sites of the tunnel: The settings on this Mac have no list of sites. Cloudflare can keep that list. [a Cloudflare token that can only read]\n"},
	} {
		t.Run(name, func(t *testing.T) { t.Parallel(); same(t, named(read(t, c.r, c.h)), c.want) })
	}
}

// serve answers TLS on 127.0.0.1 with a certificate for the name. It fails the test when it gets a byte after the handshake.
func serve(t *testing.T, name string, from, to time.Time, issuer pkix.Name) string {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	c := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: issuer, DNSNames: []string{name}, NotBefore: from, NotAfter: to}
	der, err := x509.CreateCertificate(rand.Reader, c, c, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	l, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for c, err := l.Accept(); err == nil; c, err = l.Accept() {
			if n, _ := c.Read(make([]byte, 1)); n > 0 {
				t.Error("the reader sent something after the handshake")
			}
			_ = c.Close()
		}
	}()
	return l.Addr().String()[len("127.0.0.1"):]
}

// closed gives a port of this machine that is in use, so nobody else can take it, and where nothing answers.
func closed(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	c, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = l.Close(), c.Close() })
	return c.LocalAddr().String()[len("127.0.0.1"):]
}

func TestCertificates(t *testing.T) {
	t.Parallel()
	le := pkix.Name{Organization: []string{"Let's Encrypt"}, CommonName: "E7"}
	quiet, err := net.Listen("tcp", "127.0.0.1:0") // takes the call and says nothing
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = quiet.Close() })
	h, d := time.Hour, day
	const look = " Check the program that renews it."
	for name, c := range map[string]struct{ port, want string }{
		"15 days":       {serve(t, "a.b", at.Add(-70*d), at.Add(15*d+h), le), `days_left=15 read|issuer="Let's Encrypt" read`},
		"14 days":       {serve(t, "a.b", at.Add(-70*d), at.Add(14*d+h), le), `days_left=14 read The certificate of a.b ends in 14 days.` + look + `|issuer="Let's Encrypt" read`},
		"ended":         {serve(t, "a.b", at.Add(-70*d), at.Add(-3*d), le), `days_left=-3 read The certificate of a.b has ended.` + look + `|issuer="Let's Encrypt" read`},
		"made for 12h":  {serve(t, "a.b", at.Add(-h), at.Add(11*h), pkix.Name{CommonName: "Caddy Local Authority"}), `days_left=0 read|issuer="Caddy Local Authority" read`},
		"12h, not new":  {serve(t, "a.b", at.Add(-10*h), at.Add(2*h), pkix.Name{CommonName: "anna@SECRET"}), `days_left=0 read The certificate of a.b ends in less than 2 days.` + look},
		"another name":  {serve(t, "x.y", at.Add(-d), at.Add(80*d), le), `gap: This Mac answers with a certificate for another name.`},
		"says nothing":  {quiet.Addr().String()[len("127.0.0.1"):], `gap: It did not answer in time.`},
		"nothing there": {closed(t), `gap: Nothing answers on its port on this Mac.`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			want := fwOn
			for _, w := range strings.Split(c.want, "|") {
				if why, ok := strings.CutPrefix(w, "gap"); ok {
					want += `site:a.b reach="home" guess` + "\n" + base + "gap the certificate of a.b" + why + "\n"
				} else {
					want += "site:a.b " + w + "\n"
				}
			}
			if !strings.HasPrefix(c.want, "gap") {
				want += `site:a.b reach="home" guess` + "\n" + base
			}
			same(t, named(read(t, Reader{"c", ""}, answers{wall: probe.CmdResult{Stdout: isOn}, files: map[string]string{"c": "a.b" + c.port + " {\n}\n"}})), want)
		})
	}
}

func TestAWildcardNextToASiteThatWasRead(t *testing.T) {
	t.Parallel()
	good, other := serve(t, "a.x.org", at.Add(-day), at.Add(80*day), pkix.Name{}), serve(t, "b.y.org", at.Add(-day), at.Add(80*day), pkix.Name{})
	for _, c := range []struct {
		name, file string
		isGap      bool
	}{
		{"read", "a.x.org" + good + " {\n}\n*.x.org" + good + " {\n}\n", false},
		{"alone", "*.x.org" + good + " {\n}\n", true},
		{"another zone", "b.y.org" + other + " {\n}\n*.x.org" + good + " {\n}\n", true},
		{"only the end of the word", "b.y.org" + other + " {\n}\n*.org.y.org" + good + " {\n}\n", true},
		{"not read", "a.x.org" + other + " {\n}\n*.x.org" + good + " {\n}\n", true},
	} {
		got := read(t, Reader{"c", ""}, answers{files: map[string]string{"c": c.file}})
		if strings.Contains(got, "gap the certificate of *.") != c.isGap {
			t.Errorf("%s: %s", c.name, got)
		}
	}
}
