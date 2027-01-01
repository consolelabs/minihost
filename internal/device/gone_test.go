package device

import (
	"context"
	"io/fs"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/testenv"
)

// In a tailnet of somebody else only a Tailscale client can see that the node is gone: one that is in that tailnet, and that was read.
func TestRemoveEndsOnlyWhenSomebodySawThatTheNodeIsGone(t *testing.T) {
	const (
		work  = `{"BackendState":"Running","Self":{"DNSName":"mac-mini.work-team.ts.net."},"Peer":{`
		home  = `{"BackendState":"Running","Self":{"DNSName":"noa-mini.noa-home.ts.net."},"Peer":{`
		node  = `"p1":{"HostName":"lab-out","DNSName":"lab-out.work-team.ts.net.","TailscaleIPs":["198.51.100.250"]}`
		other = `"p2":{"HostName":"lab-two","DNSName":"lab-two.work-team.ts.net.","TailscaleIPs":["198.51.100.251"]}`
	)
	say := func(text string) probe.CmdResult { return probe.CmdResult{Stdout: text} }
	gui, gone, failed := say(testenv.GUILine), probe.CmdResult{ExitCode: 2, Err: fs.ErrNotExist}, probe.CmdResult{ExitCode: 1}
	late := probe.CmdResult{ExitCode: 2, Err: context.DeadlineExceeded}
	for what, c := range map[string]struct {
		service, app probe.CmdResult
		want         State
		reason       string
	}{
		"both answer as an app":                 {gui, gui, StateDraining, "nobody saw"},
		"empty JSON":                            {say(`{}`), say(`{}`), StateDraining, "nobody saw"},
		"exit code 1":                           {failed, failed, StateDraining, "nobody saw"},
		"too late":                              {late, late, StateDraining, "nobody saw"},
		"nobody installed Tailscale":            {gone, gone, StateDraining, "nobody saw"},
		"the client of that tailnet is stopped": {say(home + `}}`), say(strings.Replace(work, "Running", "Stopped", 1) + `}}`), StateDraining, "nobody saw"},
		"half an answer without it":             {say(home + `}}`), say(work + `"p2":7}}`), StateDraining, "nobody saw"},
		"only the other tailnet was read":       {say(home + `}}`), gui, StateDraining, "nobody saw"},
		"no client is in that tailnet":          {say(home + `}}`), say(home + `}}`), StateDraining, "nobody saw"},
		"it is still there":                     {say(home + `}}`), say(work + node + `}}`), StateDraining, "must be removed"},
		"it is there, and exit code 1":          {gone, probe.CmdResult{ExitCode: 1, Stdout: work + node + `}}`}, StateDraining, "must be removed"},
		"the other client still lists it":       {say(work + `}}`), say(home + node + `}}`), StateDraining, "must be removed"},
		"it is gone":                            {gui, say(work + other + `}}`), StateRemoved, ""},
		"it is gone, the tailnet by its suffix": {gone, say(`{"BackendState":"Running","CurrentTailnet":{"MagicDNSSuffix":"Work-Team.ts.net"},"Peer":null}`), StateRemoved, ""},
	} {
		t.Run(what, func(t *testing.T) {
			cfg, path, home, w, tx := seedWithDevice(t, config.DeviceSpec{ID: "lab-out", Role: "client", State: "draining", Tailnet: "work-team.ts.net", TailscaleName: "lab-out", SSHAlias: "lab-out", SSHUser: "admin"})
			r := &fakeRunner{cmds: func(name string, _ []string) probe.CmdResult {
				return map[string]probe.CmdResult{brewTailscaleBin: c.service, appTailscaleBin: c.app}[name]
			}}
			res, code := RemoveDevice(context.Background(), cfg, RemoveOptions{Runner: r, Writer: w, Tx: tx, ConfigPath: path, Home: home, ID: "lab-out", Apply: true})
			if res.FinalState != c.want || (code == ExitOK) != (c.want == StateRemoved) {
				t.Fatalf("exit %d, %+v, want %s", code, res, c.want)
			}
			if c.want == StateDraining && (code != ExitHumanGate || res.HumanGate == nil || res.HumanGate.Step != "tailscale_revoke" || !strings.Contains(res.Message, c.reason)) {
				t.Errorf("exit %d, %+v, want a stop that says %q", code, res, c.reason)
			}
			saved, err := config.Parse(string(w.files[path]))
			if err != nil {
				t.Fatal(err)
			}
			if d, ok := findDevice(saved, "lab-out"); !ok || d.State != string(c.want) {
				t.Errorf("the settings say %q, want %s", d.State, c.want)
			}
		})
	}
}
