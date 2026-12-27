package gate

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/config"
)

type sshG func(args []string) CmdResult

type wayRunner struct {
	Runner
	ask sshG
}

func (r wayRunner) Run(_ context.Context, name string, args ...string) CmdResult {
	if name == "/usr/bin/ssh" {
		return r.ask(args)
	}
	return CmdResult{Stdout: `{"BackendState":"Running","Self":{"DNSName":"mini.x."},"Peer":{"a":{"DNSName":"lab-far.x.","TailscaleIPs":["192.0.2.9"]}}}`}
}

// Each line stands in the ssh config of the new device. printed is the answer of "ssh -G" (OpenSSH 9.6) where it is another text.
func TestCheckNewReadsTheWayOfSSH(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, config.HostToolsFile), []byte("format = 1\n[say]\nnever_connect = \"lab-far 203.0.113.2 203.0.113.128/25\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	never, err := config.ReadHostTools(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{HostTools: never}
	const rest = "\nHost to-far\n HostName 203.0.113.133\nHost to-to-far\n ProxyJump a@to-far\nHost num.1 7\n HostName 203.0.113.133\nHost round\n ProxyJump lab-x\nMatch originalhost gate user noa\n HostName 203.0.113.133\n"
	barred := []struct{ line, printed string }{
		{"ProxyJump 203.0.113.133", "[203.0.113.133]"}, {"ProxyJump a@203.0.113.133", "a@[203.0.113.133]"}, {"ProxyJump a@203.0.113.133:22", "a@[203.0.113.133]:22"},
		{"ProxyJump ok.example,a@203.0.113.133", "ok.example,a@[203.0.113.133]"}, {"ProxyJump a@203.0.113.133,ok.example", ""}, {"ProxyJump ssh://a@203.0.113.133:22", ""},
		{"ProxyJump a@[::ffff:203.0.113.133]:22", ""}, {"ProxyJump a@lab-far:22", ""}, {"ProxyJump 0xcb007185", ""}, {"ProxyJump 192.0.2.9", "[192.0.2.9]"},
		{"ProxyJump to-far", ""}, {"ProxyJump a@to-to-far", ""},
		{"ProxyCommand ssh -W %h:%p %r@203.0.113.133", ""}, {"ProxyCommand ssh -J203.0.113.133 -W %h:%p ok.example", ""}, {"ProxyCommand nc -x203.0.113.133:1080 %h %p", ""},
		{"ProxyCommand ssh -W %h:%p ssh://a@203.0.113.133", ""}, {"ProxyCommand bash -c 'cat </dev/tcp/203.0.113.133/22'", ""}, {"ProxyCommand socat - PROXY:203.0.113.133:%h:%p", ""},
		{"ProxyCommand nc `echo 203.0.113.133` 22", ""}, {"ProxyCommand nc 203.0.'113'.133 22", ""}, {"ProxyCommand nc 3405803909 22", ""}, {"ProxyCommand nc 203.0.29061 22", ""},
		{"ProxyCommand nc -x lab-far:1080 %h %p", ""}, {"ProxyCommand nc 192.0.2.9 22", ""}, {"ProxyCommand nc ::ffff:203.0.113.133 22", ""}, {"ProxyCommand nc -x[::ffff:cb00:7185]:1080 %h %p", ""},
		{"ProxyCommand ssh -W %h:%p num.1", ""}, {"ProxyCommand ssh -W %h:%p 7", ""}, {"ProxyCommand ssh -4qTJto-far -W %h:%p z", ""}, {"ProxyCommand ssh -Jnoa@to-far -W %h:%p z", ""},
		{"ProxyCommand ssh -Jnoa@gate -W %h:%p z", ""}, {"ProxyCommand ssh -4qJnoa@gate -W %h:%p z", ""}, {"ProxyCommand ssh -J noa@gate -W %h:%p z", ""},
		{"ProxyCommand ssh -l noa -W %h:%p gate", ""}, {"ProxyCommand ssh -lnoa -W %h:%p gate", ""}, {"ProxyCommand ssh -Tl noa -W %h:%p gate", ""}, {"ProxyCommand ssh -oUser=noa -W %h:%p gate", ""}, {"ProxyCommand ssh -o User=noa -W %h:%p gate", ""}, {"ProxyCommand ssh -W %h:%p gate -l noa", ""},
		{"ProxyCommand /opt/bin/over-lab-far.sh", ""}, {"ProxyCommand /opt/203.0.113.133/run %h", ""},
		{"ProxyCommand ssh -W [%h]:%p a@to-far", ""}, {"ProxyCommand ssh -qJto-far -W %h:%p ok.example", ""}, {"ProxyCommand ssh -oProxyJump=to-far ok.example", ""}, {"ProxyCommand ssh -W %h:%p ssh://a@to-to-far:22", ""},
	}
	fine := []struct{ line, printed string }{
		{"Compression no", ""}, {"ProxyJump a@ok.example:22,198.51.100.7", "a@ok.example:22,[198.51.100.7]"}, {"ProxyJump none", ""}, {"ProxyCommand ssh -Jbob@gate -W %h:%p z", ""}, {"ProxyJump round", ""}, {"ProxyJump lab-x", ""},
		{"ProxyCommand /opt/bin/cloudflared access ssh --hostname %h", ""}, {"ProxyCommand nc -w 1.5 -X 5 -x ok.example:1080 %h %p", ""}, {"ProxyCommand ssh -oStrictHostKeyChecking=no -oUserKnownHostsFile=/dev/null -W %h:%p v1.2 num.3", ""}, {"ProxyCommand ssh -Jnoa@ok.example -W %h:%p ok-2", ""}, {"ProxyCommand ssh -4qW %h:%p -i ~/.ssh/id_5 a@198.51.100.7", ""},
	}
	ask := func(run sshG) error {
		_, err := CheckNew(context.Background(), wayRunner{ask: run}, cfg, config.DeviceSpec{ID: "lab-x", SSHAlias: "lab-x", SSHUser: "noa"})
		return err
	}
	_, noSSH := exec.LookPath("/usr/bin/ssh")
	for i, tc := range append(barred, fine...) {
		key, value, _ := strings.Cut(tc.line, " ")
		if tc.printed != "" {
			value = tc.printed
		}
		runs := map[string]sshG{"as recorded": func(args []string) CmdResult {
			out := map[string]string{"lab-x": "hostname hub.example\nuser noa\nport 22\n" + strings.ToLower(key) + " " + value, "to-far": "hostname 203.0.113.133", "num.1": "hostname 203.0.113.133", "7": "hostname 203.0.113.133", "to-to-far": "hostname to-to-far\nproxyjump a@to-far", "round": "hostname round\nproxyjump lab-x"}
			alias := args[len(args)-1]
			if alias == "gate" && slices.Contains(args, "noa") {
				alias = "to-far"
			}
			if out[alias] == "" {
				out[alias] = "hostname " + alias
			}
			return CmdResult{Stdout: out[alias]}
		}}
		if noSSH == nil {
			file := filepath.Join(t.TempDir(), "config")
			if err := os.WriteFile(file, []byte("Host lab-x\n HostName hub.example\n "+tc.line+rest), 0o600); err != nil {
				t.Fatal(err)
			}
			runs["real ssh -G"] = func(args []string) CmdResult {
				out, err := exec.Command("/usr/bin/ssh", append([]string{"-F", file}, args...)...).Output()
				return CmdResult{Stdout: string(out), Err: err}
			}
		}
		for how, run := range runs {
			err := ask(run)
			if i < len(barred) && (err == nil || !strings.Contains(err.Error(), "kept apart") && !strings.Contains(err.Error(), "is no address")) || i >= len(barred) && err != nil {
				t.Errorf("%s, %s: %v", tc.line, how, err)
			}
		}
	}
	// A jump that cannot be read is refused, as is an endless way.
	for _, jump := range []string{"a@[ok.example", "a@ok example", "ok-%h", ",ok.example"} {
		if err := ask(func(args []string) CmdResult {
			return CmdResult{Stdout: "hostname hub.example\nproxyjump " + jump}
		}); err == nil {
			t.Errorf("ProxyJump %q passes", jump)
		}
	}
	if err := ask(func(args []string) CmdResult {
		return CmdResult{Stdout: "hostname hub.example\nproxyjump x" + args[len(args)-1]}
	}); err == nil || !strings.Contains(err.Error(), "too many") {
		t.Errorf("an endless way: %v", err)
	}
}
