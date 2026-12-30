package addmachine

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/gate"
	"github.com/consolelabs/minihost/internal/noa"
	"github.com/consolelabs/minihost/internal/testenv"
)

const ourKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOurs"

// installIn runs the installer the way sshd does: a shell with a home, and the text on its standard input.
func installIn(t *testing.T, home string) (out string, code int) {
	t.Helper()
	cmd := testenv.Shell("sh", home, "exec sh")
	cmd.Stdin = strings.NewReader(installer(ourKey))
	b, err := cmd.CombinedOutput()
	if exit := (*exec.ExitError)(nil); errors.As(err, &exit) {
		return string(b), exit.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return string(b), 0
}

func TestTheLineInAuthorizedKeys(t *testing.T) {
	const line = `restrict,command="sh .minihost/look.sh" ` + ourKey + " minihost\n"
	const other = `restrict,command="sh .minihost/look.sh" ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOther minihost` + "\n"
	for name, c := range map[string]struct{ before, after, says string }{
		"no file":                            {"", line, "line added"},
		"other lines":                        {"# noa\nssh-rsa AAAA noa@air\n", "# noa\nssh-rsa AAAA noa@air\n" + line, "line added"},
		"no end of the last line":            {"ssh-rsa AAAA noa@air", "ssh-rsa AAAA noa@air\n" + line, "line added"},
		"it is there":                        {"ssh-rsa AAAA a\n" + line + "ssh-rsa BBBB b\n", "ssh-rsa AAAA a\n" + line + "ssh-rsa BBBB b\n", "line same"},
		"without command=":                   {"ssh-rsa AAAA a\n" + ourKey + " minihost\nssh-rsa BBBB b\n", "ssh-rsa AAAA a\n" + line + "ssh-rsa BBBB b\n", "line repaired"},
		"two times, one wrong":               {line + "ssh-rsa AAAA a\n" + `command="sh" ` + ourKey + "\n", line + "ssh-rsa AAAA a\n", "line repaired"},
		"the end of the line is missing":     {strings.TrimSuffix(line, "\n"), line, "line repaired"},
		"CRLF stays, and ours gets repaired": {"ssh-rsa AAAA a\r\n" + strings.TrimSuffix(line, "\n") + "\r\nssh-rsa BBBB b\r\n", "ssh-rsa AAAA a\r\n" + line + "ssh-rsa BBBB b\r\n", "line repaired"},
		"bytes that are no UTF-8":            {"ssh-rsa AAAA \xff\xfe\n\n  \n", "ssh-rsa AAAA \xff\xfe\n\n  \n" + line, "line added"},
		"words with signs of the shell":      {`environment="A=$(id)\n" ssh-rsa AAAA 'a' & \` + "\n", `environment="A=$(id)\n" ssh-rsa AAAA 'a' & \` + "\n" + line, "line added"},
		"another Mac reads it too":           {other, other + line, "others 1"},
	} {
		home := t.TempDir()
		keys := filepath.Join(home, ".ssh/authorized_keys")
		if c.before != "" {
			write(t, keys, c.before)
			_ = os.Chmod(keys, 0o664)
			_ = os.Chmod(filepath.Join(home, ".ssh"), 0o775)
		}
		for i, says := range []string{c.says, "line same"} { // a second run changes nothing
			out, code := installIn(t, home)
			for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
				if !strings.HasPrefix(line, "minihost ") {
					t.Errorf("%s: more ran than the installer: %s", name, line)
				}
			}
			if got := read(t, keys); code != 0 || got != c.after || !strings.Contains(out, "minihost "+says+"\n") || !strings.HasSuffix(out, "minihost done\n") {
				t.Errorf("%s, run %d: exit %d, %s\ngot  %q\nwant %q", name, i+1, code, out, got, c.after)
			}
		}
		st, _ := os.Stat(keys)
		dir, _ := os.Stat(filepath.Dir(keys))
		if st.Mode().Perm()&0o022 != 0 || dir.Mode().Perm()&0o022 != 0 {
			t.Errorf("%s: others can write: %v %v", name, st.Mode(), dir.Mode())
		}
		if left, _ := filepath.Glob(filepath.Join(home, ".*/*new")); len(left) > 0 {
			t.Errorf("%s: left behind: %v", name, left)
		}
	}
}

func TestTheInstallerStops(t *testing.T) {
	home := t.TempDir()
	target := filepath.Join(home, "shared")
	write(t, target, "ssh-rsa AAAA a\n")
	_ = os.Mkdir(filepath.Join(home, ".ssh"), 0o700)
	if err := os.Symlink(target, filepath.Join(home, ".ssh/authorized_keys")); err != nil {
		t.Fatal(err)
	}
	if out, code := installIn(t, home); code != 3 || out != "minihost stop link\n" || read(t, target) != "ssh-rsa AAAA a\n" {
		t.Errorf("a link: exit %d, %s", code, out)
	}
	if _, err := os.Stat(filepath.Join(home, ".minihost")); err == nil {
		t.Error("a folder was made before it stopped")
	}
	// A connection that breaks in the middle runs nothing at all.
	for _, part := range []int{3, 2} {
		home, text := t.TempDir(), installer(ourKey)
		cmd := testenv.Shell("sh", home, "exec sh")
		cmd.Stdin = strings.NewReader(text[:len(text)*(part-1)/part])
		_ = cmd.Run()
		if left, _ := os.ReadDir(home); len(left) > 0 {
			t.Errorf("a half text left %v", left)
		}
	}
}

func TestTheSumIsTheOneOfCksum(t *testing.T) {
	for _, text := range []string{"", "a", lookMac, lookLinux, strings.Repeat("x", 70000)} {
		cmd := exec.Command("/usr/bin/cksum")
		cmd.Stdin = strings.NewReader(text)
		if out, err := cmd.Output(); err != nil || strings.TrimSpace(string(out)) != sum(text) {
			t.Errorf("cksum says %s, we say %s, %v", out, sum(text), err)
		}
	}
}

// Both scripts hold the same mask, and both only read. The words of a program and the environment are never asked for.
func TestTheScripts(t *testing.T) {
	for _, part := range []string{"@MAC@", "@LINUX@", "@KEY@"} {
		if strings.Count(installText, part) != 1 {
			t.Errorf("%s has to stand in the installer once, else a script runs in the wrong place", part)
		}
	}
	maskOf := func(s string) string { return s[strings.Index(s, "mask() {"):strings.Index(s, "\n}\n")] }
	if maskOf(lookMac) != maskOf(lookLinux) {
		t.Error("the two masks differ")
	}
	for _, text := range []string{lookMac, lookLinux} {
		for _, no := range []string{"SSH_ORIGINAL_COMMAND\"", "args", "command=", "cmdline", "environ\n", "sudo", "curl", " > ", ">>", "rm ", "eval"} {
			if strings.Contains(text, no) {
				t.Errorf("the script has %q", no)
			}
		}
	}
	in := "x password=hunter2 y\nTOKEN: 'a b' z\ncurl https://noa:pw@host/x\nAuthorization: Bearer abc\n--api-key s3cret run\nmysql -phunter2\ncurl -u noa:pw x\n" + strings.Repeat("ab12", 7) + "\n1 1 0.0 400 /usr/sbin/sshd\n"
	want := "x password=*** y\nTOKEN: *** z\ncurl https://***@host/x\nAuthorization: *** ***\n--api-key *** run\nmysql -p***\ncurl -u noa:*** x\n***\n1 1 0.0 400 /usr/sbin/sshd\n"
	cmd := testenv.Shell("sh", t.TempDir(), maskOf(lookLinux)+"\n}\nmask")
	cmd.Stdin = strings.NewReader(in)
	if out, err := cmd.CombinedOutput(); err != nil || string(out) != want {
		t.Errorf("the mask gives %v\n%s", err, out)
	}
}

func TestJudge(t *testing.T) {
	const mark = "minihost-0011"
	good := "look.sh 1 " + sum(lookLinux) + "\n== machine\ncores 4\n== end\n"
	oldSums["7 7"] = "mac"
	defer delete(oldSums, "7 7")
	for name, c := range map[string]struct {
		res         result
		state, kind string
	}{
		"good":                     {result{out: good}, Ready, "linux"},
		"the other command ran":    {result{out: mark + "\n"}, NotHeld, ""},
		"both ran":                 {result{out: good + mark + "\n"}, NotHeld, ""},
		"it ran, then went silent": {result{out: mark + "\n", timedOut: true, code: -1}, NotHeld, ""},
		"no end":                   {result{out: strings.TrimSuffix(good, "== end\n")}, BadAnswer, "linux"},
		"too much":                 {result{out: good, isOver: true}, BadAnswer, ""},
		"no time":                  {result{timedOut: true, code: -1}, NoAnswer, ""},
		"no file":                  {result{code: 127, err: "sh: .minihost/look.sh: No such file or directory"}, ScriptGone, ""},
		"an empty file":            {result{}, ScriptChanged, ""},
		"another sum":              {result{out: "look.sh 1 5 5\n== end\n"}, ScriptChanged, ""},
		"no first line":            {result{out: "hello\n"}, ScriptChanged, ""},
		"an older one":             {result{out: "look.sh 0 7 7\n== machine\n== end\n"}, ScriptOld, "mac"},
		"the key":                  {result{code: 255, err: "noa@192.0.2.7: Permission denied (publickey)."}, Refused, ""},
		"another host key":         {result{code: 255, err: "@ WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED! @\nHost key verification failed."}, HostChanged, ""},
		"no host key kept":         {result{code: 255, err: "No ED25519 host key is known for kitchen-mac and you have requested strict checking."}, HostChanged, ""},
		"nobody there":             {result{code: 255, err: "ssh: connect to host 192.0.2.7 port 22: Operation timed out"}, NoAnswer, ""},
		"refused by the gate":      {result{code: -1, err: Barred}, Barred, ""},
	} {
		if state, kind, _ := judge(c.res, mark); state != c.state || kind != c.kind {
			t.Errorf("%s: %s %s, want %s %s", name, state, kind, c.state, c.kind)
		}
	}
}

// The moves of sm-node that a read can cause.
func TestTook(t *testing.T) {
	kept := &Answer{OS: "Debian"}
	for _, c := range []struct{ from, why, state, to, reason string }{
		{"unread", "", Ready, "up", ""}, {"refused", Refused, Ready, "up", ""}, {"old", NoAnswer, ScriptOld, "up", ""},
		{"up", "", NoAnswer, "old", NoAnswer}, {"up", "", NoName, "old", NoAnswer}, {"refused", ScriptGone, NoAnswer, "refused", ScriptGone},
		{"up", "", HostChanged, "refused", HostChanged}, {"up", "", NotHeld, "refused", NotHeld}, {"refused", NotHeld, NoKey, "refused", NotHeld},
		{"up", "", NoKey, "refused", Refused}, {"up", "", BadAnswer, "refused", BadAnswer}, {"up", "", Barred, "refused", Barred},
	} {
		m := &saved{State: c.from, Reason: c.why, AsOf: "before", Answer: kept}
		m.took(c.state, "linux", &Answer{OS: "new"}, "now")
		isGood := c.to == "up"
		if m.State != c.to || m.Reason != c.reason || m.ReadAt != "now" || isGood != (m.AsOf == "now") ||
			c.state != Barred && !isGood && (m.Answer != kept || m.AsOf != "before") || c.state == Barred && m.Answer != nil {
			t.Errorf("%+v: %+v", c, m)
		}
	}
}

func TestTheWordsForAMachine(t *testing.T) {
	for text, want := range map[string]string{"noa@kitchen-mac": "kitchen-mac noa@kitchen-mac", "noa@Kitchen-Mac.example:2222": "kitchen-mac noa@Kitchen-Mac.example:2222",
		"noa@192.0.2.7": "192-0-2-7 noa@192.0.2.7", "noa@[2001:db8::1]:23": "2001-db8-1 noa@[2001:db8::1]:23", "noa@2001:db8::1": "2001-db8-1 noa@2001:db8::1"} {
		a, err := parseTarget(text)
		if err != nil || a.id()+" "+a.String() != want || !config.ValidFleetID(a.id()) {
			t.Errorf("%s: %s %s, %v", text, a.id(), a, err)
		}
		if again, err := parseTarget(a.String()); err != nil || again != a {
			t.Errorf("%s is read as %v the second time, %v", a, again, err)
		}
	}
	for _, text := range []string{"", "kitchen-mac", "@kitchen-mac", "-oProxyCommand=x@kitchen-mac", "noa@", "noa@-oProxyCommand=x", "noa@a b", "noa@host:0", "noa@host:99999", "noa@host:22x", "noa@127.9", "noa@2130706433",
		"noa@x\ny", "noa;id@x", "noa@x;id", "noa@fe80::1%en0", "noa@203。0。113。7", `noa@"x"`} {
		if a, err := parseTarget(text); err == nil {
			t.Errorf("%q is taken as %+v", text, a)
		}
	}
}

// A machine that the settings keep apart is never called: not by its name, not by its address, and not by a name that leads to it.
func TestTheSettingsAreAskedFirst(t *testing.T) {
	cfg, err := config.Load(filepath.Join(noa.Dir(t), "minihost.toml"))
	if err != nil {
		t.Fatal(err)
	}
	noTools := *cfg
	noTools.HostTools = nil
	for name, c := range map[string]struct {
		cfg      *config.Config
		host, ip string
		mayLook  bool
	}{
		"its name":                     {cfg, "work-gateway", "192.0.2.7", false},
		"its address":                  {cfg, "203.0.113.7", "203.0.113.7", false},
		"a name that leads to it":      {cfg, "kitchen-mac", "203.0.113.7", true},
		"the same in the form of IPv6": {cfg, "kitchen-mac", "::ffff:203.0.113.7", true},
		"no list of such machines":     {&noTools, "kitchen-mac", "192.0.2.7", false},
	} {
		hasLooked := false
		e := New(c.cfg, silent{}, t.TempDir())
		e.lookup = func(context.Context, string) ([]netip.Addr, error) {
			hasLooked = true
			return []netip.Addr{netip.MustParseAddr("192.0.2.8"), netip.MustParseAddr(c.ip)}, nil
		}
		asked, err := e.Ask(t.Context(), c.host)
		if err != nil || asked.State != Barred || asked.Code() != 3 || hasLooked != c.mayLook {
			t.Errorf("%s: ask says %+v, %v, looked up: %v", name, asked, err, hasLooked)
		}
		if checked, err := e.Check(t.Context(), "noa@"+c.host); err != nil || checked.State != Barred || checked.Code() != 3 {
			t.Errorf("%s: check says %+v, %v", name, checked, err)
		}
		var out strings.Builder
		if code := e.Add(t.Context(), "noa@"+c.host, "", &out, &out); code != 3 {
			t.Errorf("%s: add ends with %d: %s", name, code, out.String())
		}
		if left, _ := os.ReadDir(filepath.Join(e.Home, ".ssh")); len(left) > 0 {
			t.Errorf("%s: a key was made", name)
		}
	}
	// A name of Tailscale that stands for it, with an address that the settings do not know.
	e := New(cfg, silent{}, t.TempDir())
	e.barred = func() func(netip.Addr) bool {
		return cfg.Barred(map[string][]string{"work-gateway": {"192.0.2.50"}})
	}
	if asked, _ := e.Ask(t.Context(), "192.0.2.50"); asked.State != Barred {
		t.Errorf("an address that Tailscale gives to it: %+v", asked)
	}
}

// A rule can come after a machine was added. Then nothing connects and its last answer is not shown.
func TestAMachineThatIsBarredLater(t *testing.T) {
	cfg, err := config.Load(filepath.Join(noa.Dir(t), "minihost.toml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, onlyKept := range []bool{true, false} {
		e := New(cfg, silent{}, t.TempDir())
		m := &saved{ID: "gw", Name: "Gateway", address: address{"noa", "work-gateway", 22}, Kind: "linux", State: "up", AsOf: e.stamp(), ReadAt: e.stamp(), Answer: &Answer{OS: "Debian"}}
		if err := e.locked(func() error { return e.save(m) }); err != nil {
			t.Fatal(err)
		}
		if got := e.ReadAll(t.Context(), onlyKept).Machines[0]; got.State != "refused" || *got.Reason != Barred || got.OS != "" {
			t.Errorf("only kept %v: %+v", onlyKept, got)
		}
	}
}

func TestAsk(t *testing.T) {
	serve := func(text string) int {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				_, _ = c.Write([]byte(text))
				_ = c.Close()
			}
		}()
		return l.Addr().(*net.TCPAddr).Port
	}
	closed, _ := net.Listen("tcp", "127.0.0.1:0")
	nobody := closed.Addr().(*net.TCPAddr).Port
	closed.Close()
	e := New(config.BuiltIn("noa"), silent{}, t.TempDir())
	e.lookup = func(_ context.Context, host string) ([]netip.Addr, error) {
		if host == "nobody" {
			return nil, &net.DNSError{IsNotFound: true}
		}
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
	}
	for name, c := range map[string]struct {
		host        string
		port        int
		state, kind string
		code        int
	}{
		"Ubuntu":             {"box", serve("SSH-2.0-OpenSSH_9.6p1 Ubuntu-3ubuntu13\r\n"), "known", "linux", 0},
		"lines before it":    {"box", serve("hello\r\nSSH-2.0-OpenSSH_9.2p1 Debian-2\r\n"), "known", "linux", 0},
		"only OpenSSH":       {"box", serve("SSH-2.0-OpenSSH_10.0\r\n"), "known", "", 0},
		"Windows":            {"box", serve("SSH-2.0-OpenSSH_for_Windows_9.5\r\n"), "other", "", 1},
		"another server":     {"box", serve("SSH-2.0-dropbear\r\n"), "other", "", 1},
		"no SSH":             {"box", serve("220 mail\r\n"), "no_ssh", "", 1},
		"nobody on the port": {"box", nobody, "no_ssh", "", 1},
		"no name":            {"nobody", 22, NoName, "", 1},
	} {
		got, err := e.Ask(t.Context(), c.host+":"+strconv.Itoa(c.port))
		if err != nil || got.State != c.state || got.Kind != c.kind || got.Code() != c.code || got.Text == "" {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	if left, _ := os.ReadDir(e.Home); len(left) > 0 {
		t.Errorf("ask wrote %v", left)
	}
}

// The strict words of each read. gate.Cmd holds the rest.
func TestTheWordsForSSH(t *testing.T) {
	e := New(config.BuiltIn("noa"), silent{}, "/Users/noa")
	args := e.readArgs("kitchen-mac", address{"noa", "kitchen-mac", 2222}, netip.MustParseAddr("192.0.2.7"), "minihost-0011")
	line := strings.Join(args, " ")
	for _, want := range []string{"-F none -T", "GlobalKnownHostsFile=/dev/null", "ForwardAgent=no", "ClearAllForwardings=yes", "ProxyCommand=none", "ControlMaster=no", "ControlPath=none", "PermitLocalCommand=no",
		`UserKnownHostsFile="/Users/noa/.local/state/minihost/added/kitchen-mac.hosts"`, "Port=2222", "-l noa -o BatchMode=yes -o IdentitiesOnly=yes",
		`IdentityFile="/Users/noa/.ssh/minihost_kitchen-mac"`, "IdentityAgent=none", "PreferredAuthentications=publickey", "StrictHostKeyChecking=yes", "ConnectTimeout=3", " -- 192.0.2.7 echo minihost-0011"} {
		if !strings.Contains(line, want) {
			t.Errorf("%q is not in %s", want, line)
		}
	}
	if err := gate.Cmd(t.Context(), e.Cfg, e.Run, sshBin, args...); err != nil {
		t.Error(err)
	}
}

func TestTheListOfMachines(t *testing.T) {
	e := New(config.BuiltIn("noa"), silent{}, t.TempDir())
	one := &saved{ID: "kitchen-mac", Name: "Kitchen Mac", address: address{"noa", "kitchen-mac", 22}, Kind: "mac", State: "up"}
	if err := e.locked(func() error { return e.save(one) }); err != nil {
		t.Fatal(err)
	}
	for file, text := range map[string]string{"broken": "{", "other-id": `{"schema_version":1,"id":"x","kind":"mac","user":"noa","host":"x","port":22}`,
		"bad-host": `{"schema_version":1,"id":"bad-host","kind":"mac","user":"noa","host":"-oProxyCommand=x","port":22}`} {
		write(t, filepath.Join(e.dir(), file+".json"), text)
	}
	list, errs := e.all()
	if len(list) != 1 || len(errs) != 3 || e.load("../x") != nil {
		t.Errorf("%v %v", list, errs)
	}
	if id := e.newID(address{"noa", "kitchen-mac.example", 22}); id != "kitchen-mac-2" {
		t.Errorf("another machine gets the id %s", id)
	}
	var out strings.Builder
	if code := e.Add(t.Context(), "eli@kitchen-mac", "", &out, &out); code != 3 || !strings.Contains(out.String(), "in the list already") {
		t.Errorf("the same machine twice: %d %s", code, out.String())
	}
	// It was forgotten while it was read: the answer must not bring it back.
	if _, err := e.Forget("kitchen-mac"); err != nil {
		t.Fatal(err)
	}
	if err := e.saveAnswer(one); err != nil || e.load("kitchen-mac") != nil {
		t.Errorf("the machine is back, %v", err)
	}
	b, _ := json.Marshal(Added{SchemaVersion: 1, Machines: []Machine{one.shown()}, Errors: []string{}})
	for _, want := range []string{`"reason":null`, `"read_at":null`, `"disks":[]`, `"jobs":[]`, `"apps":[]`, `"gaps":[]`, `"errors":[]`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("%s is not in %s", want, b)
		}
	}
	if strings.Contains(string(b), `"machine"`) || !slices.Contains(errs, "the file broken.json in ~/.local/state/minihost/added cannot be used") {
		t.Errorf("%s %v", b, errs)
	}
}

// The sample that the app reads in its tests is what these types write. MINIHOST_WRITE_SAMPLES=1 writes it again.
func TestTheSampleForTheApp(t *testing.T) {
	const gb = int64(1) << 30
	at := time.Date(2026, 12, 27, 9, 30, 0, 0, time.UTC).Format(time.RFC3339)
	macPort := newGap("Ports of the system and of other users", "Only an administrator can see which program opened them.")
	air := (&saved{ID: "noas-air", Name: "Noa's MacBook Air", address: address{"noa", "noas-air", 22}, Kind: "mac", State: "up", ReadAt: at, AsOf: at, Answer: &Answer{
		OS:      "macOS 27.2",
		Numbers: &Numbers{CPUPct: ptr(9.0), MemoryUsed: ptr(6 * gb), MemoryTotal: ptr(16 * gb), UptimeS: ptr(int64(345600)), DiskUsedPct: ptr(52), Cores: ptr(8)},
		Disks:   []Disk{{"/", 52}},
		Jobs:    []Job{{ID: "user:com.noa.photo-sync", Name: "com.noa.photo-sync", State: "ok", LastExitCode: ptr(0)}},
		Apps: []App{{ID: "app:storefront", Name: "storefront", Kind: "dev", CPUPct: ptr(1.2), Memory: 6 * gb / 10, Processes: []Process{{PID: 812, Name: "node", CPUPct: ptr(1.2), Memory: 6 * gb / 10}},
			Ports: []Port{{3000, "local", "127.0.0.1"}}, Jobs: []string{}, Sites: []string{}, Guesses: []string{"name"}}},
		Gaps: []Gap{macPort},
	}}).shown()
	osaka := (&saved{ID: "osaka", Name: "Osaka", address: address{"noa", "osaka", 22}, Kind: "linux", State: "up", ReadAt: at, AsOf: at, Answer: &Answer{
		OS:      "Debian GNU/Linux 13 (trixie)",
		Numbers: &Numbers{CPUPct: ptr(4.0), MemoryUsed: ptr(12 * gb / 10), MemoryTotal: ptr(4 * gb), UptimeS: ptr(int64(2592000)), DiskUsedPct: ptr(38), Cores: ptr(2)},
		Disks:   []Disk{{"/", 38}},
		Jobs:    []Job{{ID: "system:backup-receiver.service", Name: "backup-receiver.service", State: "running"}},
		Apps: []App{{ID: "app:backup-receiver.service", Name: "backup-receiver", Kind: "service", CPUPct: ptr(0.3), Memory: gb / 8, Processes: []Process{{PID: 640, Name: "backup-receiver", CPUPct: ptr(0.3), Memory: gb / 8}},
			Ports: []Port{{8022, "home", "0.0.0.0"}}, Jobs: []string{"system:backup-receiver.service"}, Sites: []string{}, Guesses: []string{}}},
	}}).shown()
	b, err := json.MarshalIndent(Added{SchemaVersion: 1, At: at, Machines: []Machine{air, osaka}, Errors: []string{}}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	const file = "../../app/Tests/MiniHostCoreTests/Fixtures/added-tool.json"
	if os.Getenv("MINIHOST_WRITE_SAMPLES") == "1" {
		if err := os.WriteFile(file, append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if read(t, file) != string(b)+"\n" {
		t.Error("the sample is not what these types write")
	}
}

func newGap(what, why string) Gap { return Gap{What: what, Why: why} }
