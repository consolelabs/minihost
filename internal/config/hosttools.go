package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// HostToolsFile lies next to minihost.toml and says which scripts and files this host has. It may be missing.
const HostToolsFile = "host-tools.toml"

// HostTools is host-tools.toml. The names in Run, Read and Say are free, so a name for a newer CLI does not stop an older one.
type HostTools struct {
	Format int               `json:"format"`
	MinCLI string            `json:"min_cli"` // the oldest CLI for this folder
	Base   string            `json:"base"`    // the paths of Run and Read start here, seen from the config folder
	Run    map[string]string `json:"run"`     // scripts the CLI starts
	Read   map[string]string `json:"read"`    // files the CLI reads
	Say    map[string]string `json:"say"`     // texts a person gets to see, never run
	Dir    string            `json:"-"`       // the config folder
	Root   string            `json:"-"`       // the folder that Base leads to
	Gone   []string          `json:"-"`       // names of Run with no script behind them, sorted
	Set    map[string]string `json:"-"`       // the lines of [say] that are settings and no words for a person, see settingNames
	Never  *NeverConnect     `json:"-"`       // from Say, never nil after a read
}

// NotSetUp is what a part says when this host has no name for it. It is not an error. The app reads these words.
const NotSetUp = "not set up on this host"

// runNames and readNames are the names that this CLI uses. A script counts only in [run], where it is checked.
var (
	runNames  = []string{"disk_links", "duplicate_jobs", "job_systems", "jobs", "router", "snapshot", "tailnet", "tailscale_admin", "tunnel"}
	readNames = []string{"agent_pins", "brewfile", "caddyfile", "clusters", "connect_check", "host_map", "ingress", "ollama_models", "root_manifest", "server_user", "system_settings", "systems"}
)

// Path is what the file says for a name, as minihost.toml writes paths. Empty: not set up on this host.
func (c *Config) Path(name string) string {
	switch {
	case c == nil || c.HostTools == nil:
		return ""
	case slices.Contains(runNames, name):
		return c.HostTools.Run[name]
	}
	return c.HostTools.Read[name]
}

// Tool is the path behind a name of [run] or [read]. Empty: not set up on this host, or the script is gone. Then run and read nothing.
func (c *Config) Tool(name string) string {
	p := c.Path(name)
	if p == "" || slices.Contains(c.HostTools.Gone, name) {
		return ""
	}
	return filepath.Join(c.HostTools.Root, p)
}

// NotSetUp gives those of the names that this host does not have.
func (c *Config) NotSetUp(names ...string) []string {
	return slices.DeleteFunc(slices.Clone(names), func(name string) bool { return c.Path(name) != "" })
}

// Gone gives an error for each of the names that has a path but no script there, for example after a rename.
func (c *Config) Gone(names ...string) (errs []string) {
	for _, name := range names {
		if p := c.Path(name); p != "" && c.Tool(name) == "" {
			errs = append(errs, filepath.Base(p)+" failed: the script "+p+" is not there")
		}
	}
	return errs
}

// Need is asked by a command that changes this host, before its first step: it stops when one of the scripts is gone or not set up.
func (c *Config) Need(names ...string) error {
	missing := c.Gone(names...)
	for _, name := range c.NotSetUp(names...) {
		missing = append(missing, name+" is "+NotSetUp+" ("+HostToolsFile+")")
	}
	if len(missing) == 0 {
		return nil
	}
	return errors.New(strings.Join(missing, "; "))
}

// Unknown gives the names that this CLI does not use, as "run.ruoter", sorted. It is a slip or a name for a newer CLI, so only a warning.
func (t *HostTools) Unknown() (names []string) {
	if t == nil {
		return nil
	}
	for name := range t.Run {
		if !slices.Contains(runNames, name) {
			names = append(names, "run."+name)
		}
	}
	for name := range t.Read {
		if !slices.Contains(readNames, name) {
			names = append(names, "read."+name)
		}
	}
	for name := range t.Say {
		if _, ok := sayNames[name]; !ok && !appWords.MatchString(name) {
			names = append(names, "say."+name)
		}
	}
	slices.Sort(names)
	return names
}

// HostToolsError says that the mistake is in host-tools.toml and not in minihost.toml.
type HostToolsError struct {
	Path string
	Err  error
}

func (e *HostToolsError) Error() string { return e.Path + ": " + e.Err.Error() }
func (e *HostToolsError) Unwrap() error { return e.Err }

// settingNames stand in [say] for the reason of neverConnect. agent_python and agent_home: the program and the folder of the agent whose
// updates count. protected_devices: see Protects. old_app_id, root_jobs, root_subjobs: see jobnames.Host. service_user: see ServiceUser. step_log: the end of the path of the log with the steps of a runner. watch_automation: the id of the Orca automation that gets a failed job, only the app uses it.
var settingNames = []string{"agent_home", "agent_python", neverConnect, "old_app_id", "protected_devices", "root_jobs", "root_subjobs", "service_user", "step_log", "watch_automation"}

// automationRe is an id that Orca cannot take for an option.
var automationRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

var rootJobsRe = regexp.MustCompile(`^([a-z0-9][a-z0-9-]*\.)+$`)

// Setting is a line of settingNames, or "" when this host has none.
func (c *Config) Setting(name string) string {
	if c == nil || c.HostTools == nil {
		return ""
	}
	return c.HostTools.Set[name]
}

// accountRe is a name that a person can paste into a sudo command.
var accountRe = regexp.MustCompile(`^[a-z_][a-z0-9_-]*$`)

// ServiceUser is the account that runs the services of this host: the user of minihost.toml that service_user names.
func (c *Config) ServiceUser() (UserSpec, error) {
	name := c.Setting("service_user")
	for _, u := range c.UserList {
		if u.Name == name && accountRe.MatchString(name) && accountRe.MatchString(u.Group) && u.UID > 0 && u.GID > 0 {
			return u, nil
		}
	}
	return UserSpec{}, fmt.Errorf("service_user in %s must name a user of %s that has uid, group and gid, got %q", HostToolsFile, ManifestFile, name)
}

// Lost names what minihost.toml has and only host-tools.toml can reach, when that whole file is not there.
func (c *Config) Lost() (names []string) {
	if c.HostTools != nil {
		return nil
	}
	for _, one := range [][2]string{{"brewfile_source", c.Packages.BrewfileSource}, {"agent_pins_file", c.Packages.AgentPinsFile}, {"ollama_pins", c.Packages.OllamaPins}} {
		if one[1] != "" {
			names = append(names, one[0])
		}
	}
	for _, d := range c.Storage.External {
		if d.RequiredBus != "" {
			names = append(names, "required_bus of "+d.ID)
		}
	}
	return names
}

// neverConnect stands in [say], because a CLI from before refuses a table that it does not know.
const neverConnect = "never_connect"

// NeverConnect is what no command may connect to and no device may be, with or without a rule in minihost.toml.
type NeverConnect struct {
	Names []string
	Nets  []netip.Prefix // an address is a net of one
}

// mappedNet holds the IPv6 form of each IPv4 address. A guard compares the IPv4 form, so a network here would bar nothing.
var mappedNet = netip.MustParsePrefix("::ffff:0:0/96")

// parseNeverConnect takes names, addresses and networks, or the one word none. Whoever forgets the line gets an error and not a CLI without its guard.
func parseNeverConnect(text string) (*NeverConnect, error) {
	never, words := &NeverConnect{}, strings.Fields(text)
	if len(words) == 0 {
		return nil, fmt.Errorf("say.%s is missing: write the names, addresses and networks that Mini Host must never connect to, or \"none\"", neverConnect)
	}
	if len(words) == 1 && words[0] == "none" {
		return never, nil
	}
	for _, word := range words {
		if ip, ok := address(word); ok {
			never.Nets = append(never.Nets, netip.PrefixFrom(ip, ip.BitLen()))
		} else if net, err := netip.ParsePrefix(word); err == nil && net == net.Masked() && !net.Overlaps(mappedNet) {
			never.Nets = append(never.Nets, net)
		} else if err == nil && net == net.Masked() && net.Addr().Is4In6() {
			never.Nets = append(never.Nets, netip.PrefixFrom(net.Addr().Unmap(), net.Bits()-96))
		} else if ValidFleetID(word) && CheckHost(word) == nil && word != "none" {
			never.Names = append(never.Names, word)
		} else {
			return nil, fmt.Errorf("say.%s: %q is no name, address or network", neverConnect, word)
		}
	}
	return never, nil
}

type versions [2]int64 // the oldest and the newest

func (v versions) has(n int64) bool { return n >= v[0] && n <= v[1] }

// Reads is what this CLI can read: the current number of each file, and the one before it.
var Reads = struct {
	SchemaVersion versions `json:"schema_version"`
	Format        versions `json:"format"`
}{versions{1, 2}, versions{1, 1}}

var dottedRe = regexp.MustCompile(`^\d{1,9}(\.\d{1,9})*`)

// ReadHostTools reads host-tools.toml of a config folder. No file is nil and no error, a link that leads nowhere is an error.
// A script that is not there goes to Gone and stops only its own part.
func ReadHostTools(dir string) (*HostTools, error) {
	path := filepath.Join(dir, HostToolsFile)
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	t, err := readHostTools(path)
	if err != nil {
		return nil, &HostToolsError{path, err}
	}
	return t, nil
}

func readHostTools(path string) (*HostTools, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	t, err := parseHostTools(string(b))
	if err != nil {
		return nil, err
	}
	if t.Dir, err = filepath.Abs(filepath.Dir(path)); err != nil {
		return nil, err
	}
	if t.Root = filepath.Join(t.Dir, t.Base); t.Root == "/" {
		return nil, errors.New("base must not lead to /")
	}
	for name, p := range t.Run {
		// Only the router is a folder, of Python modules. bash cannot run one.
		if info, err := os.Stat(filepath.Join(t.Root, p)); err != nil || info.IsDir() != (name == "router") {
			t.Gone = append(t.Gone, name)
		}
	}
	slices.Sort(t.Gone)
	return t, nil
}

func parseHostTools(src string) (*HostTools, error) {
	if err := ScanSecretsString(src); err != nil {
		return nil, err
	}
	raw, err := ParseTOML(src)
	if err != nil {
		return nil, err
	}
	// First the number: a newer format may have fields that are unknown here.
	if n, ok := raw["format"].(int64); !ok || !Reads.Format.has(n) {
		return nil, fmt.Errorf("format must be a number from %d to %d, got %v", Reads.Format[0], Reads.Format[1], raw["format"])
	}
	data, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	var t HostTools
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&t); err != nil {
		return nil, err
	}
	if t.MinCLI != "" && dottedRe.FindString(t.MinCLI) != t.MinCLI {
		return nil, fmt.Errorf("min_cli must be numbers with dots, got %q", t.MinCLI)
	}
	if up := strings.TrimPrefix(filepath.Clean(t.Base), "../"); filepath.IsAbs(t.Base) || up != ".." && !filepath.IsLocal(up) {
		return nil, fmt.Errorf("base must be the config folder or at most two folders above it, got %q", t.Base)
	}
	for table, names := range map[string]map[string]string{"run": t.Run, "read": t.Read, "say": t.Say} {
		for name, v := range names {
			if strings.TrimSpace(v) == "" {
				return nil, fmt.Errorf("%s.%s is empty", table, name)
			}
			if table != "say" && !filepath.IsLocal(v) {
				return nil, fmt.Errorf("%s.%s must be a path inside base, got %q", table, name, v)
			}
			if table == "run" && strings.Contains(v, ":") {
				return nil, fmt.Errorf("run.%s must have no colon, PYTHONPATH splits there, got %q", name, v)
			}
			if table == "read" && t.Run[name] != "" {
				return nil, fmt.Errorf("%s is in run and in read", name)
			}
		}
	}
	if t.Never, err = parseNeverConnect(t.Say[neverConnect]); err != nil {
		return nil, err
	}
	t.Set = map[string]string{}
	for _, name := range settingNames {
		t.Set[name] = t.Say[name]
		delete(t.Say, name)
	}
	if id := t.Set["watch_automation"]; id != "" && !automationRe.MatchString(id) {
		return nil, fmt.Errorf("say.watch_automation: %q is no id of an automation", id)
	}
	for _, start := range strings.Fields(t.Set["root_jobs"]) {
		if !rootJobsRe.MatchString(start) {
			return nil, fmt.Errorf("say.root_jobs: %q is no start of a job name, as com.noa.", start)
		}
	}
	return &t, nil
}

// Fit says if this CLI and the config folder belong together: "ok", "cli_too_old" or "config_too_old". It looks at the version numbers only.
// It is "" when a number cannot be read. A CLI built outside git has no version, so min_cli says nothing about it.
func Fit(path, cliVersion string) string {
	old := false
	for _, f := range []struct {
		path, key string
		reads     versions
	}{
		{path, "schema_version", Reads.SchemaVersion},
		{filepath.Join(filepath.Dir(path), HostToolsFile), "format", Reads.Format},
	} {
		b, err := os.ReadFile(f.path)
		if f.path != path && errors.Is(err, fs.ErrNotExist) {
			continue
		}
		raw, perr := ParseTOML(string(b))
		n, ok := raw[f.key].(int64)
		if err != nil || perr != nil || !ok {
			return ""
		}
		if n > f.reads[1] {
			return "cli_too_old"
		}
		old = old || n < f.reads[0]
		if want, _ := raw["min_cli"].(string); f.path != path && olderThan(cliVersion, want) {
			return "cli_too_old"
		}
	}
	if old {
		return "config_too_old"
	}
	return "ok"
}

// olderThan compares the numbers in front: 0.9.1 is older than 0.10, and 0.1.0 than 20261222.075824-9a694d1dc.
func olderThan(have, want string) bool {
	have, want = dottedRe.FindString(have), dottedRe.FindString(want)
	if have == "" || want == "" {
		return false
	}
	h, w := strings.Split(have, "."), strings.Split(want, ".")
	for i := range w {
		n := 0
		if i < len(h) {
			n, _ = strconv.Atoi(h[i])
		}
		if m, _ := strconv.Atoi(w[i]); n != m {
			return n < m
		}
	}
	return false
}
