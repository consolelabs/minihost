package config

import (
	"fmt"
	"maps"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

var (
	fleetIDRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,30}[a-z0-9])?$`)
	// numericRe finds what SSH may take for an address: a colon, or a last part that is a number.
	numericRe = regexp.MustCompile(`:|(^|\.)(0[xX][0-9a-fA-F]*|[0-9]+)\.?$`)
)

// ValidFleetID says whether an id may name a node, and so a file.
func ValidFleetID(id string) bool { return fleetIDRe.MatchString(id) }

// MachineFacts is what only this Mac can tell about the names in the file. Collecting it reaches no other machine.
type MachineFacts struct {
	SelfNames []string            // this Mac's own names in Tailscale
	Peers     map[string][]string // Tailscale name -> addresses, as the local clients list them
	SSHHosts  map[string]string   // device id -> the host its ssh_alias resolves to
}

// address reads a text as an address. Every way to write one address gives the same value.
func address(text string) (netip.Addr, bool) {
	a, err := netip.ParseAddr(strings.TrimSuffix(strings.TrimSpace(text), "."))
	return a.Unmap().WithZone(""), err == nil
}

// PlainAddr refuses all but the plain ways to write an address: no zone, which can be any text, no space and no short form.
func PlainAddr(text string) error {
	if ip, err := netip.ParseAddr(text); err != nil || ip.Zone() != "" {
		return fmt.Errorf("%q is no address, or not the plain way to write one", text)
	}
	return nil
}

// checkAddresses holds each address that a command or a page can get from the settings.
func checkAddresses(c *Config) error {
	at := map[string]string{"host.lan_ip": c.Host.LANIP, "network.dns.router_ip": c.Network.DNS.RouterIP, "network.tailscale.peer_probe_ip": c.Network.Tailscale.PeerProbeIP}
	for i, n := range c.Network.Tailscale.Nodes {
		at[fmt.Sprintf("network.tailscale.nodes[%d].expected_ip", i)] = n.ExpectedIP
	}
	for i, d := range c.Devices {
		at[fmt.Sprintf("devices[%d] tailscale_ip", i)] = d.TailscaleIP
	}
	for _, key := range slices.Sorted(maps.Keys(at)) {
		if at[key] == "" {
			continue
		}
		if err := PlainAddr(at[key]); err != nil {
			return fmt.Errorf("%s %w", key, err)
		}
	}
	for _, key := range []string{"network.dns.router_ip", "network.tailscale.peer_probe_ip"} {
		if to := c.isolatedAs(at[key]); to != "" {
			return fmt.Errorf("%s violates the isolation rule (it stands for %s, which is kept apart)", key, to)
		}
	}
	return nil
}

// plainHost refuses a sign that is not ASCII. Go and other programs turn some of them, such as the full stop U+3002, into a dot, so a guard would compare another host.
func plainHost(text string) error {
	if strings.ContainsFunc(text, func(r rune) bool { return r > unicode.MaxASCII }) {
		return fmt.Errorf("%q has a sign that is not plain ASCII, so nobody can tell which host it is", text)
	}
	return nil
}

// CheckHost refuses a text that is neither a name nor an address we can read, such as 127.9 or 2130706433.
func CheckHost(text string) error {
	if err := plainHost(text); err != nil {
		return err
	}
	if _, ok := address(text); !ok && numericRe.MatchString(strings.TrimSpace(text)) {
		return fmt.Errorf("%q is no address", text)
	}
	return nil
}

// isolatedAs returns the isolated host that a name or an address stands for, or "".
func (c *Config) isolatedAs(name string) string {
	name = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(name), "."))
	if name == "" {
		return ""
	}
	if ip, ok := address(name); ok {
		for _, net := range c.never().Nets {
			if net.Contains(ip) {
				return strings.Join(append(slices.Clone(c.never().Names), net.String()), " ")
			}
		}
		for _, iso := range c.DeviceIsolation {
			for _, also := range iso.AlsoNamed {
				if other, ok := address(also); ok && other == ip {
					return iso.To
				}
			}
		}
		return ""
	}
	names := []string{name}
	if host, _, ok := strings.Cut(name, "."); ok {
		names = append(names, host)
	}
	for _, iso := range c.IsolationRules() {
		to := "-" + strings.ToLower(iso.To) + "-"
		for _, n := range names {
			// Tailscale calls a second machine of the same name "name-1".
			if n != "" && (strings.Contains(to, "-"+n+"-") || strings.Contains("-"+n+"-", to)) {
				return iso.To
			}
			if slices.ContainsFunc(iso.AlsoNamed, func(a string) bool { return strings.EqualFold(a, n) }) {
				return iso.To
			}
		}
	}
	return ""
}

// BarredURL says why Mini Host must not connect to the host of this address, or "". The name is not looked up.
func (c *Config) BarredURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "" // the reader cannot connect to it either
	}
	if err := CheckHost(u.Hostname()); err != nil {
		return err.Error()
	}
	if to := c.isolatedAs(u.Hostname()); to != "" {
		return "Mini Host must never connect to " + to
	}
	return ""
}

func (c *Config) never() *NeverConnect {
	if c.HostTools == nil || c.HostTools.Never == nil {
		return &NeverConnect{}
	}
	return c.HostTools.Never
}

// IsolationRules are the rules of the file, and one for each name of never_connect that has none.
func (c *Config) IsolationRules() []IsolationSpec {
	rules := slices.Clone(c.DeviceIsolation)
	for _, name := range c.never().Names {
		if !slices.ContainsFunc(rules, func(r IsolationSpec) bool { return r.To == name }) {
			rules = append(rules, IsolationSpec{From: c.Host.Name, To: name, Expected: "absent"})
		}
	}
	return rules
}

// BarredRoute gives the network of never_connect that a line of "netstat -rn" leads into, or "". macOS cuts the zeros at the end: the first two numbers alone, or three, can stand before the slash.
// A single address does not count: the Tailscale app adds a route for each machine of its tailnet, and that is no connection.
func (c *Config) BarredRoute(line string) string {
	dest, _, _ := strings.Cut(strings.TrimSpace(line), " ")
	host, bits, hasBits := strings.Cut(dest, "/")
	if dots := strings.Count(host, "."); !strings.Contains(host, ":") && dots < 3 {
		if !hasBits {
			bits = strconv.Itoa(8 * (dots + 1))
		}
		host += strings.Repeat(".0", 3-dots)
	} else if !hasBits {
		bits = strconv.Itoa(32 + 96*min(1, strings.Count(host, ":")))
	}
	route, err := netip.ParsePrefix(host + "/" + bits)
	if err != nil {
		return ""
	}
	for _, net := range c.never().Nets {
		if !net.IsSingleIP() && net.Contains(route.Addr()) && route.Bits() >= net.Bits() {
			return net.String()
		}
	}
	return ""
}

// IsolatedAs is isolatedAs for a reader of this Mac's own state, such as doctor.
func (c *Config) IsolatedAs(name string) string { return c.isolatedAs(name) }

// hubRe is a hub that each program reads the same way: https, a plain name or an address, and a port.
var hubRe = regexp.MustCompile(`^https://(\[[0-9A-Fa-f:.]+\]|[0-9A-Za-z.-]+)(:[0-9]+)?/?$`)

var ipv4Re = regexp.MustCompile(`[0-9]+(\.[0-9]+){3}`)

// hubHost is the host in the address of a Runnerpool hub, also when nobody wrote https:// in front of it.
func hubHost(raw string) string {
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// BarredIn gives the isolated host that a text stands for, or whose name or address stands anywhere in it, or "".
func (c *Config) BarredIn(text string) string {
	for _, part := range append(ipv4Re.FindAllString(text, -1), text) {
		if to := c.isolatedAs(part); to != "" {
			return to
		}
	}
	for _, iso := range c.IsolationRules() {
		if strings.Contains(strings.ToLower(text), strings.ToLower(iso.To)) {
			return iso.To
		}
	}
	return ""
}

// CheckNewDevice is asked before anything connects to a device that is not in minihost.toml yet, or to its hub.
// isBarred: one of its texts stands for an isolated host or has its name or address in it. Else err says which one is no plain name or address.
func (c *Config) CheckNewDevice(d DeviceSpec) (isBarred bool, err error) {
	hub, names := hubHost(d.RunnerpoolHub), []string{d.ID, d.TailscaleName, d.SSHAlias, d.TailscaleIP}
	for _, n := range slices.Concat(names, []string{hub, d.RunnerpoolHub}) {
		if to := c.BarredIn(n); to != "" {
			return true, fmt.Errorf("%q stands for %s", n, to)
		}
	}
	for _, n := range append(names, hub) {
		if err := CheckHost(n); err != nil {
			return false, err
		}
	}
	if _, ok := address(d.TailscaleIP); !ok && d.TailscaleIP != "" {
		return false, fmt.Errorf("the Tailscale address %q is no address", d.TailscaleIP)
	}
	if d.RunnerpoolHub != "" && !hubRe.MatchString(d.RunnerpoolHub) {
		return false, fmt.Errorf("the hub %q must be a plain https address", d.RunnerpoolHub)
	}
	return false, nil
}

// GuardGap says why nothing keeps Mini Host away from a machine although minihost.toml names machines, or "".
func (c *Config) GuardGap() string {
	switch {
	case c.HostTools == nil && (len(c.Devices) > 0 || c.Fleet.WatchkeeperURL != ""):
		return "the file is not there, so nobody knows which machines Mini Host must never connect to"
	case c.HostTools != nil && len(c.never().Names)+len(c.never().Nets) == 0 && len(c.DeviceIsolation) > 0:
		return "say." + neverConnect + " is none, but minihost.toml has a rule in devices.isolation"
	}
	return ""
}

// Protects says if a device is one that no command of device add and device remove may change: a name of protected_devices in [say].
// A host that names none protects each device of minihost.toml, so a line that is gone never opens the way.
func (c *Config) Protects(name string) bool {
	if c == nil {
		return true
	}
	names := []string{c.Host.Name, c.Host.LocalHostname}
	if own := strings.Fields(c.Setting("protected_devices")); len(own) > 0 {
		names = append(names, own...)
	} else {
		for _, d := range c.Devices {
			names = append(names, d.ID, d.TailscaleName, d.SecondaryTS, d.SSHAlias)
		}
	}
	has := func(one string) bool {
		return one != "" && slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, one) })
	}
	// One protected name protects the device, so each of its names is one.
	for _, d := range c.Devices {
		if own := []string{d.ID, d.TailscaleName, d.SecondaryTS, d.SSHAlias}; slices.ContainsFunc(own, has) {
			names = append(names, own...)
		}
	}
	return name == "" || has(name)
}

// GUIDomain is the launchd domain of the jobs of the login user: its number in [[users]], else the user that runs Mini Host.
func (c *Config) GUIDomain() string {
	uid := os.Getuid()
	if i := slices.IndexFunc(c.UserList, func(u UserSpec) bool { return u.UID > 0 && u.Name == c.Host.AutologinUser }); i >= 0 {
		uid = c.UserList[i].UID
	}
	return fmt.Sprintf("gui/%d", uid)
}

// ProtectedFaults says what is wrong in protected_devices: a word that is no name of a device protects nothing.
func (c *Config) ProtectedFaults() (faults []string) {
	known := []string{c.Host.Name, c.Host.LocalHostname}
	for _, d := range c.Devices {
		known = append(known, d.ID, d.TailscaleName, d.SecondaryTS, d.SSHAlias)
	}
	for _, word := range strings.Fields(c.Setting("protected_devices")) {
		if strings.Contains(word, ",") {
			faults = append(faults, fmt.Sprintf("protected_devices has a comma in %q: write a space between the names, else none of them is protected", word))
		} else if !slices.ContainsFunc(known, func(one string) bool { return strings.EqualFold(one, word) }) {
			faults = append(faults, fmt.Sprintf("protected_devices has %q, but no device of %s has that name, so it protects none of them", word, ManifestFile))
		}
	}
	return faults
}

// checkFleet holds the checks on devices that need nothing but the file.
func checkFleet(c *Config) error {
	for i, iso := range c.DeviceIsolation {
		if !ValidFleetID(iso.To) {
			return fmt.Errorf("devices.isolation[%d] invalid to %q", i, iso.To)
		}
		for _, also := range iso.AlsoNamed {
			if err := CheckHost(also); err != nil {
				return fmt.Errorf("devices.isolation[%d] also_named: %w", i, err)
			}
		}
	}
	if raw := c.Fleet.WatchkeeperURL; raw != "" {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || CheckHost(u.Hostname()) != nil {
			return fmt.Errorf("fleet.watchkeeper_url must be a plain https address")
		}
		if to := c.isolatedAs(u.Hostname()); to != "" {
			return fmt.Errorf("fleet.watchkeeper_url violates the isolation rule (it names %s, which is kept apart)", to)
		}
	}
	if err := checkAddresses(c); err != nil {
		return err
	}
	primary := ""
	for i, d := range c.Devices {
		if !ValidFleetID(d.ID) {
			return fmt.Errorf("devices[%d] invalid id %q", i, d.ID)
		}
		if d.PrimaryHost {
			if primary != "" {
				return fmt.Errorf("devices[%d] second primary_host %q, %q is one already", i, d.ID, primary)
			}
			primary = d.ID
		}
		isolated := ""
		for _, n := range []string{d.TailscaleName, d.SecondaryTS, d.SSHAlias} {
			if err := CheckHost(n); err != nil && d.State != "removed" {
				return fmt.Errorf("devices[%d] (%s): %w", i, d.ID, err)
			}
		}
		for _, n := range []string{d.ID, d.TailscaleName, d.SecondaryTS, d.SSHAlias, d.TailscaleIP} {
			if to := c.isolatedAs(n); to != "" {
				isolated = to
				if d.State != "removed" {
					return fmt.Errorf("devices[%d] violates the isolation rule (%s: %q stands for %s, which is kept apart)", i, d.ID, n, to)
				}
			}
		}
		if d.State != "removed" && d.RunnerpoolHub != "" {
			hub := hubHost(d.RunnerpoolHub)
			if err := plainHost(d.RunnerpoolHub + hub); err != nil {
				return fmt.Errorf("devices[%d] (%s): %w", i, d.ID, err)
			}
			if err := CheckHost(hub); hub == "" || err != nil || !hubRe.MatchString(d.RunnerpoolHub) {
				return fmt.Errorf("devices[%d] runnerpool_hub %q must be a plain https address", i, d.RunnerpoolHub)
			}
			if to := c.isolatedAs(hub); to != "" {
				return fmt.Errorf("devices[%d] runnerpool_hub violates the isolation rule (it names %s, which is kept apart)", i, to)
			}
		}
		if d.FleetKeyRef != "" {
			if err := validFleetKeyRef(d.FleetKeyRef); err != nil {
				return fmt.Errorf("devices[%d] %w", i, err)
			}
			if d.PrimaryHost || isolated != "" || d.ShareMode == "one-way-share" {
				return fmt.Errorf("devices[%d] fleet_key_ref is not for a primary, isolated, or shared host (%s)", i, d.ID)
			}
		}
		switch d.FleetAccess {
		case "":
			continue
		case "jobs", "runnerpool":
		default:
			return fmt.Errorf("devices[%d] invalid fleet_access %q", i, d.FleetAccess)
		}
		if d.PrimaryHost || isolated != "" {
			return fmt.Errorf("devices[%d] fleet_access is not for a primary or an isolated host (%s)", i, d.ID)
		}
		if d.FleetAccess == "jobs" && d.ShareMode == "one-way-share" {
			return fmt.Errorf("devices[%d] fleet_access = \"jobs\" is not for a shared device (%s)", i, d.ID)
		}
	}
	return nil
}

func validFleetKeyRef(ref string) error {
	rest, ok := strings.CutPrefix(ref, "op://")
	if !ok {
		return fmt.Errorf("fleet_key_ref must start with op://")
	}
	parts := strings.Split(rest, "/")
	if len(parts) != 3 {
		return fmt.Errorf("fleet_key_ref must have the form op://<vault>/<item>/<field>")
	}
	for _, p := range parts {
		if p == "" || strings.ContainsAny(p, "\"\\") || strings.ContainsFunc(p, unicode.IsControl) {
			return fmt.Errorf("fleet_key_ref contains invalid segment")
		}
	}
	return nil
}

// Barred says whether an address is one of an isolated host, so that no reader may connect to it. The addresses are
// those of the file, of never_connect, and of the peers that Tailscale lists under an isolated name.
func (c *Config) Barred(peers map[string][]string) func(netip.Addr) bool {
	listed := map[netip.Addr]bool{}
	for name, ips := range peers {
		for _, text := range ips {
			if ip, ok := address(text); ok && c.isolatedAs(name) != "" {
				listed[ip] = true
			}
		}
	}
	return func(ip netip.Addr) bool {
		ip = ip.Unmap().WithZone("")
		return listed[ip] || c.isolatedAs(ip.String()) != ""
	}
}

// CheckMachine holds the checks on devices that need this Mac's own view. What cannot be told is refused.
func (c *Config) CheckMachine(f MachineFacts) error {
	isolatedIPs := map[netip.Addr]string{}
	for name, ips := range f.Peers {
		if to := c.isolatedAs(name); to != "" {
			for _, text := range ips {
				ip, ok := address(text)
				if !ok {
					return fmt.Errorf("tailscale gives %q for %s, which is no address", text, to)
				}
				isolatedIPs[ip] = to
			}
		}
	}
	for i, d := range c.Devices {
		if d.PrimaryHost && !slices.ContainsFunc(f.SelfNames, func(self string) bool {
			return self != "" && (strings.EqualFold(self, d.TailscaleName) || strings.EqualFold(self, d.SecondaryTS))
		}) {
			return fmt.Errorf("devices[%d] primary_host %q is not this Mac, Tailscale calls it %q", i, d.ID, f.SelfNames)
		}
		if d.State == "removed" {
			continue
		}
		host := f.SSHHosts[d.ID]
		if d.SSHAlias != "" && host == "" {
			return fmt.Errorf("devices[%d] cannot tell which host ssh_alias %q means", i, d.SSHAlias)
		}
		if err := CheckHost(host); err != nil {
			return fmt.Errorf("devices[%d] ssh_alias %q: %w", i, d.SSHAlias, err)
		}
		to := c.isolatedAs(host)
		for _, text := range []string{host, d.TailscaleIP} {
			if ip, ok := address(text); ok && to == "" {
				to = isolatedIPs[ip]
			}
		}
		if to != "" {
			return fmt.Errorf("devices[%d] violates the isolation rule (%s reaches %s, which is kept apart)", i, d.ID, to)
		}
	}
	return nil
}
