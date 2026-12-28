package config

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync/atomic"
	"unicode"

	"github.com/consolelabs/minihost/internal/jobnames"
)

type DeviceSpec struct {
	ID               string   `json:"id"`
	Role             string   `json:"role"`
	Roles            []string `json:"roles"`
	State            string   `json:"state"`
	Tailnet          string   `json:"tailnet"`
	TailscaleName    string   `json:"tailscale_name"`
	TailscaleIP      string   `json:"tailscale_ip"`
	SecondaryTS      string   `json:"secondary_ts"`
	ShareMode        string   `json:"share_mode"`
	SSHAlias         string   `json:"ssh_alias"`
	SSHUser          string   `json:"ssh_user"`
	SSHKeyRef        string   `json:"ssh_key_ref"`
	Tags             []string `json:"tags"`
	RunnerpoolHub    string   `json:"runnerpool_hub"`
	ExpectedServices []string `json:"expected_services"`
	PrimaryHost      bool     `json:"primary_host"`
	ArchivedAt       string   `json:"archived_at"`
	FleetAccess      string   `json:"fleet_access"`
	FleetKeyRef      string   `json:"fleet_key_ref"`
}

// FleetSpec holds what `fleet status` needs and no device entry can say. Nothing in it is secret.
type FleetSpec struct {
	WatchkeeperURL string `json:"watchkeeper_url"` // base address, asked about isolated hosts
}

// ThingsSpec holds the paths and names that `things` cannot find by itself. All of it may be missing.
type ThingsSpec struct {
	NoSettings  bool   `json:"-"` // as of the Config
	Caddyfile   string `json:"caddyfile"`
	Cloudflared string `json:"cloudflared"` // config.yml of cloudflared
	UPS         string `json:"ups"`         // name for upsc, "ups@host"
	Restic      []struct {
		Name  string `json:"name"`
		Place string `json:"place"` // itself, home or far
		Log   string `json:"log"`
		Test  string `json:"test"` // file with a date and PASS or FAIL for each test

		Machine string `json:"machine"` // id in [[devices]] of the machine that is saved, empty for this Mac
	} `json:"restic"`
	Cluster []ClusterSpec `json:"cluster"`
	Service []ServiceSpec `json:"service"`
}

// ServiceSpec says what a service of this home is. Only its owner knows that, so no code holds it. Only the name has to be there.
type ServiceSpec struct {
	Name  string `json:"name"` // as in `services` of `minihost topology --json`
	Title string `json:"title"`
	Line  string `json:"line"` // what it is for, in a few words
	Sign  string `json:"sign"` // a kind that the app can draw, it falls back to the gear
}

// ClusterSpec is a group of machines that work as one. No command tells it, so the settings do.
type ClusterSpec struct {
	Name     string   `json:"name"`
	Machines []string `json:"machines"` // ids in [[devices]]
	Agree    int      `json:"agree"`    // how many have to be up for it to work, 0 when nobody said it
}

type IsolationSpec struct {
	From      string   `json:"from"`
	To        string   `json:"to"`
	Expected  string   `json:"expected"`
	Reason    string   `json:"reason"`
	AlsoNamed []string `json:"also_named"`
}

type StorageSymlinkSpec struct {
	Path   string `json:"path"`
	Target string `json:"target"`
	Note   string `json:"note"`
}

// StoragePlaceSpec is a folder of this Mac that `storage` measures too. Only its owner knows it, so no code holds it.
type StoragePlaceSpec struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Kind   string `json:"kind"`   // again, costly or only. Empty is only: nobody said that it can go
	Maker  string `json:"maker"`  // "job: Site check", "bot: Helper" or "app: Ollama", empty for the person
	Copies bool   `json:"copies"` // each folder in it is one copy
}

var storageMaker = regexp.MustCompile(`^((job|bot|app): \S.*)?$`)

type BrewFormulaOpt struct {
	Args           []string `json:"args"`
	Link           *bool    `json:"link"`
	RestartService string   `json:"restart_service"`
}

type TailscaleServeSpec struct {
	Node        string `json:"node"`
	Proto       string `json:"proto"`
	ListenPort  int    `json:"listen_port"`
	Target      string `json:"target"`
	TailnetOnly bool   `json:"tailnet_only"`
}

type DNSRecordSpec struct {
	Zone    string `json:"zone"`
	Name    string `json:"name"`
	Type    string `json:"type"`
	Value   string `json:"value"`
	Proxied bool   `json:"proxied"`
	Note    string `json:"note"`
}

type CloudflareTunnelSpec struct {
	Name         string   `json:"name"`
	Job          string   `json:"job"`
	Subjob       string   `json:"subjob"`
	AccountScope string   `json:"account_scope"`
	TokenRef     string   `json:"token_ref"`
	TokenFile    string   `json:"token_file"`
	ConfigFile   string   `json:"config_file"`
	Ingress      []string `json:"ingress"`
}

type CaddySiteSpec struct {
	Host          string   `json:"host"`
	Bind          string   `json:"bind"`
	TLS           string   `json:"tls"`
	Auth          string   `json:"auth"`
	Redirect      string   `json:"redirect"`
	Routes        []string `json:"routes"`
	UnknownAction string   `json:"unknown_action"`
}

type GroupSpec struct {
	Name string `json:"name"`
	GID  int    `json:"gid"`
}

type UserSpec struct {
	Name         string   `json:"name"`
	UID          int      `json:"uid"`
	Group        string   `json:"group"`
	GID          int      `json:"gid"`
	Role         string   `json:"role"`
	Hidden       bool     `json:"hidden"`
	RefuseStaff  bool     `json:"refuse_staff"`
	HomeMode     string   `json:"home_mode"`
	OperatorACL  string   `json:"operator_acl"`
	Shell        string   `json:"shell"`
	ExtraGroups  []string `json:"extra_groups"`
	PasswordRef  string   `json:"password_ref"`
	BootstrapCmd string   `json:"bootstrap_cmd"`
}

type LittleSnitchRuleSpec struct {
	Process   string `json:"process"`
	Direction string `json:"direction"`
	Remote    string `json:"remote"`
	Ports     string `json:"ports"`
	Action    string `json:"action"`
	Note      string `json:"note"`
}

type PFAnchorSpec struct {
	Subjob string `json:"subjob"`
	Every  string `json:"every"`
	Anchor string `json:"anchor"`
	Loader string `json:"loader"`
}

type JobSpec struct {
	Label              string `json:"label"`
	Domain             string `json:"domain"`
	User               string `json:"user"`
	Ownership          string `json:"ownership"`
	SystemID           string `json:"system_id"`
	Packaging          string `json:"packaging"`
	AssociatedBundleID string `json:"associated_bundle_id"`
	EstateRootVerb     string `json:"estate_root_verb"`
	PlistSource        string `json:"plist_source"`
	HeartbeatFile      string `json:"heartbeat_file"`
	ActiveGuard        bool   `json:"active_guard"`
}

type Config struct {
	HostTools     *HostTools `json:"-"` // host-tools.toml, nil without that file
	NoSettings    bool       `json:"-"` // see BuiltIn
	SchemaVersion int        `json:"schema_version"`
	Host          struct {
		Name, Timezone string
		LocalHostname  string `json:"local_hostname"`
		LANInterface   string `json:"lan_interface"`
		LANIP          string `json:"lan_ip"`
		AutologinUser  string `json:"autologin_user"`
		FileVault      bool
		SystemsFile    string `json:"systems_file"`
	}
	Devices         []DeviceSpec    `json:"devices"`
	DeviceIsolation []IsolationSpec `json:"device_isolation"`
	Fleet           FleetSpec       `json:"fleet"`
	Things          ThingsSpec      `json:"things"`
	Storage         struct {
		Internal struct {
			Mount      string
			MaxUsedPct int `json:"max_used_pct"`
		}
		External []struct {
			ID, Volume, Mount, Tier string
			RequiredBus             string `json:"required_bus"`
			QuotaGB                 int    `json:"quota_gb"`
			MaxUsedPct              int    `json:"max_used_pct"` // 0: the CLI takes its own
			OwnersEnabled           bool   `json:"owners_enabled"`
			Encrypted               bool
			PassphraseRef           string `json:"passphrase_ref"`
		}
		Symlinks []StorageSymlinkSpec `json:"symlinks"`
		Places   []StoragePlaceSpec   `json:"places"`
	}
	Network struct {
		Tailscale struct {
			Tailnet     string
			PeerProbeIP string `json:"peer_probe_ip"`
			MagicDNS    bool   `json:"magic_dns"`
			AuthKeyRef  string `json:"auth_key_ref"`
			ACL         struct {
				Source       string `json:"source"`
				PolicyURL    string `json:"policy_url"`
				APITokenRef  string `json:"api_token_ref"`
				SSHRulesNote string `json:"ssh_rules_note"`
			} `json:"acl"`
			Nodes []struct {
				Name, Kind, Socket string
				ExpectedIP         string   `json:"expected_ip"`
				Tags               []string `json:"tags"`
				SSH                bool     `json:"ssh"`
				AcceptRoutes       bool     `json:"accept_routes"`
				BoundPorts         []int    `json:"bound_ports"`
				AuthKeyRef         string   `json:"auth_key_ref"`
			}
			Serve  []TailscaleServeSpec `json:"serve"`
			Funnel struct {
				Enabled bool     `json:"enabled"`
				Routes  []string `json:"routes"`
			} `json:"funnel"`
			ExitNode struct {
				Advertise      bool   `json:"advertise"`
				UseExitNode    string `json:"use_exit_node"`
				AllowLANAccess bool   `json:"allow_lan_access"`
			} `json:"exit_node"`
		}
		DNS struct {
			RouterIP        string          `json:"router_ip"`
			DoTEnabled      bool            `json:"dot_enabled"`
			DNSSECEnabled   bool            `json:"dnssec_enabled"`
			DoTUpstreams    []string        `json:"dot_upstreams"`
			RouterCredRef   string          `json:"router_cred_ref"`
			LocalResolvers  []string        `json:"local_resolvers"`
			ColimaDockerDNS []string        `json:"colima_docker_dns"`
			Records         []DNSRecordSpec `json:"records"`
		} `json:"dns"`
		CloudflareTunnels []CloudflareTunnelSpec `json:"cloudflare_tunnels"`
		Caddy             struct {
			ConfigSource  string          `json:"config_source"`
			SecretsEnv    string          `json:"secrets_env"`
			CFDNSTokenRef string          `json:"cf_dns_token_ref"`
			BasicAuthRef  string          `json:"basic_auth_ref"`
			Sites         []CaddySiteSpec `json:"sites"`
		} `json:"caddy"`
	}
	Secrets struct {
		OnePasswordConnect struct {
			Runtime         string   `json:"runtime"`
			LoopbackURL     string   `json:"loopback_url"`
			TailnetURL      string   `json:"tailnet_url"`
			DaemonJob       string   `json:"daemon_job"`
			ForwarderJob    string   `json:"forwarder_job"`
			CredentialsFile string   `json:"credentials_file"`
			CredentialsRef  string   `json:"credentials_ref"`
			TokenFile       string   `json:"token_file"`
			TokenRef        string   `json:"token_ref"`
			Vaults          []string `json:"vaults"`
			VerifyCmd       string   `json:"verify_cmd"`
		} `json:"onepassword_connect"`
	} `json:"secrets"`
	Groups   []GroupSpec                `json:"groups"`
	Users    map[string]json.RawMessage `json:"users"`
	UserList []UserSpec                 `json:"user_list"`
	Firewall struct {
		LittleSnitch struct {
			Installed     bool                   `json:"installed"`
			AppPath       string                 `json:"app_path"`
			XPLReadPolicy string                 `json:"xpl_read_policy"`
			RequiredRules []LittleSnitchRuleSpec `json:"required_rules"`
		} `json:"little_snitch"`
	} `json:"firewall"`
	SystemSettings struct {
		Power struct {
			Autorestart int `json:"autorestart"`
			Sleep       int `json:"sleep"`
			Disksleep   int `json:"disksleep"`
			Powernap    int `json:"powernap"`
		} `json:"power"`
		Security struct {
			FileVault            bool   `json:"filevault"`
			AutologinUser        string `json:"autologin_user"`
			SSHDKeysOnly         bool   `json:"sshd_keys_only"`
			SSHDKeyPath          string `json:"sshd_key_path"`
			SoftwareUpdateAutoOS bool   `json:"softwareupdate_auto_os"`
		} `json:"security"`
		Sysctl map[string]int64 `json:"sysctl"`
		PF     struct {
			Enabled bool           `json:"enabled"`
			Job     string         `json:"job"`
			Anchors []PFAnchorSpec `json:"anchors"`
		} `json:"pf"`
		Sudoers struct {
			ManagedBy string   `json:"managed_by"`
			Files     []string `json:"files"`
		} `json:"sudoers"`
	} `json:"system_settings"`
	Packages struct {
		BrewfileSource  string                    `json:"brewfile_source"`
		BrewTaps        []string                  `json:"brew_taps"`
		BrewFormulae    []string                  `json:"brew_formulae"`
		BrewCasks       []string                  `json:"brew_casks"`
		MasApps         []string                  `json:"mas_apps"`
		UVTools         []string                  `json:"uv_tools"`
		CargoCrates     []string                  `json:"cargo_crates"`
		NPMGlobals      []string                  `json:"npm_globals"`
		VSCodeExts      []string                  `json:"vscode_exts"`
		AgentPinsFile   string                    `json:"agent_pins_file"`
		OllamaPins      string                    `json:"ollama_pins"`
		BrewFormulaOpts map[string]BrewFormulaOpt `json:"brew_formula_opts"`
	}
	RootWall struct {
		LibexecDir    string `json:"libexec_dir"`
		LogDir        string `json:"log_dir"`
		EstateRootBin string `json:"estate_root_bin"`
		RequiredTeam  string `json:"required_team"`
	} `json:"root_wall"`
	JobScopes struct {
		ScanDirs []string `json:"scan_dirs"`
	} `json:"job_scopes"`
	UnmanagedAllowlist struct{ Prefixes, Labels []string } `json:"unmanaged_allowlist"`
	Jobs               []JobSpec
	Checks             []struct {
		Name, Kind, URL, Cmd, Path string
		ExpectStatus               int    `json:"expect_status"`
		ExpectContains             string `json:"expect_contains"`
		TeamID                     string `json:"team_id"`
	}
	Monitoring json.RawMessage `json:"monitoring"`
	Backup     struct {
		SnapshotHelper string `json:"snapshot_helper"`
		ResticRepo     string `json:"restic_repo"`
		ResticBin      string `json:"restic_bin"`
		PasswordRef    string `json:"password_ref"`
		SamplePath     string `json:"sample_path"`
	}
	App struct {
		BundleID    string `json:"bundle_id"`
		StarterPath string `json:"starter_path"`
		PendingDir  string `json:"pending_dir"`
	}
}

var (
	secretPrefixRe = regexp.MustCompile(`(?:^|[^A-Za-z0-9_-])(?:ghp_|gho_|ghs_|ghu_|github_pat_|sk-[A-Za-z0-9_-]{12,}|sk_live_|sk_test_|xox[bpa]-|AKIA[0-9A-Z]{12,}|ops_[A-Za-z0-9_-]{12,}|tskey-|eyJ[A-Za-z0-9_-]{10,}|AIza[0-9A-Za-z_-]{16,})`)
	basicAuthURLRe = regexp.MustCompile(`https?://[^/\s:@]+:[^/\s@]+@`)
	pathPointerKey = map[string]bool{
		"secrets_env":      true,
		"token_file":       true,
		"credentials_file": true,
		"heartbeat_file":   true,
	}
	validDeviceRoles = map[string]bool{
		"host": true, "client": true, "runnerpool-node": true, "runnerpool-hub": true, "workstation": true,
	}
	validDeviceStates = map[string]bool{
		"planned": true, "joining": true, "joined": true, "draining": true, "removed": true,
	}
)

// ScanSecretsString checks raw rendered text for credential-shaped strings.
func ScanSecretsString(s string) error {
	for i, line := range strings.Split(s, "\n") {
		if secretPrefixRe.MatchString(line) || strings.Contains(line, "-----BEGIN ") || basicAuthURLRe.MatchString(line) {
			return fmt.Errorf("line %d appears to contain a raw secret", i+1)
		}
	}
	return nil
}

// Load reads minihost.toml, and the second names of jobs from the same folder. A bad name file is no error here: doctor and plan say it.
// A broken host-tools.toml in that folder is one, so no command runs with half of the settings.
func Load(path string) (*Config, error) {
	cfg, err := load(path)
	if errors.Is(err, fs.ErrNotExist) && !errors.As(err, new(*HostToolsError)) {
		inUse.Store(&Config{}) // no settings: nobody named a machine to keep away from
	} else {
		inUse.Store(cfg)
	}
	return cfg, err
}

var inUse atomic.Pointer[Config]

// InUse is what Load read last, for the gate in front of each command. It is nil when nobody can tell which machines are barred: nothing was
// read, or the file is broken.
func InUse() *Config { return inUse.Load() }

func load(path string) (*Config, error) {
	jobnames.Load(filepath.Dir(path))
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if _, err := Parse(string(b)); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	tools, err := ReadHostTools(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	cfg, err := ParseFor(string(b), tools)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	jobnames.SetHost(jobnames.Host{
		OldAppID: cfg.Setting("old_app_id"), RootJobs: strings.Fields(cfg.Setting("root_jobs")), RootSubjobs: strings.Fields(cfg.Setting("root_subjobs")),
	})
	return cfg, nil
}

// ParseFor is Parse, and then the checks on devices once more with what this host must never connect to.
func ParseFor(src string, tools *HostTools) (*Config, error) {
	cfg, err := Parse(src)
	if err != nil {
		return nil, err
	}
	cfg.HostTools = tools
	return cfg, checkFleet(cfg)
}

// PendingDir is the folder where scripts wait that need the password of the owner.
func (c *Config) PendingDir(home string) string {
	dir := c.App.PendingDir
	if dir == "" {
		dir = "~/.local/state/minihost-app/minihost-root"
	}
	if rest, ok := strings.CutPrefix(dir, "~/"); ok && home != "" {
		return filepath.Join(home, rest)
	}
	return dir
}

// StateDir holds the scripts that this host wrote for itself, next to the folder of PendingDir.
func (c *Config) StateDir(home string) string {
	return filepath.Dir(filepath.Clean(c.PendingDir(home)))
}

// ManifestFile is the name of the settings in the config folder.
const ManifestFile = "minihost.toml"

// builtInPath is the last place of the lookup, seen from the home folder. build.sh --config-path writes it.
var builtInPath string

// ResolvePath finds the settings of this host. The first place that is set wins, also when its file is missing or broken: --config,
// MINIHOST_CONFIG_PATH, manifest_path in ~/.config/minihost/config.toml, ~/.config/minihost/minihost.toml. The first three take a file or a folder.
// isSet is false when none of them is set, so a missing file means a host without settings. The current folder is never asked: settings name scripts,
// and a strange repo can hold some.
func ResolvePath(flagPath, home string) (path string, isSet bool, err error) {
	expand := func(p string) string {
		if home != "" && strings.HasPrefix(p, "~/") {
			p = filepath.Join(home, p[2:])
		}
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			return filepath.Join(p, ManifestFile)
		}
		return p
	}
	if flagPath != "" {
		return expand(flagPath), true, nil
	}
	if p := os.Getenv("MINIHOST_CONFIG_PATH"); p != "" {
		return expand(p), true, nil
	}
	if home != "" {
		dir := filepath.Join(home, ".config/minihost")
		mp, err := pointer(filepath.Join(dir, "config.toml"))
		if err != nil {
			return "", true, err
		}
		if mp != "" {
			return expand(mp), true, nil
		}
		// Lstat: a link that leads nowhere is set and broken.
		own := filepath.Join(dir, ManifestFile)
		if _, err := os.Lstat(own); !errors.Is(err, fs.ErrNotExist) {
			return own, true, nil
		}
	}
	if home != "" {
		return filepath.Join(home, cmp.Or(builtInPath, filepath.Join(".config/minihost", ManifestFile))), false, nil
	}
	return "", false, fmt.Errorf("could not locate minihost.toml; pass --config <file or folder>")
}

// pointer reads manifest_path of config.toml. No file, no such line or an empty one is "".
func pointer(file string) (string, error) {
	// Lstat, as for step 4: a link that leads nowhere is set and broken.
	if _, err := os.Lstat(file); errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return "", err
	}
	raw, err := ParseTOML(string(b))
	if err != nil {
		return "", fmt.Errorf("%s: %w", file, err)
	}
	for k := range raw {
		if k != "manifest_path" && k != "state_dir" {
			return "", fmt.Errorf("%s: unknown field %q", file, k)
		}
	}
	mp, ok := raw["manifest_path"].(string)
	if raw["manifest_path"] != nil && !ok {
		return "", fmt.Errorf("%s: manifest_path must be a text", file)
	}
	return strings.TrimSpace(mp), nil
}

func Parse(src string) (*Config, error) {
	root, err := ParseTOML(src)
	if err != nil {
		return nil, err
	}
	if err := scanSecrets("root", root); err != nil {
		return nil, err
	}
	if raw, ok := root["jobs"]; ok {
		var tbl map[string]any
		switch t := raw.(type) {
		case *TableArray:
			tbl, root["jobs"] = t.Table, t.Items
		case map[string]any:
			tbl = t
			delete(root, "jobs")
		}
		for k := range tbl {
			if k != "unmanaged_allowlist" && k != "scopes" {
				return nil, fmt.Errorf("jobs: unknown field %q", k)
			}
		}
		if al, ok := tbl["unmanaged_allowlist"]; ok {
			root["unmanaged_allowlist"] = al
		}
		if sc, ok := tbl["scopes"]; ok {
			root["job_scopes"] = sc
		}
	}
	if raw, ok := root["devices"]; ok {
		var tbl map[string]any
		switch t := raw.(type) {
		case *TableArray:
			tbl, root["devices"] = t.Table, t.Items
		case map[string]any:
			tbl = t
			delete(root, "devices")
		}
		for k := range tbl {
			if k != "isolation" {
				return nil, fmt.Errorf("devices: unknown field %q", k)
			}
		}
		if iso, ok := tbl["isolation"]; ok {
			root["device_isolation"] = iso
		}
	}
	var usersArray []map[string]any
	if raw, ok := root["users"]; ok {
		switch t := raw.(type) {
		case []map[string]any:
			usersArray = t
			delete(root, "users")
		}
	}
	data, err := json.Marshal(root)
	if err != nil {
		return nil, err
	}
	var cfg Config
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return nil, err
	}
	if usersArray != nil {
		ub, err := json.Marshal(usersArray)
		if err != nil {
			return nil, err
		}
		udec := json.NewDecoder(bytes.NewReader(ub))
		udec.DisallowUnknownFields()
		if err := udec.Decode(&cfg.UserList); err != nil {
			return nil, err
		}
		cfg.Users = make(map[string]json.RawMessage, len(cfg.UserList))
		for _, u := range cfg.UserList {
			if u.Name == "" {
				return nil, fmt.Errorf("users entry missing name")
			}
			rawU, _ := json.Marshal(u)
			cfg.Users[u.Name] = rawU
		}
	} else if len(cfg.Users) > 0 {
		names := make([]string, 0, len(cfg.Users))
		for n := range cfg.Users {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			var u UserSpec
			if err := json.Unmarshal(cfg.Users[n], &u); err != nil {
				return nil, fmt.Errorf("users.%s: %w", n, err)
			}
			if u.Name == "" {
				u.Name = n
			}
			cfg.UserList = append(cfg.UserList, u)
		}
	}
	if err := validate(&cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func validate(c *Config) error {
	if !Reads.SchemaVersion.has(int64(c.SchemaVersion)) {
		return fmt.Errorf("schema_version must be 1 or 2, got %d", c.SchemaVersion)
	}
	if c.Host.Name == "" || c.Host.SystemsFile == "" {
		return fmt.Errorf("missing host.name or host.systems_file")
	}
	if dir := c.App.PendingDir; dir != "" && !filepath.IsAbs(dir) && !strings.HasPrefix(dir, "~/") {
		return fmt.Errorf("app.pending_dir must start with / or ~/, got %q", dir)
	}
	if c.Storage.Internal.Mount == "" || c.Storage.Internal.MaxUsedPct < 1 || c.Storage.Internal.MaxUsedPct > 100 {
		return fmt.Errorf("invalid storage.internal")
	}
	for i, d := range c.Storage.External {
		if d.ID == "" || d.Volume == "" || d.RequiredBus == "" {
			return fmt.Errorf("storage.external[%d] requires id, volume, required_bus", i)
		}
		if d.MaxUsedPct < 0 || d.MaxUsedPct > 100 {
			return fmt.Errorf("storage.external[%d] max_used_pct must be 1 to 100", i)
		}
	}
	for i, p := range c.Storage.Places {
		if p.Name == "" || !filepath.IsAbs(p.Path) && !strings.HasPrefix(p.Path, "~/") {
			return fmt.Errorf("storage.places[%d] requires name, and path that starts with / or ~/", i)
		}
		if !slices.Contains([]string{"", "again", "costly", "only"}, p.Kind) || !storageMaker.MatchString(p.Maker) {
			return fmt.Errorf("storage.places[%d]: kind is again, costly or only, and maker is as \"job: Name\", \"bot: Name\" or \"app: Name\"", i)
		}
	}
	for i, n := range c.Network.Tailscale.Nodes {
		if n.Name == "" || n.Kind == "" || n.ExpectedIP == "" {
			return fmt.Errorf("network.tailscale.nodes[%d] requires name, kind, expected_ip", i)
		}
	}
	if rw := c.RootWall; rw.LibexecDir == "" || rw.LogDir == "" || rw.EstateRootBin == "" || rw.RequiredTeam == "" {
		return fmt.Errorf("root_wall requires libexec_dir, log_dir, estate_root_bin, required_team")
	}
	for i, iso := range c.DeviceIsolation {
		if iso.From == "" || iso.To == "" || iso.Expected != "absent" {
			return fmt.Errorf("devices.isolation[%d] requires from, to, and expected = \"absent\"", i)
		}
	}
	seenDev := map[string]bool{}
	for i, d := range c.Devices {
		if d.ID == "" {
			return fmt.Errorf("devices[%d] requires id", i)
		}
		if seenDev[d.ID] {
			return fmt.Errorf("duplicate device id %q", d.ID)
		}
		seenDev[d.ID] = true
		if !validDeviceRoles[d.Role] {
			return fmt.Errorf("devices[%d] invalid role %q", i, d.Role)
		}
		if !validDeviceStates[d.State] {
			return fmt.Errorf("devices[%d] invalid state %q", i, d.State)
		}
		if d.SSHKeyRef != "" && !strings.HasPrefix(d.SSHKeyRef, "op://") {
			return fmt.Errorf("devices[%d] ssh_key_ref must start with op://", i)
		}
	}
	if err := checkFleet(c); err != nil {
		return err
	}
	seenUsers := map[string]bool{}
	for i, u := range c.UserList {
		if u.Name == "" {
			return fmt.Errorf("users[%d] missing name", i)
		}
		if seenUsers[u.Name] {
			return fmt.Errorf("duplicate user %q", u.Name)
		}
		seenUsers[u.Name] = true
	}
	if p := c.Firewall.LittleSnitch.XPLReadPolicy; p != "" && p != "never" {
		return fmt.Errorf("firewall.little_snitch.xpl_read_policy must be \"never\", got %q", p)
	}
	if m := c.SystemSettings.Sudoers.ManagedBy; m != "" && m != "human_gate" {
		return fmt.Errorf("system_settings.sudoers.managed_by must be \"human_gate\", got %q", m)
	}
	if kp := c.SystemSettings.Security.SSHDKeyPath; kp != "" {
		if (!strings.HasPrefix(kp, "/") && !strings.HasPrefix(kp, "~/")) || strings.Contains(kp, "://") {
			return fmt.Errorf("system_settings.security.sshd_key_path must be an absolute or ~/ path")
		}
		rest := strings.TrimPrefix(kp, "~/")
		if rest == "" || strings.ContainsAny(rest, "|&;<>()$`\\\"'*?[]{}#~!") || strings.ContainsFunc(rest, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) {
			return fmt.Errorf("system_settings.security.sshd_key_path contains invalid characters")
		}
	}
	seen := map[string]bool{}
	for i, j := range c.Jobs {
		if j.Label == "" || j.Domain == "" || j.User == "" || j.SystemID == "" {
			return fmt.Errorf("jobs[%d] requires label, domain, user, system_id", i)
		}
		if seen[j.Label] {
			return fmt.Errorf("duplicate job label %q", j.Label)
		}
		seen[j.Label] = true
		if j.Ownership != "" && j.Ownership != "managed" && j.Ownership != "tenant" {
			return fmt.Errorf("jobs[%d] invalid ownership %q", i, j.Ownership)
		}
		if j.Packaging != "direct" && j.Packaging != "app-starter" && j.Packaging != "stage" {
			return fmt.Errorf("jobs[%d] invalid packaging %q", i, j.Packaging)
		}
		if j.HeartbeatFile != "" && !strings.HasPrefix(j.HeartbeatFile, "op://") && strings.Contains(j.HeartbeatFile, "://") {
			return fmt.Errorf("jobs[%d] heartbeat_file must be a path or op:// ref", i)
		}
	}
	for i, ch := range c.Checks {
		if !((ch.Kind == "http" && ch.Name != "" && ch.URL != "" && ch.ExpectStatus != 0) || (ch.Kind == "command" && ch.Name != "" && ch.Cmd != "") || (ch.Kind == "codesign" && ch.Name != "" && ch.Path != "" && ch.TeamID != "")) {
			return fmt.Errorf("checks[%d] invalid %q check", i, ch.Kind)
		}
	}
	return nil
}

// Secrets is the check of the settings for any other text or decoded JSON: an error when a part looks like a password or a key.
func Secrets(v any) error { return scanSecrets("text", v) }

func scanSecrets(path string, v any) error {
	switch t := v.(type) {
	case string:
		if !strings.HasPrefix(t, "op://") && (secretPrefixRe.MatchString(t) || strings.Contains(t, "-----BEGIN ") || basicAuthURLRe.MatchString(t)) {
			return fmt.Errorf("%s appears to contain a raw secret", path)
		}
	case map[string]any:
		for k, val := range t {
			if err := scanSecrets(path+"."+k, val); err != nil {
				return err
			}
			lk := strings.ToLower(k)
			if s, ok := val.(string); ok && s != "" {
				if pathPointerKey[lk] {
					if !strings.HasPrefix(s, "op://") && (!strings.HasPrefix(s, "/") && !strings.HasPrefix(s, "~/") || strings.Contains(s, "://")) {
						return fmt.Errorf("%s.%s must be a local path or op:// ref", path, k)
					}
				} else if !strings.HasPrefix(s, "op://") && (strings.HasSuffix(lk, "_ref") ||
					strings.Contains(lk, "secret") || strings.Contains(lk, "token") || strings.Contains(lk, "password") ||
					strings.Contains(lk, "passphrase") || strings.Contains(lk, "api_key") || strings.Contains(lk, "auth_key") || strings.Contains(lk, "credential")) {
					return fmt.Errorf("%s.%s must use op:// ref, not raw secret", path, k)
				}
			}
		}
	case *TableArray:
		if err := scanSecrets(path, t.Table); err != nil {
			return err
		}
		return scanSecrets(path, t.Items)
	case []map[string]any:
		for i, it := range t {
			if err := scanSecrets(fmt.Sprintf("%s[%d]", path, i), it); err != nil {
				return err
			}
		}
	case []any:
		for i, it := range t {
			if err := scanSecrets(fmt.Sprintf("%s[%d]", path, i), it); err != nil {
				return err
			}
		}
	}
	return nil
}
