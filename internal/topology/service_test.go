package topology

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/testenv"
)

// A service of the map stands at an address too. One that only Tailscale could bar is not asked, and those of this Mac always are.
func TestTheMapAsksNoServiceThatOnlyTailscaleCouldBar(t *testing.T) {
	const (
		self = `{"BackendState":"Running","Self":{"DNSName":"noa-mini.noa-home.ts.net.","TailscaleIPs":["198.51.100.14"]},"Peer":{`
		lab  = `"a":{"HostName":"lab","DNSName":"lab.noa-home.ts.net.","TailscaleIPs":["198.51.100.77"]}}}`
	)
	own := []string{"127.0.0.1:81", "127.0.0.2:81", "192.0.2.10:81", "198.51.100.10:81", "0.0.0.0:81", "[::1]:81"}
	say := func(text string) probe.CmdResult { return probe.CmdResult{Stdout: text} }
	nobody, gone, gui := say(self+`}}`), probe.CmdResult{ExitCode: 2, Err: os.ErrNotExist}, say(testenv.GUILine)
	for what, c := range map[string]struct {
		service, app probe.CmdResult
		told         string // the end of the error, "" when it was asked
	}{
		"both were read, nobody lists it":    {nobody, nobody, ""},
		"nobody installed the app":           {nobody, gone, ""},
		"the app answers as an app":          {nobody, gui, "a Tailscale client was not read"},
		"the app is stopped":                 {nobody, say(`{"BackendState":"Stopped","Self":{}}`), "a Tailscale client was not read"},
		"both are silent":                    {gui, gui, "a Tailscale client was not read"},
		"the service lists it":               {say(self + lab), gui, ""},
		"barred by half an answer, and free": {probe.CmdResult{ExitCode: 1, Stdout: barredPeer}, say(self + lab), "a machine of never_connect"},
	} {
		t.Run(what, func(t *testing.T) {
			f := healthyFake(t, "/repo", "/home/user", "/state")
			services := []string{`{"name":"far","bind":"198.51.100.77","port":8443}`}
			for _, at := range own {
				services = append(services, `{"name":"own","bind":"`+strings.Trim(strings.TrimSuffix(at, ":81"), "[]")+`","port":81}`)
			}
			f.files["/repo/host-map.json"] = []byte(`{"services":[` + strings.Join(services, ",") + `]}`)
			good := f.cmds
			f.cmds = func(n string, a []string) probe.CmdResult {
				switch j := n + " " + strings.Join(a, " "); {
				case strings.Contains(j, "tailscaled.socket status"):
					return c.service
				case strings.Contains(j, "Tailscale status"):
					return c.app
				}
				return good(n, a)
			}
			rep, code, err := CollectTopology(context.Background(), testCfg(t), Options{Runner: f, RepoRoot: "/repo", Home: "/home/user", StateDir: "/state", NoNetwork: true})
			if err != nil {
				t.Fatal(err)
			}
			want := own
			if c.told == "" {
				want = append([]string{"198.51.100.77:8443"}, own...)
			}
			if !slices.Equal(f.tcp, want) {
				t.Errorf("asked %v, want %v", f.tcp, want)
			}
			raw, _ := json.Marshal(rep.Services[0])
			if rep.Services[0].Healthy != (c.told == "") || strings.Contains(string(raw), `"not_read":true`) != strings.Contains(c.told, "not read") {
				t.Errorf("%s", raw)
			}
			said := strings.Join(rep.Errors, "\n")
			if strings.Contains(said, "service far") != (c.told != "") || !strings.Contains(said, c.told) || c.told != "" && code != 2 || strings.Contains(said, "service own") {
				t.Errorf("exit %d, errors %q, want %q", code, said, c.told)
			}
		})
	}
}

// An address of this Mac that only its own client knows is no stranger. What a stopped client still lists is old and proves nothing.
func TestTheMapAsksItsOwnTailscaleAddress(t *testing.T) {
	read := tsAnswer{isRead: true, status: tsStatusRaw{BackendState: "Running", Self: tsPeerRaw{TailscaleIPs: []string{"198.51.100.14"}}}}
	stopped := tsAnswer{isRead: true, status: tsStatusRaw{BackendState: "Stopped", Peer: map[string]tsPeerRaw{"a": {TailscaleIPs: []string{"198.51.100.15"}}}}}
	if mayBeBarred := cannotTell(read, stopped); mayBeBarred("198.51.100.14") || !mayBeBarred("198.51.100.15") {
		t.Error("the own address counts as one that nobody knows, or a strange one as known")
	}
}

// An address of the home network is none of Tailscale, so a service there is asked and told also when Tailscale is off or not installed.
func TestTheMapAsksAServiceOfTheHomeNetwork(t *testing.T) {
	stopped, gone := tsAnswer{isRead: true, status: tsStatusRaw{BackendState: "Stopped"}}, tsAnswer{isGone: true}
	for _, clients := range [][]tsAnswer{{stopped, gone}, {gone, gone}, {{}, {}}} {
		f, errs := healthyFake(t, "/repo", "/home/user", "/state"), []string{}
		got := collectServices(context.Background(), f, []Service{{Name: "files", Bind: strings.TrimSuffix("192.168.0.0/16", "0.0/16") + "1.20", Port: 445}, {Name: "far", Bind: "198.51.100.77", Port: 445}},
			func(string) bool { return false }, cannotTell(clients...), nil, func(m string) { errs = append(errs, m) })
		if !got[0].Healthy || got[0].NotRead || got[1].Healthy || !got[1].NotRead || len(f.tcp) != 1 || len(errs) != 1 {
			t.Errorf("%+v, asked %v, errors %q", got, f.tcp, errs)
		}
	}
}
