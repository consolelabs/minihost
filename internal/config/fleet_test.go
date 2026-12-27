package config

import (
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// exampleFacts is what the example Mini tells about itself. Every ssh_alias resolves to a name nobody isolates.
func exampleFacts(c *Config) MachineFacts {
	f := MachineFacts{
		SelfNames: []string{"example-mini", "example-mini-app"},
		Peers:     map[string][]string{"work-gateway": {"203.0.113.9", "2001:db8:a1e0::9"}, "example-air": {"203.0.113.2"}},
		SSHHosts:  map[string]string{},
	}
	for _, d := range c.Devices {
		f.SSHHosts[d.ID] = "host-of-" + d.SSHAlias
	}
	return f
}

func readFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "fleet", name+".toml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// parseWith reads the settings with Load, on a host with this never_connect.
func parseWith(src, never string) (*Config, error) {
	dir, err := os.MkdirTemp("", "")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, ManifestFile)
	err = errors.Join(os.WriteFile(path, []byte(src), 0o600),
		os.WriteFile(filepath.Join(dir, HostToolsFile), []byte("format = 1\n[say]\nnever_connect = \""+never+"\"\n"), 0o600))
	if err != nil {
		return nil, err
	}
	return Load(path)
}

// The list of the host holds without a rule in minihost.toml.
func TestNeverConnect(t *testing.T) {
	for never, want := range map[string]string{
		"": "is missing", "  ": "is empty", "none lab": "no name", "198.51.100/24": "no name", "198.51.100.1/24": "no name", "198.51.100": "no name", "Lab": "no name", "0xc6336401": "no name", "::ffff:0.0.0.0/95": "no name", "::/0": "no name",
	} {
		src := "format = 1\n"
		if never != "" {
			src += "[say]\nnever_connect = \"" + never + "\"\n"
		}
		if _, err := parseHostTools(src); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", never, err, want)
		}
	}
	c, err := parseWith(minimalValidTOML, "lab-far 198.51.100.0/24 203.0.113.7 2001:db8::/32")
	if err != nil {
		t.Fatal(err)
	}
	// A network in the IPv6 form of IPv4 bars the IPv4 addresses.
	if mapped, err := parseWith(minimalValidTOML, "::ffff:198.51.100.0/120"); err != nil || mapped.IsolatedAs("198.51.100.5") == "" || !mapped.Barred(nil)(netip.MustParseAddr("198.51.100.5")) || mapped.IsolatedAs("198.51.101.5") != "" {
		t.Errorf("a network in IPv6 form: %v", err)
	}
	none, err := parseWith(minimalValidTOML, "none")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"lab-far", "Lab-Far.example.ts.net.", "lab-far-1", "far", "198.51.100.9", "::ffff:198.51.100.9", "203.0.113.7", "2001:db8::1"} {
		if c.IsolatedAs(name) == "" || none.IsolatedAs(name) != "" {
			t.Errorf("%s: with the list %q, with none %q", name, c.IsolatedAs(name), none.IsolatedAs(name))
		}
	}
	for _, name := range []string{"", "lab", "labs-farm", "198.51.101.9", "203.0.113.8", "2001:db9::1"} {
		if to := c.IsolatedAs(name); to != "" && name != "lab" {
			t.Errorf("%s stands for %s", name, to)
		}
	}
	for line, want := range map[string]string{
		"198.51.100/24         utun4  USc": "198.51.100.0/24", "198.51.100.0/24 link#9": "198.51.100.0/24", " 198.51.100.7 utun4": "198.51.100.0/24", "198.51.100 utun4": "198.51.100.0/24",
		"203.0.113.7/32 utun4": "", "203.0.113.7 link#37 UCS utun7": "", "198.51.100.128/25 utun4": "198.51.100.0/24", "203/8 utun4": "", "10 utun4": "", "default 192.0.2.1": "", "0/1 utun4": "", "2001:db8:1::/48 utun4": "2001:db8::/32", "Destination Gateway": "", "": "",
	} {
		if got := c.BarredRoute(line); got != want {
			t.Errorf("route %q: got %q, want %q", line, got, want)
		}
	}
	if rules := c.IsolationRules(); len(rules) != 1 || rules[0].To != "lab-far" || len(none.IsolationRules()) != 0 {
		t.Errorf("rules %+v, with none %+v", rules, none.IsolationRules())
	}
}

func checkAll(src string, change func(*MachineFacts)) error {
	c, err := parseWith(src, "far-box 198.51.100.0/24")
	if err != nil {
		return err
	}
	f := exampleFacts(c)
	if change != nil {
		change(&f)
	}
	return c.CheckMachine(f)
}

// Every line of "Checks on the config" in docs/design/FLEET-DESIGN.md: a file that passes and one that is refused.
func TestFleetConfigFiles(t *testing.T) {
	for _, tc := range []struct{ ok, refused, want string }{
		{"primary-ok", "primary-refused-two", "second primary_host"},
		{"primary-ok", "primary-refused-other-mac", "is not this Mac"},
		{"id-ok", "id-refused", "invalid id"},
		{"isolated-ok", "isolated-refused", "isolation"},
		{"shared-ok", "shared-refused", "shared device"},
		{"rights-ok", "access-refused", "invalid fleet_access"},
	} {
		t.Run(tc.refused, func(t *testing.T) {
			if err := checkAll(readFixture(t, tc.ok), nil); err != nil {
				t.Errorf("%s was refused: %v", tc.ok, err)
			}
			if err := checkAll(readFixture(t, tc.refused), nil); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("%s: got %v, want %q", tc.refused, err, tc.want)
			}
		})
	}
}

func TestFleetIDs(t *testing.T) {
	long := strings.Repeat("a", 32)
	for id, want := range map[string]bool{
		"a": true, "air": true, "build-mini": true, long: true,
		"": false, long + "a": false, "../air": false, "Air": false, "air.json": false, "-air": false, "air-": false, "a/b": false, "air\n": false,
	} {
		if ValidFleetID(id) != want {
			t.Errorf("ValidFleetID(%q) = %v", id, !want)
		}
	}
}

// The address of Watchkeeper is a plain https address that does not stand for the isolated host.
func TestFleetWatchkeeperNeverNamesTheIsolatedHost(t *testing.T) {
	ok := readFixture(t, "isolated-ok") + "\n[fleet]\nwatchkeeper_url = \"https://watch.example.com\"\n"
	if err := checkAll(ok, nil); err != nil {
		t.Fatalf("a plain address was refused: %v", err)
	}
	for _, url := range []string{
		"http://watch.example.com", "https://", "https://u:p@example.com", "https://watch.example.com?x=1", "https://watch.example.com#x",
		"https://work-gateway", "https://Gateway.example.ts.net:443", "https://gw-box", "https://198.51.100.1", "https://[::ffff:198.51.100.1]", "https://0xc6336401",
	} {
		src := strings.Replace(ok, "https://watch.example.com", url, 1)
		if err := checkAll(src, nil); err == nil || !strings.Contains(err.Error(), "watchkeeper_url") {
			t.Errorf("%s: got %v", url, err)
		}
	}
}

// The address of the Hub may not stand for the isolated host.
func TestFleetHubNeverNamesTheIsolatedHost(t *testing.T) {
	ok := readFixture(t, "isolated-ok")
	for _, host := range []string{"https://work-gateway", "https://Gateway.example.ts.net", "https://gw-box", "https://198.51.100.1", "198.51.100.1", "gw-box"} {
		src := strings.Replace(ok, `fleet_access = "runnerpool"`, "fleet_access = \"runnerpool\"\nrunnerpool_hub = \""+host+":9443\"", 1)
		if err := checkAll(src, nil); err == nil || !strings.Contains(err.Error(), "runnerpool_hub") {
			t.Errorf("%s: got %v", host, err)
		}
	}
}

// Go turns some signs, such as the full stop U+3002, into a dot or a digit. So a host with one of them is refused before anything compares it.
func TestAHostThatIsNotASCIIIsRefused(t *testing.T) {
	src := readFixture(t, "isolated-ok")
	cfg, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{"198\u300251\u3002100\u30021", "198.51.100\uff0e1", "\uff1198.51.100.1", "gw\u2010box", "w\u043erk-gateway", "198%E3%80%8251.100.1"} {
		if cfg.BarredURL("http://"+host+":8200") == "" {
			t.Errorf("%+q may be asked", host)
		}
		for what, d := range map[string]DeviceSpec{"tailscale name": {ID: "lab", TailscaleName: host}, "address": {ID: "lab", TailscaleIP: host}, "alias": {ID: "lab", SSHAlias: host}, "hub": {ID: "lab", RunnerpoolHub: "https://" + host}} {
			if isBarred, err := cfg.CheckNewDevice(d); !isBarred && err == nil {
				t.Errorf("%s %+q makes a new device", what, host)
			}
		}
		for _, line := range [][2]string{{`"example-air"`, `"` + host + `"`}, {`"example-mini-app"`, `"` + host + `"`}, {`ssh_alias = "air"`, `ssh_alias = "` + host + `"`}, {`fleet_access = "runnerpool"`, "fleet_access = \"runnerpool\"\nrunnerpool_hub = \"https://" + host + "\""}} {
			if err := checkAll(strings.Replace(src, line[0], line[1], 1), nil); err == nil || !strings.Contains(host, "%") && !strings.Contains(err.Error(), "not plain ASCII") {
				t.Errorf("%s with %+q: got %v", line[0], host, err)
			}
		}
		if err := checkAll(src, func(f *MachineFacts) { f.SSHHosts["air"] = host }); err == nil {
			t.Errorf("ssh may go to %+q", host)
		}
	}
	if why := cfg.BarredURL("http://192.0.2.7:8200"); why != "" {
		t.Errorf("a plain address is refused: %s", why)
	}
}

// Each way a device can be the isolated host under another name.
func TestFleetIsolatedUnderAnotherName(t *testing.T) {
	src := readFixture(t, "isolated-ok")
	rep := func(old, to string) string {
		if !strings.Contains(src, old) {
			t.Fatalf("the fixture has no %s", old)
		}
		return strings.Replace(src, old, to, 1)
	}
	sshHost := func(host string) func(*MachineFacts) {
		return func(f *MachineFacts) { f.SSHHosts["air"] = host }
	}
	for name, tc := range map[string]struct {
		src    string
		change func(*MachineFacts)
	}{
		"id is a part":        {rep(`id = "air"`, `id = "work"`), nil},
		"id is two parts":     {strings.Replace(rep(`id = "air"`, `id = "egress-gateway"`), `"work-gateway"`, `"work-egress-gateway"`, 1), nil},
		"id also named":       {rep(`id = "air"`, `id = "gw-box"`), nil},
		"tailscale name":      {rep(`"example-air"`, `"work-gateway"`), nil},
		"tailscale full name": {rep(`"example-air"`, `"Work-Gateway.example.ts.net."`), nil},
		"second name":         {rep(`"example-mini-app"`, `"gateway"`), nil},
		"ssh alias":           {rep(`ssh_alias = "air"`, `ssh_alias = "gateway"`), nil},
		"ssh host":            {src, sshHost("gw-box")},
		"ssh host full name":  {src, sshHost("gateway.example.net")},
		"ssh host address":    {src, sshHost("203.0.113.9")},
		"wireguard address":   {src, sshHost("198.51.100.1")},
		"device address":      {rep(`ssh_alias = "air"`, "ssh_alias = \"air\"\ntailscale_ip = \"203.0.113.9\""), nil},
		"ssh host unknown":    {src, sshHost("")},
		"address uppercase":   {src, sshHost("2001:DB8:A1E0::9")},
		"address long":        {src, sshHost("2001:db8:a1e0:0000:0000:0000:0000:0009")},
		"address with a zone": {src, sshHost("2001:db8:a1e0::9%utun5")},
		"address in IPv6":     {src, sshHost("::ffff:203.0.113.9")},
		"address with a dot":  {src, sshHost(" 203.0.113.9. ")},
		"wireguard in IPv6":   {src, sshHost("::FFFF:198.51.100.1")},
		"wireguard in hex":    {src, sshHost("::ffff:c633:6401")},
		"device address IPv6": {rep(`ssh_alias = "air"`, "ssh_alias = \"air\"\ntailscale_ip = \"2001:DB8:A1E0:0::9\""), nil},
		"wireguard in file":   {rep(`ssh_alias = "air"`, "ssh_alias = \"air\"\ntailscale_ip = \"::ffff:198.51.100.1\""), nil},
		"address also named":  {rep(`["gw-box"]`, `["2001:db8::7"]`), sshHost("2001:DB8:0::7")},
	} {
		t.Run(name, func(t *testing.T) {
			want := "isolation rule"
			if name == "ssh host unknown" {
				want = "cannot tell which host"
			}
			if err := checkAll(tc.src, tc.change); err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("got %v, want %q", err, want)
			}
		})
	}
	// A name that only looks alike is fine.
	if err := checkAll(rep(`"example-air"`, `"gateway2"`), sshHost("mini-gatewayman")); err != nil {
		t.Fatal(err)
	}
}

// SSH would turn some of these into an address. Nobody can tell which one, so they are refused.
func TestFleetTextThatIsNoAddress(t *testing.T) {
	src := readFixture(t, "isolated-ok")
	for _, text := range []string{"203.0.9", "3405803785", "0xcb007109", "203.0.113.0x9", "0313.0.0161.011", "2001:db8", "203.0.113.9:22"} {
		if err := checkAll(src, func(f *MachineFacts) { f.SSHHosts["air"] = text }); err == nil || !strings.Contains(err.Error(), "no address") {
			t.Errorf("ssh host %q: got %v", text, err)
		}
		if err := checkAll(strings.Replace(src, `ssh_alias = "air"`, "ssh_alias = \"air\"\ntailscale_ip = \""+text+"\"", 1), nil); err == nil || !strings.Contains(err.Error(), "no address") {
			t.Errorf("tailscale_ip %q: got %v", text, err)
		}
	}
	if err := checkAll(strings.Replace(src, `ssh_alias = "air"`, "ssh_alias = \"air\"\ntailscale_ip = \"example\"", 1), nil); err == nil {
		t.Error("a tailscale_ip may be a name")
	}
	if err := checkAll(strings.Replace(src, `["gw-box"]`, `["203.0.9"]`, 1), nil); err == nil {
		t.Error("also_named takes half an address")
	}
	if err := checkAll(src, func(f *MachineFacts) { f.Peers["work-gateway"] = []string{"?"} }); err == nil {
		t.Error("the isolated host has an address that cannot be read")
	}
	for _, fine := range []string{"203.0.113.2", "2001:DB8:A1E0::2", "build-mini", "example-air.example.ts.net."} {
		if err := checkAll(src, func(f *MachineFacts) { f.SSHHosts["air"] = fine }); err != nil {
			t.Errorf("%q: %v", fine, err)
		}
	}
}

func TestFleetAccessPlaces(t *testing.T) {
	src := readFixture(t, "rights-ok")
	for name, bad := range map[string]string{
		"on the primary":          strings.Replace(src, "primary_host = true", "primary_host = true\nfleet_access = \"jobs\"", 1),
		"on an isolated host":     strings.Replace(strings.Replace(src, `id = "air"`, `id = "gateway"`, 1), "state = \"joined\"\ntailscale_name = \"example-air\"", "state = \"removed\"\ntailscale_name = \"example-air\"", 1),
		"another word":            strings.Replace(src, `fleet_access = "jobs"`, `fleet_access = "all"`, 1),
		"rule names a bad target": strings.Replace(src, `to = "work-gateway"`, `to = "../gateway"`, 1),
	} {
		if bad == src {
			t.Fatalf("%s: the fixture did not change", name)
		}
		if _, err := Parse(bad); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestFleetKeyRefValidation(t *testing.T) {
	src := readFixture(t, "rights-ok")
	ok := strings.Replace(src, `fleet_access = "jobs"`, "fleet_access = \"jobs\"\nfleet_key_ref = \"op://example/air-reader/private key\"", 1)
	if _, err := Parse(ok); err != nil {
		t.Fatalf("valid fleet_key_ref refused: %v", err)
	}
	for name, bad := range map[string]string{
		"not op ref":       strings.Replace(src, `fleet_access = "jobs"`, "fleet_access = \"jobs\"\nfleet_key_ref = \"/tmp/key\"", 1),
		"missing field":    strings.Replace(src, `fleet_access = "jobs"`, "fleet_access = \"jobs\"\nfleet_key_ref = \"op://example/air-reader\"", 1),
		"extra slash":      strings.Replace(src, `fleet_access = "jobs"`, "fleet_access = \"jobs\"\nfleet_key_ref = \"op://example/air/extra/key\"", 1),
		"empty vault":      strings.Replace(src, `fleet_access = "jobs"`, "fleet_access = \"jobs\"\nfleet_key_ref = \"op:///air/key\"", 1),
		"quote in segment": strings.Replace(src, `fleet_access = "jobs"`, "fleet_access = \"jobs\"\nfleet_key_ref = \"op://example/air\\\"x/key\"", 1),
		"on primary":       strings.Replace(src, "primary_host = true", "primary_host = true\nfleet_key_ref = \"op://example/air/key\"", 1),
		"on shared device": strings.Replace(src, `share_mode = "one-way-share"`, "share_mode = \"one-way-share\"\nfleet_key_ref = \"op://example/air/key\"", 1),
		"on isolated host": strings.Replace(strings.Replace(src, `id = "air"`, `id = "gateway"`, 1), "state = \"joined\"\ntailscale_name = \"example-air\"", "state = \"removed\"\ntailscale_name = \"example-air\"\nfleet_key_ref = \"op://example/air/key\"", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if bad == src {
				t.Fatalf("%s: fixture unchanged", name)
			}
			if _, err := Parse(bad); err == nil {
				t.Fatalf("%s: accepted", name)
			}
		})
	}
}

// Machines without a guard, and a rule without a list, are both said by doctor.
func TestGuardGap(t *testing.T) {
	rule := []IsolationSpec{{To: "lab-far"}}
	for _, tc := range []struct {
		c    Config
		want string
	}{
		{Config{}, ""},
		{Config{Devices: []DeviceSpec{{ID: "a"}}}, "not there"},
		{Config{Fleet: FleetSpec{WatchkeeperURL: "https://watch.example.com"}}, "not there"},
		{Config{HostTools: &HostTools{Never: &NeverConnect{}}, DeviceIsolation: rule}, "is none"},
		{Config{HostTools: &HostTools{Never: &NeverConnect{}}}, ""},
		{Config{HostTools: &HostTools{Never: &NeverConnect{Names: []string{"lab-far"}}}, DeviceIsolation: rule}, ""},
	} {
		if got := tc.c.GuardGap(); (tc.want == "") != (got == "") || !strings.Contains(got, tc.want) {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
}

// Each address and each name of the settings can end in a command, so only the plain way to write one is taken, and none of a barred machine.
func TestAddressesOfTheSettings(t *testing.T) {
	never := &NeverConnect{Names: []string{"work-gateway"}, Nets: []netip.Prefix{netip.MustParsePrefix("203.0.113.0/24")}}
	for value, bad := range map[string]bool{"": false, "192.0.2.7": false, "2001:db8::7": false, "fe80::1%x; id": true, " 192.0.2.7": true, "192.0.2.7.": true, "-c": true, "192.519": true, "lab": true, "192.0.2.7;id": true} {
		for what, set := range map[string]func(*Config){
			"lan_ip": func(c *Config) { c.Host.LANIP = value }, "router_ip": func(c *Config) { c.Network.DNS.RouterIP = value }, "peer_probe_ip": func(c *Config) { c.Network.Tailscale.PeerProbeIP = value },
			"tailscale_ip": func(c *Config) { c.Devices = []DeviceSpec{{ID: "lab", TailscaleIP: value}} },
			"expected_ip": func(c *Config) {
				c.Network.Tailscale.Nodes = slices.Grow(c.Network.Tailscale.Nodes, 1)[:1]
				c.Network.Tailscale.Nodes[0].ExpectedIP = value
			},
		} {
			c := &Config{HostTools: &HostTools{Never: never}}
			set(c)
			if err := checkFleet(c); (err != nil) != bad || bad && !strings.Contains(err.Error(), what) {
				t.Errorf("%s = %q: %v", what, value, err)
			}
		}
	}
	for what, d := range map[string]DeviceSpec{
		"hub in code": {RunnerpoolHub: "https://203%2E0%2E113%2E7"}, "hub with U+3002 in code": {RunnerpoolHub: "https://203%E3%80%820.113.7"}, "short hub": {RunnerpoolHub: "https://203.0.29063"}, "hex hub": {RunnerpoolHub: "https://0xcb007107"},
		"hub without a host": {RunnerpoolHub: "https://"}, "hub with a login": {RunnerpoolHub: "https://a@192.0.2.7"}, "short alias": {SSHAlias: "203.0.29063"}, "short name": {TailscaleName: "203.0.29063"}, "short second name": {SecondaryTS: "3405803783"},
	} {
		d.ID = "lab"
		if err := checkFleet(&Config{HostTools: &HostTools{Never: never}, Devices: []DeviceSpec{d}}); err == nil {
			t.Errorf("%s passes", what)
		}
	}
	for _, set := range []func(*Config){func(c *Config) { c.Network.DNS.RouterIP = "203.0.113.7" }, func(c *Config) { c.Network.Tailscale.PeerProbeIP = "::ffff:203.0.113.7" }} {
		c := &Config{HostTools: &HostTools{Never: never}}
		set(c)
		if err := checkFleet(c); err == nil || !strings.Contains(err.Error(), "isolation rule") {
			t.Errorf("a barred address passes: %v", err)
		}
	}
}

func TestStateDirIsBesideThePendingDir(t *testing.T) {
	for _, dir := range []string{"/s/app/root", "/s/app/root/", "/s/app//root//", "/s/app/x/../root/"} {
		c := &Config{}
		c.App.PendingDir = dir
		if got := c.StateDir("/Users/noa"); got != "/s/app" {
			t.Errorf("%s: %s", dir, got)
		}
	}
}
