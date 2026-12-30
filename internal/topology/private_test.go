package topology

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/probe"
)

// tailnet is the answer of a client. Each peer is NAME IP ENDPOINT, without an endpoint it goes over a relay, and "off" is offline.
func tailnet(state, org, suffix, self string, peers ...string) string {
	peer := map[string]any{}
	for i, p := range peers {
		f := strings.Fields(p + " - -")
		at := strings.TrimPrefix(f[2], "-")
		one := map[string]any{"DNSName": f[0] + "." + suffix + ".", "TailscaleIPs": []string{f[1]}, "Online": at != "off", "Relay": "sin", "OS": "linux", "LastSeen": "2026-12-20T19:40:00Z"}
		if at != "off" {
			one["CurAddr"], one["LastSeen"] = at, "0001-01-01T00:00:00Z"
		}
		peer[fmt.Sprint(i)] = one
	}
	b, _ := json.Marshal(map[string]any{"BackendState": state, "CurrentTailnet": map[string]string{"Name": org, "MagicDNSSuffix": suffix}, "Self": map[string]any{"DNSName": "studio-mini." + suffix + ".", "TailscaleIPs": []string{self}}, "Peer": peer})
	return string(b)
}

const (
	lanRoutes = "default 192.0.2.1 UGScg en1\n192.0.2 link#14 UCS en1\n198.51.100.10 198.51.100.10 UH utun5\n"
	gone      = "not here"
	family    = "home-example.ts.net"
)

// networksOf gives the block of topology for the answers of both clients, the VPN list and the routes. The rest is the healthy home of Noa.
func networksOf(t *testing.T, brew, app, vpns, routes string) ([]PrivateNetwork, string, string) {
	t.Helper()
	f := healthyFake(t, "/repo", "/home/user", "/state")
	answers := f.cmds
	say := func(text string) probe.CmdResult {
		switch text {
		case gone:
			return probe.CmdResult{ExitCode: 2, Err: os.ErrNotExist}
		case "silent":
			return probe.CmdResult{ExitCode: 2, Err: errors.New("timed out")}
		case "quit":
			return probe.CmdResult{ExitCode: 1, Stderr: "failed to connect to local Tailscale service; is Tailscale running?"}
		}
		return probe.CmdResult{Stdout: text}
	}
	f.cmds = func(n string, a []string) probe.CmdResult {
		switch j := n + " " + strings.Join(a, " "); {
		case strings.Contains(j, "tailscaled.socket status"):
			return say(brew)
		case strings.Contains(j, "Tailscale status"):
			return say(app)
		case j == "/usr/sbin/scutil --nc list":
			return probe.CmdResult{Stdout: vpns}
		case strings.Contains(j, "netstat -rn"):
			return probe.CmdResult{Stdout: routes}
		}
		return answers(n, a)
	}
	rep, _, err := CollectTopology(context.Background(), testCfg(t), Options{Runner: f, RepoRoot: "/repo", Home: "/home/user", StateDir: "/state"})
	if err != nil {
		t.Fatal(err)
	}
	f.checkReadOnly(t, false)
	raw, _ := json.Marshal(rep)
	return rep.Network.PrivateNetworks, rep.Network.WayOut, string(raw)
}

func brief(all []PrivateNetwork, way string) string {
	out := []string{}
	for _, n := range all {
		s := n.Kind + " " + n.Name + " " + n.State
		if n.MembersReadable {
			s += fmt.Sprintf(" %d", len(n.Members))
		}
		if n.IsWayOut {
			s += " out"
		}
		out = append(out, s)
	}
	return strings.Join(append(out, way), " | ")
}

func vpn(state, app, name string) string {
	return fmt.Sprintf("* (%s)   0A1B2C3D-0000-4000-8000-00000000000%d VPN (%s) %q   [VPN:%s]\n", state, len(name)%10, app, name, app)
}

// parts are the routes of WireGuard with "Exclude private IPs". Without the first ones a part of the internet stays outside.
func parts(port string, without int) string {
	all := strings.Fields("128/3 64/2 32/3 0/5 8/7 11/8 12/6 16/4 160/5 168/6 172/12 172.32/11 172.64/10 172.128/9 173/8 174/7 176/4 192/9 192.128/11 192.160/13 192.169/16 192.170/15 192.172/14 192.176/12 192.192/10 193/8 194/7 196/6 200/5 208/4")
	return strings.Join(all[without:], " link#27 UCS "+port+"\n") + " link#27 UCS " + port + "\n"
}

func TestPrivateNetworks(t *testing.T) {
	const tunnel = "default link#27 UCSg utun7\ndefault 192.0.2.1 UGScIg en1\n192.0.2 link#14 UCS en1\n"
	one := tailnet("Running", "Family", family, "198.51.100.10", "noa-air 198.51.100.12")
	work := tailnet("Running", "Work", "work-team.ts.net", "198.51.100.11", "print-server 198.51.100.40", "build 198.51.100.41")
	exit := strings.Replace(one, `"Online":true`, `"ExitNode":true,"Online":true`, 1)
	wire, nord := vpn("Connected", "com.example.wireguard", "Parents home"), vpn("Connected", "com.example.vpn", "Example VPN")
	for what, c := range map[string]struct{ brew, app, vpns, routes, want string }{
		"none":                      {gone, gone, "", lanRoutes, "own"},
		"the client does not run":   {"quit", gone, "", lanRoutes, "own"},
		"one":                       {one, gone, "", lanRoutes, "tailscale Family on 2 | own"},
		"two":                       {one, work, "", lanRoutes, "tailscale Family on 2 | tailscale Work on 3 | own"},
		"signed out":                {gone, `{"BackendState":"NeedsLogin","Self":{}}`, "", lanRoutes, "tailscale Tailscale signed_out | own"},
		"stopped":                   {tailnet("Stopped", "Family", family, "198.51.100.10"), gone, "", lanRoutes, "tailscale Family off | own"},
		"no answer":                 {one, "silent", "", lanRoutes, "tailscale Family on 2 | tailscale Tailscale unread | own"},
		"no JSON":                   {gone, "<html>", "", lanRoutes, "tailscale Tailscale unread | own"},
		"an exit node":              {exit, gone, "", strings.Replace(lanRoutes, "default 192.0.2.1 UGScg en1", "default link#27 UCSg utun5", 1), "tailscale Family on 2 out | private"},
		"an exit node, not used":    {exit, gone, "", lanRoutes, "tailscale Family on 2 | own"},
		"wireguard":                 {gone, gone, wire, lanRoutes, "wireguard Parents home on | own"},
		"a VPN is the way out":      {gone, gone, nord, tunnel, "vpn Example VPN on out | private"},
		"a VPN that is off":         {gone, gone, vpn("Disconnected", "com.example.vpn", "Example VPN"), lanRoutes, "vpn Example VPN off | own"},
		"a modem is no VPN":         {gone, gone, "* (Disconnected)   0A1B2C3D-0000-4000-8000-000000000001 PPP --> USB ACM    \"USB board\"   [PPP:Modem]\n* (Connected)   0A1B2C3D-0000-4000-8000-000000000002 PPP --> L2TP    \"Office\"   [PPP:L2TP]\n", lanRoutes, "vpn Office on | own"},
		"halves win over a default": {gone, gone, nord, "0/1 link#27 UCSg utun7\n128.0/1 link#27 UCSg utun7\ndefault 192.0.2.1 UGScg en1\n", "vpn Example VPN on out | private"},
		"many parts, no private":    {gone, gone, wire, "default 192.0.2.1 UGScg en1\n" + parts("utun7", 0), "wireguard Parents home on out | private"},
		"half of the parts":         {gone, gone, wire, "default 192.0.2.1 UGScg en1\n" + parts("utun7", 3), "wireguard Parents home on | not_known"},
		"a split tunnel":            {gone, gone, wire, lanRoutes + "203.0.113 link#27 UCS utun7\n8/8 link#27 UCS utun7\n", "wireguard Parents home on | own"},
		"silent, and a tunnel":      {gone, "silent", "", tunnel, "tailscale Tailscale unread | not_known"},
		"silent, a VPN, a tunnel":   {gone, "silent", nord, tunnel, "tailscale Tailscale unread | vpn Example VPN on | not_known"},
		"a VPN named by an address": {gone, gone, vpn("Connected", "com.example.vpn", "Home 203.0.113.77"), lanRoutes, "vpn VPN on | own"},
		"a tunnel of nobody":        {gone, gone, "", tunnel, "vpn VPN on out | private"},
		"two tunnels: no guess":     {gone, gone, wire + nord, tunnel, "wireguard Parents home on | vpn Example VPN on | not_known"},
		"public LAN, offline":       {gone, gone, "", "203.0.113 link#14 UCS en1\n", "not_known"},
		"public LAN":                {gone, gone, "", "default 203.0.113.1 UGScg en1\n203.0.113 link#14 UCS en1\n", "own"},
		"IPv6 lines":                {gone, gone, "", lanRoutes + "::1 ::1 UHL lo0\ndefault fe80::1%en1 UGcg en1\n2001:db8::/32 link#14 UCS en1\n", "own"},
		"no routes":                 {gone, gone, "", "", "not_known"},
		"tailscale in the VPN list": {one, gone, vpn("Connected", "com.example.tailscale", "Tailscale"), lanRoutes, "tailscale Family on 2 | own"},
	} {
		if all, way, _ := networksOf(t, c.brew, c.app, c.vpns, c.routes); brief(all, way) != c.want {
			t.Errorf("%s: got %q, want %q", what, brief(all, way), c.want)
		}
	}
}

func TestOneTailnetInBothClientsIsOneNetwork(t *testing.T) {
	brew := tailnet("Running", "Family", family, "198.51.100.10", "noa-air 198.51.100.12", "mac-mini 198.51.100.11")
	app := tailnet("Running", "Family", family, "198.51.100.11", "noa-air 198.51.100.12", "studio-mini 198.51.100.10", "nina-phone 198.51.100.13")
	all, way, _ := networksOf(t, brew, app, "", lanRoutes)
	if brief(all, way) != "tailscale Family on 3 | own" || strings.Join(all[0].Clients, " ") != "homebrew app" {
		t.Fatalf("%+v", all)
	}
	if !all[0].Members[0].IsThisMac || all[0].Members[1].IsThisMac || all[0].Members[2].IsThisMac {
		t.Errorf("this Mac has two names there and is one member: %+v", all[0].Members)
	}
	alone, _, _ := networksOf(t, gone, app, "", lanRoutes)
	off, _, _ := networksOf(t, tailnet("Stopped", "Family", family, "198.51.100.10"), app, "", lanRoutes)
	if alone[0].ID != all[0].ID || len(off) != 1 || off[0].State != "on" {
		t.Errorf("the id has to stay with the tailnet: %+v %+v", alone, off)
	}
}

// An old name of a tailnet was made of the address too.
func TestAnAddressOfAPersonIsToldNowhere(t *testing.T) {
	brew := tailnet("Running", "noa@example.com", "noa.example.com.beta.tailscale.net", "198.51.100.10")
	all, way, raw := networksOf(t, brew, tailnet("Running", "nina@example.org", "nina.example.org.beta.tailscale.net", "198.51.100.11"), vpn("Connected", "com.example.vpn", "noa@example.com"), lanRoutes)
	if brief(all, way) != "tailscale Personal on 1 | tailscale Personal 2 on 1 | vpn VPN on | own" {
		t.Error(brief(all, way))
	}
	for _, word := range []string{"noa@", "nina@", "noa.example.com", "nina.example.org"} {
		if strings.Contains(raw, word) {
			t.Errorf("the answer has %q", word)
		}
	}
}

func TestMembersOfANetwork(t *testing.T) {
	st := tailnet("Running", "Family", family, "198.51.100.10",
		"near 198.51.100.21 192.0.2.40:41641", "far 198.51.100.22 192.0.3.9:1", "farther 198.51.100.23 192.0.3.9:2", "relayed 198.51.100.24", "asleep 198.51.100.25 off",
		"other-lan 198.51.100.26 10.9.8.7:1", "behind 198.51.100.27 203.0.113.42:1", "rented.mullvad 198.51.100.28") // private-data: allow a made-up address of another LAN
	st = strings.Replace(st, "rented.mullvad."+family, "rented.mullvad.ts.net", 1) // private-data: allow the public name of rented exit nodes
	st = strings.Replace(st, `"Peer":{`, `"Peer":{"guest":{"DNSName":"guest.example.ts.net.","ShareeNode":true,"TailscaleIPs":["198.51.100.29"]},`, 1)
	all, _, raw := networksOf(t, gone, st, "", strings.ReplaceAll(lanRoutes, "en1", testCfg(t).Host.LANInterface)) // the fake answers only the pings of the app
	got := []string{}
	for _, m := range all[0].Members {
		s := m.Node + " " + m.Path
		if m.OnLAN != nil {
			s += fmt.Sprintf(" lan=%v", *m.OnLAN)
		}
		if m.RTTMS != nil {
			s += " ms"
		}
		if m.LastSeen != "" {
			s += " seen"
		}
		got = append(got, strings.Join(append([]string{s}, m.SameSpot...), " +"))
	}
	want := "studio-mini | asleep  seen | behind direct ms | far direct lan=false ms +farther | farther direct lan=false ms +far | near direct lan=true ms | other-lan direct ms | relayed direct ms"
	if strings.Join(got, " | ") != strings.Replace(want, "studio-mini |", "studio-mini  |", 1) {
		t.Errorf("got  %s\nwant %s", strings.Join(got, " | "), want)
	}
	if strings.Contains(raw, "192.0.3.9") || strings.Contains(raw, "192.0.2.40") {
		t.Error("the address of a member is in the answer")
	}
}

// Without a DNS name the peer has the name that a person gave the device.
func TestAPeerNamedByAnAddressIsToldWithoutIt(t *testing.T) {
	st := `{"BackendState":"Running","Self":{"ID":"n0","DNSName":"studio-mini.` + family + `."},"Peer":{"a":{"ID":"n1","HostName":"noa@example.com","TailscaleIPs":["198.51.100.21"]},"b":{"ID":"n2","HostName":"ip-203-0-113-77","TailscaleIPs":["198.51.100.22"]}}}`
	_, _, raw := networksOf(t, gone, st, "", lanRoutes)
	if strings.Contains(raw, "noa@") || !strings.Contains(raw, `"node":"Device","ip":"198.51.100.21"`) || !strings.Contains(raw, `"node":"ip-203-0-113-77","ip":"198.51.100.22"`) {
		t.Errorf("the peers are told wrong: %s", raw)
	}
}

// Two devices can have one short name, and a name can hold an address. The id stays with the device.
func TestAMemberHasAnIDAndAPlainName(t *testing.T) {
	read := func(peers string) string {
		st := `{"BackendState":"Running","Self":{"ID":"n0","DNSName":"studio-mini.` + family + `."},"Peer":{` + peers + `}}`
		all, _, raw := networksOf(t, gone, st, "", lanRoutes)
		list, _ := json.Marshal(all)
		if !strings.Contains(raw, "private_networks") || strings.Contains(string(list), "noa@") || strings.Contains(string(list), "203") {
			t.Errorf("an address is told: %s", list)
		}
		out := []string{}
		for _, m := range all[0].Members[1:] {
			out = append(out, m.Node+" "+m.ID)
		}
		return strings.Join(out, ", ")
	}
	one, two := `"a":{"ID":"n1","DNSName":"box.`+family+`.","TailscaleIPs":["198.51.100.21"]}`, `"b":{"ID":"n2","DNSName":"box.work-team.ts.net.","TailscaleIPs":["198.51.100.22"]}`
	if alone, both := read(one), read(one+","+two); !strings.HasPrefix(both, alone+", box ") || strings.Count(both, strings.Fields(alone)[1]) != 1 {
		t.Errorf("alone %q, both %q", alone, both)
	}
	for _, name := range []string{"noa@example.com's Mac", "ip-203-0-113-77", "2001:db8::77"} {
		if got := read(`"c":{"ID":"n3","HostName":"` + name + `","TailscaleIPs":["198.51.100.23"]}`); !strings.HasPrefix(got, "Device ") {
			t.Errorf("%s: %s", name, got)
		}
	}
}
