package devices

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/gate"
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
	isLive         bool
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
	Online           *bool    `json:"online,omitempty"` // left out when it was not read
	PrimaryHost      bool     `json:"primary_host"`
	ArchivedAt       string   `json:"archived_at,omitempty"`
	ExpectedServices []string `json:"expected_services"`
}

type IsolationStatus struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Expected string `json:"expected"`
	Status   string `json:"status"` // ok, violated, or not_read
	Reason   string `json:"reason,omitempty"`
}

type tsPeerRaw struct {
	HostName     string   `json:"HostName"`
	DNSName      string   `json:"DNSName"`
	TailscaleIPs []string `json:"TailscaleIPs"`
	Online       bool     `json:"Online"`
	Expired      bool     `json:"Expired"` // its key ended, and nothing reaches it by this entry
	Tags         []string `json:"Tags"`
}

type tsStatusRaw struct {
	BackendState string               `json:"BackendState"`
	Self         tsPeerRaw            `json:"Self"`
	Peer         map[string]tsPeerRaw `json:"Peer"`
}

// tsClient is what one Tailscale client of this Mac said. Nobody installed one that is gone.
type tsClient struct {
	tsStatusRaw
	isGone, isRead bool
}

func readClient(res probe.CmdResult) (c tsClient, err error) {
	err = gate.ReadJSON(res, &c.tsStatusRaw)
	if err == nil && c.BackendState == "" && c.Self.DNSName == "" {
		err = errors.New("no status in its answer")
	}
	if err != nil { // half an answer is none, and a peer that it names still counts against a rule
		c.tsStatusRaw = tsStatusRaw{Peer: c.Peer}
	}
	c.isGone, c.isRead = errors.Is(err, fs.ErrNotExist), err == nil
	return c, err
}

// knowsPeers is false for a client that is stopped or signed out: it is in no network, so it cannot say who else is.
func (c tsClient) knowsPeers() bool {
	return c.isRead && (c.BackendState == "" || c.BackendState == "Running")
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
	var brewTS, appTS tsClient
	var netstatOut string
	rpStates, errs := map[string]string{}, []string{}
	var mu sync.Mutex
	addErr := func(m string) { mu.Lock(); errs = append(errs, m); mu.Unlock() }
	if opts.Live && !cfg.NoSettings {
		var wg sync.WaitGroup
		goFn := func(fn func()) { wg.Add(1); go func() { defer wg.Done(); fn() }() }
		goFn(func() {
			var err error
			if brewTS, err = readClient(r.Run(ctx, brewTailscaleBin, "--socket", brewTailscaleSocket, "status", "--json")); err != nil {
				addErr("tailscale brew status failed: " + err.Error())
			}
		})
		goFn(func() {
			var err error
			if appTS, err = readClient(r.Run(ctx, appTailscaleBin, "status", "--json")); err != nil {
				addErr("tailscale app status failed: " + err.Error())
			}
		})
		goFn(func() {
			var err error
			if netstatOut, err = ReadRoutes(ctx, r); err != nil {
				addErr(err.Error())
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
			v.Online = matchOnline(d, brewTS, appTS)
			if d.SSHAlias != "" {
				if sr := r.Run(ctx, "/usr/bin/ssh", "-G", d.SSHAlias); sr.Err == nil && sr.ExitCode == 0 {
					v.SSHResolvedHost, v.SSHPort = parseSSHG(sr.Stdout)
				}
			}
			v.RunnerpoolState = probe.DefStr(rpStates[strings.ToLower(d.ID)], rpStates[strings.ToLower(d.TailscaleName)])
		}
		views = append(views, v)
	}
	iso := CheckIsolation(r, repo, cfg, peerTags(brewTS.tsStatusRaw), brewTS.knowsPeers(), netstatOut)
	rep := &DeviceListReport{isLive: opts.Live, NoSettings: cfg.NoSettings, SchemaVersion: 2, CheckedAt: now.UTC().Format(time.RFC3339), Devices: views, IsolationRules: iso, Errors: errs}
	if len(rep.Errors) > 0 {
		return rep, 2, nil
	}
	for _, rule := range rep.IsolationRules {
		if rule.Status != "ok" && (opts.Live || rule.Status != "not_read") {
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

// matchOnline is nil when nobody can say it: the clients that answered do not know the machine, and another one did not answer. The address counts
// first, then the full name, then the short one. An entry with a key that ended never counts: a machine that joined again leaves it behind.
func matchOnline(d config.DeviceSpec, clients ...tsClient) *bool {
	online, isSilent, areGone := false, false, true
	var peers []tsPeerRaw
	for _, c := range clients {
		areGone = areGone && c.isGone
		if d.PrimaryHost {
			online, isSilent = online || c.Self.Online, isSilent || !c.isRead && !c.isGone
			continue
		}
		if !c.knowsPeers() {
			isSilent = isSilent || !c.isGone
			continue
		}
		for _, p := range c.Peer {
			if !p.Expired {
				peers = append(peers, p)
			}
		}
	}
	short := strings.ToLower(d.TailscaleName)
	full := strings.ToLower(strings.TrimSuffix(d.TailscaleName+"."+d.Tailnet, "."))
	isFound := online
	for _, is := range []func(tsPeerRaw) bool{
		func(p tsPeerRaw) bool { return d.TailscaleIP != "" && slices.Contains(p.TailscaleIPs, d.TailscaleIP) },
		func(p tsPeerRaw) bool {
			return short != "" && d.Tailnet != "" && strings.ToLower(strings.TrimSuffix(p.DNSName, ".")) == full
		},
		func(p tsPeerRaw) bool { return short != "" && tsShortName(p) == short },
	} {
		if isFound {
			break
		}
		for _, p := range peers {
			if is(p) {
				isFound, online = true, online || p.Online
			}
		}
	}
	if !isFound && (isSilent || areGone) {
		return nil
	}
	return &online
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

// ReadRoutes gives the routing table of this Mac. It always has a line, so an empty one was not read.
func ReadRoutes(ctx context.Context, r probe.CmdRunner) (string, error) {
	res := r.Run(ctx, "/usr/sbin/netstat", "-rn", "-f", "inet")
	switch {
	case res.Err != nil:
		return "", fmt.Errorf("netstat probe failed: %w", res.Err)
	case res.ExitCode != 0:
		return "", fmt.Errorf("netstat probe failed: exit code %d", res.ExitCode)
	case strings.TrimSpace(res.Stdout) == "":
		return "", errors.New("netstat probe failed: no table in its answer")
	}
	return res.Stdout, nil
}

// CheckIsolation says for each rule if something connects the two machines. peers are the tags that the service client of Tailscale lists for each name.
// What was not read can hide a connection, so then a rule is not_read, and ok only when all was read. An empty netstatOut was not read.
func CheckIsolation(r probe.CmdRunner, repo string, cfg *config.Config, peers map[string][]string, arePeersRead bool, netstatOut string) []IsolationStatus {
	rules := cfg.IsolationRules()
	var unread []string
	if !arePeersRead {
		unread = append(unread, "the Tailscale service was not read")
	}
	if strings.TrimSpace(netstatOut) == "" {
		unread = append(unread, "the routing table was not read")
	}
	var fleetLinks [][]string
	if b, err := r.ReadFile(filepath.Join(repo, "docs", "infra", "fleet.json")); err == nil {
		var doc struct{ Links [][]string }
		if json.Unmarshal(b, &doc) != nil {
			unread = append(unread, "fleet.json was not read")
		}
		fleetLinks = doc.Links
	} else if !errors.Is(err, fs.ErrNotExist) {
		unread = append(unread, "fleet.json was not read")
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
		} else if len(unread) > 0 {
			st, reasons = "not_read", unread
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
			} else if rep.isLive {
				on = "not read"
			}
			fmt.Fprintf(w, "%-12s %-16s %-9s %-18s %-16s %-13s %s\n", d.ID, d.Role, d.State, d.Tailnet, d.TailscaleName, d.SSHAlias, on)
		}
	}
	for _, iso := range rep.IsolationRules {
		fmt.Fprintf(w, "kept apart: %s -/- %s: %s", iso.From, iso.To, strings.ReplaceAll(iso.Status, "_", " "))
		if iso.Reason != "" {
			fmt.Fprintf(w, " (%s)", iso.Reason)
		}
		fmt.Fprintln(w)
	}
	for _, e := range rep.Errors {
		fmt.Fprintf(w, "ERR %s\n", e)
	}
}
