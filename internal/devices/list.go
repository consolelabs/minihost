package devices

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/probe"
)

const (
	brewTailscaleBin    = "/opt/homebrew/opt/tailscale/bin/tailscale"
	brewTailscaleSocket = "/var/run/tailscaled.socket"
	appTailscaleBin     = "/Applications/Tailscale.app/Contents/MacOS/Tailscale"
)

type ListOptions struct {
	Runner                     probe.CmdRunner
	ConfigPath, RepoRoot, Role string
	State                      string
	IncludeRemoved, Live       bool
	Now                        time.Time
}

type DeviceListReport struct {
	SchemaVersion  int               `json:"schema_version"`
	CheckedAt      string            `json:"checked_at"`
	Devices        []DeviceView      `json:"devices"`
	IsolationRules []IsolationStatus `json:"isolation_rules"`
	Errors         []string          `json:"errors"`
	NoSettings     bool              `json:"no_settings,omitempty"`
}

type DeviceView struct {
	ID               string   `json:"id"`
	Role             string   `json:"role"`
	Roles            []string `json:"roles"`
	State            string   `json:"state"`
	Tailnet          string   `json:"tailnet"`
	TailscaleName    string   `json:"tailscale_name"`
	TailscaleIP      string   `json:"tailscale_ip"`
	SSHAlias         string   `json:"ssh_alias"`
	SSHUser          string   `json:"ssh_user"`
	SSHResolvedHost  string   `json:"ssh_resolved_host,omitempty"`
	SSHPort          int      `json:"ssh_port,omitempty"`
	RunnerpoolState  string   `json:"runnerpool_state,omitempty"`
	Online           *bool    `json:"online,omitempty"`
	PrimaryHost      bool     `json:"primary_host"`
	ArchivedAt       string   `json:"archived_at,omitempty"`
	ExpectedServices []string `json:"expected_services"`
}

type IsolationStatus struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Expected string `json:"expected"`
	Status   string `json:"status"`
	Reason   string `json:"reason,omitempty"`
}

type tsPeerRaw struct {
	HostName     string   `json:"HostName"`
	DNSName      string   `json:"DNSName"`
	TailscaleIPs []string `json:"TailscaleIPs"`
	Online       bool     `json:"Online"`
	Tags         []string `json:"Tags"`
}

type tsStatusRaw struct {
	Self tsPeerRaw            `json:"Self"`
	Peer map[string]tsPeerRaw `json:"Peer"`
}

var (
	validRoles  = map[string]bool{"host": true, "client": true, "runnerpool-node": true, "runnerpool-hub": true, "workstation": true}
	validStates = map[string]bool{"planned": true, "joining": true, "joined": true, "draining": true, "removed": true}
)

func ListDevices(ctx context.Context, cfg *config.Config, opts ListOptions) (*DeviceListReport, int, error) {
	if opts.Role != "" && !validRoles[opts.Role] {
		return nil, 2, fmt.Errorf("unknown device role %q", opts.Role)
	}
	if opts.State != "" && !validStates[opts.State] {
		return nil, 2, fmt.Errorf("unknown device state %q", opts.State)
	}
	r := opts.Runner
	if r == nil {
		r = &probe.OSRunner{EstateRootBin: cfg.RootWall.EstateRootBin}
	}
	now := opts.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	repo := probe.RepoRootFromConfig(opts.ConfigPath, opts.RepoRoot)
	var selected []config.DeviceSpec
	for _, d := range cfg.Devices {
		if (d.State == "removed" && !opts.IncludeRemoved && opts.State != "removed") ||
			(opts.State != "" && d.State != opts.State) || (opts.Role != "" && !hasRole(d, opts.Role)) {
			continue
		}
		selected = append(selected, d)
	}
	var brewTS, appTS tsStatusRaw
	var netstatOut string
	rpStates, errs := map[string]string{}, []string{}
	var mu sync.Mutex
	addErr := func(m string) { mu.Lock(); errs = append(errs, m); mu.Unlock() }
	if opts.Live && !cfg.NoSettings {
		var wg sync.WaitGroup
		goFn := func(fn func()) { wg.Add(1); go func() { defer wg.Done(); fn() }() }
		goFn(func() {
			if res := r.Run(ctx, brewTailscaleBin, "--socket", brewTailscaleSocket, "status", "--json"); res.Err != nil {
				addErr("tailscale brew status failed: " + res.Err.Error())
			} else if res.Stdout != "" {
				_ = json.Unmarshal([]byte(res.Stdout), &brewTS)
			}
		})
		goFn(func() {
			if res := r.Run(ctx, appTailscaleBin, "status", "--json"); res.Err != nil {
				addErr("tailscale app status failed: " + res.Err.Error())
			} else if res.Stdout != "" {
				_ = json.Unmarshal([]byte(res.Stdout), &appTS)
			}
		})
		goFn(func() {
			if res := r.Run(ctx, "/usr/sbin/netstat", "-rn", "-f", "inet"); res.Err != nil {
				addErr("netstat probe failed: " + res.Err.Error())
			} else {
				netstatOut = res.Stdout
			}
		})
		goFn(func() {
			if res := r.Run(ctx, "runnerpool", "nodes", "--json"); res.Err == nil && res.ExitCode == 0 && res.Stdout != "" {
				var doc struct {
					Nodes []struct{ Name, State string }
				}
				if json.Unmarshal([]byte(res.Stdout), &doc) == nil {
					mu.Lock()
					for _, n := range doc.Nodes {
						rpStates[strings.ToLower(n.Name)] = n.State
					}
					mu.Unlock()
				}
			}
		})
		wg.Wait()
	}
	views := make([]DeviceView, 0, len(selected))
	for _, d := range selected {
		roles, svcs := d.Roles, d.ExpectedServices
		if len(roles) == 0 && d.Role != "" {
			roles = []string{d.Role}
		}
		if svcs == nil {
			svcs = []string{}
		}
		v := DeviceView{
			ID: d.ID, Role: d.Role, Roles: roles, State: d.State,
			Tailnet: d.Tailnet, TailscaleName: d.TailscaleName, TailscaleIP: d.TailscaleIP,
			SSHAlias: d.SSHAlias, SSHUser: d.SSHUser, PrimaryHost: d.PrimaryHost,
			ArchivedAt: d.ArchivedAt, ExpectedServices: svcs,
		}
		if opts.Live {
			online := matchOnline(d, brewTS, appTS)
			v.Online = &online
			if d.SSHAlias != "" {
				if sr := r.Run(ctx, "/usr/bin/ssh", "-G", d.SSHAlias); sr.Err == nil && sr.ExitCode == 0 {
					v.SSHResolvedHost, v.SSHPort = parseSSHG(sr.Stdout)
				}
			}
			v.RunnerpoolState = probe.DefStr(rpStates[strings.ToLower(d.ID)], rpStates[strings.ToLower(d.TailscaleName)])
		}
		views = append(views, v)
	}
	iso := CheckIsolation(r, repo, cfg, peerTags(brewTS), netstatOut)
	rep := &DeviceListReport{NoSettings: cfg.NoSettings, SchemaVersion: 2, CheckedAt: now.UTC().Format(time.RFC3339), Devices: views, IsolationRules: iso, Errors: errs}
	if len(rep.Errors) > 0 {
		return rep, 2, nil
	}
	for _, rule := range rep.IsolationRules {
		if rule.Status != "ok" {
			return rep, 1, nil
		}
	}
	for _, v := range rep.Devices {
		if v.State == "joining" || v.State == "draining" || (opts.Live && v.State == "joined" && (v.Online == nil || !*v.Online)) {
			return rep, 1, nil
		}
	}
	return rep, 0, nil
}

func hasRole(d config.DeviceSpec, want string) bool {
	if d.Role == want {
		return true
	}
	for _, r := range d.Roles {
		if r == want {
			return true
		}
	}
	return false
}

func tsShortName(p tsPeerRaw) string {
	if p.DNSName != "" {
		if h, _, ok := strings.Cut(strings.TrimSuffix(p.DNSName, "."), "."); ok && h != "" {
			return h
		}
	}
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(p.HostName), " ", "-"))
}

func matchOnline(d config.DeviceSpec, brewTS, appTS tsStatusRaw) bool {
	if d.PrimaryHost {
		return brewTS.Self.Online || appTS.Self.Online
	}
	var peers []tsPeerRaw
	for _, ts := range []tsStatusRaw{brewTS, appTS} {
		for _, p := range ts.Peer {
			peers = append(peers, p)
		}
	}
	for _, p := range peers {
		for _, ip := range p.TailscaleIPs {
			if d.TailscaleIP != "" && ip == d.TailscaleIP {
				return p.Online
			}
		}
	}
	if d.TailscaleName != "" && d.Tailnet != "" {
		wantFQDN := strings.ToLower(strings.TrimSuffix(d.TailscaleName+"."+d.Tailnet, "."))
		for _, p := range peers {
			if strings.ToLower(strings.TrimSuffix(p.DNSName, ".")) == wantFQDN {
				return p.Online
			}
		}
	}
	wantShort := strings.ToLower(d.TailscaleName)
	for _, p := range peers {
		if tsShortName(p) == wantShort {
			return p.Online
		}
	}
	return false
}

func parseSSHG(raw string) (string, int) {
	var host string
	var port int
	for _, line := range strings.Split(raw, "\n") {
		if f := strings.Fields(line); len(f) >= 2 {
			if f[0] == "hostname" && host == "" {
				host = f[1]
			} else if f[0] == "port" && port == 0 {
				port, _ = strconv.Atoi(f[1])
			}
		}
	}
	return host, port
}

func peerTags(ts tsStatusRaw) map[string][]string {
	peers := map[string][]string{}
	for _, p := range ts.Peer {
		peers[tsShortName(p)] = append(peers[tsShortName(p)], p.Tags...)
	}
	return peers
}

// CheckIsolation says for each rule if something connects the two machines. peers are the tags that the service client of Tailscale lists for each name.
func CheckIsolation(r probe.CmdRunner, repo string, cfg *config.Config, peers map[string][]string, netstatOut string) []IsolationStatus {
	rules := cfg.IsolationRules()
	var fleetLinks [][]string
	if b, err := r.ReadFile(filepath.Join(repo, "docs", "infra", "fleet.json")); err == nil {
		var doc struct{ Links [][]string }
		if json.Unmarshal(b, &doc) == nil {
			fleetLinks = doc.Links
		}
	}
	out := make([]IsolationStatus, 0, len(rules))
	for _, rule := range rules {
		var reasons []string
		for _, d := range cfg.Devices {
			if d.State != "removed" && (d.ID == rule.To || d.TailscaleName == rule.To || cfg.IsolatedAs(d.TailscaleIP) != "") {
				reasons = append(reasons, "device "+d.ID+" matches forbidden target "+rule.To)
			}
		}
		for _, pair := range fleetLinks {
			if len(pair) >= 2 && ((strings.Contains(pair[0], rule.From) && strings.Contains(pair[1], rule.To)) || (strings.Contains(pair[1], rule.From) && strings.Contains(pair[0], rule.To))) {
				reasons = append(reasons, "fleet.json links "+rule.From+" and "+rule.To)
			}
		}
		for name, tags := range peers {
			if slices.Contains(tags, "tag:egress") || strings.Contains(name, rule.To) {
				reasons = append(reasons, "brew tailscaled peers with "+rule.To)
				break
			}
		}
		for _, line := range strings.Split(netstatOut, "\n") {
			if net := cfg.BarredRoute(line); net != "" {
				reasons = append(reasons, "the routing table has a route into "+net)
				break
			}
		}
		st := "ok"
		if len(reasons) > 0 {
			st = "violated"
		}
		out = append(out, IsolationStatus{From: rule.From, To: rule.To, Expected: rule.Expected, Status: st, Reason: strings.Join(reasons, "; ")})
	}
	return out
}

func RenderTable(w io.Writer, rep *DeviceListReport, quiet bool) {
	if !quiet {
		fmt.Fprintf(w, "%-12s %-16s %-9s %-18s %-16s %-13s %s\n", "ID", "ROLE", "STATE", "TAILNET", "TAILSCALE", "SSH", "ONLINE")
		for _, d := range rep.Devices {
			on := "-"
			if d.Online != nil {
				on = map[bool]string{true: "online", false: "offline"}[*d.Online]
			}
			fmt.Fprintf(w, "%-12s %-16s %-9s %-18s %-16s %-13s %s\n", d.ID, d.Role, d.State, d.Tailnet, d.TailscaleName, d.SSHAlias, on)
		}
	}
	for _, iso := range rep.IsolationRules {
		fmt.Fprintf(w, "kept apart: %s -/- %s: %s", iso.From, iso.To, iso.Status)
		if iso.Reason != "" {
			fmt.Fprintf(w, " (%s)", iso.Reason)
		}
		fmt.Fprintln(w)
	}
	for _, e := range rep.Errors {
		fmt.Fprintf(w, "ERR %s\n", e)
	}
}
