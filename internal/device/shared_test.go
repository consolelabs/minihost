package device

import (
	"context"
	"testing"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/probe"
)

// A node that somebody shares with this Mac is listed in the tailnet of this Mac. This Mac is never in the other tailnet, so its own clients
// have to be enough: the removal stops while one lists the node, and ends when each of them was read and none does.
func TestRemoveOfASharedNodeEnds(t *testing.T) {
	const (
		home = `{"BackendState":"Running","Self":{"DNSName":"noa-mini.noa-home.ts.net."},"Peer":{`
		node = `"p1":{"HostName":"build-two","DNSName":"build-two.work-team.ts.net.","TailscaleIPs":["198.51.100.20"]}`
	)
	cfg, path, dir, w, tx := seedWithDevice(t, config.DeviceSpec{ID: "build-two", Role: "client", State: "joined", Tailnet: "work-team.ts.net", TailscaleName: "build-two", TailscaleIP: "198.51.100.20", ShareMode: "one-way-share", SSHAlias: "build-two", SSHUser: "admin"})
	for _, c := range []struct {
		what, service, app string
		want               State
	}{
		{"it is shared", home + node + `}}`, home + `}}`, StateDraining},
		{"one client was not read", home + `}}`, `{}`, StateDraining},
		{"one client is stopped", home + `}}`, `{"BackendState":"Stopped","Self":{}}`, StateDraining},
		{"the share ended", home + `}}`, home + `}}`, StateRemoved},
	} {
		r := &fakeRunner{cmds: func(name string, _ []string) probe.CmdResult {
			return probe.CmdResult{Stdout: map[string]string{brewTailscaleBin: c.service, appTailscaleBin: c.app}[name]}
		}}
		res, code := RemoveDevice(context.Background(), cfg, RemoveOptions{Runner: r, Writer: w, Tx: tx, ConfigPath: path, Home: dir, ID: "build-two", Apply: true})
		if res.FinalState != c.want || (code == ExitOK) != (c.want == StateRemoved) {
			t.Fatalf("%s: exit %d, %s, %q, want %s", c.what, code, res.FinalState, res.Message, c.want)
		}
		saved, err := config.Parse(string(w.files[path]))
		if err != nil {
			t.Fatal(err)
		}
		saved.HostTools = cfg.HostTools
		cfg = saved
	}
}
