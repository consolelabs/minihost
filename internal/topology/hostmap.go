package topology

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/netip"
	"regexp"
	"slices"
	"strings"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/probe"
)

// hostMap is what nobody can read from the Mac: the other machines, the ports to check, the names of the tunnels.
// It is a file of the host, host_map in host-tools.toml. Without it these parts are empty.
type hostMap struct {
	About    string       `json:"about"`
	Machines []mapMachine `json:"machines"`
	Links    []Link       `json:"links"`
	Tailnets []Tailnet    `json:"tailnets"`
	Services []Service    `json:"services"`
	Endpoint []Endpoint   `json:"endpoints"`
	Internet struct {
		ISP               string `json:"isp"`
		DoubleNAT         bool   `json:"double_nat"`
		ONTModel          string `json:"ont_model"`
		ForwardedUDPPorts []int  `json:"forwarded_udp_ports"`
		RouterIP          string `json:"router_ip"`
	} `json:"internet"`
	Tunnels []struct {
		Subjob string   `json:"subjob"`
		Name   string   `json:"name"`
		Routes []string `json:"routes"`
	} `json:"tunnels"`
	Supervised []struct {
		Supervisor string   `json:"supervisor"` // a program in libexecDir, which only root can change
		Name       string   `json:"name"`
		Job        string   `json:"job"`
		Routes     []string `json:"routes"`
		Source     string   `json:"source"` // the name of the answer in topology, else the supervisor
	} `json:"supervised_tunnels"`
}

type mapMachine struct {
	Machine
	Self bool   `json:"self"`
	Peer string `json:"peer"`
	SSH  string `json:"ssh"`
	Away bool   `json:"away"`
}

const libexecDir = "/usr/local/libexec/"

var (
	supervisorRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	sshNameRe    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
)

func readHostMap(r probe.CmdRunner, cfg *config.Config) (*hostMap, error) {
	path := cfg.Tool("host_map")
	if path == "" {
		return &hostMap{}, nil
	}
	b, err := r.ReadFile(path)
	if err != nil {
		return &hostMap{}, fmt.Errorf("host map read failed: %w", err)
	}
	m, err := parseHostMap(b)
	if err != nil {
		return &hostMap{}, fmt.Errorf("host map %s: %w", path, err)
	}
	return m, nil
}

// parseHostMap refuses what would end as an argument of a command and is no plain name or address.
func parseHostMap(b []byte) (*hostMap, error) {
	var m hostMap
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return nil, err
	}
	if dec.Decode(&struct{}{}) != io.EOF || bytes.TrimSpace(b)[0] != '{' {
		return nil, errors.New("the file must be one object in {}, with nothing after it")
	}
	if ip := m.Internet.RouterIP; ip != "" && config.PlainAddr(ip) != nil {
		return nil, fmt.Errorf("router_ip: %w", config.PlainAddr(ip))
	}
	for _, one := range m.Services {
		if config.PlainAddr(one.Bind) != nil {
			return nil, fmt.Errorf("service %s: bind: %w", one.Name, config.PlainAddr(one.Bind))
		}
	}
	for _, one := range m.Machines {
		for _, ip := range one.TailnetIPs {
			if err := config.PlainAddr(ip); err != nil {
				return nil, fmt.Errorf("machine %s: tailnet_ips: %w", one.ID, err)
			}
		}
		for _, name := range []string{one.Peer, one.SSH} {
			if err := config.CheckHost(name); err != nil {
				return nil, fmt.Errorf("machine %s: %w", one.ID, err)
			}
		}
		if one.SSH != "" && !sshNameRe.MatchString(one.SSH) {
			return nil, fmt.Errorf("machine %s: ssh %q is no host name", one.ID, one.SSH)
		}
	}
	for _, one := range m.Supervised {
		if !supervisorRe.MatchString(one.Supervisor) {
			return nil, fmt.Errorf("supervisor %q must be the name of a program in %s", one.Supervisor, libexecDir)
		}
	}
	return &m, nil
}

// isIsolatedPeer: one name or one address of never_connect is enough.
func isIsolatedPeer(cfg *config.Config, p tsPeerRaw) bool {
	return slices.ContainsFunc(wordsOf(p), func(at string) bool { return cfg.IsolatedAs(at) != "" })
}

func wordsOf(p tsPeerRaw) []string {
	return append([]string{tsShortName(p), p.DNSName, p.HostName}, p.TailscaleIPs...)
}

func plain(at string) string {
	if ip, err := netip.ParseAddr(at); err == nil {
		return ip.Unmap().String()
	}
	return strings.ToLower(strings.TrimSuffix(at, "."))
}

// cannotTell says whether an address can be that of a machine of never_connect, with nobody here who knows it: a client was not read, and none
// of the others lists the address. A client that nobody installed knows nothing, and when that is each of them, nobody was read.
func cannotTell(clients ...tsAnswer) func(ip string) bool {
	isSilent, areGone, listed := false, true, map[string]bool{}
	for _, c := range clients {
		isSilent, areGone = isSilent || !c.isGone && !c.knowsPeers(), areGone && c.isGone
		if !c.knowsPeers() {
			continue
		}
		for _, p := range append(slices.Collect(maps.Values(c.status.Peer)), c.status.Self) {
			for _, ip := range p.TailscaleIPs {
				listed[plain(ip)] = true
			}
		}
	}
	return func(ip string) bool { return (isSilent || areGone) && !listed[plain(ip)] }
}

// neverAsk says whether a name or an address of the map belongs to a machine of never_connect, also when only Tailscale knows that it does.
func neverAsk(cfg *config.Config, statuses ...tsStatusRaw) func(string) bool {
	isBarred := map[string]bool{}
	for _, ts := range statuses {
		for _, p := range ts.Peer {
			if isIsolatedPeer(cfg, p) {
				for _, word := range wordsOf(p) {
					isBarred[plain(word)] = word != ""
				}
			}
		}
	}
	return func(at string) bool { return cfg.IsolatedAs(at) != "" || isBarred[plain(at)] }
}

// orEmpty keeps a list that nobody filled a list in the JSON.
func orEmpty[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}
