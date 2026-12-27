package config

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/noa"
)

const minimalValidTOML = `schema_version = 1
[host]
name = "mini-noa"
systems_file = "tools/watch/systems.json"
[storage.internal]
mount = "/"
max_used_pct = 80
[[storage.external]]
id = "projects"
volume = "Projects"
required_bus = "Thunderbolt"
owners_enabled = true
[network.tailscale]
[[network.tailscale.nodes]]
name = "noa-mini"
kind = "brew-tailscaled"
expected_ip = "198.51.100.10"
[root_wall]
libexec_dir = "/usr/local/libexec/mini-root"
log_dir = "/var/log/mini-root"
estate_root_bin = "/usr/local/libexec/estate-root"
required_team = "TEAM000000"
[jobs.unmanaged_allowlist]
prefixes = ["org.nixos.", "com.example."]
labels = ["homebrew.mxcl.tailscale"]
[[jobs]]
label = "com.noa.host.caddy"
domain = "system"
user = "root"
system_id = "net"
packaging = "app-starter"
heartbeat_file = "/etc/watchkeeper/caddy-heartbeat-url"
`

// The made-up home has every part, and every part is read. A test beside your own settings file can ask the same of it.
func TestLoadNoa(t *testing.T) {
	cfg, err := Load(filepath.Join("..", "..", "examples", "noa", "minihost.toml"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.SchemaVersion != 2 || cfg.Host.LocalHostname != "Studio-mini" || len(cfg.Devices) != 3 || len(cfg.Storage.External) != 4 || len(cfg.Network.Tailscale.Nodes) != 2 || len(cfg.Jobs) != 12 || len(cfg.Packages.BrewFormulae) != 6 || len(cfg.Checks) != 4 || len(cfg.Things.Restic) != 2 {
		t.Fatalf("unexpected manifest decode: ver=%d dev=%d ext=%d ts=%d jobs=%d brew=%d", cfg.SchemaVersion, len(cfg.Devices), len(cfg.Storage.External), len(cfg.Network.Tailscale.Nodes), len(cfg.Jobs), len(cfg.Packages.BrewFormulae))
	}
}

// keysOf adds the name of each field that a settings file can have.
func keysOf(typ reflect.Type, keys map[string]bool) {
	for typ.Kind() == reflect.Pointer || typ.Kind() == reflect.Slice || typ.Kind() == reflect.Map {
		typ = typ.Elem()
	}
	if typ.Kind() != reflect.Struct {
		return
	}
	for i := range typ.NumField() {
		f := typ.Field(i)
		if tag, _, _ := strings.Cut(f.Tag.Get("json"), ","); tag != "-" {
			if tag == "" {
				tag = strings.ToLower(f.Name)
			}
			keys[tag] = true
			keysOf(f.Type, keys)
		}
	}
}

// A new field of the settings needs a line in the example.
func TestNoaHasEveryPart(t *testing.T) {
	dir := noa.Dir(t)
	text, err := os.ReadFile(dir + "/minihost.toml")
	if err != nil {
		t.Fatal(err)
	}
	tools, err := ReadHostTools(dir)
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]bool{}
	keysOf(reflect.TypeFor[Config](), keys)
	// The first three are other words for users, isolation and the tables of [jobs]. `device remove` writes the last one.
	for _, own := range []string{"user_list", "device_isolation", "job_scopes", "archived_at"} {
		delete(keys, own)
	}
	if len(keys) < 150 {
		t.Fatalf("only %d keys", len(keys))
	}
	for key := range keys {
		if !regexp.MustCompile(`(?m)^` + key + ` = |^\[.*\b` + key + `\b.*\]$|[{,] ?` + key + ` = `).Match(text) {
			t.Errorf("minihost.toml has no %s", key)
		}
	}
	for _, name := range slices.Concat(runNames, readNames) {
		if tools.Run[name]+tools.Read[name] == "" {
			t.Errorf("host-tools.toml has no %s", name)
		}
	}
	// A strict TOML reader takes no table [jobs.x] in front of the first [[jobs]].
	if s := string(text); strings.Index(s, "\n[jobs.") < strings.LastIndex(s, "\n[[jobs]]") {
		t.Error("a table of [jobs] stands in front of a job")
	}
}

// The file says that a part can go when its comment does not say "Needed".
func TestNoaWithoutAPart(t *testing.T) {
	text, err := os.ReadFile("../../examples/noa/minihost.toml")
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(string(text), "\n\n")
	if len(parts) < 20 {
		t.Fatalf("only %d parts", len(parts))
	}
	for i, part := range parts[1:] {
		_, err := Parse(strings.Join(slices.Concat(parts[:i+1], parts[i+2:]), "\n\n"))
		if needed := strings.HasPrefix(part, "# Needed."); needed != (err != nil) {
			t.Errorf("needed %v, and without it: %v\n%.80s", needed, err, part)
		}
	}
}

func TestParseTable(t *testing.T) {
	fakeGHP := "ghp" + "_" + strings.Repeat("a", 24)
	fakeSK := "sk" + "-" + strings.Repeat("b", 24)
	fakeTS := "tskey" + "-auth-" + strings.Repeat("c", 12)
	fakePEM := "-----BEGIN " + "PRIVATE KEY-----"
	fakeURL := "https://user:pass" + "@example.com/hook"
	reordered := strings.Replace(minimalValidTOML, "[jobs.unmanaged_allowlist]\nprefixes = [\"org.nixos.\", \"com.example.\"]\nlabels = [\"homebrew.mxcl.tailscale\"]\n", "", 1) + "\n[jobs.unmanaged_allowlist]\nprefixes = [\"org.nixos.\"]\nlabels = []\n"
	rep := func(old, nw string) string { return strings.Replace(minimalValidTOML, old, nw, 1) }

	cases := []struct{ name, src, wantErr string }{
		{"valid minimal", minimalValidTOML, ""},
		{"allowlist after jobs", reordered, ""},
		{"op ref allowed", rep(`/etc/watchkeeper/caddy-heartbeat-url`, `op://example/caddy/hb`), ""},
		{"bad schema version", rep("schema_version = 1", "schema_version = 3"), "schema_version"},
		{"missing host name", rep(`name = "mini-noa"`, ""), "host.name"},
		{"missing systems_file", rep(`systems_file = "tools/watch/systems.json"`, ""), "systems_file"},
		{"missing estate_root_bin", rep(`estate_root_bin = "/usr/local/libexec/estate-root"`, ""), "estate_root_bin"},
		{"missing external volume", rep(`volume = "Projects"`, ""), "volume"},
		{"missing job label", rep(`label = "com.noa.host.caddy"`, ""), "label"},
		{"invalid packaging", rep(`packaging = "app-starter"`, `packaging = "wrapper"`), "packaging"},
		{"duplicate job label", minimalValidTOML + "\n[[jobs]]\nlabel = \"com.noa.host.caddy\"\ndomain = \"system\"\nuser = \"root\"\nsystem_id = \"net\"\npackaging = \"direct\"\n", "duplicate job"},
		{"unknown table", minimalValidTOML + "\n[bogus]\nfoo = \"bar\"\n", "unknown"},
		{"unknown field", rep("owners_enabled = true", "owners_enabled = true\nextra = true"), "unknown"},
		{"duplicate key", rep("owners_enabled = true", "owners_enabled = true\nowners_enabled = false"), "duplicate key"},
		{"duplicate table", minimalValidTOML + "\n[root_wall]\nlog_dir = \"/x\"\n", "duplicate table"},
		{"unterminated string", rep(`name = "mini-noa"`, `name = "mini-noa`), "unterminated"},
		{"unterminated array", rep(`labels = ["homebrew.mxcl.tailscale"]`, `labels = ["homebrew.mxcl.tailscale"`), "unterminated"},
		{"raw secret ghp", rep(`mini-noa`, fakeGHP), "secret"},
		{"raw secret sk", rep(`mini-noa`, fakeSK), "secret"},
		{"raw secret tskey", rep(`mini-noa`, fakeTS), "secret"},
		{"raw secret pem", rep(`mini-noa`, fakePEM), "secret"},
		{"raw secret url creds", rep(`/etc/watchkeeper/caddy-heartbeat-url`, fakeURL), "secret"},
		{"heartbeat url refused", rep(`/etc/watchkeeper/caddy-heartbeat-url`, `https://mon.example.com/hb`), "heartbeat_file"},
		{"sshd_key_path tilde ok", minimalValidTOML + "\n[system_settings.security]\nsshd_key_path = \"~/.ssh/id_rsa\"\n", ""},
		{"sshd_key_path abs ok", minimalValidTOML + "\n[system_settings.security]\nsshd_key_path = \"/Users/noa/.ssh/id_ed25519\"\n", ""},
		{"sshd_key_path url refused", minimalValidTOML + "\n[system_settings.security]\nsshd_key_path = \"https://example.com/k\"\n", "sshd_key_path"},
		{"sshd_key_path rel refused", minimalValidTOML + "\n[system_settings.security]\nsshd_key_path = \".ssh/id_rsa\"\n", "sshd_key_path"},
		{"sshd_key_path metachar refused", minimalValidTOML + "\n[system_settings.security]\nsshd_key_path = \"~/.ssh/id_rsa;id\"\n", "sshd_key_path"},
		{"sshd_key_path space refused", minimalValidTOML + "\n[system_settings.security]\nsshd_key_path = \"~/.ssh/id rsa\"\n", "sshd_key_path"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse(tc.src)
			if tc.wantErr == "" && err != nil {
				t.Fatalf("unexpected: %v", err)
			} else if tc.wantErr != "" && (err == nil || !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(tc.wantErr))) {
				t.Fatalf("got %v want %q", err, tc.wantErr)
			}
		})
	}
}

func TestParseTOMLMultilineArray(t *testing.T) {
	src := "[packages]\nbrew_taps = [\n  \"a/b\", \"c/d\",\n  \"e/f\"\n]\n"
	m, err := ParseTOML(src)
	if err != nil {
		t.Fatalf("ParseTOML multiline failed: %v", err)
	}
	t.Logf("parsed=%+v", m)
}

const fullV2TOML = `schema_version = 2
[host]
name = "mini-noa"
local_hostname = "Studio-mini"
systems_file = "tools/watch/systems.json"
[[devices]]
id = "mini"
role = "host"
roles = ["host", "runnerpool-hub"]
state = "joined"
tailnet = "noa-home.ts.net"
tailscale_name = "noa-mini"
tailscale_ip = "198.51.100.10"
ssh_alias = "home-mini"
ssh_user = "noa"
ssh_key_ref = "op://example/mini-login/public-key"
primary_host = true
[[devices]]
id = "build-mini"
role = "runnerpool-node"
roles = ["runnerpool-node"]
state = "joined"
tailnet = "work-team.ts.net"
tailscale_name = "build-mini"
tailscale_ip = "198.51.100.20"
ssh_alias = "build-mini"
ssh_user = "admin"
ssh_key_ref = "op://example/ssh-ed25519-build/public-key"
[[devices.isolation]]
from = "mini"
to = "work-gateway"
expected = "absent"
reason = "kept apart"
[storage.internal]
mount = "/"
max_used_pct = 80
[[storage.external]]
id = "backup"
volume = "Backup"
mount = "/Volumes/Backup"
tier = "backup"
required_bus = "USB"
owners_enabled = true
encrypted = true
passphrase_ref = "op://example/backup-disk/credential"
[[storage.symlinks]]
path = "~/.lume/ui-base"
target = "/Volumes/Projects/lume/ui-base"
note = "offloaded"
[packages]
brewfile_source = "tools/home/Brewfile"
brew_taps = ["hashicorp/tap"]
brew_formulae = ["mosh", "git-delta", "tailscale"]
brew_casks = ["tailscale-app"]
mas_apps = ["Xcode=497799835"]
uv_tools = ["digest"]
cargo_crates = ["ctx"]
npm_globals = ["wrangler"]
[packages.brew_formula_opts]
mosh = { args = ["HEAD"] }
git-delta = { link = false }
tailscale = { restart_service = "changed" }
[network.tailscale]
tailnet = "noa-home.ts.net"
magic_dns = true
auth_key_ref = "op://example/tailscale-authkey/credential"
[network.tailscale.acl]
source = "tailscale-admin-console"
policy_url = "https://login.tailscale.com/admin/acls"
api_token_ref = "op://example/tailscale-api-key/credential"
[[network.tailscale.nodes]]
name = "noa-mini"
kind = "brew-tailscaled"
socket = "/var/run/tailscaled.socket"
expected_ip = "198.51.100.10"
tags = ["tag:home-server"]
ssh = true
accept_routes = false
auth_key_ref = "op://example/tailscale-authkey/credential"
[[network.tailscale.serve]]
node = "noa-mini"
proto = "tcp"
listen_port = 443
target = "tcp://127.0.0.1:443"
tailnet_only = true
[network.tailscale.funnel]
enabled = false
routes = []
[network.tailscale.exit_node]
advertise = false
use_exit_node = ""
allow_lan_access = true
[network.dns]
router_ip = "192.0.2.1"
dot_enabled = true
dnssec_enabled = false
dot_upstreams = ["1.1.1.1 (cloudflare-dns.com)"]
router_cred_ref = "op://example/Router"
local_resolvers = ["198.51.100.100", "1.1.1.1"]
colima_docker_dns = ["1.1.1.1"]
[[network.dns.records]]
zone = "noa.example"
name = "*.noa.example"
type = "A"
value = "198.51.100.10"
proxied = false
[[network.cloudflare_tunnels]]
name = "mini-ingress"
job = "so.console.minihost.cloudflare-tunnel"
subjob = "ingress-tunnel-serve"
account_scope = "personal"
token_ref = "op://example/tunnel-token/credential"
token_file = "~/.cloudflared/mini-ingress-token"
ingress = ["mini-ssh.noa.example"]
[network.caddy]
config_source = "tools/home/Caddyfile"
secrets_env = "/Users/noa/.caddy/secrets.env" # secret-scan: allow a path
cf_dns_token_ref = "op://example/caddy-dns-token/credential"
basic_auth_ref = "op://example/assistant-dashboard-basic-auth/credential"
[[network.caddy.sites]]
host = "*.noa.example"
bind = "127.0.0.1:443"
tls = "acme-dns01-cloudflare"
routes = ["assistant.noa.example->127.0.0.1:9120"]
unknown_action = "abort"
[secrets.onepassword_connect]
runtime = "apple-container"
loopback_url = "http://127.0.0.1:8090"
tailnet_url = "http://198.51.100.11:8090"
daemon_job = "com.noa.host.1password-connect"
forwarder_job = "com.noa.host.1password-connect-tailnet"
credentials_file = "/Users/noa/op-connect/1password-credentials.json"
credentials_ref = "op://example/connect-file/credential"
token_file = "/Users/noa/op-connect/.connect-token"
token_ref = "op://example/connect-token/credential"
vaults = ["example"]
[[groups]]
name = "staff"
gid = 20
[[users]]
name = "server"
uid = 502
group = "example-team"
gid = 502
role = "tenant"
hidden = true
refuse_staff = true
home_mode = "0710"
shell = "/opt/homebrew/bin/fish"
password_ref = "op://example/runner-login/password" # secret-scan: allow a made-up reference
bootstrap_cmd = "tools/home/service-account.sh"
[firewall.little_snitch]
installed = true
app_path = "/Applications/Little Snitch.app"
xpl_read_policy = "never"
[[firewall.little_snitch.required_rules]]
process = "/opt/homebrew/bin/cloudflared"
direction = "outgoing"
remote = "any"
ports = "443,7844"
action = "allow"
[system_settings.power]
autorestart = 1
sleep = 0
disksleep = 0
powernap = 0
[system_settings.security]
filevault = false
autologin_user = "noa"
sshd_keys_only = true
softwareupdate_auto_os = false
[system_settings.sysctl]
"kern.maxfiles" = 1048576
"kern.maxfilesperproc" = 524288
[system_settings.pf]
enabled = true
job = "so.console.minihost.system-settings"
[[system_settings.pf.anchors]]
subjob = "guest-rules"
every = "empty"
anchor = "noa.guests"
loader = "/usr/local/libexec/guest-rules load"
[system_settings.sudoers]
managed_by = "human_gate"
files = ["estate-root"]
[root_wall]
libexec_dir = "/usr/local/libexec/mini-root"
log_dir = "/var/log/mini-root"
estate_root_bin = "/usr/local/libexec/estate-root"
required_team = "TEAM000000"
[jobs.scopes]
scan_dirs = ["/Users/noa/Library/LaunchAgents", "/Library/LaunchDaemons"]
[jobs.unmanaged_allowlist]
prefixes = ["org.nixos."]
labels = ["homebrew.mxcl.tailscale"]
[[jobs]]
label = "com.example.assistant"
domain = "system"
user = "server"
ownership = "tenant"
system_id = "rooms"
packaging = "direct"
plist_source = "/Library/LaunchDaemons/com.example.assistant.plist"`

func TestParseSchemaV2(t *testing.T) {
	cfg, err := Parse(fullV2TOML)
	if err != nil {
		t.Fatalf("Parse fullV2TOML: %v", err)
	}
	if cfg.SchemaVersion != 2 || len(cfg.Devices) != 2 || len(cfg.DeviceIsolation) != 1 {
		t.Fatalf("unexpected v2 devices: ver=%d dev=%d iso=%d", cfg.SchemaVersion, len(cfg.Devices), len(cfg.DeviceIsolation))
	}
	if len(cfg.UserList) != 1 || cfg.UserList[0].Name != "server" || len(cfg.Groups) != 1 {
		t.Fatalf("unexpected users/groups: users=%+v groups=%+v", cfg.UserList, cfg.Groups)
	}
	if cfg.SystemSettings.Sysctl["kern.maxfiles"] != 1048576 {
		t.Fatalf("quoted sysctl key failed: %+v", cfg.SystemSettings.Sysctl)
	}
	if opt := cfg.Packages.BrewFormulaOpts["mosh"]; len(opt.Args) != 1 || opt.Args[0] != "HEAD" {
		t.Fatalf("inline table failed: %+v", cfg.Packages.BrewFormulaOpts)
	}
	if cfg.Packages.BrewFormulaOpts["git-delta"].Link == nil || *cfg.Packages.BrewFormulaOpts["git-delta"].Link {
		t.Fatalf("inline bool link failed: %+v", cfg.Packages.BrewFormulaOpts["git-delta"])
	}
	if len(cfg.JobScopes.ScanDirs) != 2 || cfg.Jobs[0].Ownership != "tenant" {
		t.Fatalf("jobs scopes/ownership failed: scopes=%+v jobs=%+v", cfg.JobScopes, cfg.Jobs)
	}

	// Isolation table before [[devices]] must still parse identically.
	reordered := strings.Replace(fullV2TOML, "[[devices.isolation]]\nfrom = \"mini\"\nto = \"work-gateway\"\nexpected = \"absent\"\nreason = \"kept apart\"\n", "", 1)
	reordered = strings.Replace(reordered, "[[devices]]\nid = \"mini\"", "[[devices.isolation]]\nfrom = \"mini\"\nto = \"work-gateway\"\nexpected = \"absent\"\nreason = \"kept apart\"\n\n[[devices]]\nid = \"mini\"", 1)
	rcfg, err := Parse(reordered)
	if err != nil || len(rcfg.Devices) != 2 || len(rcfg.DeviceIsolation) != 1 {
		t.Fatalf("reordered devices.isolation failed: err=%v dev=%d iso=%d", err, len(rcfg.Devices), len(rcfg.DeviceIsolation))
	}

	rep := func(old, nw string) string { return strings.Replace(fullV2TOML, old, nw, 1) }
	cases := []struct{ name, src, wantErr string }{
		{"raw auth_key_ref", rep(`op://example/tailscale-authkey/credential`, `not-an-op-ref`), "op://"},
		{"raw ssh_key_ref", rep(`op://example/mini-login/public-key`, `ssh-ed25519 AAAA`), "op://"},
		{"raw passphrase_ref", rep(`op://example/backup-disk/credential`, `hunter2`), "op://"},
		{"raw router_cred_ref", rep(`op://example/Router`, `admin123`), "op://"},
		{"raw secrets_env value", rep(`/Users/noa/.caddy/secrets.env`, `CLOUDFLARE_API_TOKEN=abc`), "secrets_env"},
		{"isolation target in devices", rep(`id = "build-mini"`, `id = "work-gateway"`), "isolation"},
		{"isolation ip in devices", rep(`198.51.100.20`, `203.0.113.1`), "isolation"},
		{"xpl policy must be never", rep(`xpl_read_policy = "never"`, `xpl_read_policy = "read"`), "xpl_read_policy"},
		{"sudoers must be human_gate", rep(`managed_by = "human_gate"`, `managed_by = "apply"`), "managed_by"},
		{"invalid ownership", rep(`ownership = "tenant"`, `ownership = "other"`), "ownership"},
		{"duplicate device id", rep(`id = "build-mini"`, `id = "mini"`), "duplicate device"},
		{"bad device state", rep(`state = "joined"`, `state = "bogus"`), "state"},
		{"bad device role", rep(`role = "runnerpool-node"`, `role = "bogus"`), "role"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseWith(tc.src, "203.0.113.0/24"); err == nil || !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(tc.wantErr)) {
				t.Fatalf("got err=%v want substring %q", err, tc.wantErr)
			}
		})
	}
}
