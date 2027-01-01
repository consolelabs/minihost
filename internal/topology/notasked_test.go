package topology

import (
	"bytes"
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/testenv"
)

// Only Tailscale can tie an address of the map to a machine of never_connect. A client that was not read could have done it, so nobody asks
// a machine that no other client lists, and the map says that it was not read.
func TestTheMapAsksNobodyThatOnlyTailscaleCouldBar(t *testing.T) {
	const (
		self    = `{"BackendState":"Running","Self":{"DNSName":"noa-mini.noa-home.ts.net."},"Peer":{`
		lab     = `"a":{"HostName":"lab","DNSName":"lab.noa-home.ts.net.","TailscaleIPs":["198.51.100.77"],"Online":`
		another = `"b":{"HostName":"lab","DNSName":"lab.noa-home.ts.net.","TailscaleIPs":["198.51.100.78"]}`
	)
	say := func(text string) probe.CmdResult { return probe.CmdResult{Stdout: text} }
	nobody, gone, gui := say(self+`}}`), probe.CmdResult{ExitCode: 2, Err: os.ErrNotExist}, say(testenv.GUILine)
	for what, c := range map[string]struct {
		service, app    probe.CmdResult
		askPeers        bool
		tcp, ssh        bool
		reachable, link string
	}{
		"both were read, nobody lists it": {nobody, nobody, false, true, false, "true", "ok"},
		"nobody installed the app":        {nobody, gone, false, true, false, "true", "ok"},
		"nobody installed Tailscale":      {gone, gone, false, false, false, "not read", "degraded"},
		"the app answers as an app":       {nobody, gui, false, false, false, "not read", "degraded"},
		"the app is late":                 {nobody, probe.CmdResult{ExitCode: 2, Err: context.DeadlineExceeded}, false, false, false, "not read", "degraded"},
		"the app has empty JSON":          {nobody, say(`{}`), false, false, false, "not read", "degraded"},
		"the app is stopped":              {nobody, say(`{"BackendState":"Stopped","Self":{}}`), false, false, false, "not read", "degraded"},
		"the service is silent":           {gui, nobody, false, false, false, "not read", "degraded"},
		"the service lists it, offline":   {say(self + lab + `false}}}`), gui, false, true, false, "true", "ok"},
		"the service says online":         {say(self + lab + `true}}}`), gui, false, false, false, "true", "ok"},
		"its name has another address":    {say(self + another + `}}`), gui, false, false, false, "not read", "degraded"},
		"--peers, both were read":         {say(self + lab + `true}}}`), nobody, true, false, true, "true", "ok"},
		"--peers, the app is silent":      {say(self + lab + `true}}}`), gui, true, false, false, "not read", "degraded"},
		"barred, with exit code 1":        {probe.CmdResult{ExitCode: 1, Stdout: barredPeer}, nobody, false, false, false, "false", "degraded"},
	} {
		t.Run(what, func(t *testing.T) {
			f, cfg := healthyFake(t, "/repo", "/home/user", "/state"), testCfg(t)
			f.files["/repo/host-map.json"] = []byte(`{"machines":[{"id":"lab","peer":"lab","ssh":"lab-way","tailnet_ips":["198.51.100.77"]}],"links":[{"from":"home","to":"lab","kind":"tailscale"}]}`)
			good := f.cmds
			f.cmds = func(n string, a []string) probe.CmdResult {
				switch j := n + " " + strings.Join(a, " "); {
				case strings.Contains(j, "tailscaled.socket status"):
					return c.service
				case strings.Contains(j, "Tailscale status"):
					return c.app
				case strings.Contains(j, "ssh -G"):
					return say("hostname 198.51.100.77\n")
				}
				return good(n, a)
			}
			rep, code, err := CollectTopology(context.Background(), cfg, Options{Runner: f, RepoRoot: "/repo", Home: "/home/user", StateDir: "/state", NoNetwork: true, Peers: c.askPeers})
			if err != nil {
				t.Fatal(err)
			}
			if tcp, ssh := slices.Contains(f.tcp, "198.51.100.77:22"), f.hasCall("BatchMode"); tcp != c.tcp || ssh != c.ssh {
				t.Errorf("port 22 was asked: %v, ssh: %v, want %v and %v", tcp, ssh, c.tcp, c.ssh)
			}
			if m := rep.Machines[0]; m.Reachable != (c.reachable == "true") || rep.Links[0].Status != c.link || c.link != "ok" && code == 0 {
				t.Errorf("exit %d, %+v, %+v, want %s", code, m, rep.Links, c.reachable)
			}
			var buf bytes.Buffer
			RenderASCII(&buf, rep, false)
			if want := "reachable=" + c.reachable + "\n"; !strings.Contains(buf.String(), want) {
				t.Errorf("want %q in\n%s", want, buf.String())
			}
		})
	}
}
