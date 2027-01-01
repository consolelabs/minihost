package topology

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/probe"
)

// PrivateNetwork is a Tailscale network, a WireGuard tunnel or a VPN of this Mac.
type PrivateNetwork struct {
	ID              string          `json:"id"`                // a hash or a random id of macOS, so it names nobody
	Kind            string          `json:"kind"`              // tailscale, wireguard or vpn
	Name            string          `json:"name"`              // never an e-mail address
	State           string          `json:"state"`             // on, off, signed_out or unread
	Clients         []string        `json:"clients,omitempty"` // of Tailscale: homebrew, app
	Members         []NetworkMember `json:"members"`
	MembersReadable bool            `json:"members_readable"`
	IsWayOut        bool            `json:"is_way_out"`
	ReadAt          string          `json:"read_at"`
}

// NetworkMember is one device of a network. No address of it is told.
type NetworkMember struct {
	ID        string   `json:"id"` // a hash
	Node      string   `json:"node"`
	IsThisMac bool     `json:"is_this_mac"`
	Online    bool     `json:"online"`
	Path      string   `json:"path"` // direct or relay, empty when it is not online
	RTTMS     *float64 `json:"rtt_ms"`
	LastSeen  string   `json:"last_seen"`
	OS        string   `json:"os,omitempty"`
	OnLAN     *bool    `json:"on_lan,omitempty"`    // left out when its way does not say it
	SameSpot  []string `json:"same_spot,omitempty"` // away members that come from the same public address
	ip        string
	from      netip.Addr
}

// tsAnswer is what one Tailscale client of this Mac said.
type tsAnswer struct {
	client         string // homebrew or app
	status         tsStatusRaw
	isHere, isRead bool
	isGone         bool // nobody installed it
}

// knowsPeers is false for a client that is stopped or signed out: it is in no network, so it cannot say who else is.
func (a tsAnswer) knowsPeers() bool {
	return a.isRead && (a.status.BackendState == "" || a.status.BackendState == "Running")
}

func tsAnswerOf(client string, res probe.CmdResult, status tsStatusRaw) tsAnswer {
	isOff := res.Err == nil && res.ExitCode != 0 && strings.Contains(res.Stderr, "failed to connect to local")
	isGone := errors.Is(res.Err, fs.ErrNotExist)
	return tsAnswer{client: client, status: status, isGone: isGone, isHere: !isGone && !isOff, isRead: res.Err == nil && (status.BackendState != "" || status.Self.DNSName != "")}
}

// tailnetOf gives an id that stays, and the name of the organisation. A name with an address of a person in it is told nowhere, and old names of
// a tailnet were made of such an address, so the id is only a hash.
func tailnetOf(a tsAnswer) (id, name string) {
	st, suffix := a.status, ""
	if st.CurrentTailnet != nil {
		name, suffix = strings.TrimSpace(st.CurrentTailnet.Name), st.CurrentTailnet.MagicDNSSuffix
	}
	if suffix == "" {
		_, suffix, _ = strings.Cut(strings.TrimSuffix(st.Self.DNSName, "."), ".")
	}
	if id = "tailscale:" + a.client; suffix != "" {
		id = fmt.Sprintf("tailscale:%x", sha256.Sum256([]byte(strings.ToLower(strings.TrimSuffix(suffix, ".")))))[:22]
	}
	return id, plainName(name, "Tailscale", "Personal")
}

// An e-mail address, or an address of the network, also as a host name writes it: ip-192-0-2-7.
var addressRe = regexp.MustCompile(`(?i)@|(?:^|\D)\d{1,3}(?:[._-]\d{1,3}){3}(?:\D|$)|[0-9a-f]*:[0-9a-f]*:[0-9a-f:]*`)

func plainName(name, none, neutral string) string {
	if addressRe.MatchString(name) {
		return neutral
	}
	return probe.DefStr(name, none)
}

// memberOf has the name of a device, and an id that stays when another one gets the same name.
func memberOf(p tsPeerRaw) NetworkMember {
	return NetworkMember{ID: fmt.Sprintf("%x", sha256.Sum256([]byte(probe.DefStr(p.ID, p.DNSName))))[:10], Node: plainName(tsShortName(p), "Device", "Device"), Online: p.Online, OS: p.OS, ip: ipv4Of(p)}
}

// ncLineRe reads a line of `scutil --nc list`: * (Connected) UUID VPN (com.example.app) "Name" [VPN:com.example.app]
var ncLineRe = regexp.MustCompile(`^\*?\s*\(([A-Za-z ]+)\)\s+([0-9A-Fa-f-]{36})\s+.*?"(.*)"\s+\[(.*)\]\s*$`)

func parseVPNs(raw, at string) []PrivateNetwork {
	out := []PrivateNetwork{}
	for _, line := range strings.Split(raw, "\n") {
		m := ncLineRe.FindStringSubmatch(line)
		if m == nil || strings.Contains(strings.ToLower(m[4]), "tailscale") { // its own client says more
			continue
		}
		// The list has modems and the logins of a DSL line too.
		if strings.HasPrefix(m[4], "PPP") && m[4] != "PPP:L2TP" && m[4] != "PPP:PPTP" {
			continue
		}
		n := PrivateNetwork{ID: "vpn:" + strings.ToLower(m[2]), Kind: "vpn", Name: plainName(strings.TrimSpace(m[3]), "VPN", "VPN"), State: "off", Members: []NetworkMember{}, ReadAt: at}
		if strings.Contains(strings.ToLower(m[4]), "wireguard") {
			n.Kind = "wireguard"
		}
		if m[1] == "Connected" {
			n.State = "on"
		}
		out = append(out, n)
	}
	return out
}

type route struct {
	to       netip.Prefix
	port     string
	isScoped bool // only for a program that asks for this port
	isLink   bool // the port reaches it without a router
}

// parseRoutes reads the IPv4 lines of `netstat -rn`, which cuts zeros: 192.0.2 is 192.0.2.0/24, and 128.0/1 is half of all.
func parseRoutes(table string) []route {
	var out []route
	for _, line := range strings.Split(table, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		at, bits, hasBits := strings.Cut(f[0], "/")
		if f[0] == "default" {
			at, bits, hasBits = "0", "0", true
		}
		parts := strings.Split(at, ".")
		if !hasBits {
			bits = strconv.Itoa(8 * len(parts))
		}
		for len(parts) < 4 {
			parts = append(parts, "0")
		}
		if to, err := netip.ParsePrefix(strings.Join(parts, ".") + "/" + bits); err == nil && to.Addr().Is4() {
			out = append(out, route{to, f[3], strings.Contains(f[2], "I"), strings.HasPrefix(f[1], "link#")})
		}
	}
	return out
}

func isTunnel(port string) bool {
	return slices.ContainsFunc([]string{"utun", "ipsec", "ppp", "tun", "tap", "wg"}, func(p string) bool { return strings.HasPrefix(port, p) })
}

// notPublic are the IPv4 addresses that lead to no server of the internet.
var notPublic = parseRoutes("0/8 - - x\n10/8 - - x\n100.64/10 - - x\n127/8 - - x\n169.254/16 - - x\n172.16/12 - - x\n192.168/16 - - x\n224/3 - - x") // private-data: allow the ranges of the standards

// wayOutPort is the port that a normal program takes to the public addresses, by the share of them that each port has. A VPN can take them with one
// default route, with two halves, or with many parts around the home. Empty when it is not clear, or when most of them have no port: a home network can
// have public addresses, and it is no way out by itself.
func wayOutPort(routes []route) string {
	span := func(p netip.Prefix) (from, to uint64) {
		at := p.Masked().Addr().As4()
		from = uint64(binary.BigEndian.Uint32(at[:]))
		return from, from + 1<<(32-p.Bits())
	}
	all, ends := []route{}, []uint64{}
	for _, r := range append(slices.Clone(notPublic), routes...) {
		if !r.isScoped && r.to.Bits() <= 24 { // a smaller one changes no share
			from, to := span(r.to)
			all, ends = append(all, r), append(ends, from, to)
		}
	}
	slices.Sort(ends)
	ends = slices.Compact(ends)
	has, public := map[string]float64{}, 0.0
	for i, from := range ends[:len(ends)-1] {
		best, isPublic := route{}, true
		for j, r := range all {
			if a, b := span(r.to); from < a || from >= b {
				continue
			} else if j < len(notPublic) {
				isPublic = false
			} else if best.port == "" || r.to.Bits() > best.to.Bits() {
				best = r
			}
		}
		if size := float64(ends[i+1] - from); isPublic {
			has[best.port] += size
			public += size
		}
	}
	top, tunnels := map[bool]string{}, 0.0 // the port with the most, of the tunnels and of the others
	for port, size := range has {
		is := isTunnel(port)
		if port != "" && size > has[top[is]] || port != "" && top[is] == "" {
			top[is] = port
		}
		if is {
			tunnels += size
		}
	}
	if top[true] != "" && has[top[true]] > public*3/4 {
		return top[true]
	} else if tunnels < public/10 && has[top[false]] > public*3/4 {
		return top[false]
	}
	return ""
}

// collectPrivateNetworks says which private networks this Mac is in, from its Tailscale clients, the VPN list of macOS and its own routes.
// The second answer is its way out: own, private, or not_known.
func collectPrivateNetworks(ctx context.Context, r probe.CmdRunner, cfg *config.Config, clients []tsAnswer, nb *NetworkBlock, table string, now time.Time) ([]PrivateNetwork, string) {
	at, routes := now.UTC().Format(time.RFC3339), parseRoutes(table)
	port, mine := wayOutPort(routes), map[string]bool{}
	for _, n := range cfg.Network.Tailscale.Nodes {
		mine[n.ExpectedIP] = true
	}
	for _, a := range clients {
		mine[ipv4Of(a.status.Self)] = true
	}
	delete(mine, "")
	all, ports := []PrivateNetwork{}, map[string]bool{} // of Tailscale
	for _, a := range clients {
		if !a.isHere {
			continue
		}
		id, name := tailnetOf(a)
		n := PrivateNetwork{ID: id, Kind: "tailscale", Name: name, State: "unread", Clients: []string{a.client}, Members: []NetworkMember{}, ReadAt: at}
		if a.isRead {
			n.State = map[string]string{"": "on", "Running": "on", "NeedsLogin": "signed_out"}[a.status.BackendState]
			n.State = probe.DefStr(n.State, "off")
		}
		if n.State == "on" {
			own, usesExit := "", false
			for _, one := range routes {
				if one.to.IsSingleIP() && one.to.Addr().String() == ipv4Of(a.status.Self) && isTunnel(one.port) {
					own, ports[one.port] = one.port, true
				}
			}
			for _, p := range a.status.Peer {
				usesExit = usesExit || p.ExitNode
			}
			n.IsWayOut = isTunnel(port) && (own == port || own == "" && usesExit)
			n.Members, n.MembersReadable = membersOf(a.status, mine, nb, routes), true
		}
		i := slices.IndexFunc(all, func(old PrivateNetwork) bool { return old.ID == n.ID })
		if i < 0 {
			all = append(all, n)
			continue
		}
		old, both := all[i], append(slices.Clone(all[i].Clients), a.client)
		if old.State != "on" {
			old, n = n, old
		}
		for _, m := range n.Members {
			if !slices.ContainsFunc(old.Members, func(o NetworkMember) bool { return o.ip == m.ip || o.IsThisMac && m.IsThisMac }) {
				old.Members = append(old.Members, m)
			}
		}
		old.Clients, old.IsWayOut = both, old.IsWayOut || n.IsWayOut
		all[i] = old
	}
	vpns, others, on := parseVPNs(r.Run(ctx, "/usr/sbin/scutil", "--nc", "list").Stdout, at), map[string]bool{}, []int{}
	for _, one := range routes {
		if isTunnel(one.port) && !one.isScoped && !ports[one.port] {
			others[one.port] = true
		}
	}
	for i, n := range vpns {
		if n.State == "on" {
			on = append(on, i)
		}
	}
	way, isIn := "own", func(is func(PrivateNetwork) bool) bool { return slices.ContainsFunc(all, is) }
	switch {
	case port == "":
		way = "not_known"
	case !isTunnel(port):
	case isIn(func(n PrivateNetwork) bool { return n.IsWayOut }):
		way = "private"
	case isIn(func(n PrivateNetwork) bool { return n.State == "unread" }): // it can be the tunnel of the client that is silent
		way = "not_known"
	case len(on) == 0: // a tunnel that no app told macOS about, as wg-quick makes it
		way = "private"
		vpns = append(vpns, PrivateNetwork{ID: "vpn:" + port, Kind: "vpn", Name: "VPN", State: "on", Members: []NetworkMember{}, IsWayOut: true, ReadAt: at})
	case len(on) == 1 && len(others) == 1:
		way = "private"
		vpns[on[0]].IsWayOut = true
	default: // more than one tunnel, and nothing says whose this one is
		way = "not_known"
	}
	all = append(all, vpns...)
	count := map[string]int{}
	for i := range all {
		name := all[i].Name
		if count[name]++; count[name] > 1 {
			all[i].Name = fmt.Sprintf("%s %d", name, count[name])
		}
	}
	return all, way
}

func ipv4Of(p tsPeerRaw) string {
	for _, ip := range p.TailscaleIPs {
		if !strings.Contains(ip, ":") {
			return ip
		}
	}
	return ""
}

// membersOf has this Mac first. Rented exit nodes and the people that a device is shared with are no members.
func membersOf(st tsStatusRaw, mine map[string]bool, nb *NetworkBlock, routes []route) []NetworkMember {
	self := memberOf(st.Self)
	self.IsThisMac, self.Online = true, true
	out := []NetworkMember{self}
	peers := []NetworkMember{}
	for _, p := range st.Peer {
		ip := ipv4Of(p)
		if mine[ip] || p.ShareeNode || hasTag(p.Tags, "tag:mullvad-exit-node") || strings.HasSuffix(strings.TrimSuffix(p.DNSName, "."), ".mullvad.ts.net") { // private-data: allow the public name of the exit nodes that Tailscale rents out
			continue
		}
		m := memberOf(p)
		if t, err := time.Parse(time.RFC3339, p.LastSeen); err == nil && t.Year() > 1 {
			m.LastSeen = p.LastSeen
		}
		if p.Online {
			m.Path = "relay"
			if p.CurAddr != "" {
				m.Path = "direct"
			}
		}
		// The ping of the peers knows more than the status.
		if i := slices.IndexFunc(nb.TailscalePeers, func(o TailscalePeer) bool { return ip != "" && o.IP == ip }); i >= 0 && p.Online {
			m.RTTMS = nb.TailscalePeers[i].RTTMS
			m.Path = map[bool]string{true: "direct", false: "relay"}[nb.TailscalePeers[i].Path == "direct"]
		}
		if end, err := netip.ParseAddrPort(p.CurAddr); err == nil && m.Path == "direct" && end.Addr().Is4() {
			from := end.Addr()
			isNear := slices.ContainsFunc(routes, func(r route) bool {
				return r.port == nb.WAN.LANInterface && r.isLink && r.to.Bits() > 1 && r.to.Contains(from)
			})
			// Behind the own public address it is another part of this home, or a neighbour. Nobody knows.
			if isNear || !from.IsPrivate() && from.String() != nb.WAN.PublicIP {
				m.OnLAN = &isNear
			}
			if !isNear && m.OnLAN != nil {
				m.from = from
			}
		}
		peers = append(peers, m)
	}
	slices.SortFunc(peers, func(a, b NetworkMember) int { return strings.Compare(a.Node+a.ip, b.Node+b.ip) })
	for i := range peers {
		for j := range peers {
			if i != j && peers[i].from.IsValid() && peers[i].from == peers[j].from {
				peers[i].SameSpot = append(peers[i].SameSpot, peers[j].Node)
			}
		}
	}
	return append(out, peers...)
}
