package importer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/jobnames"
	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/starter"
)

const (
	brewTSBin, brewTSSock = "/opt/homebrew/opt/tailscale/bin/tailscale", "/var/run/tailscaled.socket"
	brewKind              = "brew-tailscaled"
	appTSBin              = "/Applications/Tailscale.app/Contents/MacOS/Tailscale"
	defaultSysF           = "systems.json"
)

var (
	allOrder = []string{"host", "devices", "storage", "packages", "jobs", "tailscale", "dns", "tunnels", "caddy", "connect", "users", "littlesnitch", "system"}
	// What an app puts next to itself. A job that runs from there came with the app.
	appDirRe    = regexp.MustCompile(`^(/Users/[^/]+)?/(Applications/[^/]+\.app|Library/PrivilegedHelperTools|Library/Application Support)/`)
	routeRe     = regexp.MustCompile(`(?m)^\s*interface: (en[0-9]+)$`)
	ipSummaryRe = regexp.MustCompile(`^\s*0\s*:\s*([0-9]+\.[0-9]+\.[0-9]+\.[0-9]+)\s*$`)
	// The name, then each address of the node, also as [IPv6]:port.
	serveLineRe  = regexp.MustCompile(`^\|--\s+(tcp|https|http)://(?:\[[^]]*\]|[^:\[]+):([0-9]+)(?:\s|$)`)
	quotaRe      = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?) ([MGTP]B)$`)
	todoRefRe    = regexp.MustCompile(`op://TODO/[A-Za-z0-9_./-]+`) // private-data: allow the form of a reference, it names no vault
	quotedLineRe = regexp.MustCompile(`^(tap|brew|cask)\s+"([^"]+)"(.*)$`)
	masRe        = regexp.MustCompile(`^\s*([0-9]+)\s+(.+?)\s+\([^)]*\)\s*$`)
	tokenFileRe  = regexp.MustCompile(`--token-file\s+"?([^"\s]+)"?`)
)

type Options struct {
	Runner                               probe.CmdRunner
	ConfigPath, RepoRoot, Home, Sections string
	HostTools                            *config.HostTools // nil: read them next to ConfigPath
	IncludeUnmanaged                     bool
	LSRulesPath                          string
	Now                                  time.Time
}
type Result struct {
	SchemaVersion int      `json:"schema_version"`
	Sections      []string `json:"sections"`
	TOML          string   `json:"toml"`
	Warnings      []string `json:"warnings"`
	TodoRefs      []string `json:"todo_refs"`
}
type tsPeer struct {
	HostName, DNSName  string
	TailscaleIPs, Tags []string
	Online             bool
}
type tsStatus struct {
	Self tsPeer
	Peer map[string]tsPeer
}

// hostParts are the parts that come from a script or a file of this host, in words of a person. No section: only in a full import.
var hostParts = []struct {
	section, name, words string
	isScript             bool
}{
	{"storage", "disk_links", "outer disks", true},
	{"dns", "router", "DNS of the router", true},
	{"packages", "brewfile", "the list of programs to keep", false},
	{"packages", "agent_pins", "the versions of the coding agents", false},
	{"packages", "ollama_models", "the models to keep", false},
	{"tunnels", "ingress", "where the key of the tunnel is, so the place in the settings stays", false},
	{"caddy", "caddyfile", "sites of the web server", false},
	{"connect", "connect_check", "1Password Connect", false},
	{"users", "server_user", "how the user for the server is made", false},
	{"system", "system_settings", "rules of the firewall", false},
	{"jobs", "systems", "which system a job belongs to, so a guess is written", false},
	{"", "snapshot", "the snapshot before a change", false},
}

type draft struct {
	cfg                     config.Config
	prior                   *config.Config // the minihost.toml of now: what nobody can read from the Mac comes from it. Empty without one
	unmanaged, sectionList  []string
	warnings, leftOut       []string
	selected                map[string]bool
	wantAll, includeUnmanag bool
	noPrior                 bool // the settings are there and cannot be read
	priorRaw                map[string]any
	notes                   []string // what the draft does not hold or decides against the Mac, as comments in the file
	home, scanNote          string
	quotaNotes              map[string]string // by volume
}

func RunImport(ctx context.Context, opts Options) (*Result, int, error) {
	if strings.HasSuffix(strings.ToLower(opts.LSRulesPath), ".xpl") {
		return nil, 2, fmt.Errorf("refused Little Snitch .xpl path %q (export JSON rules instead)", opts.LSRulesPath)
	}
	sel, list, wantAll, err := parseSections(opts.Sections)
	if err != nil {
		return nil, 2, err
	}
	r := opts.Runner
	if r == nil {
		r = &probe.OSRunner{}
	}
	repo, home := probe.RepoRootFromConfig(opts.ConfigPath, opts.RepoRoot), opts.Home
	d := &draft{selected: sel, sectionList: list, wantAll: wantAll, includeUnmanag: opts.IncludeUnmanaged, warnings: []string{}, home: home, quotaNotes: map[string]string{}}
	if d.cfg.HostTools = opts.HostTools; d.cfg.HostTools == nil && opts.ConfigPath != "" {
		if d.cfg.HostTools, err = config.ReadHostTools(filepath.Dir(opts.ConfigPath)); err != nil {
			return nil, 2, err
		}
	}
	// A script that is gone stops it, because then the answer would be wrong. A part that is not set up is left out:
	// a Mac that has no host-tools.toml yet starts with this command.
	calm := 0 // warnings that do not count for the exit code
	missing := []string{}
	for _, one := range hostParts {
		if one.section == "" && !wantAll || one.section != "" && !sel[one.section] {
			continue
		}
		if one.isScript {
			if gone := d.cfg.Gone(one.name); len(gone) > 0 {
				return nil, 2, errors.New(gone[0])
			}
		}
		if d.cfg.Path(one.name) == "" {
			missing = append(missing, one.words+" ("+one.name+")")
		}
	}
	if len(missing) > 0 {
		d.leftOut = missing
		d.warn(config.NotSetUp + ", so left out: " + strings.Join(missing, ", "))
		calm = 1
	}
	for sec, name := range map[string]string{"dns": "router", "connect": "connect_check"} {
		if sel[sec] && d.cfg.Path(name) == "" {
			sel[sec], d.sectionList = false, slices.DeleteFunc(d.sectionList, func(s string) bool { return s == sec })
		}
	}
	d.cfg.SchemaVersion, d.cfg.Host.SystemsFile = 2, probe.DefStr(d.cfg.Path("systems"), defaultSysF)
	d.cfg.JobScopes.ScanDirs = []string{filepath.Join(home, "Library/LaunchAgents"), "/Library/LaunchDaemons", "/Library/LaunchAgents"}
	d.cfg.RootWall.LibexecDir, d.cfg.RootWall.LogDir = "/usr/local/libexec/mini-root", "/var/log/mini-root"
	d.cfg.RootWall.EstateRootBin = "/usr/local/libexec/estate-root"
	d.cfg.Backup.SnapshotHelper = d.cfg.Path("snapshot")
	d.cfg.App.BundleID, d.cfg.App.StarterPath = starter.DefaultBundleID, starter.DefaultStarterPath
	loadPrior(r, opts.ConfigPath, d)
	if d.wantAll && d.cfg.RootWall.RequiredTeam == "" {
		if d.cfg.RootWall.RequiredTeam = teamOf(r.Run(ctx, "/usr/bin/codesign", "-dvv", d.cfg.App.StarterPath)); d.cfg.RootWall.RequiredTeam == "" {
			d.cfg.RootWall.RequiredTeam = "TODO"
			d.note("root_wall.required_team is not known: it is the team that signed Mini Host, and until it stands there no starter is taken")
		}
	}
	if bad := jobnames.Problem(); bad != "" {
		d.warn(bad)
	}
	var brewTS, appTS tsStatus
	if sel["host"] || sel["devices"] || sel["tailscale"] || sel["dns"] {
		if res := r.Run(ctx, brewTSBin, "--socket", brewTSSock, "status", "--json"); res.Err == nil && res.Stdout != "" {
			if json.Unmarshal([]byte(res.Stdout), &brewTS) != nil {
				d.warn("tailscale brew status failed: no JSON in its answer")
			}
		} else if res.Err != nil {
			d.warn("tailscale brew status failed: " + res.Err.Error())
		}
		if out := r.Run(ctx, appTSBin, "status", "--json").Stdout; out != "" && json.Unmarshal([]byte(out), &appTS) != nil {
			d.warn("tailscale app status failed: no JSON in its answer")
		}
	}
	steps := []struct {
		sec string
		fn  func()
	}{{"host", func() { importHost(ctx, r, d, brewTS) }}, {"devices", func() { importDevices(d, brewTS, appTS) }}, {"storage", func() { importStorage(ctx, r, d, home) }}, {"packages", func() { importPackages(ctx, r, d) }}, {"tailscale", func() { importTailscale(ctx, r, d, brewTS, appTS) }}, {"dns", func() { importDNS(ctx, r, d, home, brewTS) }}, {"tunnels", func() { importTunnels(ctx, r, d, home) }}, {"caddy", func() { importCaddy(r, d) }}, {"connect", func() { importConnect(ctx, r, d) }}, {"users", func() { importUsers(ctx, r, d, home) }}, {"system", func() { importSystem(ctx, r, d) }}, {"jobs", func() { importJobs(r, d, repo, home) }}}
	for _, st := range steps {
		if sel[st.sec] {
			st.fn()
		}
	}
	if sel["littlesnitch"] {
		if err := importLittleSnitch(r, d, opts.LSRulesPath); err != nil {
			return nil, 2, err
		}
	}
	rendered := renderDraft(d)
	d.noteLost(rendered)
	rendered = d.head() + rendered
	if err := config.ScanSecretsString(rendered); err != nil {
		return nil, 2, fmt.Errorf("secret guard blocked import output: %w", err)
	}
	if d.wantAll {
		if _, err := config.Parse(rendered); err != nil {
			return nil, 2, fmt.Errorf("generated manifest failed schema validation: %w", err)
		}
	}
	todos := dedupSorted(todoRefRe.FindAllString(rendered, -1))
	sort.Strings(d.warnings)
	res := &Result{SchemaVersion: 2, Sections: d.sectionList, TOML: rendered, Warnings: d.warnings, TodoRefs: todos}
	if len(todos) > 0 || len(d.warnings) > calm {
		return res, 1, nil
	}
	return res, 0, nil
}

func (d *draft) warn(msg string) { d.warnings = append(d.warnings, msg) }
func pickSlice(got, def []string) []string {
	if len(got) > 0 {
		return got
	}
	return def
}
func pick(cond bool, a, b string) string {
	if cond {
		return a
	}
	return b
}

// teamOf reads the team that signed a program from the answer of codesign.
func teamOf(res probe.CmdResult) string {
	for _, line := range strings.Split(res.Stdout+"\n"+res.Stderr, "\n") {
		if team, ok := strings.CutPrefix(strings.TrimSpace(line), "TeamIdentifier="); ok && team != "not set" {
			return team
		}
	}
	return ""
}

func loadPrior(r probe.CmdRunner, path string, d *draft) {
	d.prior = &config.Config{}
	if path == "" {
		return
	}
	b, err := r.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	p := &config.Config{}
	if err == nil {
		p, err = config.Parse(string(b))
	}
	if err != nil {
		d.noPrior = true
		d.warn("the settings of now cannot be read, so what only they know is left out: " + err.Error())
		return
	}
	d.prior = p
	d.priorRaw, _ = config.ParseTOML(string(b)) // Parse read it already
	d.cfg.Host.SystemsFile = probe.DefStr(p.Host.SystemsFile, d.cfg.Host.SystemsFile)
	d.cfg.RootWall, d.cfg.Checks, d.cfg.Monitoring = p.RootWall, p.Checks, p.Monitoring
	if len(p.JobScopes.ScanDirs) > 0 {
		d.scanDirs(r, p.JobScopes.ScanDirs)
	}
	if p.Backup.SnapshotHelper != "" {
		d.cfg.Backup = p.Backup
	}
	if p.App.BundleID != "" {
		d.cfg.App = p.App
	}
}

// scanDirs takes the folders of the settings. Those of a person who is not on this Mac go, and then the own folder is in.
func (d *draft) scanDirs(r probe.CmdRunner, dirs []string) {
	own, out, others := d.cfg.JobScopes.ScanDirs[0], []string{}, []string{}
	hasOwn := false
	for _, dir := range dirs {
		full := probe.ExpandPath(dir, d.home)
		hasOwn = hasOwn || full == own
		if rest, ok := strings.CutPrefix(full, "/Users/"); ok && !strings.HasPrefix(full, d.home+"/") {
			others = append(others, dir)
			name, _, _ := strings.Cut(rest, "/")
			if st, err := r.Stat("/Users/" + name); err == nil && !st.Exists {
				continue
			}
		}
		out = append(out, dir)
	}
	if len(others) > 0 && !hasOwn {
		out = append([]string{own}, out...)
		d.scanNote = "The settings look in " + strings.Join(others, " and ") + ", which is not the folder of the person who ran import. So " + own + " is in."
	}
	d.cfg.JobScopes.ScanDirs = out
}

func parseSections(raw string) (map[string]bool, []string, bool, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "all" {
		m := map[string]bool{}
		for _, s := range allOrder {
			m[s] = true
		}
		return m, slices.Clone(allOrder), true, nil
	}
	m, out := map[string]bool{}, []string{}
	for _, part := range strings.Split(raw, ",") {
		switch s := strings.TrimSpace(part); {
		case s == "":
		case s == "all":
			return parseSections("all")
		case !slices.Contains(allOrder, s):
			return nil, nil, false, fmt.Errorf("unknown import section %q", s)
		case !m[s]:
			m[s], out = true, append(out, s)
		}
	}
	return m, out, len(m) == len(allOrder), nil
}

func firstIPv4(ips []string) string {
	for _, ip := range ips {
		if !strings.Contains(ip, ":") {
			return ip
		}
	}
	return ""
}

func importHost(ctx context.Context, r probe.CmdRunner, d *draft, brewTS tsStatus) {
	d.cfg.Host.Name = probe.DefStr(strings.TrimSpace(brewTS.Self.HostName), d.prior.Host.Name)
	if res := r.Run(ctx, "/usr/sbin/scutil", "--get", "LocalHostName"); res.Err == nil && res.ExitCode == 0 {
		d.cfg.Host.LocalHostname = strings.TrimSpace(res.Stdout)
	}
	d.cfg.Host.Name = probe.DefStr(d.cfg.Host.Name, probe.DefStr(d.cfg.Host.LocalHostname, "this-mac"))
	if sr, ok := r.(probe.SymlinkReader); ok {
		if tgt, err := sr.Readlink("/etc/localtime"); err == nil {
			if _, tz, ok := strings.Cut(tgt, "zoneinfo/"); ok {
				d.cfg.Host.Timezone = tz
			}
		}
	}
	d.cfg.Host.LANInterface = d.prior.Host.LANInterface
	if m := routeRe.FindStringSubmatch(r.Run(ctx, "/sbin/route", "-n", "get", "default").Stdout); m != nil {
		d.cfg.Host.LANInterface = m[1]
	} else {
		d.warn("the default route names no network port such as en0 (this Mac is on no network, or a VPN has the route), so lan_interface is the one of the settings")
	}
	summary := ""
	if d.cfg.Host.LANInterface != "" {
		summary = r.Run(ctx, "/usr/sbin/ipconfig", "getsummary", d.cfg.Host.LANInterface).Stdout
	}
	for _, ln := range strings.Split(summary, "\n") {
		if m := ipSummaryRe.FindStringSubmatch(ln); len(m) == 2 {
			d.cfg.Host.LANIP = m[1]
			break
		}
	}
	d.cfg.Host.FileVault = strings.Contains(r.Run(ctx, "/usr/bin/fdesetup", "status").Stdout, "FileVault is On")
	d.cfg.Host.AutologinUser = strings.TrimSpace(r.Run(ctx, "/usr/bin/defaults", "read", "/Library/Preferences/com.apple.loginwindow", "autoLoginUser").Stdout)
}

func importDevices(d *draft, brewTS, appTS tsStatus) {
	d.cfg.Devices, d.cfg.DeviceIsolation = slices.Clone(d.prior.Devices), d.prior.DeviceIsolation
	for i := range d.cfg.Devices {
		dev := &d.cfg.Devices[i]
		if dev.PrimaryHost {
			dev.TailscaleName, dev.TailscaleIP = probe.DefStr(brewTS.Self.HostName, dev.TailscaleName), probe.DefStr(firstIPv4(brewTS.Self.TailscaleIPs), dev.TailscaleIP)
			continue
		}
		for _, ts := range []tsStatus{brewTS, appTS} {
			for _, p := range ts.Peer {
				if dev.TailscaleName != "" && strings.EqualFold(strings.TrimSuffix(p.DNSName, "."), dev.TailscaleName+"."+dev.Tailnet) {
					dev.TailscaleIP = probe.DefStr(firstIPv4(p.TailscaleIPs), dev.TailscaleIP)
				}
			}
		}
	}
}

// quotas gives the quota of each disk of Time Machine in GB, by volume. tmutil separates its disks with a line of =.
func (d *draft) quotas(text string) map[string]int {
	out := map[string]int{}
	for _, disk := range regexp.MustCompile(`(?m)^.*====.*$`).Split(text, -1) {
		kv := probe.ParseKV(disk)
		quota, volume := kv["Quota"], filepath.Base(kv["Mount Point"])
		if volume == "." {
			volume = kv["Name"]
		}
		if quota == "" {
			continue
		}
		m := quotaRe.FindStringSubmatch(quota)
		if m == nil {
			d.quotaNotes[volume] = fmt.Sprintf("The quota of Time Machine is %q, which import does not understand. Write it as quota_gb.", quota)
			d.warn(volume + ": " + d.quotaNotes[volume])
			continue
		}
		n, _ := strconv.ParseFloat(m[1], 64)
		out[volume] = int(math.Round(n * map[string]float64{"MB": 0.001, "GB": 1, "TB": 1000, "PB": 1e6}[m[2]]))
	}
	return out
}

func importStorage(ctx context.Context, r probe.CmdRunner, d *draft, home string) {
	d.cfg.Storage.Internal.Mount, d.cfg.Storage.Internal.MaxUsedPct = "/", 80
	links := probe.ReadDiskLinks(ctx, r.Run, d.cfg.Tool("disk_links"))
	if links.NotRead != "" {
		d.warn(links.NotRead + "; required_bus holds the defaults")
	}
	if links.NotSetUp {
		return // nobody can say which cable an outer disk needs
	}
	quotas := d.quotas(r.Run(ctx, "/usr/bin/tmutil", "destinationinfo").Stdout)
	var ext []map[string]any
	for _, sp := range d.prior.Storage.External {
		di := r.Run(ctx, "/usr/sbin/diskutil", "info", "/Volumes/"+sp.Volume)
		if di.Err != nil || di.ExitCode != 0 {
			continue
		}
		kv := probe.ParseKV(di.Stdout)
		enc, ref, q := strings.EqualFold(kv["FileVault"], "Yes") || strings.EqualFold(kv["Encryption"], "Yes") || strings.EqualFold(kv["Encrypted"], "Yes"), "", quotas[sp.Volume]
		if enc {
			ref = probe.DefStr(sp.PassphraseRef, "op://TODO/storage/"+sp.Volume+"-passphrase") // private-data: allow the form of a reference, it names no vault
		}
		ext = append(ext, map[string]any{"id": sp.ID, "volume": sp.Volume, "mount": "/Volumes/" + sp.Volume, "tier": sp.Tier, "required_bus": probe.DefStr(links.Table[sp.Volume][0], sp.RequiredBus), "quota_gb": q, "max_used_pct": sp.MaxUsedPct, "owners_enabled": strings.EqualFold(kv["Owners"], "Enabled"), "encrypted": enc, "passphrase_ref": ref})
	}
	if b, _ := json.Marshal(ext); len(ext) > 0 {
		_ = json.Unmarshal(b, &d.cfg.Storage.External)
	}
	if sr, ok := r.(probe.SymlinkReader); ok && home != "" {
		for _, base := range []string{".lume", ".cache"} {
			es, _ := r.ReadDir(filepath.Join(home, base))
			for _, e := range es {
				if tgt, err := sr.Readlink(filepath.Join(home, base, e.Name())); err == nil {
					d.cfg.Storage.Symlinks = append(d.cfg.Storage.Symlinks, config.StorageSymlinkSpec{Path: "~/" + base + "/" + e.Name(), Target: tgt})
				}
			}
		}
		sort.Slice(d.cfg.Storage.Symlinks, func(i, j int) bool { return d.cfg.Storage.Symlinks[i].Path < d.cfg.Storage.Symlinks[j].Path })
	}
}

func importPackages(ctx context.Context, r probe.CmdRunner, d *draft) {
	p := &d.cfg.Packages
	p.BrewfileSource, p.AgentPinsFile, p.OllamaPins = d.cfg.Path("brewfile"), d.cfg.Path("agent_pins"), d.cfg.Path("ollama_models")
	p.BrewFormulaOpts = map[string]config.BrewFormulaOpt{}
	res := r.Run(ctx, "/usr/bin/env", "HOMEBREW_NO_AUTO_UPDATE=1", "HOMEBREW_NO_ENV_HINTS=1", "/opt/homebrew/bin/brew", "bundle", "dump", "--taps", "--brews", "--casks", "--file=-", "--force")
	raw := res.Stdout
	if res.Err != nil || res.ExitCode != 0 || strings.TrimSpace(raw) == "" {
		d.warn("brew bundle dump failed; fell back to Brewfile")
		b, _ := r.ReadFile(d.cfg.Tool("brewfile"))
		raw = string(b)
	}
	lists := map[string]*[]string{"tap": &p.BrewTaps, "brew": &p.BrewFormulae, "cask": &p.BrewCasks}
	for _, ln := range strings.Split(raw, "\n") {
		m := quotedLineRe.FindStringSubmatch(strings.TrimSpace(ln))
		if len(m) != 4 {
			continue
		}
		*lists[m[1]] = append(*lists[m[1]], m[2])
		if m[1] == "brew" {
			var o config.BrewFormulaOpt
			if strings.Contains(m[3], `args: ["HEAD"]`) {
				o.Args = []string{"HEAD"}
			}
			if strings.Contains(m[3], "link: false") {
				o.Link = new(bool)
			}
			if strings.Contains(m[3], "restart_service: :changed") {
				o.RestartService = "changed"
			}
			if len(o.Args) > 0 || o.Link != nil || o.RestartService != "" {
				p.BrewFormulaOpts[m[2]] = o
			}
		}
	}
	p.BrewTaps, p.BrewFormulae, p.BrewCasks = dedupSorted(p.BrewTaps), dedupSorted(p.BrewFormulae), dedupSorted(p.BrewCasks)
	if mas := r.Run(ctx, "/opt/homebrew/bin/mas", "list"); mas.Err == nil {
		for _, ln := range strings.Split(mas.Stdout, "\n") {
			if m := masRe.FindStringSubmatch(ln); len(m) == 3 {
				p.MasApps = append(p.MasApps, strings.TrimSpace(m[2])+"="+m[1])
			}
		}
		p.MasApps = dedupSorted(p.MasApps)
	} else {
		d.warn("mas list failed: " + mas.Err.Error())
	}
	for _, t := range []struct {
		cmd  []string
		dest *[]string
	}{{[]string{"/opt/homebrew/bin/uv", "tool", "list"}, &p.UVTools}, {[]string{"cargo", "install", "--list"}, &p.CargoCrates}} {
		for _, ln := range strings.Split(r.Run(ctx, t.cmd[0], t.cmd[1:]...).Stdout, "\n") {
			if ln != "" && !strings.HasPrefix(ln, " ") && !strings.HasPrefix(ln, "-") {
				*t.dest = append(*t.dest, strings.Fields(ln)[0])
			}
		}
		*t.dest = dedupSorted(*t.dest)
	}
	var doc struct{ Dependencies map[string]any }
	if np := r.Run(ctx, "npm", "ls", "-g", "--depth=0", "--json"); np.Err == nil && json.Unmarshal([]byte(np.Stdout), &doc) == nil {
		for k := range doc.Dependencies {
			if k != "npm" && k != "corepack" {
				p.NPMGlobals = append(p.NPMGlobals, k)
			}
		}
		p.NPMGlobals = dedupSorted(p.NPMGlobals)
	}
}

func importTailscale(ctx context.Context, r probe.CmdRunner, d *draft, brewTS, appTS tsStatus) {
	ts := &d.cfg.Network.Tailscale
	was := d.prior.Network.Tailscale
	_, live, _ := strings.Cut(strings.TrimSuffix(brewTS.Self.DNSName, "."), ".")
	ts.Tailnet, ts.PeerProbeIP, ts.MagicDNS, ts.AuthKeyRef, ts.ACL = probe.DefStr(was.Tailnet, live), was.PeerProbeIP, true, was.AuthKeyRef, was.ACL
	d.beats("network.tailscale.tailnet", was.Tailnet, live)
	bp, ap := r.Run(ctx, brewTSBin, "--socket", brewTSSock, "debug", "prefs").Stdout, r.Run(ctx, appTSBin, "debug", "prefs").Stdout
	bn, ip := brewTS.Self.HostName, firstIPv4(brewTS.Self.TailscaleIPs)
	ts.Nodes = slices.Clone(was.Nodes)
	if len(ts.Nodes) == 0 && bn != "" && ip != "" {
		ts.Nodes = slices.Grow(ts.Nodes, 1)[:1]
		ts.Nodes[0].Kind, ts.Nodes[0].Socket = brewKind, brewTSSock
	}
	for i := range ts.Nodes {
		if n := &ts.Nodes[i]; n.Kind == brewKind {
			n.Name, n.ExpectedIP, n.Tags = probe.DefStr(bn, n.Name), probe.DefStr(ip, n.ExpectedIP), brewTS.Self.Tags
			n.SSH, n.AcceptRoutes, bn = strings.Contains(bp, `"RunSSH": true`), strings.Contains(bp, `"RouteAll": true`), n.Name
		} else {
			n.ExpectedIP = probe.DefStr(firstIPv4(appTS.Self.TailscaleIPs), n.ExpectedIP)
			n.SSH, n.AcceptRoutes = strings.Contains(ap, `"RunSSH": true`), strings.Contains(ap, `"RouteAll": true`)
		}
	}
	curProto, curPort, seen, funnel := "", 0, map[int]bool{}, map[int]bool{}
	for _, ln := range strings.Split(r.Run(ctx, brewTSBin, "--socket", brewTSSock, "serve", "status").Stdout, "\n") {
		tr := strings.TrimSpace(ln)
		if m := serveLineRe.FindStringSubmatch(tr); len(m) == 3 {
			curProto = m[1]
			curPort, _ = strconv.Atoi(m[2])
			funnel[curPort] = funnel[curPort] || strings.Contains(tr, "Funnel on")
		} else if strings.HasPrefix(tr, "https://") || strings.HasPrefix(tr, "http://") {
			curPort = 0
			d.note("the web service " + strings.Fields(tr)[0] + " of Tailscale: import reads only services of kind tcp")
		} else if strings.HasPrefix(tr, "|--> ") && funnel[curPort] {
			d.note(fmt.Sprintf("the service on port %d of Tailscale: Funnel is on, so it is not for the tailnet only", curPort))
			curPort = 0
		} else if strings.HasPrefix(tr, "|--> ") && curPort > 0 && !seen[curPort] {
			seen[curPort] = true
			ts.Serve = append(ts.Serve, config.TailscaleServeSpec{Node: bn, Proto: curProto, ListenPort: curPort, Target: strings.TrimSpace(strings.TrimPrefix(tr, "|--> ")), TailnetOnly: true})
		}
	}
	// Tailscale prints them in another order each time.
	slices.SortFunc(ts.Serve, func(a, b config.TailscaleServeSpec) int { return a.ListenPort - b.ListenPort })
	ts.Funnel.Enabled = strings.Contains(r.Run(ctx, brewTSBin, "--socket", brewTSSock, "funnel", "status").Stdout, "(Funnel on)")
	ts.ExitNode.AllowLANAccess = strings.Contains(bp, `"ExitNodeAllowLANAccess": true`)
}

func importDNS(ctx context.Context, r probe.CmdRunner, d *draft, home string, brewTS tsStatus) {
	dns := &d.cfg.Network.DNS
	was := d.prior.Network.DNS
	dns.RouterIP, dns.RouterCredRef, dns.ColimaDockerDNS = was.RouterIP, was.RouterCredRef, []string{"1.1.1.1", "8.8.8.8"}
	if res := r.Run(ctx, "/usr/bin/env", "PYTHONPATH="+d.cfg.Tool("router"), "/usr/bin/python3", "-m", "asus_mesh", "dns", "--json"); res.Err == nil {
		if i := strings.IndexByte(res.Stdout, '{'); i >= 0 {
			var doc struct {
				NVRAM   map[string]string
				Servers []struct{ Addr, Port, Host string } `json:"dnspriv_servers"`
			}
			if json.Unmarshal([]byte(res.Stdout[i:]), &doc) == nil {
				dns.DoTEnabled, dns.DNSSECEnabled = doc.NVRAM["dnspriv_enable"] == "1", doc.NVRAM["dnssec_enable"] == "1"
				for _, s := range doc.Servers {
					dns.DoTUpstreams = append(dns.DoTUpstreams, s.Addr+pick(s.Port != "", ":"+s.Port, "")+pick(s.Host != "", " ("+s.Host+")", ""))
				}
			}
		}
	} else {
		d.warn("asus_mesh dns probe failed: " + res.Err.Error())
	}
	seen := map[string]bool{}
	for _, ln := range strings.Split(r.Run(ctx, "/usr/sbin/scutil", "--dns").Stdout, "\n") {
		if _, v, ok := strings.Cut(strings.TrimSpace(ln), ":"); ok && strings.HasPrefix(strings.TrimSpace(ln), "nameserver[") {
			if v = strings.TrimSpace(v); v != "" && !strings.Contains(v, ":") && !seen[v] {
				seen[v], dns.LocalResolvers = true, append(dns.LocalResolvers, v)
			}
		}
	}
	if b, err := r.ReadFile(filepath.Join(home, ".colima/default/colima.yaml")); home != "" && err == nil {
		for _, ln := range strings.Split(string(b), "\n") {
			if tr := strings.TrimSpace(ln); strings.HasPrefix(tr, "dns: [") && strings.HasSuffix(tr, "]") {
				dns.ColimaDockerDNS = nil
				for _, x := range strings.Split(tr[6:len(tr)-1], ",") {
					if x = strings.Trim(strings.TrimSpace(x), `"'`); x != "" {
						dns.ColimaDockerDNS = append(dns.ColimaDockerDNS, x)
					}
				}
			}
		}
	}
	dns.Records = slices.Clone(was.Records)
	for i := range dns.Records {
		dns.Records[i].Value = probe.DefStr(firstIPv4(brewTS.Self.TailscaleIPs), dns.Records[i].Value)
	}
}

func importTunnels(ctx context.Context, r probe.CmdRunner, d *draft, home string) {
	tf, hosts := "", []string{}
	if b, err := r.ReadFile(d.cfg.Tool("ingress")); err == nil {
		if m := tokenFileRe.FindStringSubmatch(string(b)); len(m) == 2 {
			tf = strings.Replace(m[1], "$HOME/", "~/", 1)
		}
	}
	if b, err := r.ReadFile(filepath.Join(home, ".cloudflared/config.yml")); home != "" && err == nil {
		for _, ln := range strings.Split(string(b), "\n") {
			if _, h, ok := strings.Cut(ln, "hostname:"); ok && strings.TrimSpace(h) != "" {
				hosts = append(hosts, strings.TrimSpace(h))
			}
		}
	}
	d.cfg.Network.CloudflareTunnels = slices.Clone(d.prior.Network.CloudflareTunnels)
	for i := range d.cfg.Network.CloudflareTunnels {
		t := &d.cfg.Network.CloudflareTunnels[i]
		if t.TokenFile != "" {
			t.TokenFile = probe.DefStr(tf, t.TokenFile)
		}
		if t.ConfigFile != "" {
			t.Ingress = pickSlice(hosts, t.Ingress)
		}
	}
}

func importCaddy(r probe.CmdRunner, d *draft) {
	c := &d.cfg.Network.Caddy
	was := d.prior.Network.Caddy
	c.ConfigSource, c.SecretsEnv, c.CFDNSTokenRef, c.BasicAuthRef = d.cfg.Path("caddyfile"), was.SecretsEnv, was.CFDNSTokenRef, was.BasicAuthRef
	if c.ConfigSource == "" {
		return
	}
	b, err := r.ReadFile(d.cfg.Tool("caddyfile"))
	if err != nil {
		d.warn("could not read Caddyfile: " + err.Error())
		return
	}
	depth, matchers, inHandle := 0, map[string]string{}, ""
	var cur *config.CaddySiteSpec
	for _, raw := range strings.Split(string(b), "\n") {
		ln := strings.TrimSpace(raw)
		if ln == "" || strings.HasPrefix(ln, "#") {
			continue
		}
		if depth == 0 && strings.HasSuffix(ln, "{") {
			cur, matchers, inHandle = &config.CaddySiteSpec{Host: strings.TrimSpace(strings.TrimSuffix(ln, "{"))}, map[string]string{}, ""
		} else if cur != nil {
			f := strings.Fields(ln)
			switch {
			case len(f) >= 2 && f[0] == "bind" && cur.Bind == "":
				_, p, ok := strings.Cut(strings.TrimPrefix(cur.Host, "https://"), ":")
				cur.Bind = f[1] + ":" + pick(strings.HasPrefix(cur.Host, "http://"), "80", pick(ok, p, "443"))
			case len(f) >= 1 && f[0] == "tls":
				cur.TLS = pick(len(f) >= 2 && strings.HasPrefix(f[1], "/"), "tailscale-cert", "acme-dns01-cloudflare")
			case strings.HasPrefix(ln, "basic_auth"):
				cur.Auth = "basic_auth"
			case len(f) >= 2 && f[0] == "redir":
				cur.Redirect = f[1]
			case len(f) >= 3 && strings.HasPrefix(f[0], "@") && f[1] == "host":
				matchers[f[0]] = f[2]
			case len(f) >= 2 && f[0] == "handle" && strings.HasPrefix(f[1], "@"):
				inHandle = matchers[f[1]]
			case len(f) >= 2 && f[0] == "reverse_proxy":
				cur.Routes = append(cur.Routes, probe.DefStr(inHandle, "/")+"->"+strings.TrimPrefix(strings.TrimPrefix(f[1], "http://"), "https://"))
			case ln == "abort":
				cur.UnknownAction = "abort"
			}
		}
		if depth += strings.Count(ln, "{") - strings.Count(ln, "}"); depth <= 0 {
			if cur != nil && cur.Host != "" {
				c.Sites = append(c.Sites, *cur)
			}
			cur, depth = nil, 0
		}
	}
}

func importConnect(ctx context.Context, r probe.CmdRunner, d *draft) {
	oc := &d.cfg.Secrets.OnePasswordConnect
	*oc = d.prior.Secrets.OnePasswordConnect
	if oc.VerifyCmd = d.cfg.Path("connect_check"); oc.LoopbackURL == "" {
		return // nobody wrote down yet where it runs
	}
	if dir := filepath.Dir(oc.CredentialsFile); oc.CredentialsFile != "" {
		if st, err := r.Stat(dir); err != nil || !st.Exists {
			d.warn(dir + " missing")
		}
	}
	guard := d.cfg
	guard.DeviceIsolation = d.prior.DeviceIsolation // with one section alone the draft has no machines yet
	if why := guard.BarredURL(oc.LoopbackURL); why != "" {
		d.warn("op-connect was not asked: " + why)
	} else if code, err := r.HTTPGetStatus(ctx, oc.LoopbackURL+"/heartbeat"); err != nil || code != 200 {
		d.warn("op-connect loopback heartbeat failed")
	}
}

func importUsers(ctx context.Context, r probe.CmdRunner, d *draft, home string) {
	gByID := map[int]string{}
	for _, ln := range strings.Split(r.Run(ctx, "/usr/bin/dscl", ".", "-list", "/Groups", "PrimaryGroupID").Stdout, "\n") {
		if f := strings.Fields(ln); len(f) == 2 {
			if gid, err := strconv.Atoi(f[1]); err == nil && (gid == 20 || (gid >= 500 && gid < 600)) {
				gByID[gid], d.cfg.Groups = f[0], append(d.cfg.Groups, config.GroupSpec{Name: f[0], GID: gid})
			}
		}
	}
	sort.Slice(d.cfg.Groups, func(i, j int) bool { return d.cfg.Groups[i].GID < d.cfg.Groups[j].GID })
	for _, ln := range strings.Split(r.Run(ctx, "/usr/bin/dscl", ".", "-list", "/Users", "UniqueID").Stdout, "\n") {
		f := strings.Fields(ln)
		if len(f) != 2 {
			continue
		}
		uid, err := strconv.Atoi(f[1])
		if err != nil || uid < 500 || uid >= 600 {
			continue
		}
		kv := probe.ParseKV(r.Run(ctx, "/usr/bin/dscl", ".", "-read", "/Users/"+f[0], "UniqueID", "PrimaryGroupID", "UserShell", "NFSHomeDirectory", "IsHidden").Stdout)
		gid, _ := strconv.Atoi(kv["PrimaryGroupID"])
		u := config.UserSpec{Name: f[0], UID: uid, Group: gByID[gid], GID: gid, Shell: kv["UserShell"], Hidden: kv["dsAttrTypeNative:IsHidden"] == "1" || kv["IsHidden"] == "1"}
		if f[0] == filepath.Base(home) {
			u.Role = "operator"
			for _, g := range []string{"admin", "com.apple.access_ssh", "com.apple.access_screensharing"} {
				if strings.Contains(r.Run(ctx, "/usr/bin/id", f[0]).Stdout, "("+g+")") {
					u.ExtraGroups = append(u.ExtraGroups, g)
				}
			}
		} else {
			u.Role, u.RefuseStaff = "tenant", true
			if st, err := r.Stat("/Users/" + f[0]); err == nil && st.Exists {
				u.HomeMode = fmt.Sprintf("%04o", st.Mode)
			}
			for _, was := range d.prior.UserList {
				if was.Name == f[0] && was.BootstrapCmd != "" {
					u.OperatorACL, u.PasswordRef, u.BootstrapCmd = was.OperatorACL, was.PasswordRef, d.cfg.Path("server_user")
				}
			}
		}
		d.cfg.UserList = append(d.cfg.UserList, u)
	}
	sort.Slice(d.cfg.UserList, func(i, j int) bool { return d.cfg.UserList[i].UID < d.cfg.UserList[j].UID })
}

func importLittleSnitch(r probe.CmdRunner, d *draft, lsPath string) error {
	ls := &d.cfg.Firewall.LittleSnitch
	st, _ := r.Stat("/Applications/Little Snitch.app")
	ls.Installed, ls.AppPath, ls.XPLReadPolicy = st.Exists, "/Applications/Little Snitch.app", "never"
	ls.RequiredRules = slices.Clone(d.prior.Firewall.LittleSnitch.RequiredRules)
	if lsPath == "" {
		return nil
	}
	b, err := r.ReadFile(lsPath)
	if err != nil {
		return err
	}
	if err := config.ScanSecretsString(string(b)); err != nil {
		return fmt.Errorf("lsrules secret guard: %w", err)
	}
	var doc struct {
		Rules []struct{ Process, Action, Direction, Remote, Ports string }
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return fmt.Errorf("invalid lsrules JSON: %w", err)
	}
	for _, rule := range doc.Rules {
		ls.RequiredRules = append(ls.RequiredRules, config.LittleSnitchRuleSpec{Process: rule.Process, Direction: probe.DefStr(rule.Direction, "outgoing"), Remote: probe.DefStr(rule.Remote, "any"), Ports: rule.Ports, Action: probe.DefStr(rule.Action, "allow")})
	}
	return nil
}

func importSystem(ctx context.Context, r probe.CmdRunner, d *draft) {
	ss := &d.cfg.SystemSettings
	pm := map[string]*int{"autorestart": &ss.Power.Autorestart, "sleep": &ss.Power.Sleep, "disksleep": &ss.Power.Disksleep, "powernap": &ss.Power.Powernap}
	for _, ln := range strings.Split(r.Run(ctx, "/usr/bin/pmset", "-g").Stdout, "\n") {
		if f := strings.Fields(ln); len(f) >= 2 && pm[f[0]] != nil {
			*pm[f[0]], _ = strconv.Atoi(f[1])
		}
	}
	ss.Security.FileVault = d.cfg.Host.FileVault
	ss.Security.AutologinUser = probe.DefStr(d.cfg.Host.AutologinUser, strings.TrimSpace(r.Run(ctx, "/usr/bin/defaults", "read", "/Library/Preferences/com.apple.loginwindow", "autoLoginUser").Stdout))
	b, err := r.ReadFile("/etc/ssh/sshd_config.d/000-keys-only.conf")
	ss.Security.SSHDKeysOnly = err == nil && strings.Contains(string(b), "PasswordAuthentication no")
	ss.Security.SoftwareUpdateAutoOS = strings.TrimSpace(r.Run(ctx, "/usr/bin/defaults", "read", "/Library/Preferences/com.apple.SoftwareUpdate", "AutomaticallyInstallMacOSUpdates").Stdout) == "1"
	ss.Sysctl = map[string]int64{}
	for _, ln := range strings.Split(r.Run(ctx, "/usr/sbin/sysctl", "kern.maxfiles", "kern.maxfilesperproc").Stdout, "\n") {
		if k, v, ok := strings.Cut(ln, ":"); ok {
			if n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil {
				ss.Sysctl[strings.TrimSpace(k)] = n
			}
		}
	}
	ss.PF.Enabled, ss.PF.Job, ss.Sudoers.ManagedBy = true, "so.console.minihost.system-settings", "human_gate"
	if b, err := r.ReadFile(d.cfg.Tool("system_settings")); err == nil {
		in := false
		for _, raw := range strings.Split(string(b), "\n") {
			if in = in || strings.HasPrefix(raw, `STAGES="`); !in {
				continue
			}
			raw = strings.TrimPrefix(raw, `STAGES="`)
			if f := strings.Fields(strings.TrimSuffix(raw, `"`)); len(f) >= 5 && f[1] != "sysctl" {
				ss.PF.Anchors = append(ss.PF.Anchors, config.PFAnchorSpec{Subjob: f[0], Every: f[1], Anchor: f[2], Loader: strings.Join(f[4:], " ")})
			}
			if strings.HasSuffix(raw, `"`) {
				break
			}
		}
	}
	if es, err := r.ReadDir("/etc/sudoers.d"); err == nil {
		for _, e := range es {
			if n := e.Name(); !strings.Contains(n, ".bak.") && !strings.HasPrefix(n, ".") {
				ss.Sudoers.Files = append(ss.Sudoers.Files, n)
			}
		}
		sort.Strings(ss.Sudoers.Files)
	}
}

func importJobs(r probe.CmdRunner, d *draft, repo, home string) {
	sysMap, priorByLbl, repoPlists := map[string]string{}, map[string]config.JobSpec{}, map[string]string{}
	if b, err := r.ReadFile(d.cfg.Tool("systems")); err == nil {
		var doc struct{ Jobs map[string]string }
		_ = json.Unmarshal(b, &doc)
		sysMap = doc.Jobs
	}
	for _, j := range d.prior.Jobs {
		priorByLbl[j.Label] = j
	}
	_ = filepath.WalkDir(filepath.Join(repo, "tools"), func(p string, de os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if de.IsDir() && slices.Contains([]string{"retired", "testdata", ".git"}, de.Name()) {
			return filepath.SkipDir
		}
		if lbl, ok := strings.CutSuffix(de.Name(), ".plist"); !de.IsDir() && ok && repoPlists[lbl] == "" {
			repoPlists[lbl], _ = filepath.Rel(repo, p)
		}
		return nil
	})
	seen := map[string]bool{}
	uids, roles := map[string]int{filepath.Base(home): 501}, map[string]string{} // 501 is the first user of a Mac
	for _, u := range slices.Concat(d.prior.UserList, d.cfg.UserList) {
		uids[u.Name], roles[u.Name] = u.UID, u.Role
	}
	for _, dir := range d.cfg.JobScopes.ScanDirs {
		dir = probe.ExpandPath(dir, home)
		sd := struct{ path, domain, defUser string }{dir, "system", "root"}
		if dir != "/Library/LaunchDaemons" {
			sd.defUser = filepath.Base(home)
			if rest, ok := strings.CutPrefix(dir, "/Users/"); ok {
				sd.defUser, _, _ = strings.Cut(rest, "/")
			}
			sd.domain = ""
			if uid := uids[sd.defUser]; uid > 0 {
				sd.domain = fmt.Sprintf("gui/%d", uid)
			}
		}
		es, _ := r.ReadDir(sd.path)
		for _, e := range es {
			lbl, ok := strings.CutSuffix(e.Name(), ".plist")
			if !ok || seen[lbl] {
				continue
			}
			livePath := filepath.Join(sd.path, e.Name())
			lb, _ := r.ReadFile(livePath)
			meta := probe.ReadPlistMeta(lb)
			if d.isUnmanaged(lbl, probe.DefStr(meta.Program, append(meta.ProgramArguments, "")[0]), either(priorByLbl, lbl).Label != "") {
				d.unmanaged = append(d.unmanaged, lbl)
				continue
			}
			seen[lbl] = true
			pkg, bid := probe.PkgInfo(meta)
			src, pj := pick(home != "", strings.Replace(livePath, home+"/", "~/", 1), livePath), either(priorByLbl, lbl)
			own := probe.DefStr(pj.Ownership, pick(!jobnames.IsHostJob(lbl) && (strings.HasPrefix(lbl, "so.console.") || roles[probe.DefStr(meta.UserName, sd.defUser)] == "tenant"), "tenant", "managed"))
			if pj.PlistSource != "" {
				src = pj.PlistSource
			} else if wb, err := r.ReadFile(filepath.Join(repo, either(repoPlists, lbl))); own == "managed" && either(repoPlists, lbl) != "" && err == nil && plistMatches(lbl, lb, wb) {
				src = either(repoPlists, lbl)
			}
			if sd.domain == "" {
				d.note("the domain of the jobs of " + sd.defUser + ": no [[users]] says the number of that user")
			}
			d.beats("the user of the job "+lbl, pj.User, probe.DefStr(meta.UserName, sd.defUser))
			d.cfg.Jobs = append(d.cfg.Jobs, config.JobSpec{
				Label: lbl, Domain: sd.domain, User: probe.DefStr(pj.User, probe.DefStr(meta.UserName, sd.defUser)), Ownership: own,
				SystemID: probe.DefStr(either(sysMap, lbl), inferSystemID(lbl)), Packaging: pkg, AssociatedBundleID: bid,
				PlistSource: src, EstateRootVerb: pick(jobnames.Same(lbl, "so.console.minihost.caddy") && pj.EstateRootVerb == "", "caddy-wall", pj.EstateRootVerb),
				HeartbeatFile: pj.HeartbeatFile, ActiveGuard: pj.ActiveGuard || jobnames.Same(lbl, "so.console.minihost.backup"),
			})
		}
	}
	sort.Slice(d.cfg.Jobs, func(i, j int) bool { return d.cfg.Jobs[i].Label < d.cfg.Jobs[j].Label })
	d.unmanaged = dedupSorted(d.unmanaged)
}

// isUnmanaged says whether a job is none of the business of Mini Host, because the settings say so or because it came with an app.
// What said so goes into the new allowlist, so that holds only what stands on this Mac.
func (d *draft) isUnmanaged(lbl string, program string, isInSettings bool) bool {
	now, old := &d.cfg.UnmanagedAllowlist, d.prior.UnmanagedAllowlist
	for _, prefix := range old.Prefixes {
		if probe.IsAllowlisted(lbl, []string{prefix}, nil) {
			now.Prefixes = dedupSorted(append(now.Prefixes, prefix))
			return true
		}
	}
	cameWithApp := !isInSettings && appDirRe.MatchString(program) && !strings.HasPrefix(program, filepath.Dir(d.cfg.App.StarterPath)+"/")
	if cameWithApp || lbl == "homebrew.mxcl.tailscale" && !isInSettings || probe.IsAllowlisted(lbl, nil, old.Labels) {
		now.Labels = dedupSorted(append(now.Labels, lbl))
		return true
	}
	return false
}

func plistMatches(lbl string, liveBytes, wantBytes []byte) bool {
	live, want := probe.ReadPlistMeta(liveBytes), probe.ReadPlistMeta(wantBytes)
	return len(want.ProgramArguments) == 0 || slices.Contains(live.ProgramArguments, want.ProgramArguments[0]) || (len(live.ProgramArguments) > 0 && strings.Contains(live.ProgramArguments[0], "/libexec/jobs/"+lbl))
}

// either looks a job up under the name it has, then under its second name.
func either[V any](m map[string]V, lbl string) V {
	if v, ok := m[lbl]; ok {
		return v
	}
	return m[jobnames.Other(lbl)]
}

func inferSystemID(lbl string) string {
	for _, p := range []struct{ sub, id string }{{"runner", "ci"}, {"caddy", "net"}, {"tunnel", "net"}, {"mcp", "net"}, {"orca", "net"}, {"1password", "secrets"}, {"claude-swap", "secrets"}, {"ollama", "models"}, {"backup", "backup"}} {
		if strings.Contains(lbl, p.sub) {
			return p.id
		}
	}
	return "upkeep"
}

func dedupSorted(in []string) []string {
	out := append([]string{}, in...)
	slices.Sort(out)
	return slices.Compact(slices.DeleteFunc(out, func(s string) bool { return s == "" }))
}
