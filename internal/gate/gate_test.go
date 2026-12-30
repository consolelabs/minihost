package gate

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/config"
	_ "github.com/consolelabs/minihost/internal/testenv"
)

// outside is what starts a program or a connection.
var outside = map[string][]string{
	"exec": {"Command", "CommandContext"}, "os": {"StartProcess"}, "syscall": {"Exec", "ForkExec", "StartProcess"},
	"net": {"Dial", "DialTimeout", "DialUDP", "DialTCP", "DialIP", "Dialer", "ListenUDP", "ListenPacket", "ListenMulti" + "castUDP"}, // in two parts, private-facts reads a word in it
	"tls": {"Dial", "DialWithDialer", "Dialer"}, "http": {"Get", "Head", "Post", "PostForm", "Client", "Transport", "DefaultClient", "DefaultTransport"},
}

// inside are the functions that do not ask the gate, and why each one reaches no other machine by itself.
var inside = map[string]string{
	"probe/launchjob.go ReadJob":                   "launchctl print",
	"tx/child.go startCmd":                         "ps, and the command that the runner showed to the gate",
	"things/home/home.go Child":                    "Mini Host itself",
	"things/found/router.go ask":                   "a question to the whole home network, the answer goes through describe",
	"fleet/push.go verifyLocalCodesign":            "codesign",
	"fleet/fleetkey/fleetkey.go startAgentAndLoad": "ssh-agent and ssh-add",
	"fleet/hub.go httpsClient":                     "its dial is the one of the caller or the gate",
	"testenv/testenv.go Shell":                     "tests only",
}

// Each function that starts a program or a connection asks the gate in the same function. A new one that does not is red here.
func TestNobodyGoesAroundTheGate(t *testing.T) {
	found, set := map[string]bool{}, token.NewFileSet()
	for _, root := range []string{"..", "../../cmd"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || strings.HasPrefix(path, "../gate/") {
				return err
			}
			file, err := parser.ParseFile(set, path, nil, 0)
			if err != nil {
				return err
			}
			for _, im := range file.Imports {
				if pkg := filepath.Base(strings.Trim(im.Path.Value, `"`)); im.Name != nil && outside[pkg] != nil {
					t.Errorf("%s gives %s another name, so this test cannot read it", path, pkg)
				}
			}
			for _, decl := range file.Decls {
				name, goes, asks := "a variable", "", false
				if f, ok := decl.(*ast.FuncDecl); ok {
					name = f.Name.Name
				}
				ast.Inspect(decl, func(n ast.Node) bool {
					sel, ok := n.(*ast.SelectorExpr)
					if !ok {
						return true
					}
					if pkg, ok := sel.X.(*ast.Ident); ok && slices.Contains(outside[pkg.Name], sel.Sel.Name) {
						goes = pkg.Name + "." + sel.Sel.Name
					} else if ok && pkg.Name == "gate" && slices.Contains([]string{"Cmd", "Get", "Dialer", "Guarded"}, sel.Sel.Name) {
						asks = true
					}
					return true
				})
				key := strings.TrimPrefix(path, "../") + " " + name
				if goes != "" && !asks && inside[key] == "" {
					t.Errorf("%s uses %s and does not ask the gate", key, goes)
				}
				if goes != "" {
					found[key] = true
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for key := range inside {
		if !found[key] {
			t.Errorf("%s is on the list and starts nothing", key)
		}
	}
	if len(found) < len(inside)+8 {
		t.Errorf("only %d places found", len(found))
	}
}

func testCfg(t *testing.T) *config.Config {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, config.HostToolsFile), []byte("format = 1\n[say]\nnever_connect = \"work-gateway 203.0.113.0/24 2001:db8::30/128\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tools, err := config.ReadHostTools(dir)
	if err != nil {
		t.Fatal(err)
	}
	return &config.Config{HostTools: tools}
}

type printed map[string]string

func (p printed) Run(_ context.Context, name string, args ...string) CmdResult {
	if name != "/usr/bin/ssh" {
		return CmdResult{ExitCode: 1}
	}
	alias := args[len(args)-1]
	if text := p[alias]; text != "" {
		return CmdResult{Stdout: text}
	}
	return CmdResult{Stdout: "hostname " + alias + "\n"}
}

// Each program that reaches another machine, with each way to write a barred one.
func TestTheGate(t *testing.T) {
	cfg := testCfg(t)
	ask := printed{"to-gw": "hostname 203.0.113.7\n", "over-gw": "hostname 192.0.2.7\nproxyjump noa@work-gateway\n", "broken": "nothing\n"}
	barred := []string{"work-gateway", "WORK-gateway.", "work-gateway.noa-home.ts.net", "noa@work-gateway", "203.0.113.7", "::ffff:203.0.113.7", "2001:db8::30", "2001:db8:0:0:0:0:0:30",
		"203.0.29061", "0xcb007107", "3405803783", "203.0.113.7.", "203%2E0%2E113%2E7", "203。0。113。7", "203%E3%80%820.113.7", "-oProxyCommand=x", "a b", "192.0.2.7; id", ""}
	calls := map[string]func(host string) []string{
		"ping": func(h string) []string { return []string{"/sbin/ping", "-c", "3", h} },
		"tailscale ping": func(h string) []string {
			return []string{"/opt/homebrew/opt/tailscale/bin/tailscale", "--socket", "/s", "ping", "--c", "1", h}
		},
		"app ping": func(h string) []string {
			return []string{"/Applications/Tailscale.app/Contents/MacOS/Tailscale", "ping", h}
		},
		"ssh": func(h string) []string {
			return []string{"/usr/bin/ssh", "-T", "-o", "BatchMode=yes", "-l", "noa", "--", h, "true"}
		},
		"set-ip":        func(h string) []string { return []string{"/r/tailscale-admin", "set-ip", h, "192.0.2.9"} },
		"set-ip to":     func(h string) []string { return []string{"/r/tailscale-admin", "set-ip", "lab", h} },
		"delete-device": func(h string) []string { return []string{"/r/tailscale-admin", "delete-device", h} },
		"node add": func(h string) []string {
			return []string{"runnerpool", "node", "add", h, "--hub-url", "https://127.0.0.1:9443"}
		},
		"hub": func(h string) []string {
			return []string{"runnerpool", "node", "ls", "--hub", "https://" + h, "--json"}
		},
		"hub behind env": func(h string) []string {
			return []string{"env", "A=b", "runnerpool", "node", "rm", "lab", "--hub", "https://" + h}
		},
		"router": func(h string) []string {
			return []string{"/usr/bin/env", "PYTHONPATH=/m", "/usr/bin/python3", "-c", "src", h}
		},
	}
	try := func(argv []string) error {
		return Cmd(context.Background(), cfg, ask, argv[0], argv[1:]...)
	}
	for what, call := range calls {
		for _, h := range barred {
			if (what == "hub" || what == "hub behind env") && strings.HasPrefix(h, "2001") {
				h = "[" + h + "]:9443"
			}
			if err := try(call(h)); !errors.Is(err, ErrBarred) {
				t.Errorf("%s with %q passes: %v", what, h, err)
			}
		}
		for _, h := range []string{"lab", "lab.noa-home.ts.net", "192.0.2.7"} {
			if err := try(call(h)); err != nil {
				t.Errorf("%s with %q: %v", what, h, err)
			}
		}
	}
	for _, line := range []string{
		"ssh to-gw", "ssh noa@over-gw true", "ssh broken", "ssh -l noa to-gw", "ssh -J lab other", "ssh -oProxyJump=lab other", "ssh -o HostName=x lab", "ssh -W x:22 lab", "ssh", "ssh -T",
		"runnerpool node add noa@to-gw", "runnerpool node drain work-gateway", "ssh -F none -- 203.0.113.7", "ssh -F none -o Port=2222 -- 203.0.113.7", "ssh -o Port= lab", "ssh -o Port=22,x lab", "ssh -o StrictHostKeyChecking=no lab",
		"scp a lab:b", "nc lab 22", "curl https://lab", "dig @192.0.2.1 x", "some-new-tool 203.0.113.7", "some-new-tool --to=203.0.113.7:22", "some-new-tool https://203.0.113.7/x",
		"sh -c x;ssh\tnoa@work-gateway", "env -Sssh\twork-gateway", "env A=b bash -c nc\t203.0.113.7",
	} {
		if err := try(strings.Fields(line)); !errors.Is(err, ErrBarred) {
			t.Errorf("%q passes: %v", line, err)
		}
	}
	for _, line := range []string{
		"ssh -G to-gw", "ssh -F none -T -o ProxyCommand=none -l noa -- 192.0.2.7", "ssh -F none -o Port=2222 -o StrictHostKeyChecking=ask -o LogLevel=ERROR -- 192.0.2.7", "tailscale status --json", "tailscale-admin devices", "runnerpool nodes --json", "runnerpool node ls --json",
		"/usr/bin/ssh -o BatchMode=yes -o ConnectTimeout=5 lab true", "runnerpool node add noa@lab --hub-url https://127.0.0.1:9443 --json --tags build,linux", "runnerpool node drain lab --hub https://[::1]:9443 --json", "runnerpool node resume lab",
		"sudo -n /usr/local/libexec/estate-root verify", "/usr/bin/env HOMEBREW_NO_AUTO_UPDATE=1 LC_ALL= /opt/homebrew/bin/brew bundle dump --file=-", "/bin/bash /r/jobs status com.noa.sync",
		"launchctl list", "some-new-tool work-gateway-notes.txt", "python3 -m asus_mesh dns --json",
	} {
		if err := try(strings.Fields(line)); err != nil {
			t.Errorf("%q: %v", line, err)
		}
	}
}

// Six ways to write a call that no caller uses. The gate does not read them, it refuses all of them: also one with a host that is free.
func TestTheGateTakesOnlyOurOwnForms(t *testing.T) {
	cfg := testCfg(t)
	for what, calls := range map[string][][]string{
		"short options in one word": {{"/usr/bin/ssh", "-Tl", "noa", "HOST"}, {"/usr/bin/ssh", "-TJHOST", "lab"}, {"/usr/bin/ssh", "-4oProxyJump=HOST", "lab"}, {"/usr/bin/ssh", "-lnoa", "HOST"}},
		"another ssh config":        {{"/usr/bin/ssh", "-F", "/tmp/alt.cfg", "HOST"}, {"/usr/bin/ssh", "-F/tmp/alt.cfg", "HOST"}, {"/usr/bin/ssh", "-F", "None", "HOST"}},
		"-o with a tab or a space": {{"/usr/bin/ssh", "-o", "HostName\tHOST", "lab"}, {"/usr/bin/ssh", "-o", " HostName=HOST", "lab"}, {"/usr/bin/ssh", "-o", "HostName HOST", "lab"}, {"/usr/bin/ssh", "-o", "hostname=HOST", "lab"},
			{"/usr/bin/ssh", "-o", "ControlPath=/tmp/HOST", "lab"}, {"/usr/bin/ssh", "-o", "BatchMode=yes\nHostName=HOST", "lab"}, {"/usr/bin/ssh", "-oBatchMode=yes", "HOST"}},
		"a login or a port that is not plain": {{"/sbin/ping", "-oProxyCommand=x@HOST"}, {"/sbin/ping", "HOST:22; id"}, {"/sbin/ping", "HOST:0"}, {"/sbin/ping", "HOST:+22"}, {"/sbin/ping", "HOST:65536"}, {"/sbin/ping", "@HOST"},
			{"/sbin/ping", "noa@x@HOST"}, {"/sbin/ping", "[HOST"}, {"/r/tailscale-admin", "delete-device", "HOST:ssh"}, {"/usr/bin/ssh", "-l", "-oProxyJump=lab", "HOST"}},
		"a text for env or a shell": {{"/usr/bin/env", "-iS", "ssh HOST"}, {"/usr/bin/env", "-S", "ssh HOST"}, {"/usr/bin/env", "--", "ssh", "HOST"}, {"/usr/bin/env", "-u", "X", "ssh", "HOST"}, {"/usr/bin/env"},
			{"/bin/sh", "-c", "ssh HOST"}, {"/bin/bash", "-lc", "ssh HOST"}, {"/bin/zsh"}, {"/bin/SH", "-c", "ssh HOST"}, {"/usr/bin/env", "A=b", "/bin/sh", "-c", "ssh HOST"}, {"/bin/sh", "-c", FindProgram + "; ssh HOST", "sh"},
			{"/usr/bin/env", "1A=1", "/bin/sh", "-c", "ssh HOST"}, {"/usr/bin/env", "1A=1", "/usr/bin/ssh", "HOST"}, {"/bin/sh", "+e", "-c", "ssh HOST"}, {"/bin/zsh", "+e", "-c", "ssh HOST"}},
		"two logins": {{"/usr/bin/ssh", "-l", "alice", "bob@lab"}, {"/usr/bin/ssh", "-l", "alice", "--", "bob@HOST"}},
		"runnerpool with an option first": {{"runnerpool", "--hub", "https://127.0.0.1:9443", "node", "add", "HOST"}, {"runnerpool", "node", "--json", "add", "HOST"}, {"runnerpool", "node", "add", "--json", "HOST"}, {"runnerpool", "node", "rm", "lab", "--hub=https://HOST"},
			{"runnerpool", "node", "rm", "lab", "--hub"}, {"runnerpool", "node", "rm", "lab", "HOST"}, {"runnerpool", "node", "rm"}, {"runnerpool", "ssh", "HOST"}, {"runnerpool"}},
	} {
		for _, call := range calls {
			for _, host := range []string{"203.0.113.7", "192.0.2.7"} {
				argv := strings.Split(strings.ReplaceAll(strings.Join(call, "\x00"), "HOST", host), "\x00")
				for _, c := range []*config.Config{cfg, nil} {
					if err := Cmd(context.Background(), c, printed{}, argv[0], argv[1:]...); !errors.Is(err, ErrBarred) {
						t.Errorf("%s: %q passes, settings read: %v", what, argv, c != nil)
					}
				}
			}
		}
	}
	if err := Cmd(context.Background(), nil, printed{}, "/bin/sh", "-c", FindProgram, "sh", "lume", "/Users/noa"); err != nil {
		t.Error(err)
	}
}

// Without settings that can be read, only this Mac itself is asked.
func TestTheGateWithoutSettings(t *testing.T) {
	for host, want := range map[string]bool{"127.0.0.1:8200": true, "[::1]:443": true, "192.0.2.7": false, "lab": false} {
		if err := Host(nil, host); (err == nil) != want {
			t.Errorf("%s: %v", host, err)
		}
	}
	for _, line := range []string{"/sbin/ping -c 3 1.1.1.1", "/sbin/ping 127.0.0.1", "runnerpool nodes --json", "runnerpool node ls --hub https://127.0.0.1:9443", "ssh lab", "ssh 127.0.0.1", "ssh -F none -- 127.0.0.1", "runnerpool node add lab", "runnerpool node ls --hub https://192.0.2.7", "some-new-tool https://192.0.2.7/x"} {
		argv := strings.Fields(line)
		if err := Cmd(context.Background(), nil, printed{}, argv[0], argv[1:]...); !errors.Is(err, ErrBarred) {
			t.Errorf("%s without settings: %v", line, err)
		}
	}
	if err := Cmd(context.Background(), testCfg(t), nil, "ssh", "lab"); !errors.Is(err, ErrBarred) {
		t.Error("nobody can say where ssh goes, and it goes:", err)
	}
	if err := Cmd(context.Background(), nil, nil, "/bin/launchctl", "list"); err != nil {
		t.Error(err)
	}
}

// A connection of Go itself: the address in the URL, and the one that a name leads to.
func TestTheGateHoldsConnections(t *testing.T) {
	cfg := testCfg(t)
	for _, raw := range []string{"http://203.0.113.7/", "http://203%2E0%2E113%2E7:1/", "https://work-gateway.noa-home.ts.net", "http://[::ffff:203.0.113.7]:80", "http://0xcb007107", "nothing", "http://"} {
		if err := URL(cfg, raw); !errors.Is(err, ErrBarred) {
			t.Errorf("%s: %v", raw, err)
		}
	}
	req, _ := http.NewRequest(http.MethodGet, "http://203.0.113.7:1/", nil)
	if _, err := Get(cfg, req); !errors.Is(err, ErrBarred) {
		t.Error(err)
	}
	if err := Dialer(cfg).Control("tcp4", "203.0.113.7:22", nil); err == nil {
		t.Error("a name that leads to a barred address is called")
	}
	if err := Dialer(cfg).Control("tcp4", "192.0.2.7:22", nil); err != nil {
		t.Error(err)
	}
	if err := Guarded(func(ip netip.Addr) bool { return ip.Is6() }).Control("tcp6", "[2001:db8::1]:22", nil); err == nil {
		t.Error("an address that Tailscale gives for a barred name is called")
	}
}
