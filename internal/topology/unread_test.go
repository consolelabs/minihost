package topology

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/testenv"
)

const barredPeer = `{"BackendState":"Running","Self":{"DNSName":"noa-mini.noa-home.ts.net."},"Peer":{"p1":{"HostName":"lab","DNSName":"work-gateway.noa-other.ts.net.","TailscaleIPs":["198.51.100.77"]}}}`

// The map says what it did not read, and keeps no rule on the word of a client that gave no answer.
func TestTheMapSaysThatTailscaleWasNotRead(t *testing.T) {
	quit := probe.CmdResult{ExitCode: 1, Stderr: "failed to connect to local Tailscale service; is Tailscale running?"}
	gui, missing := probe.CmdResult{Stdout: testenv.GUILine}, probe.CmdResult{ExitCode: 2, Err: os.ErrNotExist}
	for what, c := range map[string]struct {
		part        string
		res         probe.CmdResult
		noSettings  bool
		rule, error string
	}{
		"all was read":                          {"nothing", gui, false, "ok", ""},
		"the app answers as an app":             {"Tailscale status", gui, false, "ok", "tailscale app status failed: no JSON in its answer"},
		"the service answers no JSON":           {"tailscaled.socket status", gui, false, "not_read", "tailscale brew status failed: no JSON in its answer"},
		"the service does not run":              {"tailscaled.socket status", quit, false, "not_read", "tailscale brew status failed: exit code 1"},
		"half an answer":                        {"tailscaled.socket status", probe.CmdResult{Stdout: `{"BackendState":"Running","Self":{"DNSName":"noa-mini.noa-home.ts.net."},"Peer":7}`}, false, "not_read", "tailscale brew status failed: no JSON in its answer"},
		"the service is stopped":                {"tailscaled.socket status", probe.CmdResult{Stdout: `{"BackendState":"Stopped","Self":{"DNSName":"noa-mini.noa-home.ts.net."}}`}, false, "not_read", ""},
		"the service is signed out":             {"tailscaled.socket status", probe.CmdResult{Stdout: `{"BackendState":"NeedsLogin","Self":{}}`}, false, "not_read", ""},
		"a barred peer, and exit code 1":        {"tailscaled.socket status", probe.CmdResult{ExitCode: 1, Stdout: barredPeer}, false, "violated", "tailscale brew status failed: exit code 1"},
		"a barred peer, and an odd field":       {"tailscaled.socket status", probe.CmdResult{Stdout: strings.Replace(barredPeer, `{"HostName"`, `{"Online":"yes","HostName"`, 1)}, false, "violated", "tailscale brew status failed: no JSON in its answer"},
		"no routing table":                      {"netstat -rn", probe.CmdResult{ExitCode: 1}, false, "not_read", "netstat probe failed: exit code 1"},
		"without settings, it does not run":     {"tailscaled.socket status", quit, true, "not_read", ""},
		"without settings, nobody installed it": {"Tailscale status", missing, true, "ok", ""},
	} {
		t.Run(what, func(t *testing.T) {
			f, cfg := healthyFake(t, "/repo", "/home/user", "/state"), testCfg(t)
			good := f.cmds
			f.cmds = func(n string, a []string) probe.CmdResult {
				if strings.Contains(n+" "+strings.Join(a, " "), c.part) {
					return c.res
				}
				return good(n, a)
			}
			cfg.NoSettings = c.noSettings
			rep, _, err := CollectTopology(context.Background(), cfg, Options{Runner: f, RepoRoot: "/repo", Home: "/home/user", StateDir: "/state"})
			if err != nil {
				t.Fatal(err)
			}
			if got := rep.IsolationRules[0]; got.Status != c.rule {
				t.Errorf("the rule is %s (%s), want %s", got.Status, got.Reason, c.rule)
			}
			if all := strings.Join(rep.Errors, "\n"); !strings.Contains(all, c.error) || c.error == "" && strings.Contains(all, "tailscale") {
				t.Errorf("errors %q, want %q", all, c.error)
			}
			var buf bytes.Buffer
			RenderASCII(&buf, rep, true)
			if strings.Contains(buf.String(), ": not read (") != (c.rule == "not_read") {
				t.Errorf("the rule is %s, and the text says\n%s", c.rule, buf.String())
			}
		})
	}
}
