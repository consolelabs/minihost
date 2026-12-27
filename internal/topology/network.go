package topology

import (
	"context"
	"encoding/json"
	"math"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/probe"
)

var (
	derpCodes = map[int]string{
		1: "nyc", 2: "sfo", 3: "sin", 4: "fra", 5: "syd", 6: "bom", 7: "tok", 8: "lhr",
		9: "dfw", 10: "sea", 11: "sao", 12: "ord", 13: "den", 14: "ams", 15: "jnb", 16: "mia",
		17: "lax", 18: "par", 19: "mad", 20: "hkg", 21: "tor", 22: "waw", 23: "dbi", 25: "nai",
		26: "nue", 27: "iad", 28: "hel",
	}
	pingAvgRe      = regexp.MustCompile(`round-trip min/avg/max(?:/stddev)?\s*=\s*[0-9.]+/([0-9.]+)/`)
	tsPingDERPRe   = regexp.MustCompile(`via DERP\(([^)]+)\)\s+in\s+([0-9.]+)ms`)
	tsPingDirectRe = regexp.MustCompile(`via [0-9a-fA-F.:]+\s+in\s+([0-9.]+)ms`)
	tunnelLineRe   = regexp.MustCompile(`^(\S+)\s+(up|down)(?:\s+\(pid\s+([0-9]+)\))?\s+restarts\s+([0-9]+)`)
	supervisedRe   = regexp.MustCompile(`^tunnel-serve\s+\S+\s+\S+\s+\S+\s+(.*)`)
	pidNumRe       = regexp.MustCompile(`pid\s+([0-9]+)`)
	ipv4LineRe     = regexp.MustCompile(`^\s*0\s*:\s*([0-9]+\.[0-9]+\.[0-9]+\.[0-9]+)\s*$`)
	uptimeSecRe    = regexp.MustCompile(`\((\d+)\s+secs`)
)

const asusBundlePy = `import json, sys
from asus_mesh import cli, client
out = {"dns": {"server": sys.argv[1], "verdict": "unreachable", "nvram": {}, "dnspriv_servers": []}, "wan_nvram": {}}
try:
    probes = [{"name": n, "cd": cd, "status": cli._dig_status(sys.argv[1], n, cd)} for n in cli.DNS_PROBE_NAMES for cd in (False, True)]
    out["dns"]["verdict"] = cli.dns_verdict(probes)
except Exception as e:
    out["dns_error"] = str(e)
try:
    tok = client.login()
    cfg = client.loads_lenient(client.appget(tok, "get_cfg_clientlist()", "AiMesh.asp")).get("get_cfg_clientlist", [])
    mem = client.loads_lenient(client.appget(tok, "memory_usage(appobj)")).get("memory_usage", {})
    up = client.loads_lenient(client.appget(tok, "uptime()")).get("uptime", "")
    cpu = cli._cpu_pct(tok)
    nv = client.nvram(tok, "link_internet", "wan0_state_t", "wan0_ipaddr", "wan0_proto", *cli.DNS_NVRAM_KEYS, "dnspriv_rulelist")
    out["wan_nvram"] = {k: str(nv.get(k, "") or "") for k in ("link_internet", "wan0_state_t", "wan0_ipaddr", "wan0_proto")}
    out["dns"]["nvram"] = {k: str(nv.get(k, "") or "") for k in cli.DNS_NVRAM_KEYS}
    out["dns"]["dnspriv_servers"] = cli.parse_rulelist(nv.get("dnspriv_rulelist", ""))
    alias_by_mac = {(n.get("mac") or "").upper(): (n.get("alias") or n.get("model_name") or "?") for n in cfg}
    grp = client.loads_lenient(client.appget(tok, "get_allclientlist()")).get("get_allclientlist", {})
    det = client.loads_lenient(client.appget(tok, "get_clientlist()")).get("get_clientlist", {})
    by_alias = {}
    for nm, bands in grp.items():
        al = alias_by_mac.get((nm or "").upper(), "unknown")
        by_alias[al] = by_alias.get(al, 0) + sum(len(macs) for macs in (bands or {}).values() if isinstance(macs, dict))
    offline = sum(1 for k, v in det.items() if isinstance(v, dict) and ":" in k and str(v.get("isOnline")) != "1")
    out["mesh"] = {"cpu_pct": cpu, "mem": {"used": int(mem.get("used") or 0), "total": int(mem.get("total") or 0)}, "uptime": up, "nodes": cfg, "online_clients_by_alias": by_alias, "offline_clients_known": offline}
except (SystemExit, Exception) as e:
    out["mesh_error"] = str(e)
    if not isinstance(e, (SystemExit, OSError)):  # not a refused login, and not silence
        out["bad_page"] = "broken" if getattr(e, "doc", "x").strip() else "empty"
print(json.dumps(out))
`

func collectNetwork(ctx context.Context, r probe.CmdRunner, cfg *config.Config, hosts *hostMap, opts Options, brewTS, appTS tsStatusRaw, _ string, now time.Time, addErr func(string)) *NetworkBlock {
	nb := &NetworkBlock{
		CollectedAt: now.UTC().Format(time.RFC3339),
		WAN: WANInfo{
			State: "down", ISP: hosts.Internet.ISP, DoubleNAT: hosts.Internet.DoubleNAT, ONTModel: hosts.Internet.ONTModel,
			LANInterface: probe.DefStr(cfg.Host.LANInterface, "en1"), ForwardedUDPPorts: orEmpty(hosts.Internet.ForwardedUDPPorts),
			Source: "tailscale_netcheck+asus_nvram+ipconfig", Mode: "live",
			Sources: map[string]string{"isp": "fixed", "double_nat": "fixed", "ont_model": "fixed", "forwarded_udp_ports": "fixed"},
		},
		Speed:   SpeedInfo{Source: "networkQuality -c", Mode: "cached_6h", Stale: true},
		Latency: LatencyInfo{Source: "ping+tailscale_netcheck", Mode: "live_5m"},
		DNS: DNSInfo{
			Verdict: "unreachable", RouterIP: hosts.Internet.RouterIP, DoTServers: []string{},
			LocalResolvers: []string{}, Source: "asus_mesh_dns+scutil", Mode: "live_5m",
		},
		Mesh: MeshInfo{
			State: "blind", Nodes: []MeshNode{}, Source: "asus_mesh_status+clients", Mode: "live_5m",
			Note: "per-node CPU/RAM/temp not exposed by AiMesh API; counts only, zero client MACs or names",
		},
		TailscalePeers: []TailscalePeer{},
		Tunnels:        []TunnelInfo{},
	}

	var wg sync.WaitGroup
	goFn := func(fn func()) { wg.Add(1); go func() { defer wg.Done(); fn() }() }
	var mu sync.Mutex
	var derpMS *float64

	goFn(func() {
		res := r.Run(ctx, brewTailscaleBin, "--socket", brewTailscaleSocket, "netcheck", "--format=json")
		ip, udp, code, rtt := parseNetcheck(res.Stdout)
		if ip == "" {
			ip = probe.PublicIP(ctx, r)
		}
		mu.Lock()
		nb.WAN.PublicIP, nb.WAN.UDPDirect, nb.WAN.PreferredDERP = ip, udp, code
		derpMS = rtt
		if ip != "" {
			nb.WAN.State = "up"
		}
		mu.Unlock()
	})
	goFn(func() {
		ipc := r.Run(ctx, "/usr/sbin/ipconfig", "getsummary", nb.WAN.LANInterface)
		ip := parseIPConfigIPv4(ipc.Stdout)
		mu.Lock()
		nb.WAN.LANIP = ip
		mu.Unlock()
	})
	goFn(func() {
		var gw *float64
		if ip := hosts.Internet.RouterIP; ip != "" {
			gw = parsePingAvg(r.Run(ctx, "/sbin/ping", "-c", "3", "-W", "1000", ip).Stdout)
		}
		cf := parsePingAvg(r.Run(ctx, "/sbin/ping", "-c", "3", "-W", "1000", "1.1.1.1").Stdout)
		mu.Lock()
		nb.Latency.GatewayMS, nb.Latency.CloudflareMS = gw, cf
		mu.Unlock()
	})
	goFn(func() {
		sp := collectSpeed(ctx, r, opts, now)
		mu.Lock()
		nb.Speed = sp
		mu.Unlock()
	})
	goFn(func() {
		resolvers := parseScutilResolvers(r.Run(ctx, "/usr/sbin/scutil", "--dns").Stdout)
		mu.Lock()
		nb.DNS.LocalResolvers = resolvers
		mu.Unlock()
	})
	goFn(func() {
		mesh, dns, wan := collectASUS(ctx, r, cfg.Tool("router"), hosts.Internet.RouterIP)
		if gone := cfg.Gone("router"); len(gone) > 0 {
			mesh.Reason = gone[0]
		}
		if mesh.State == "blind" && mesh.Reason != config.NotSetUp {
			addErr("router read failed: " + mesh.Reason)
		}
		mu.Lock()
		nb.Mesh = mesh
		nb.DNS.DoTNotRead, nb.DNS.DNSSECNotRead = dns.DoTNotRead, dns.DNSSECNotRead
		nb.DNS.Verdict, nb.DNS.DoTEnabled, nb.DNS.DNSSECEnabled, nb.DNS.DoTServers = dns.Verdict, dns.DoTEnabled, dns.DNSSECEnabled, dns.DoTServers
		nb.WAN.RouterWANIP, nb.WAN.RouterWANProto, nb.WAN.LinkInternet = wan.RouterWANIP, wan.RouterWANProto, wan.LinkInternet
		if nb.WAN.LinkInternet == 0 && nb.WAN.State == "up" && wan.RouterWANIP != "" {
			nb.WAN.State = "degraded"
		}
		mu.Unlock()
	})
	goFn(func() {
		peers := collectTailscalePeers(ctx, r, cfg, brewTS, appTS)
		mu.Lock()
		nb.TailscalePeers = peers
		mu.Unlock()
	})
	goFn(func() {
		tunnels := collectTunnels(ctx, r, hosts, cfg.Tool("tunnel"), opts.Home)
		mu.Lock()
		nb.Tunnels = tunnels
		mu.Unlock()
	})
	wg.Wait()
	nb.Latency.PreferredDERPMS = derpMS
	return nb
}

func parseNetcheck(raw string) (publicIP string, udp bool, derpCode string, derpRTT *float64) {
	idx := strings.IndexByte(raw, '{')
	if idx < 0 {
		return "", false, "", nil
	}
	var nc struct {
		UDP             bool           `json:"UDP"`
		PreferredDERP   int            `json:"PreferredDERP"`
		RegionV4Latency map[string]int `json:"RegionV4Latency"`
		GlobalV4        string         `json:"GlobalV4"`
	}
	if json.Unmarshal([]byte(raw[idx:]), &nc) != nil {
		return "", false, "", nil
	}
	ip := nc.GlobalV4
	if h, _, ok := strings.Cut(ip, ":"); ok {
		ip = h
	}
	code := derpCodes[nc.PreferredDERP]
	if ns, ok := nc.RegionV4Latency[strconv.Itoa(nc.PreferredDERP)]; ok && ns > 0 {
		ms := math.Round(float64(ns)/1e5) / 10
		derpRTT = &ms
	}
	return ip, nc.UDP, code, derpRTT
}

func parseIPConfigIPv4(raw string) string {
	for _, line := range strings.Split(raw, "\n") {
		if m := ipv4LineRe.FindStringSubmatch(line); len(m) == 2 {
			return m[1]
		}
	}
	return ""
}

func parsePingAvg(raw string) *float64 {
	m := pingAvgRe.FindStringSubmatch(raw)
	if len(m) != 2 {
		return nil
	}
	v, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return nil
	}
	v = math.Round(v*10) / 10
	return &v
}

func parseScutilResolvers(raw string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "nameserver[") {
			continue
		}
		_, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		if v == "" || strings.Contains(v, ":") || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func collectSpeed(ctx context.Context, r probe.CmdRunner, opts Options, now time.Time) SpeedInfo {
	sp := SpeedInfo{Source: "networkQuality -c", Mode: "cached_6h", Stale: true}
	if opts.SpeedTest {
		res := r.Run(ctx, "/usr/bin/networkQuality", "-c")
		if res.Err != nil || res.ExitCode != 0 {
			return sp
		}
		parsed, ok := parseNetworkQuality([]byte(res.Stdout), now, false, "live_opt_in")
		if !ok {
			return sp
		}
		if opts.StateDir != "" {
			_ = writeFileAtomic(filepath.Join(opts.StateDir, "net-speed-last.json"), []byte(res.Stdout))
		}
		return parsed
	}
	cacheDir := opts.StateDir
	if cacheDir == "" && opts.Home != "" {
		cacheDir = filepath.Join(opts.Home, ".local", "state", "minihost")
	}
	if cacheDir == "" {
		return sp
	}
	b, err := r.ReadFile(filepath.Join(cacheDir, "net-speed-last.json"))
	if err != nil {
		return sp
	}
	parsed, ok := parseNetworkQuality(b, now, true, "cached_6h")
	if !ok {
		return sp
	}
	return parsed
}

func parseNetworkQuality(b []byte, now time.Time, checkAge bool, mode string) (SpeedInfo, bool) {
	var raw struct {
		DLThroughput     float64 `json:"dl_throughput"`
		ULThroughput     float64 `json:"ul_throughput"`
		DLResponsiveness float64 `json:"dl_responsiveness"`
		ULResponsiveness float64 `json:"ul_responsiveness"`
		BaseRTT          float64 `json:"base_rtt"`
		EndDate          string  `json:"end_date"`
		CachedAt         string  `json:"cached_at"`
	}
	if json.Unmarshal(b, &raw) != nil {
		return SpeedInfo{}, false
	}
	sp := SpeedInfo{Source: "networkQuality -c", Mode: mode, Stale: false}
	if raw.DLThroughput > 0 {
		v := math.Round(raw.DLThroughput/1e5) / 10
		sp.DownloadMbps = &v
	}
	if raw.ULThroughput > 0 {
		v := math.Round(raw.ULThroughput/1e5) / 10
		sp.UploadMbps = &v
	}
	if raw.DLResponsiveness > 0 {
		v := int(math.Round(raw.DLResponsiveness))
		sp.DLResponsivenessRPM = &v
	}
	if raw.ULResponsiveness > 0 {
		v := int(math.Round(raw.ULResponsiveness))
		sp.ULResponsivenessRPM = &v
	}
	if raw.BaseRTT > 0 {
		v := math.Round(raw.BaseRTT*10) / 10
		sp.BaseRTTMS = &v
	}
	ts := probe.DefStr(raw.EndDate, raw.CachedAt)
	if ts == "" {
		sp.CachedAt = now.UTC().Format(time.RFC3339)
	} else {
		sp.CachedAt = ts
		t, err := time.Parse(time.RFC3339, ts)
		if err != nil { // networkQuality writes the time of this Mac without its zone
			t, err = time.ParseInLocation("2006-01-02 15:04:05", ts, time.Local)
		}
		if err == nil {
			sp.CachedAt = t.UTC().Format(time.RFC3339)
		}
		sp.Stale = checkAge && (err != nil || now.Sub(t) > 24*time.Hour)
	}
	return sp, true
}

// collectASUS asks a second time after a bad page: the router lets one login read at a time and gives the other an empty page.
func collectASUS(ctx context.Context, r probe.CmdRunner, module, routerIP string) (MeshInfo, DNSInfo, WANInfo) {
	mesh, dns, wan := readASUS(ctx, r, module, routerIP)
	if mesh.badPage == "" {
		return mesh, dns, wan
	}
	select {
	case <-ctx.Done():
	case <-time.After(3 * time.Second):
		// A second read that the time limit cut says less than the first one.
		if m, d, w := readASUS(ctx, r, module, routerIP); m.State != "blind" || ctx.Err() == nil {
			mesh, dns, wan = m, d, w
		}
	}
	if mesh.badPage != "" {
		article := map[string]string{"empty": "an ", "broken": "a "}[mesh.badPage]
		mesh.Reason = "the router gave " + article + mesh.badPage + " page, another program may be reading it (" + mesh.Reason + ")"
	}
	return mesh, dns, wan
}

func readASUS(ctx context.Context, r probe.CmdRunner, module, routerIP string) (MeshInfo, DNSInfo, WANInfo) {
	mesh := MeshInfo{
		State: "blind", Nodes: []MeshNode{}, Source: "asus_mesh_status+clients", Mode: "live_5m",
		Note: "per-node CPU/RAM/temp not exposed by AiMesh API; counts only, zero client MACs or names",
	}
	dns := DNSInfo{Verdict: "unreachable", RouterIP: routerIP, DoTServers: []string{}, DoTNotRead: true, DNSSECNotRead: true, Source: "asus_mesh_dns+scutil", Mode: "live_5m"}
	var wan WANInfo

	if module == "" || routerIP == "" {
		mesh.Reason = config.NotSetUp
		return mesh, dns, wan
	}
	res := r.Run(ctx, "/usr/bin/env", "PYTHONPATH="+module, "/usr/bin/python3", "-c", asusBundlePy, routerIP)
	if res.Err != nil {
		mesh.Reason = res.Err.Error()
		return mesh, dns, wan
	}
	idx := strings.IndexByte(res.Stdout, '{')
	if idx < 0 {
		mesh.Reason = "asus_mesh returned empty or invalid JSON"
		return mesh, dns, wan
	}
	var doc struct {
		DNS struct {
			Verdict string            `json:"verdict"`
			NVRAM   map[string]string `json:"nvram"`
			Servers []struct {
				Addr, Port, Host string
			} `json:"dnspriv_servers"`
		} `json:"dns"`
		WANNVRAM  map[string]string `json:"wan_nvram"`
		MeshError string            `json:"mesh_error"`
		BadPage   string            `json:"bad_page"`
		Mesh      *struct {
			CPUPct *float64 `json:"cpu_pct"`
			Mem    struct {
				Used  any `json:"used"`
				Total any `json:"total"`
			} `json:"mem"`
			Uptime string `json:"uptime"`
			Nodes  []struct {
				Alias    string `json:"alias"`
				Model    string `json:"model_name"`
				Level    string `json:"level"`
				Online   string `json:"online"`
				RSSI5G   string `json:"rssi5g"`
				RSSI2G   string `json:"rssi2g"`
				FWVer    string `json:"fwver"`
				NewFWVer string `json:"newfwver"`
				WiredMAC any    `json:"wired_mac"`
			} `json:"nodes"`
			OnlineByAlias map[string]int `json:"online_clients_by_alias"`
			OfflineKnown  int            `json:"offline_clients_known"`
		} `json:"mesh"`
	}
	if err := json.Unmarshal([]byte(res.Stdout[idx:]), &doc); err != nil {
		mesh.Reason = "asus_mesh JSON parse error: " + err.Error()
		return mesh, dns, wan
	}
	dns.Verdict = probe.DefStr(doc.DNS.Verdict, "unreachable")
	dns.DoTEnabled = doc.DNS.NVRAM["dnspriv_enable"] == "1"
	dns.DNSSECEnabled = doc.DNS.NVRAM["dnssec_enable"] == "1"
	dns.DoTNotRead, dns.DNSSECNotRead = doc.DNS.NVRAM["dnspriv_enable"] == "", doc.DNS.NVRAM["dnssec_enable"] == ""
	for _, s := range doc.DNS.Servers {
		label := s.Addr
		if s.Port != "" {
			label += ":" + s.Port
		}
		if s.Host != "" {
			label += " (" + s.Host + ")"
		}
		dns.DoTServers = append(dns.DoTServers, label)
	}
	wan.RouterWANIP = doc.WANNVRAM["wan0_ipaddr"]
	wan.RouterWANProto = doc.WANNVRAM["wan0_proto"]
	wan.LinkInternet, _ = strconv.Atoi(doc.WANNVRAM["link_internet"])

	if doc.MeshError != "" {
		mesh.Reason, mesh.badPage = doc.MeshError, doc.BadPage
		return mesh, dns, wan
	}
	if doc.Mesh == nil || len(doc.Mesh.Nodes) == 0 {
		mesh.Reason, mesh.badPage = "asus_mesh returned no nodes", "empty"
		return mesh, dns, wan
	}
	// A login that another reader took away in the middle gives empty words, and an empty word would read as "off".
	if strings.Join([]string{doc.WANNVRAM["link_internet"], doc.WANNVRAM["wan0_proto"], doc.DNS.NVRAM["dnspriv_enable"], doc.DNS.NVRAM["dnssec_enable"]}, "") == "" {
		mesh.Reason, mesh.badPage = "asus_mesh returned no settings", "empty"
		return mesh, dns, wan
	}
	mesh.State = "ok"
	mesh.CPUPct = doc.Mesh.CPUPct
	if usedKB, totKB := parseFlexNum(doc.Mesh.Mem.Used), parseFlexNum(doc.Mesh.Mem.Total); totKB > 0 {
		u, tot := int(usedKB/1024), int(totKB/1024)
		mesh.RAMUsedMB, mesh.RAMTotalMB = &u, &tot
	}
	if m := uptimeSecRe.FindStringSubmatch(doc.Mesh.Uptime); len(m) == 2 {
		if sec, err := strconv.Atoi(m[1]); err == nil {
			mesh.UptimeSec = &sec
		}
	}
	mesh.OfflineClientsKnown = doc.Mesh.OfflineKnown
	for _, n := range doc.Mesh.Nodes {
		alias := probe.DefStr(n.Alias, probe.DefStr(n.Model, "?"))
		role, link := "node", backhaulLink(n.WiredMAC)
		backhaul := "5G wireless"
		if n.Level == "0" {
			role, backhaul, link = "root", "root", "root"
			mesh.MainRouter = alias
		} else if n.WiredMAC != nil {
			if s, ok := n.WiredMAC.([]any); ok && len(s) > 0 {
				backhaul = "wired"
			}
		}
		var rssiPtr *int
		var grade string
		if role != "root" {
			rawRssi := probe.DefStr(n.RSSI5G, n.RSSI2G)
			if v, err := strconv.Atoi(strings.TrimSpace(rawRssi)); err == nil {
				rssiPtr = &v
				switch {
				case v >= -50:
					grade = "excellent"
				case v >= -60:
					grade = "good"
				case v >= -67:
					grade = "fair"
				default:
					grade = "weak"
				}
			}
		}
		count := doc.Mesh.OnlineByAlias[alias]
		mesh.OnlineClientsTotal += count
		fw := n.FWVer
		if parts := strings.Split(fw, "."); len(parts) >= 5 {
			fw = strings.Split(parts[len(parts)-1], "-")[0]
		}
		mesh.Nodes = append(mesh.Nodes, MeshNode{
			Alias: alias, Role: role, Online: n.Online == "1", Backhaul: backhaul, BackhaulLink: link,
			RSSIDBM: rssiPtr, SignalGrade: grade, Firmware: fw,
			UpdatePending: n.NewFWVer != "", OnlineClients: count,
		})
		if n.Online != "1" {
			mesh.State = "degraded"
		}
	}
	sort.Slice(mesh.Nodes, func(i, j int) bool {
		if mesh.Nodes[i].Role != mesh.Nodes[j].Role {
			return mesh.Nodes[i].Role == "root"
		}
		return mesh.Nodes[i].Alias < mesh.Nodes[j].Alias
	})
	return mesh, dns, wan
}

// backhaulLink says only what the router said about a cable. No word, or an empty one, is not "no cable".
func backhaulLink(wiredMAC any) string {
	switch v := wiredMAC.(type) {
	case []any:
		if len(v) == 0 {
			return "wireless"
		}
		return "wired"
	case string:
		if v == "[]" {
			return "wireless"
		} else if v != "" {
			return "wired"
		}
	}
	return "not known"
}

func parseFlexNum(v any) float64 {
	switch t := v.(type) {
	case float64:
		return t
	case string:
		f, _ := strconv.ParseFloat(strings.TrimSpace(t), 64)
		return f
	}
	return 0
}

// nodeName is the name of this Mac in one of its two Tailscale clients.
func nodeName(cfg *config.Config, kind string) string {
	for _, n := range cfg.Network.Tailscale.Nodes {
		if n.Kind == kind {
			return n.Name
		}
	}
	return ""
}

func collectTailscalePeers(ctx context.Context, r probe.CmdRunner, cfg *config.Config, brewTS, appTS tsStatusRaw) []TailscalePeer {
	selfIPs := map[string]bool{}
	for _, n := range cfg.Network.Tailscale.Nodes {
		selfIPs[n.ExpectedIP] = true
	}
	type cand struct {
		peer     tsPeerRaw
		viaLocal string
		bin      string
		args     []string
		isEgress bool
	}
	seen := map[string]bool{}
	var cands []cand
	add := func(ts tsStatusRaw, viaLocal, bin string, pingPrefix []string) {
		for _, p := range ts.Peer {
			var ipv4 string
			for _, ip := range p.TailscaleIPs {
				if !strings.Contains(ip, ":") {
					ipv4 = ip
					break
				}
			}
			if ipv4 == "" || selfIPs[ipv4] || seen[ipv4] {
				continue
			}
			seen[ipv4] = true
			cands = append(cands, cand{
				peer: p, viaLocal: viaLocal, bin: bin, args: append(append([]string{}, pingPrefix...), "ping", "--c", "1", "--timeout", "2s", ipv4),
				isEgress: hasTag(p.Tags, "tag:egress") || isIsolatedPeer(cfg, p),
			})
		}
	}
	add(appTS, nodeName(cfg, "app"), appTailscaleBin, nil)
	add(brewTS, nodeName(cfg, "brew-tailscaled"), brewTailscaleBin, []string{"--socket", brewTailscaleSocket})

	peers := make([]TailscalePeer, len(cands))
	var wg sync.WaitGroup
	for i, c := range cands {
		var ip string
		for _, addr := range c.peer.TailscaleIPs {
			if !strings.Contains(addr, ":") {
				ip = addr
				break
			}
		}
		path := "offline"
		if c.peer.Online {
			if c.peer.CurAddr != "" {
				path = "direct"
			} else {
				path = "derp"
			}
		}
		peers[i] = TailscalePeer{
			Node: tsShortName(c.peer), IP: ip, ViaLocal: c.viaLocal, Online: c.peer.Online,
			Path: path, Relay: c.peer.Relay, LastSeen: c.peer.LastSeen,
			Source: "tailscale_status+ping", Mode: "live_5m",
		}
		// Never ping a machine that is kept apart.
		if !c.peer.Online || c.isEgress {
			continue
		}
		wg.Add(1)
		go func(idx int, bin string, args []string) {
			defer wg.Done()
			res := r.Run(ctx, bin, args...)
			if m := tsPingDERPRe.FindStringSubmatch(res.Stdout); len(m) == 3 {
				peers[idx].Path = "derp"
				peers[idx].Relay = m[1]
				if v, err := strconv.ParseFloat(m[2], 64); err == nil {
					peers[idx].RTTMS = &v
				}
			} else if m := tsPingDirectRe.FindStringSubmatch(res.Stdout); len(m) == 2 {
				peers[idx].Path = "direct"
				if v, err := strconv.ParseFloat(m[1], 64); err == nil {
					peers[idx].RTTMS = &v
				}
			}
		}(i, c.bin, c.args)
	}
	wg.Wait()
	sort.Slice(peers, func(i, j int) bool { return peers[i].Node < peers[j].Node })
	return peers
}

func collectTunnels(ctx context.Context, r probe.CmdRunner, hosts *hostMap, script, home string) []TunnelInfo {
	out := []TunnelInfo{}
	if script == "" {
		return out
	}
	routesBySub, nameBySub := map[string][]string{}, map[string]string{}
	for _, one := range hosts.Tunnels {
		routesBySub[one.Subjob], nameBySub[one.Subjob] = one.Routes, one.Name
	}
	cfRes := r.Run(ctx, "/bin/bash", script, "status")
	for _, line := range strings.Split(cfRes.Stdout, "\n") {
		m := tunnelLineRe.FindStringSubmatch(strings.TrimSpace(line))
		if len(m) != 5 {
			continue
		}
		sub, state := m[1], m[2]
		var pidPtr *int
		if m[3] != "" {
			if pid, err := strconv.Atoi(m[3]); err == nil {
				pidPtr = &pid
			}
		}
		restarts, _ := strconv.Atoi(m[4])
		last := ""
		// cloudflare-tunnel-run writes this file when the tunnel drops, and a 0 when its job starts.
		if st, err := r.Stat(filepath.Join(home, ".local/state/cloudflare-tunnel", sub+".restarts")); restarts > 0 && err == nil && !st.ModTime.IsZero() {
			last = st.ModTime.UTC().Format(time.RFC3339)
		}
		out = append(out, TunnelInfo{
			Name: probe.DefStr(nameBySub[sub], sub), Job: "so.console.minihost.cloudflare-tunnel", Subjob: sub,
			State: state, PID: pidPtr, Restarts: restarts, LastRestart: last, Routes: routesBySub[sub],
			Source: "cloudflare-tunnel-run", Mode: "live_60s",
		})
	}
	for _, one := range hosts.Supervised {
		hRes := r.Run(ctx, libexecDir+one.Supervisor, "status")
		hState := "unknown" // until its status names the tunnel
		var hPID *int
		for _, line := range strings.Split(hRes.Stdout, "\n") {
			if m := supervisedRe.FindStringSubmatch(strings.TrimSpace(line)); len(m) == 2 {
				hState = "down"
				if strings.Contains(m[1], "up") {
					hState = "up"
				}
				if pm := pidNumRe.FindStringSubmatch(m[1]); len(pm) == 2 {
					if pid, err := strconv.Atoi(pm[1]); err == nil {
						hPID = &pid
					}
				}
			}
		}
		out = append(out, TunnelInfo{
			Name: one.Name, Job: one.Job, Subjob: "tunnel-serve",
			State: hState, PID: hPID, Restarts: 0, Routes: orEmpty(one.Routes),
			Source: probe.DefStr(one.Source, one.Supervisor), Mode: "live_60s",
		})
	}
	return out
}
