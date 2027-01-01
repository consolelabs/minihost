package topology

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/devices"
	"github.com/consolelabs/minihost/internal/gate"
	"github.com/consolelabs/minihost/internal/jobnames"
	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/things"
	"github.com/consolelabs/minihost/internal/things/copies"
)

type Options struct {
	Runner        probe.CmdRunner
	ConfigPath    string
	RepoRoot      string
	Home          string
	StateDir      string
	UserAgentsDir string
	RootDaemonDir string
	SystemFilter  string
	Peers         bool
	NoNetwork     bool
	SpeedTest     bool
	Now           time.Time
}

type TopologyReport struct {
	SchemaVersion  int             `json:"schema_version"`
	GeneratedAt    string          `json:"generated_at"`
	Host           string          `json:"host"`
	Machines       []Machine       `json:"machines"`
	Tailnets       []Tailnet       `json:"tailnets"`
	Disks          []Disk          `json:"disks"`
	Services       []Service       `json:"services"`
	Systems        []SystemNode    `json:"systems"`
	Endpoints      []Endpoint      `json:"endpoints"`
	Links          []Link          `json:"links"`
	IsolationRules []IsolationRule `json:"isolation_rules"`
	Network        *NetworkBlock   `json:"network,omitempty"`
	Errors         []string        `json:"errors"`
	NotSetUp       []string        `json:"not_set_up,omitempty"` // names of host-tools.toml that this host does not have
	NoSettings     bool            `json:"no_settings,omitempty"`
}

type Machine struct {
	ID         string   `json:"id"`
	Hostname   string   `json:"hostname"`
	LANIP      string   `json:"lan_ip,omitempty"`
	TailnetIPs []string `json:"tailnet_ips"`
	Roles      []string `json:"roles"`
	Users      []string `json:"users"`
	Reachable  bool     `json:"reachable"`
	NotRead    bool     `json:"not_read,omitempty"` // nobody asked it, so reachable is false and says nothing
}

type Tailnet struct {
	ID    string   `json:"id"`
	Scope string   `json:"scope"`
	Nodes []string `json:"nodes"`
}

type Disk struct {
	ID            string `json:"id"`
	Volume        string `json:"volume"`
	Mount         string `json:"mount"`
	Tier          string `json:"tier"`
	Bus           string `json:"bus"`
	Link          string `json:"link"`
	OwnersEnabled bool   `json:"owners_enabled"`
	UsedPct       int    `json:"used_pct"` // 0 when nobody read it
	OK            bool   `json:"ok"`
	NotRead       bool   `json:"not_read,omitempty"`
	Mounted       bool   `json:"mounted"`
	MaxUsedPct    int    `json:"max_used_pct"`          // from here on it is too full
	BackupLate    string `json:"backup_late,omitempty"` // a sentence when Time Machine writes to it and its last backup is too old
}

type Service struct {
	Name     string `json:"name"`
	Bind     string `json:"bind"`
	Port     int    `json:"port"`
	OwnerJob string `json:"owner_job"`
	Healthy  bool   `json:"healthy"`
	NotRead  bool   `json:"not_read,omitempty"` // nobody asked it, so healthy is false and says nothing
	Title    string `json:"title,omitempty"`    // this and the next two are the words of the settings
	Line     string `json:"line,omitempty"`
	Sign     string `json:"sign,omitempty"`
	// Evidence is what holds the port. Nil when nothing is known, and for a service of another machine.
	Evidence *probe.Evidence `json:"evidence,omitempty"`
}

type SystemNode struct {
	ID    string    `json:"id"`
	Kind  string    `json:"kind"`
	Label string    `json:"label"`
	Jobs  []JobNode `json:"jobs"`
}

type JobNode struct {
	Label              string `json:"label"`
	Domain             string `json:"domain"`
	User               string `json:"user"`
	Owner              string `json:"owner,omitempty"`
	Packaging          string `json:"packaging"`
	AssociatedBundleID string `json:"associated_bundle_id,omitempty"`
	State              string `json:"state"`
	LastExitCode       *int   `json:"last_exit_code"`
	HeartbeatPresent   bool   `json:"heartbeat_present"`
}

type Endpoint struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	URL        string `json:"url"`
	OwnerScope string `json:"owner_scope"`
}

type Link struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Kind   string `json:"kind"`
	Status string `json:"status"`
}

type IsolationRule = devices.IsolationStatus

type NetworkBlock struct {
	CollectedAt    string          `json:"collected_at"`
	CacheAgeSec    int             `json:"cache_age_sec"`
	WAN            WANInfo         `json:"wan"`
	Speed          SpeedInfo       `json:"speed"`
	Latency        LatencyInfo     `json:"latency"`
	DNS            DNSInfo         `json:"dns"`
	Mesh           MeshInfo        `json:"mesh"`
	TailscalePeers []TailscalePeer `json:"tailscale_peers"`
	Tunnels        []TunnelInfo    `json:"tunnels"`

	PrivateNetworks []PrivateNetwork `json:"private_networks"`
	WayOut          string           `json:"way_out"` // own, private (a network says is_way_out) or not_known
}

type WANInfo struct {
	State             string `json:"state"`
	PublicIP          string `json:"public_ip"`
	ISP               string `json:"isp"`
	DoubleNAT         bool   `json:"double_nat"`
	ONTModel          string `json:"ont_model"`
	RouterWANIP       string `json:"router_wan_ip"`
	RouterWANProto    string `json:"router_wan_proto"`
	LinkInternet      int    `json:"link_internet"`
	LANInterface      string `json:"lan_interface"`
	LANIP             string `json:"lan_ip"`
	ForwardedUDPPorts []int  `json:"forwarded_udp_ports"`
	UDPDirect         bool   `json:"udp_direct"`
	PreferredDERP     string `json:"preferred_derp"`
	Source            string `json:"source"`
	Mode              string `json:"mode"`

	// Sources names the fields that Source does not speak for. "fixed" is a word in this code that nobody read.
	Sources map[string]string `json:"sources"`
}

type SpeedInfo struct {
	CachedAt            string   `json:"cached_at,omitempty"`
	Stale               bool     `json:"stale"`
	DownloadMbps        *float64 `json:"download_mbps"`
	UploadMbps          *float64 `json:"upload_mbps"`
	DLResponsivenessRPM *int     `json:"dl_responsiveness_rpm"`
	ULResponsivenessRPM *int     `json:"ul_responsiveness_rpm"`
	BaseRTTMS           *float64 `json:"base_rtt_ms"`
	Source              string   `json:"source"`
	Mode                string   `json:"mode"`
}

type LatencyInfo struct {
	GatewayMS       *float64 `json:"gateway_ms"`
	CloudflareMS    *float64 `json:"cloudflare_1_1_1_1_ms"`
	PreferredDERPMS *float64 `json:"preferred_derp_ms"`
	Source          string   `json:"source"`
	Mode            string   `json:"mode"`
}

type DNSInfo struct {
	Verdict        string   `json:"verdict"`
	RouterIP       string   `json:"router_ip"`
	DoTEnabled     bool     `json:"dot_enabled"`
	DNSSECEnabled  bool     `json:"dnssec_enabled"`
	DoTNotRead     bool     `json:"dot_not_read,omitempty"` // dot_enabled is false then, and that is not "off"
	DNSSECNotRead  bool     `json:"dnssec_not_read,omitempty"`
	DoTServers     []string `json:"dot_servers"`
	LocalResolvers []string `json:"local_resolvers"`
	Source         string   `json:"source"`
	Mode           string   `json:"mode"`
}

type MeshInfo struct {
	State               string     `json:"state"`
	Reason              string     `json:"reason,omitempty"`
	MainRouter          string     `json:"main_router"`
	CPUPct              *float64   `json:"cpu_pct"`
	RAMUsedMB           *int       `json:"ram_used_mb"`
	RAMTotalMB          *int       `json:"ram_total_mb"`
	UptimeSec           *int       `json:"uptime_sec"`
	OnlineClientsTotal  int        `json:"online_clients_total"`
	OfflineClientsKnown int        `json:"offline_clients_known"`
	Nodes               []MeshNode `json:"nodes"`
	Source              string     `json:"source"`
	Mode                string     `json:"mode"`
	Note                string     `json:"note"`
	badPage             string     // "empty", "broken", or "" for a good read, a refused login and silence
}

type MeshNode struct {
	Alias         string `json:"alias"`
	Role          string `json:"role"`
	Online        bool   `json:"online"`
	Backhaul      string `json:"backhaul"`      // "5G wireless" also when nobody knows, the app of today draws it
	BackhaulLink  string `json:"backhaul_link"` // root, wired, wireless or "not known"
	RSSIDBM       *int   `json:"rssi_dbm"`
	SignalGrade   string `json:"signal_grade,omitempty"`
	Firmware      string `json:"firmware"`
	UpdatePending bool   `json:"update_pending"`
	OnlineClients int    `json:"online_clients"`
}

type TailscalePeer struct {
	Node     string   `json:"node"`
	IP       string   `json:"ip"`
	ViaLocal string   `json:"via_local"`
	Online   bool     `json:"online"`
	Path     string   `json:"path"`
	Relay    string   `json:"relay"`
	RTTMS    *float64 `json:"rtt_ms"`
	LastSeen string   `json:"last_seen"`
	Source   string   `json:"source"`
	Mode     string   `json:"mode"`
}

type TunnelInfo struct {
	Name        string   `json:"name"`
	Job         string   `json:"job"`
	Subjob      string   `json:"subjob"`
	State       string   `json:"state"`
	PID         *int     `json:"pid"`
	Restarts    int      `json:"restarts"`
	LastRestart string   `json:"last_restart,omitempty"`
	EdgeColo    string   `json:"edge_colo,omitempty"`
	Connections *int     `json:"connections,omitempty"`
	Routes      []string `json:"routes"`
	Source      string   `json:"source"`
	Mode        string   `json:"mode"`
}

type tsPeerRaw struct {
	ID           string   `json:"ID"`
	HostName     string   `json:"HostName"`
	DNSName      string   `json:"DNSName"`
	TailscaleIPs []string `json:"TailscaleIPs"`
	Online       bool     `json:"Online"`
	Active       bool     `json:"Active"`
	CurAddr      string   `json:"CurAddr"`
	Relay        string   `json:"Relay"`
	LastSeen     string   `json:"LastSeen"`
	Tags         []string `json:"Tags"`
	OS           string   `json:"OS"`
	ExitNode     bool     `json:"ExitNode"`
	ShareeNode   bool     `json:"ShareeNode"`
}

type tsStatusRaw struct {
	Self           tsPeerRaw            `json:"Self"`
	Peer           map[string]tsPeerRaw `json:"Peer"`
	BackendState   string               `json:"BackendState"`
	CurrentTailnet *struct {
		Name           string `json:"Name"`
		MagicDNSSuffix string `json:"MagicDNSSuffix"`
	} `json:"CurrentTailnet"`
}

const (
	brewTailscaleBin    = "/opt/homebrew/opt/tailscale/bin/tailscale"
	brewTailscaleSocket = "/var/run/tailscaled.socket"
	appTailscaleBin     = "/Applications/Tailscale.app/Contents/MacOS/Tailscale"
)

func CollectTopology(ctx context.Context, cfg *config.Config, opts Options) (*TopologyReport, int, error) {
	r := opts.Runner
	if r == nil {
		r = &probe.OSRunner{EstateRootBin: cfg.RootWall.EstateRootBin, AllowSpeedTest: opts.SpeedTest}
	}
	repo := probe.RepoRootFromConfig(opts.ConfigPath, opts.RepoRoot)
	userDir := probe.DefStr(opts.UserAgentsDir, filepath.Join(opts.Home, "Library", "LaunchAgents"))
	rootDir := probe.DefStr(opts.RootDaemonDir, "/Library/LaunchDaemons")
	now := opts.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}

	var mu sync.Mutex
	errs := append([]string{}, cfg.Gone("jobs", "tunnel")...)
	addErr := func(m string) { mu.Lock(); errs = append(errs, m); mu.Unlock() }

	hosts, err := readHostMap(r, cfg)
	if err != nil {
		addErr(err.Error())
	}
	var brewTS, appTS, brewNamed, appNamed tsStatusRaw // half an answer is none, and a peer that it names still counts against a machine
	var brewSaid, appSaid tsAnswer
	var netstatOut string
	var disks []Disk
	var services []Service
	var systems []SystemNode
	var wg, tailscale sync.WaitGroup
	goFn := func(fn func()) { wg.Add(1); go func() { defer wg.Done(); fn() }() }

	tailscale.Add(2)
	goFn(func() {
		defer tailscale.Done()
		res := r.Run(ctx, brewTailscaleBin, "--socket", brewTailscaleSocket, "status", "--json")
		err := gate.ReadJSON(res, &brewNamed)
		if err == nil {
			brewTS = brewNamed
		}
		// Without settings nobody asked for this program, so it is no fault that the Mac does not have it, or that it is off.
		if brewSaid = tsAnswerOf("homebrew", res, brewTS); err != nil && (brewSaid.isHere || !cfg.NoSettings) {
			addErr("tailscale brew status failed: " + err.Error())
		}
	})
	goFn(func() {
		defer tailscale.Done()
		res := r.Run(ctx, appTailscaleBin, "status", "--json")
		err := gate.ReadJSON(res, &appNamed)
		if err == nil {
			appTS = appNamed
		}
		if appSaid = tsAnswerOf("app", res, appTS); err != nil && (appSaid.isHere || !cfg.NoSettings) {
			addErr("tailscale app status failed: " + err.Error())
		}
	})
	goFn(func() {
		var err error
		if netstatOut, err = devices.ReadRoutes(ctx, r); err != nil {
			addErr(err.Error())
		}
	})
	goFn(func() { disks = collectDisks(ctx, r, cfg, now, addErr) })
	goFn(func() {
		tailscale.Wait()
		services = collectServices(ctx, r, hosts.Services, neverAsk(cfg, brewNamed, appNamed), cannotTell(brewSaid, appSaid), ownAddresses(cfg), addErr)
	})
	goFn(func() {
		systems = collectSystems(ctx, r, cfg, opts.Home, userDir, rootDir, opts.SystemFilter, addErr)
	})
	wg.Wait()
	if cfg.NoSettings {
		// Nobody said the port and the router of this Mac, so its own way to the internet does.
		router, port := defaultRoute(netstatOut)
		own := *cfg
		cfg, own.Host.LANInterface, hosts.Internet.RouterIP = &own, port, router
	}
	liveJobs := map[string]bool{}
	for _, s := range systems {
		for _, j := range s.Jobs {
			liveJobs[j.Label] = true
		}
	}
	live := func(l string) string { return jobnames.Live(l, func(s string) bool { return liveJobs[s] }) }
	for i := range services {
		services[i].OwnerJob = live(services[i].OwnerJob)
	}
	addEvidence(ctx, r, cfg, opts.Home, services, userDir, rootDir)

	peerOnline := map[string]bool{}
	for _, ts := range []tsStatusRaw{brewTS, appTS} {
		for _, p := range ts.Peer {
			node := tsShortName(p)
			if p.Online {
				peerOnline[node] = true
			}
			for _, ip := range p.TailscaleIPs {
				if p.Online && !strings.Contains(ip, ":") {
					peerOnline[ip] = true
				}
			}
		}
	}

	isBarred := neverAsk(cfg, brewNamed, appNamed)
	if ip := hosts.Internet.RouterIP; isBarred(ip) {
		addErr("host map: router_ip " + ip + " is a machine of never_connect, so the router was not asked")
		hosts.Internet.RouterIP = ""
	}
	machines := buildMachines(ctx, r, cfg, hosts.Machines, peerOnline, opts.Peers, isBarred, cannotTell(brewSaid, appSaid), addErr)
	up := map[string]bool{}
	for _, m := range machines {
		up[m.ID] = m.Reachable
	}
	links := orEmpty(hosts.Links)
	for i := range links {
		links[i].Status = linkStatus(up[links[i].To])
	}
	peers := map[string][]string{}
	for _, p := range brewNamed.Peer {
		peers[tsShortName(p)] = append(peers[tsShortName(p)], p.Tags...)
	}
	iso := devices.CheckIsolation(r, repo, cfg, peers, brewSaid.knowsPeers(), netstatOut)

	var netBlock *NetworkBlock
	if !opts.NoNetwork {
		netBlock = collectNetwork(ctx, r, cfg, hosts, opts, brewTS, appTS, netstatOut, now, addErr)
		for i := range netBlock.Tunnels {
			netBlock.Tunnels[i].Job = live(netBlock.Tunnels[i].Job)
		}
		netBlock.PrivateNetworks, netBlock.WayOut = collectPrivateNetworks(ctx, r, cfg, []tsAnswer{brewSaid, appSaid}, netBlock, netstatOut, now)
	}

	sort.Strings(errs)
	rep := &TopologyReport{
		SchemaVersion:  1,
		GeneratedAt:    now.UTC().Format(time.RFC3339),
		Host:           cfg.Host.Name,
		Machines:       machines,
		Tailnets:       orEmpty(hosts.Tailnets),
		Disks:          disks,
		Services:       toldServices(services, cfg.Things.Service),
		Systems:        systems,
		Endpoints:      buildEndpoints(r, cfg, hosts.Endpoint),
		Links:          links,
		IsolationRules: iso,
		Network:        netBlock,
		Errors:         errs,
		NotSetUp:       cfg.NotSetUp("clusters", "disk_links", "host_map", "jobs", "router", "systems", "tunnel"),
		NoSettings:     cfg.NoSettings,
	}
	if len(rep.Errors) > 0 {
		return rep, 2, nil
	}
	return rep, evalExitCode(rep), nil
}

func evalExitCode(rep *TopologyReport) int {
	for _, l := range rep.Links {
		if l.Status != "ok" {
			return 1
		}
	}
	for _, r := range rep.IsolationRules {
		if r.Status != "ok" {
			return 1
		}
	}
	for _, d := range rep.Disks {
		if !d.OK {
			return 1
		}
	}
	if n := rep.Network; n != nil {
		if n.WAN.State != "up" || n.Speed.Stale || n.Mesh.Reason != config.NotSetUp && (n.DNS.Verdict != "ok" || n.Mesh.State != "ok") {
			return 1
		}
		for _, t := range n.Tunnels {
			if t.State != "up" {
				return 1
			}
		}
	}
	return 0
}

// defaultRoute reads the router and the port of the first default line of netstat.
func defaultRoute(table string) (router, port string) {
	for _, line := range strings.Split(table, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || f[0] != "default" || config.PlainAddr(f[1]) != nil {
			continue
		}
		return f[1], f[3]
	}
	return "", ""
}

// peerReachable asks the machine itself when Tailscale calls it offline: Tailscale can be wrong about an idle peer.
func peerReachable(ctx context.Context, r probe.CmdRunner, online map[string]bool, ip string) bool {
	if online[ip] {
		return true
	}
	np, ok := r.(probe.NetProber)
	return ok && np.TCPCheck(ctx, net.JoinHostPort(ip, "22"))
}

func linkStatus(ok bool) string {
	if ok {
		return "ok"
	}
	return "degraded"
}

func tsShortName(p tsPeerRaw) string {
	if p.DNSName != "" {
		if h, _, ok := strings.Cut(strings.TrimSuffix(p.DNSName, "."), "."); ok && h != "" {
			return h
		}
	}
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(p.HostName), " ", "-"))
}

// peerName is the name that is told. Without a DNS name it is the one that the device gave itself, and that can hold an e-mail address.
func peerName(p tsPeerRaw) string {
	if name := tsShortName(p); !strings.Contains(name, "@") {
		return name
	}
	return "Device"
}

func hasTag(tags []string, want string) bool {
	for _, t := range tags {
		if t == want {
			return true
		}
	}
	return false
}

// answersSSH asks first where the name leads: an ssh alias can stand for another host, or go over one.
func answersSSH(ctx context.Context, r probe.CmdRunner, cfg *config.Config, one mapMachine, addErr func(string)) bool {
	if _, err := gate.CheckNew(ctx, r, cfg, config.DeviceSpec{ID: one.ID, SSHAlias: one.SSH, TailscaleIP: append(one.TailnetIPs, "")[0]}); err != nil {
		addErr("machine " + one.ID + " was not asked over ssh: " + err.Error())
		return false
	}
	sr := r.Run(ctx, "/usr/bin/ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=3", one.SSH, "true")
	return sr.Err == nil && sr.ExitCode == 0
}

func buildMachines(ctx context.Context, r probe.CmdRunner, cfg *config.Config, known []mapMachine, online map[string]bool, askPeers bool, isBarred, mayBeBarred func(string) bool, addErr func(string)) []Machine {
	type answer struct{ isUp, notRead bool }
	out, asked := []Machine{}, map[string]answer{}
	for _, one := range known {
		m := one.Machine
		m.Reachable = !one.Away
		if one.Self {
			m.Hostname, m.LANIP, m.TailnetIPs = probe.DefStr(cfg.Host.LocalHostname, cfg.Host.Name), cfg.Host.LANIP, []string{}
			for _, n := range cfg.Network.Tailscale.Nodes {
				m.TailnetIPs = append(m.TailnetIPs, n.ExpectedIP)
			}
		}
		if one.Peer != "" && !one.Away && !one.Self {
			a, known := asked[one.Peer]
			// Whatever the map says, nobody connects to a machine of never_connect.
			if slices.ContainsFunc(append([]string{m.ID, m.Hostname, m.LANIP, one.Peer, one.SSH}, m.TailnetIPs...), isBarred) {
				a = answer{}
			} else if !known {
				ip := append(m.TailnetIPs, "")[0]
				if a.isUp = online[one.Peer] || online[ip]; !a.isUp && mayBeBarred(ip) {
					a.notRead = true
				} else if !a.isUp && ip != "" {
					a.isUp = peerReachable(ctx, r, online, ip)
				}
				if a.isUp && askPeers && one.SSH != "" {
					// Nobody knows where an alias leads before ssh says it, so here each client has to be read.
					if a.notRead = mayBeBarred(""); a.notRead {
						a.isUp = false
					} else {
						a.isUp = answersSSH(ctx, r, cfg, one, addErr)
					}
				}
				asked[one.Peer] = a
			}
			m.Reachable, m.NotRead = a.isUp, a.notRead
		}
		m.TailnetIPs, m.Roles, m.Users = orEmpty(m.TailnetIPs), orEmpty(m.Roles), orEmpty(m.Users)
		out = append(out, m)
	}
	return out
}

// A disk is too full from 80% on. One of Time Machine fills on purpose, and macOS removes its oldest backups: only over 97% it is too full.
const fullPct, fullBackupPct = 80, 98

func collectDisks(ctx context.Context, r probe.CmdRunner, cfg *config.Config, now time.Time, addErr func(string)) []Disk {
	out := []Disk{}
	if df := r.Run(ctx, "/bin/df", "-k", cfg.Storage.Internal.Mount); df.Err != nil {
		addErr("df probe failed: " + df.Err.Error())
	} else if pct := probe.UsedPctOf(df, cfg.Storage.Internal.Mount); pct == nil {
		addErr(fmt.Sprintf("df probe failed: exit %d without the inside disk", df.ExitCode))
	} else {
		out = append(out, Disk{ID: "internal", Volume: "/", Mount: cfg.Storage.Internal.Mount, Tier: "hot", Bus: "NVMe", Link: "internal", OwnersEnabled: true, UsedPct: *pct, OK: *pct < cfg.Storage.Internal.MaxUsedPct, Mounted: true, MaxUsedPct: cfg.Storage.Internal.MaxUsedPct})
	}
	links := probe.HostDiskLinks(ctx, r.Run, cfg)
	if links.NotRead != "" {
		addErr(links.NotRead)
	}
	var backups []string
	late, asked := "", true
	if len(cfg.Storage.External) > 0 {
		backups, late, asked = copies.TimeMachineDisks(ctx, things.Env{Run: r.Run, Now: func() time.Time { return now }})
	}
	for _, ext := range cfg.Storage.External {
		mount := "/Volumes/" + ext.Volume
		d := Disk{ID: ext.ID, Volume: ext.Volume, Mount: mount, Tier: ext.Tier, Bus: links.Table[ext.Volume][0], Link: links.Link(ext.Volume), MaxUsedPct: fullPct}
		// Only a disk of Time Machine has a quota in the settings, so that names it when macOS is silent.
		if slices.Contains(backups, mount) || !asked && ext.QuotaGB > 0 {
			d.MaxUsedPct, d.BackupLate = fullBackupPct, late
		}
		if ext.MaxUsedPct > 0 {
			d.MaxUsedPct = ext.MaxUsedPct
		}
		if links.NotRead != "" {
			d.Bus = "not read"
		}
		info, notRead := probe.ReadVolume(ctx, r.Run, ext.Volume)
		if notRead != "" {
			d.NotRead = true
			addErr(notRead)
		} else if info != nil {
			d.OwnersEnabled = strings.EqualFold(info["Owners"], "Enabled")
			d.Bus = probe.DefStr(d.Bus, info["Protocol"])
			d.Mounted = info["Mount Point"] != ""
			d.OK = d.Mounted && (!links.Judged() || strings.EqualFold(d.Bus, ext.RequiredBus)) && (!ext.OwnersEnabled || d.OwnersEnabled)
		}
		if d.Mounted || d.NotRead {
			if pct := probe.UsedPctOf(r.Run(ctx, "/bin/df", "-k", mount), mount); pct != nil {
				d.UsedPct = *pct
			}
		}
		out = append(out, d)
	}
	return out
}

func collectServices(ctx context.Context, r probe.CmdRunner, known []Service, isBarred, mayBeBarred func(string) bool, own []string, addErr func(string)) []Service {
	defs := orEmpty(known)
	np, hasNP := r.(probe.NetProber)
	for i := range defs {
		if isBarred(defs[i].Bind) {
			addErr("host map: service " + defs[i].Name + " is on a machine of never_connect, so it was not asked")
		} else if !isOwn(own, defs[i].Bind) && !isHomeAddress(defs[i].Bind) && mayBeBarred(defs[i].Bind) {
			defs[i].NotRead = true
			addErr("host map: service " + defs[i].Name + " was not asked, because only Tailscale can say whose address it has, and a Tailscale client was not read")
		} else if hasNP {
			defs[i].Healthy = np.TCPCheck(ctx, net.JoinHostPort(defs[i].Bind, strconv.Itoa(defs[i].Port)))
		}
	}
	return defs
}

// ownAddresses are the ones of this Mac, as the settings say them.
func ownAddresses(cfg *config.Config) []string {
	own := []string{"127.0.0.1", "::1", "localhost", "0.0.0.0", "*", cfg.Host.LANIP}
	for _, n := range cfg.Network.Tailscale.Nodes {
		own = append(own, n.ExpectedIP)
	}
	return own
}

func isOwn(own []string, at string) bool {
	ip, err := netip.ParseAddr(plain(at))
	return err == nil && (ip.IsLoopback() || ip.IsUnspecified()) || slices.ContainsFunc(own, func(one string) bool { return plain(one) == plain(at) })
}

// isHomeAddress: Tailscale gives no address out of the ranges of a home network, so it could not bar one either.
func isHomeAddress(at string) bool {
	ip, err := netip.ParseAddr(plain(at))
	return err == nil && ip.Is4() && ip.IsPrivate()
}

// addEvidence says what holds the port of each service of this Mac. lsof names only the processes of this user, so for a service
// of another account launchd says the process of its job, and else its plist says what it starts.
func addEvidence(ctx context.Context, r probe.CmdRunner, cfg *config.Config, home string, all []Service, userDir, rootDir string) {
	if len(all) == 0 {
		return
	}
	evidence := probe.NewEvidenceReader(ctx, r, home)
	defer evidence.Wait()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	holders := parsePortHolders(r.Run(ctx, "/usr/sbin/lsof", "-nP", "-iTCP", "-sTCP:LISTEN", "-Fpn").Stdout)
	plists := []map[string]string{probe.PlistSet(r, userDir), probe.PlistSet(r, rootDir)}
	mine := ownAddresses(cfg)
	ofRoot := map[string]int{} // the process of each job that launchd was asked for
	for i, s := range all {
		if s.Bind == "" || !slices.Contains(mine, s.Bind) {
			continue
		}
		var m probe.PlistMeta
		for _, set := range plists {
			if path := set[s.OwnerJob]; path != "" && m.Label == "" {
				b, _ := r.ReadFile(path)
				m = probe.ReadPlistMeta(b)
			}
		}
		port := ":" + strconv.Itoa(s.Port)
		pid := holders[net.JoinHostPort(s.Bind, port[1:])]
		if pid == 0 {
			pid = holders["*"+port]
		}
		if jr, ok := r.(probe.JobReader); ok && pid == 0 && m.Label != "" && plists[1][s.OwnerJob] != "" {
			if _, isAsked := ofRoot[s.OwnerJob]; !isAsked {
				job, _ := jr.ReadJob(ctx, "system/"+s.OwnerJob)
				ofRoot[s.OwnerJob] = job.PID
			}
			pid = ofRoot[s.OwnerJob]
		}
		all[i].Evidence = evidence.Service(m, pid)
	}
}

// parsePortHolders gives the process of each address, as lsof writes it. launchd holds a port only for others.
func parsePortHolders(out string) map[string]int {
	holders, pid := map[string]int{}, 0
	for _, line := range strings.Split(out, "\n") {
		if n, ok := strings.CutPrefix(line, "p"); ok {
			pid, _ = strconv.Atoi(n)
		} else if at, ok := strings.CutPrefix(line, "n"); ok && pid > 1 && holders[at] == 0 {
			holders[at] = pid
		}
	}
	return holders
}

// toldServices adds what the settings say about each service. A name that is no service here changes nothing.
func toldServices(all []Service, told []config.ServiceSpec) []Service {
	for i := range all {
		for _, t := range told {
			if t.Name == all[i].Name {
				all[i].Title, all[i].Line, all[i].Sign = t.Title, t.Line, t.Sign
			}
		}
	}
	return all
}

func collectSystems(ctx context.Context, r probe.CmdRunner, cfg *config.Config, home, userDir, rootDir, sysFilter string, addErr func(string)) []SystemNode {
	path := cfg.Tool("systems")
	if path == "" {
		return []SystemNode{}
	}
	b, err := r.ReadFile(path)
	if err != nil {
		addErr("systems.json read failed: " + err.Error())
		return []SystemNode{}
	}
	var doc struct {
		Systems []struct{ ID, Kind, Label string } `json:"systems"`
		Jobs    map[string]string                  `json:"jobs"`
		Owners  map[string]string                  `json:"owners"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		addErr("systems.json parse failed: " + err.Error())
		return []SystemNode{}
	}
	hbByJob := map[string]string{}
	for _, j := range cfg.Jobs {
		if j.HeartbeatFile != "" && !strings.HasPrefix(j.HeartbeatFile, "op://") {
			hbByJob[j.Label] = j.HeartbeatFile
		}
	}
	userPlists := probe.PlistSet(r, userDir)
	rootPlists := probe.PlistSet(r, rootDir)
	lcRes := r.Run(ctx, "/bin/launchctl", "list")
	lcMap := probe.ParseLaunchctlList(lcRes.Stdout)
	mjBin := cfg.Tool("jobs")

	bySys := map[string][]JobNode{}
	labels := make([]string, 0, len(doc.Jobs))
	for lbl := range doc.Jobs {
		labels = append(labels, lbl)
	}
	sort.Strings(labels)
	for _, lbl := range labels {
		sid, owner := doc.Jobs[lbl], doc.Owners[lbl]
		hbFile := probe.DefStr(hbByJob[lbl], hbByJob[jobnames.Other(lbl)])
		lbl = jobnames.Live(lbl, func(l string) bool { return userPlists[l] != "" || rootPlists[l] != "" })
		if sysFilter != "" && sid != sysFilter {
			continue
		}
		var domain, user, pkg, bid, state string
		var exitCode *int
		if p, ok := rootPlists[lbl]; ok {
			domain, user = "system", "root"
			pb, _ := r.ReadFile(p)
			pkg, bid = probe.PkgInfo(probe.ReadPlistMeta(pb))
			var stRes probe.CmdResult
			if mjBin != "" {
				stRes = r.Run(ctx, "/bin/bash", mjBin, "status", lbl)
			}
			if mjBin != "" && stRes.Err == nil && stRes.ExitCode == 0 {
				st := probe.ParseMiniJobsStatus(probe.ScrubLaunchctlEnv(stRes.Stdout))
				exitCode = st.LastExitCode
				if st.Running {
					state = "running"
				} else {
					state = "stopped"
				}
			} else {
				state = "unknown"
			}
		} else if p, ok := userPlists[lbl]; ok {
			domain, user = cfg.GUIDomain(), cfg.Host.AutologinUser
			pb, _ := r.ReadFile(p)
			pkg, bid = probe.PkgInfo(probe.ReadPlistMeta(pb))
			if e, loaded := lcMap[lbl]; loaded {
				c := e[1]
				exitCode = &c
				if e[0] >= 0 {
					state = "running"
				} else {
					state = "loaded"
				}
			} else if lcRes.Err != nil || lcRes.ExitCode != 0 {
				state = "unknown"
			} else {
				state = "unloaded"
			}
		} else {
			continue
		}
		hbPresent := false
		if hbFile != "" {
			if st, serr := r.Stat(probe.ExpandPath(hbFile, home)); serr == nil && st.Exists {
				hbPresent = true
			}
		}
		bySys[sid] = append(bySys[sid], JobNode{
			Label: lbl, Domain: domain, User: user, Owner: owner,
			Packaging: pkg, AssociatedBundleID: bid, State: state,
			LastExitCode: exitCode, HeartbeatPresent: hbPresent,
		})
	}
	out := []SystemNode{}
	for _, s := range doc.Systems {
		if sysFilter != "" && s.ID != sysFilter {
			continue
		}
		if jobs := bySys[s.ID]; len(jobs) > 0 {
			out = append(out, SystemNode{ID: s.ID, Kind: s.Kind, Label: s.Label, Jobs: jobs})
		}
	}
	return out
}

func buildEndpoints(r probe.CmdRunner, cfg *config.Config, known []Endpoint) []Endpoint {
	out := orEmpty(known)
	if b, err := r.ReadFile(cfg.Tool("clusters")); err == nil {
		var doc struct {
			Clusters map[string]struct{ URL string } `json:"clusters"`
		}
		if json.Unmarshal(b, &doc) == nil {
			keys := make([]string, 0, len(doc.Clusters))
			for k := range doc.Clusters {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				if doc.Clusters[k].URL != "" {
					out = append(out, Endpoint{ID: "watchkeeper-" + k, Kind: "worker", URL: doc.Clusters[k].URL, OwnerScope: k})
				}
			}
		}
	}
	return out
}

func writeFileAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
