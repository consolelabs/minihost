package importer

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/jobnames"
	"github.com/consolelabs/minihost/internal/noa"
	"github.com/consolelabs/minihost/internal/probe"
)

type fakeDir struct {
	name  string
	isDir bool
}

func (e fakeDir) Name() string { return e.name }
func (e fakeDir) IsDir() bool  { return e.isDir }
func (e fakeDir) Type() fs.FileMode {
	if e.isDir {
		return fs.ModeDir
	}
	return 0
}
func (e fakeDir) Info() (fs.FileInfo, error) { return nil, os.ErrNotExist }

type fakeRunner struct {
	mu    sync.Mutex
	calls []string
	webs  int
	cmds  func(string, []string) probe.CmdResult
	files map[string][]byte
	dirs  map[string][]fs.DirEntry
	stats map[string]probe.PathStat
	links map[string]string
}

func (f *fakeRunner) Run(_ context.Context, n string, a ...string) probe.CmdResult {
	f.mu.Lock()
	f.calls = append(f.calls, n+" "+strings.Join(a, " "))
	f.mu.Unlock()
	if f.cmds != nil {
		return f.cmds(n, a)
	}
	return probe.CmdResult{}
}
func (f *fakeRunner) HTTPGetStatus(context.Context, string) (int, error) { f.webs++; return 200, nil }
func (f *fakeRunner) ReadFile(p string) ([]byte, error) {
	if strings.HasSuffix(p, ".xpl") || strings.HasSuffix(p, "secrets.env") || strings.HasSuffix(p, ".connect-token") || strings.HasSuffix(p, "1password-credentials.json") || strings.HasSuffix(p, "-heartbeat-url") {
		return nil, errors.New("refused read of protected secret path")
	}
	if b, ok := f.files[p]; ok {
		return b, nil
	}
	return nil, os.ErrNotExist
}
func (f *fakeRunner) ReadDir(p string) ([]fs.DirEntry, error) {
	if d, ok := f.dirs[p]; ok {
		return d, nil
	}
	return nil, os.ErrNotExist
}
func (f *fakeRunner) Stat(p string) (probe.PathStat, error) {
	if s, ok := f.stats[p]; ok {
		return s, nil
	}
	if _, ok := f.files[p]; ok {
		return probe.PathStat{Exists: true, Mode: 0o644}, nil
	}
	return probe.PathStat{}, nil
}
func (f *fakeRunner) Readlink(p string) (string, error) {
	if t, ok := f.links[p]; ok {
		return t, nil
	}
	return "", os.ErrNotExist
}
func (f *fakeRunner) checkReadOnly(t *testing.T) {
	t.Helper()
	for _, c := range f.calls {
		for _, bad := range []string{"sudo ", "bootstrap", "bootout", "brew install", "defaults write", "tailscale set", "tailscale up", "/op "} {
			if strings.Contains(c, bad) {
				t.Fatalf("read-only invariant I8 violated: %s", c)
			}
		}
	}
}
func fix(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// now is where the settings of this host stand. What nobody can read from the Mac comes from them.
const now = "/repo/tools/home/minihost.toml"

func healthyFake(t *testing.T, repo, home string) *fakeRunner {
	f := &fakeRunner{files: map[string][]byte{}, dirs: map[string][]fs.DirEntry{}, stats: map[string]probe.PathStat{}, links: map[string]string{}}
	settings, err := os.ReadFile(noa.Dir(t) + "/minihost.toml")
	if err != nil {
		t.Fatal(err)
	}
	f.files[now] = settings
	f.files[filepath.Join(repo, "tools/watch/systems.json")] = []byte(`{"jobs":{"com.noa.host.caddy":"net","com.noa.host.upkeep":"upkeep","com.noa.work.assistant":"rooms"}}`)
	f.files[filepath.Join(repo, "tools/home/Caddyfile")] = []byte(fix(t, "Caddyfile"))
	f.files[filepath.Join(repo, "tools/home/front-door")] = []byte("exec cloudflared --token-file \"$HOME/.cloudflared/front-door-token\" id\n")
	f.files[filepath.Join(repo, "tools/home/system-settings")] = []byte(fix(t, "system-settings.sh"))
	f.files[filepath.Join(home, ".cloudflared/config.yml")] = []byte("  - hostname: board.example.org\n")
	f.files[filepath.Join(home, ".colima/default/colima.yaml")] = []byte("  dns: [1.1.1.1, 8.8.8.8]\n")
	f.files["/etc/ssh/sshd_config.d/000-keys-only.conf"] = []byte("PasswordAuthentication no\n")
	f.dirs["/etc/sudoers.d"] = []fs.DirEntry{fakeDir{name: "estate-root"}, fakeDir{name: "work-ops.bak.1"}}
	f.dirs[filepath.Join(home, "Library/LaunchAgents")] = []fs.DirEntry{fakeDir{name: "com.noa.host.upkeep.plist"}, fakeDir{name: "homebrew.mxcl.tailscale.plist"}}
	f.dirs["/Library/LaunchDaemons"] = []fs.DirEntry{fakeDir{name: "com.noa.host.caddy.plist"}, fakeDir{name: "com.noa.work.assistant.plist"}, fakeDir{name: "org.nixos.nix-daemon.plist"}} // private-data: allow a public label
	f.files[filepath.Join(home, "Library/LaunchAgents/com.noa.host.upkeep.plist")] = []byte(`<plist><dict><key>Label</key><string>com.noa.host.upkeep</string></dict></plist>`)
	f.files["/Library/LaunchDaemons/com.noa.host.caddy.plist"] = []byte(`<plist><dict><key>Label</key><string>com.noa.host.caddy</string><key>AssociatedBundleIdentifiers</key><array><string>so.console.minihost</string></array></dict></plist>`)
	f.files["/Library/LaunchDaemons/com.noa.work.assistant.plist"] = []byte(`<plist><dict><key>Label</key><string>com.noa.work.assistant</string><key>UserName</key><string>runner</string></dict></plist>`)
	f.dirs[filepath.Join(home, ".lume")] = []fs.DirEntry{fakeDir{name: "ui-base"}}
	f.links[filepath.Join(home, ".lume/ui-base")] = "/Volumes/Projects/lume/ui-base"
	f.links["/etc/localtime"] = "/var/db/timezone/zoneinfo/Europe/Lisbon"
	f.stats["/Applications/Little Snitch.app"] = probe.PathStat{Exists: true, IsDir: true}
	f.stats[filepath.Join(home, "op-connect")] = probe.PathStat{Exists: true, IsDir: true}
	f.stats["/Users/runner"] = probe.PathStat{Exists: true, IsDir: true, Mode: 0o710} // private-data: allow a made-up account
	f.stats["/Users/guest"] = probe.PathStat{Exists: true, IsDir: true, Mode: 0o700}  // private-data: allow a made-up account
	outMap := map[string]string{
		"scutil --get LocalHostName": "Studio-mini\n", "fdesetup status": "FileVault is Off.\n", "autoLoginUser": "noa\n", "AutomaticallyInstallMacOSUpdates": "0\n",
		"ipconfig getsummary en0": "    0 : 192.0.2.10\n", "tailscaled.socket status": `{"Self":{"HostName":"noa-mini","DNSName":"noa-mini.noa-home.ts.net.","TailscaleIPs":["198.51.100.10"],"Online":true,"Tags":["tag:home-server"]},"Peer":{"p1":{"HostName":"Noa Air","DNSName":"noa-air.noa-home.ts.net.","TailscaleIPs":["198.51.100.12"],"Online":true}}}`,
		"Tailscale status":               `{"Self":{"HostName":"Mac mini","TailscaleIPs":["198.51.100.11"],"Online":true},"Peer":{"p1":{"HostName":"build-mini","DNSName":"build-mini.work-team.ts.net.","TailscaleIPs":["198.51.100.20"],"Online":false}}}`,
		"tailscaled.socket serve status": "|-- tcp://noa-mini.noa-home.ts.net:443 (tailnet only)\n|--> tcp://127.0.0.1:443\n",
		"tailscaled.socket debug prefs":  "\"RunSSH\": true,\n\"ExitNodeAllowLANAccess\": true,\n", "df -k /": "FS 1024-blocks Used Available\n/dev/disk3 1000 500 500\n",
		"disk-link-check":                 "DISK MODEL BUS LINK VOLUMES\ndisk6 WD Thunderbolt TB3 Projects (/Volumes/Projects)\ndisk8 SSD USB 10G TimeMachine (/Volumes/TimeMachine), Backup (/Volumes/Backup), Archive (/Volumes/Archive)\n",
		"diskutil info /Volumes/Projects": "Mount Point: /Volumes/Projects\nOwners: Enabled\n", "diskutil info /Volumes/TimeMachine": "Mount Point: /Volumes/TimeMachine\nOwners: Enabled\n",
		"diskutil info /Volumes/Backup": "Mount Point: /Volumes/Backup\nOwners: Enabled\nFileVault: Yes\n", "diskutil info /Volumes/Archive": "Mount Point: /Volumes/Archive\nOwners: Enabled\n",
		"tmutil destinationinfo": "====================\nName          : Somewhere\nKind          : Network\n> ==================\nName          : TM\nMount Point   : /Volumes/TimeMachine\nQuota         : 2.01 TB\n", "/sbin/route -n get default": "    gateway: 192.0.2.1\n  interface: en0\n", "brew bundle dump": fix(t, "brew-bundle-dump.txt"), "mas list": "497799835  Xcode (16.0)\n", "uv tool list": "digest v0.1.0\n",
		"cargo install --list": "cargo-audit v0.22.2:\n    cargo-audit\n", "npm ls -g": `{"dependencies":{"wrangler":{"version":"4.0.0"}}}`,
		"asus_mesh":    `{"verdict":"ok","nvram":{"dnspriv_enable":"1","dnssec_enable":"0"},"dnspriv_servers":[{"addr":"1.1.1.1","host":"cloudflare-dns.com"}]}`,
		"scutil --dns": "  nameserver[0] : 198.51.100.100\n", "dscl . -list /Users": "noa 501\nrunner 502\nguest 503\n",
		"dscl . -read /Users/noa": "PrimaryGroupID: 20\nUserShell: /opt/homebrew/bin/fish\n", "dscl . -read /Users/runner": "PrimaryGroupID: 502\nUserShell: /opt/homebrew/bin/fish\ndsAttrTypeNative:IsHidden: 1\n", // private-data: allow a made-up account
		"dscl . -read /Users/guest": "PrimaryGroupID: 503\nUserShell: /opt/homebrew/bin/fish\ndsAttrTypeNative:IsHidden: 1\n", "dscl . -list /Groups": "staff 20\nrunners 502\nguests 503\n", // private-data: allow a made-up account
		"/usr/bin/id noa": "uid=501(noa) gid=20(staff) groups=20(staff),80(admin)\n", "pmset -g": fix(t, "pmset-g.txt"), "sysctl kern.maxfiles": "kern.maxfiles: 1048576\nkern.maxfilesperproc: 524288\n",
	}
	f.cmds = func(n string, a []string) probe.CmdResult {
		j := n + " " + strings.Join(a, " ")
		for k, v := range outMap {
			if strings.Contains(j, k) {
				return probe.CmdResult{Stdout: v}
			}
		}
		return probe.CmdResult{}
	}
	return f
}

func hostTools(t *testing.T) *config.HostTools {
	t.Helper()
	tools, err := config.ReadHostTools(noa.Dir(t))
	if err != nil {
		t.Fatal(err)
	}
	tools.Root, tools.Gone = "/repo", nil // the scripts are in the answers of the fake runner, not on the disk
	return tools
}

func TestImport_TC_VERB_11(t *testing.T) {
	f := healthyFake(t, "/repo", "/Users/noa")
	res, code, err := RunImport(context.Background(), Options{Runner: f, ConfigPath: now, RepoRoot: "/repo", HostTools: hostTools(t), Home: "/Users/noa", Sections: "all"})
	if err != nil || code != 0 {
		t.Fatalf("TC-VERB-11 want exit 0, got code=%d err=%v res=%+v", code, err, res)
	}
	for _, want := range []string{"schema_version = 2", "[host]", "[[devices]]", "[[devices.isolation]]", "[storage.internal]", "[packages]", "[[jobs]]", "[network.tailscale]", "[network.dns]", "[[network.cloudflare_tunnels]]", "[network.caddy]", "[secrets.onepassword_connect]", "[[users]]", "[firewall.little_snitch]", "[system_settings.power]"} {
		if !strings.Contains(res.TOML, want) {
			t.Fatalf("missing %q", want)
		}
	}
	noa, err := config.Load(noa.Dir(t) + "/minihost.toml")
	if err != nil {
		t.Fatal(err)
	}
	cfg, perr := config.Parse(res.TOML)
	if perr != nil || len(cfg.Devices) != 3 || len(cfg.Jobs) != 3 {
		t.Fatalf("round-trip failed: err=%v dev=%d jobs=%d", perr, len(cfg.Devices), len(cfg.Jobs))
	}
	if strings.Index(res.TOML, "\n[jobs.") < strings.LastIndex(res.TOML, "\n[[jobs]]") {
		t.Error("a strict TOML reader takes no table of [jobs] in front of a job")
	}
	if u := cfg.UserList; len(u) != 3 || u[1].Name != "runner" || u[1].BootstrapCmd == "" || u[2].BootstrapCmd != "" {
		t.Errorf("users: %+v", u)
	}
	if n := cfg.Network.CloudflareTunnels; len(n) != 2 || n[0].Ingress[0] != "ssh.noa.example" || n[1].Ingress[0] != "board.example.org" {
		t.Errorf("tunnels: %+v", n)
	}
	for _, j := range cfg.Jobs {
		if i := slices.IndexFunc(noa.Jobs, func(o config.JobSpec) bool { return o.Label == j.Label }); i >= 0 && j.PlistSource != noa.Jobs[i].PlistSource {
			t.Errorf("%s: its plist is %s", j.Label, j.PlistSource)
		}
	}
	for _, d := range cfg.Storage.External {
		if (d.QuotaGB == 2010) != (d.Volume == "TimeMachine") {
			t.Errorf("%s: quota %d", d.Volume, d.QuotaGB)
		}
	}
	f.checkReadOnly(t)
}

// Somebody copied the settings of Noa and has another name. The jobs of this person are found, and their port of the network is asked.
func TestImportFindsTheJobsOfAStranger(t *testing.T) {
	home := "/Users/me" // private-data: allow a made-up account
	f := healthyFake(t, "/repo", home)
	f.dirs[home+"/Library/LaunchAgents"] = []fs.DirEntry{fakeDir{name: "com.noa.sync.plist"}}
	f.stats["/Users/noa"] = probe.PathStat{}
	f.files[home+"/Library/LaunchAgents/com.noa.sync.plist"] = []byte(`<plist><dict><key>Label</key><string>com.noa.sync</string></dict></plist>`)
	res, _, err := RunImport(context.Background(), Options{Runner: f, ConfigPath: now, RepoRoot: "/repo", HostTools: hostTools(t), Home: home})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"label = \"com.noa.sync\"\nuser = \"me\"\nownership = \"managed\"\nsystem_id = \"upkeep\"\npackaging = \"direct\"\ndomain = \"gui/501\"\n", "lan_interface = \"en0\"\nlan_ip = \"192.0.2.10\"\n"} {
		if !strings.Contains(res.TOML, want) {
			t.Errorf("no %q in\n%s", want, res.TOML)
		}
	}
}

// Older settings name the folder with its path. A folder of a person who is on this Mac stays, one of nobody goes, and the file says that the own folder came in.
func TestImportLooksInTheOwnFolder(t *testing.T) {
	f := healthyFake(t, "/repo", "/Users/me") // private-data: allow a made-up account
	f.files[now] = bytes.Replace(f.files[now], []byte(`["~/Library/LaunchAgents"`), []byte(`["/Users/noa/Library/LaunchAgents", "/Users/runner/Library/LaunchAgents"`), 1)
	read := func(home string) string {
		res, _, err := RunImport(context.Background(), Options{Runner: f, ConfigPath: now, RepoRoot: "/repo", HostTools: hostTools(t), Home: home, Sections: "jobs"})
		if err != nil {
			t.Fatal(err)
		}
		return res.TOML
	}
	const note = "# The settings look in /Users/noa/Library/LaunchAgents and /Users/runner/Library/LaunchAgents, which is not the folder of the person who ran import. So /Users/me/Library/LaunchAgents is in.\n" // private-data: allow a made-up account
	if got := read("/Users/me"); !strings.Contains(got, note+"[jobs.scopes]\nscan_dirs = [\"/Users/me/Library/LaunchAgents\", \"/Users/runner/Library/LaunchAgents\", \"/Library/LaunchDaemons\"]\n") {            // private-data: allow a made-up account
		t.Errorf("got\n%s", got)
	}
	if got := read("/Users/noa"); strings.Contains(got, "# The settings look") || !strings.Contains(got, "scan_dirs = [\"/Users/noa/Library/LaunchAgents\", \"/Users/runner/") {
		t.Errorf("the own folder is in the settings, and import changed them:\n%s", got)
	}
}

// The network port is the one of the default route. When a VPN has the route, it is the one of the settings, never a made-up one.
func TestImportTakesThePortOfTheDefaultRoute(t *testing.T) {
	for _, tc := range []struct {
		route, config, want string
		code                int
	}{{"  interface: en7\n", now, "en7", 0}, {"  interface: utun4\n", now, "en0", 1}, {"", "/new/minihost.toml", "", 1}} {
		f := healthyFake(t, "/repo", "/Users/noa")
		base, asked := f.cmds, ""
		f.cmds = func(n string, a []string) probe.CmdResult {
			if n == "/sbin/route" {
				return probe.CmdResult{Stdout: tc.route}
			}
			if n == "/usr/sbin/ipconfig" {
				asked = strings.Join(a, " ")
			}
			return base(n, a)
		}
		res, code, err := RunImport(context.Background(), Options{Runner: f, ConfigPath: tc.config, RepoRoot: "/repo", HostTools: hostTools(t), Home: "/Users/noa", Sections: "host"})
		if err != nil || code != tc.code || !strings.Contains(res.TOML, "lan_interface = \""+tc.want+"\"\n") {
			t.Fatalf("%q: code %d, %v, %+v", tc.route, code, err, res)
		}
		if want := "getsummary " + tc.want; tc.want != "" && asked != want || tc.want == "" && asked != "" {
			t.Errorf("%q: asked %q", tc.route, asked)
		}
	}
}

// Only what stands on this Mac is in the allowlist: a job of an app, and what the settings of now leave alone.
func TestImportWritesOnlyTheAppsOfThisMac(t *testing.T) {
	plist := func(name, key, program string) []byte {
		return []byte("<plist><dict><key>Label</key><string>" + name + "</string><key>" + key + "</key>" + program + "</dict></plist>")
	}
	f := healthyFake(t, "/repo", "/Users/noa")
	const daemons = "/Library/LaunchDaemons"
	for name, text := range map[string][]byte{
		"com.noa.app-helper":      plist("com.noa.app-helper", "Program", "<string>/Library/PrivilegedHelperTools/com.noa.app-helper</string>"),
		"com.noa.draw-update":     plist("com.noa.draw-update", "ProgramArguments", "<array><string>/Applications/Draw.app/Contents/MacOS/update</string></array>"),
		"homebrew.mxcl.tailscale": plist("homebrew.mxcl.tailscale", "Program", "<string>/opt/homebrew/bin/tailscaled</string>"),
		"com.noa.copy":            plist("com.noa.copy", "Program", "<string>/Users/noa/bin/copy</string>"),
	} {
		f.dirs[daemons], f.files[daemons+"/"+name+".plist"] = append(f.dirs[daemons], fakeDir{name: name + ".plist"}), text
	}
	for file, want := range map[string]string{
		now:                  "prefixes = [\"org.nixos.\"]\nlabels = [\"com.noa.app-helper\", \"com.noa.draw-update\", \"homebrew.mxcl.tailscale\"]\n",
		"/new/minihost.toml": "prefixes = []\nlabels = [\"com.noa.app-helper\", \"com.noa.draw-update\", \"homebrew.mxcl.tailscale\"]\n",
	} {
		res, _, err := RunImport(context.Background(), Options{Runner: f, ConfigPath: file, RepoRoot: "/repo", HostTools: hostTools(t), Home: "/Users/noa", Sections: "jobs"})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(res.TOML, "[jobs.unmanaged_allowlist]\n"+want) || !strings.Contains(res.TOML, "label = \"com.noa.copy\"") {
			t.Errorf("%s:\n%s", file, res.TOML)
		}
	}
}

func TestQuotaOfEachDisk(t *testing.T) {
	d := &draft{quotaNotes: map[string]string{}}
	got := d.quotas("====\nName : One\nMount Point : /Volumes/A\nQuota : 1.29 TB\n> ====\nName : B\nQuota : 499.6 GB\n====\nName : C\nMount Point : /Volumes/C\nQuota : 2 Tio\n====\nName : D\n")
	if len(got) != 2 || got["A"] != 1290 || got["B"] != 500 {
		t.Errorf("got %v", got)
	}
	if len(d.quotaNotes) != 1 || !strings.Contains(d.quotaNotes["C"], `"2 Tio"`) || len(d.warnings) != 1 {
		t.Errorf("notes %v, warnings %v", d.quotaNotes, d.warnings)
	}
}

// A unit that nobody knows stands as a comment at its disk.
func TestAQuotaThatIsNotUnderstoodIsAComment(t *testing.T) {
	f := healthyFake(t, "/repo", "/Users/noa")
	base := f.cmds
	f.cmds = func(n string, a []string) probe.CmdResult {
		if n == "/usr/bin/tmutil" {
			return probe.CmdResult{Stdout: "Mount Point : /Volumes/TimeMachine\nQuota : 2 Tio\n"}
		}
		return base(n, a)
	}
	res, code, err := RunImport(context.Background(), Options{Runner: f, ConfigPath: now, RepoRoot: "/repo", HostTools: hostTools(t), Home: "/Users/noa", Sections: "storage"})
	if err != nil || code != 1 || !regexp.MustCompile(`volume = "TimeMachine"\n(?:\w.*\n)*# The quota of Time Machine is "2 Tio"`).MatchString(res.TOML) || strings.Contains(res.TOML, "quota_gb =") {
		t.Errorf("%d %v %+v", code, err, res)
	}
}

// never_connect holds for the address of 1Password Connect too.
func TestImportDoesNotAskABarredConnect(t *testing.T) {
	for _, host := range []string{"203.0.113.7", "work-gw"} { // the second is only in also_named of [[devices.isolation]]
		f := healthyFake(t, "/repo", "/Users/noa")
		f.files[now] = bytes.Replace(f.files[now], []byte("http://127.0.0.1:8200"), []byte("http://"+host+":8200"), 1)
		res, code, err := RunImport(context.Background(), Options{Runner: f, ConfigPath: now, RepoRoot: "/repo", HostTools: hostTools(t), Home: "/Users/noa", Sections: "connect"})
		if err != nil || code != 1 || f.webs != 0 || !strings.Contains(strings.Join(res.Warnings, "\n"), "op-connect was not asked: Mini Host must never connect to") {
			t.Errorf("%s: code %d, %v, asked %d times, %+v", host, code, err, f.webs, res)
		}
	}
}

// Somebody else's Mac has no host-tools.toml yet, and import is its first command.
func TestImportWithAnEmptyConfigFolder(t *testing.T) {
	dir := t.TempDir()
	f := healthyFake(t, "/repo", "/Users/noa")
	unsigned, _, err := RunImport(context.Background(), Options{Runner: f, ConfigPath: filepath.Join(dir, "minihost.toml"), Home: "/Users/noa", Sections: "all"})
	if err != nil || !strings.Contains(unsigned.TOML, `required_team = "TODO"`) || !strings.Contains(unsigned.TOML, "# - root_wall.required_team is not known") {
		t.Errorf("nobody signed the app: %v %.300s", err, unsigned.TOML)
	}
	noSign := f.cmds
	f.cmds = func(n string, a []string) probe.CmdResult {
		if n == "/usr/bin/codesign" {
			return probe.CmdResult{Stderr: "Format=Mach-O thin (arm64)\nTeamIdentifier=NOATEAM123\n"}
		}
		return noSign(n, a)
	}
	res, code, err := RunImport(context.Background(), Options{Runner: f, ConfigPath: filepath.Join(dir, "minihost.toml"), Home: "/Users/noa", Sections: "all"})
	if err != nil || code != 0 || len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "disk_links") || !strings.Contains(res.Warnings[0], "router") {
		t.Fatalf("code=%d err=%v %+v", code, err, res)
	}
	for text, isThere := range map[string]bool{"[storage.internal]": true, "[packages]": true, "[[jobs]]": true, `required_team = "NOATEAM123"`: true, "[[storage.external]]": false, "[network.dns]": false, "[secrets.onepassword_connect]": false} {
		if strings.Contains(res.TOML, text) != isThere {
			t.Errorf("%s there: %v, want %v", text, !isThere, isThere)
		}
	}
	if !strings.HasPrefix(res.TOML, "# host-tools.toml does not name what reads these parts. Each is left out, or its line says what is written instead:\n# - outer disks (disk_links)\n# - DNS of the router (router)\n") {
		t.Errorf("the file does not say what is missing: %.300s", res.TOML)
	}
	// Nothing of another host stands in it: no reference to a secret, machine, tunnel, check or rule.
	for _, text := range []string{"op://", "[[devices]]", "cloudflare_tunnels", "[[checks]]", "[monitoring]", "required_rules", `kind = "app"`} {
		if strings.Contains(res.TOML, text) {
			t.Errorf("%s has no place in the file of a new Mac", text)
		}
	}
	// Quiet and with one section, the file is the only place that tells it.
	one, code, err := RunImport(context.Background(), Options{Runner: f, ConfigPath: filepath.Join(dir, "minihost.toml"), Home: "/Users/noa", Sections: "dns"})
	if err != nil || code != 0 || strings.Count(one.TOML, "# - ") != 1 || !strings.Contains(one.TOML, "# - DNS of the router (router)") {
		t.Errorf("one section: %d %v %+v", code, err, one)
	}
	for _, line := range f.calls {
		if strings.Contains(line, "asus_mesh") || strings.Contains(line, "/bin/bash") {
			t.Errorf("ran %s", line)
		}
	}
	file := filepath.Join(dir, "minihost.toml")
	if err := os.WriteFile(file, []byte(res.TOML), 0o600); err != nil {
		t.Fatal(err)
	}
	// The fourth is the job of Nix: nobody said yet that Mini Host leaves it alone.
	cfg, err := config.Load(file)
	if err != nil || len(cfg.Jobs) != 4 || cfg.HostTools != nil {
		t.Fatalf("the CLI cannot read its own file: %v", err)
	}
	for _, j := range cfg.Jobs {
		if want := map[bool]string{true: "tenant", false: "managed"}[j.User == "runner"]; j.Ownership != want {
			t.Errorf("a job of %s: %s, want %s", j.User, j.Ownership, want)
		}
	}
	// A real gap still counts.
	base := f.cmds
	f.cmds = func(n string, a []string) probe.CmdResult {
		if strings.HasSuffix(n, "/mas") {
			return probe.CmdResult{Err: errors.New("no such file")}
		}
		return base(n, a)
	}
	if _, code, _ := RunImport(context.Background(), Options{Runner: f, ConfigPath: filepath.Join(t.TempDir(), "minihost.toml"), Home: "/Users/noa", Sections: "packages"}); code != 1 {
		t.Errorf("a list that was not read gives %d, want 1", code)
	}
}

func TestImport_SecretGuardRefusesLeak(t *testing.T) {
	for _, tc := range []struct{ name, leak string }{
		{"ghp", "ghp" + "_" + strings.Repeat("z", 24)}, {"tskey", "tskey" + "-auth-" + strings.Repeat("x", 16)},
		{"pem", "-----BEGIN " + "PRIVATE KEY-----"}, {"url", "https://alice:hunter2" + "@example.com/hook"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := healthyFake(t, "/repo", "/Users/noa")
			base := f.cmds
			f.cmds = func(n string, a []string) probe.CmdResult {
				if strings.Contains(strings.Join(a, " "), "LocalHostName") {
					return probe.CmdResult{Stdout: tc.leak + "\n"}
				}
				return base(n, a)
			}
			if res, code, err := RunImport(context.Background(), Options{Runner: f, ConfigPath: now, RepoRoot: "/repo", HostTools: hostTools(t), Home: "/Users/noa", Sections: "host"}); err == nil || code != 2 || (res != nil && res.TOML != "") {
				t.Fatalf("expected secret guard exit 2 with empty TOML, got code=%d err=%v", code, err)
			}
		})
	}
}

func TestImport_FlagsAndEdgeCases(t *testing.T) {
	f := healthyFake(t, "/repo", "/Users/noa")
	if _, code, err := RunImport(context.Background(), Options{Runner: f, ConfigPath: now, RepoRoot: "/repo", HostTools: hostTools(t), Home: "/Users/noa", Sections: "bogus"}); err == nil || code != 2 {
		t.Fatalf("bogus section want exit 2, got code=%d err=%v", code, err)
	}
	if _, code, err := RunImport(context.Background(), Options{Runner: f, ConfigPath: now, RepoRoot: "/repo", HostTools: hostTools(t), Home: "/Users/noa", LSRulesPath: "/tmp/a.xpl"}); err == nil || code != 2 {
		t.Fatalf("xpl path want exit 2, got code=%d err=%v", code, err)
	}
	resInc, code, err := RunImport(context.Background(), Options{Runner: f, ConfigPath: now, RepoRoot: "/repo", HostTools: hostTools(t), Home: "/Users/noa", Sections: "jobs", IncludeUnmanaged: true})
	if err != nil || code != 0 || !strings.Contains(resInc.TOML, "org.nixos.nix-daemon") { // private-data: allow a public label
		t.Fatalf("include-unmanaged failed: code=%d err=%v", code, err)
	}
	f.files["/tmp/rules.json"] = []byte(`{"rules":[{"process":"/usr/local/bin/custom","direction":"outgoing","remote":"example.com","ports":"443","action":"allow"}]}`)
	resLS, code, err := RunImport(context.Background(), Options{Runner: f, ConfigPath: now, RepoRoot: "/repo", HostTools: hostTools(t), Home: "/Users/noa", Sections: "littlesnitch", LSRulesPath: "/tmp/rules.json"})
	if err != nil || code != 0 || !strings.Contains(resLS.TOML, "/usr/local/bin/custom") {
		t.Fatalf("lsrules merge failed: code=%d err=%v", code, err)
	}
	base := f.cmds
	f.cmds = func(n string, a []string) probe.CmdResult {
		if strings.Contains(n+" "+strings.Join(a, " "), "diskutil info /Volumes/Archive") {
			return probe.CmdResult{Stdout: "Mount Point: /Volumes/Archive\nOwners: Enabled\nEncrypted: Yes\n"}
		}
		if strings.Contains(n+" "+strings.Join(a, " "), "mas list") {
			return probe.CmdResult{ExitCode: 1, Err: errors.New("mas down")}
		}
		return base(n, a)
	}
	resTodo, code, err := RunImport(context.Background(), Options{Runner: f, ConfigPath: now, RepoRoot: "/repo", HostTools: hostTools(t), Home: "/Users/noa", Sections: "storage,packages"})
	if err != nil || code != 1 || len(resTodo.TodoRefs) == 0 || len(resTodo.Warnings) == 0 {
		t.Fatalf("todo+warning want exit 1, got code=%d err=%v todo=%v warn=%v", code, err, resTodo.TodoRefs, resTodo.Warnings)
	}
}

// The settings of now give what nobody can read from the Mac, and the Mac corrects what it knows.
// noaSettings hold what no Mac can say.
const noaSettings = `schema_version = 2
[host]
name = "noa-mini"
systems_file = "systems.json"
[storage.internal]
mount = "/"
max_used_pct = 80
[network.tailscale]
tailnet = "example.ts.net"
[root_wall]
libexec_dir = "/l"
log_dir = "/g"
estate_root_bin = "/e"
required_team = "NOATEAM"
[firewall.little_snitch]
[[firewall.little_snitch.required_rules]]
process = "/usr/bin/lab"
direction = "outgoing"
action = "allow"
[[devices]]
id = "lab"
role = "client"
state = "joined"
tailnet = "example.ts.net"
tailscale_name = "lab"
tailscale_ip = "192.0.2.7"
[[devices]]
id = "old"
role = "client"
state = "joined"
tailscale_ip = "192.0.2.8"
[[devices.isolation]]
from = "noa-mini"
to = "far"
expected = "absent"
also_named = ["far-two"]
[fleet]
watchkeeper_url = "https://watch.example"
[things]
ups = "ups@noa"
[backup]
snapshot_helper = "/s"
restic_repo = "/r"
restic_bin = "/b"
[jobs.unmanaged_allowlist]
prefixes = ["com.apple.", "example.noa."]
labels = []
`

func TestImportKeepsWhatOnlyTheSettingsKnow(t *testing.T) {
	const path = "/x/minihost.toml"
	// A job of com.apple. is on this Mac, so that rule stays in the draft.
	f := &fakeRunner{files: map[string][]byte{path: []byte(noaSettings)}, dirs: map[string][]fs.DirEntry{"/Library/LaunchDaemons": {fakeDir{name: "com.apple.update.plist"}}}, cmds: func(n string, a []string) probe.CmdResult {
		if n == brewTSBin && a[2] == "status" {
			return probe.CmdResult{Stdout: `{"Self":{"HostName":"noa-mini","DNSName":"noa-mini.noa-live.ts.net."},"Peer":{"a":{"DNSName":"lab.example.ts.net.","TailscaleIPs":["192.0.2.9"]},"b":{"DNSName":"lab.noa-other.ts.net.","TailscaleIPs":["192.0.2.10"]}}}`}
		}
		return probe.CmdResult{}
	}}
	res, _, err := RunImport(context.Background(), Options{Runner: f, ConfigPath: path, Home: "/Users/noa"})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Parse(res.TOML)
	if err != nil || len(cfg.Devices) != 2 || cfg.Devices[0].TailscaleIP != "192.0.2.9" || cfg.Devices[1].TailscaleIP != "192.0.2.8" || cfg.RootWall.RequiredTeam != "NOATEAM" || len(cfg.Firewall.LittleSnitch.RequiredRules) != 1 || len(cfg.DeviceIsolation) != 1 || len(cfg.DeviceIsolation[0].AlsoNamed) != 1 {
		t.Errorf("%v\n%s", err, res.TOML)
	}
	// What the draft does not hold stands in the file as a comment, and nothing else does.
	head, _, _ := strings.Cut(res.TOML, "schema_version")
	for _, want := range []string{"- [fleet] of", "- [things] of", "- backup.restic_bin of", "prefixes of minihost.toml: example.noa.\n", `tailnet: the settings say "example.ts.net" and the Mac says "noa-live.ts.net"`} {
		if !strings.Contains(head, want) {
			t.Errorf("the draft does not say %q:\n%s", want, head)
		}
	}
	if strings.Contains(head, "also_named") || strings.Contains(head, "storage") || strings.Contains(head, "com.apple") {
		t.Errorf("the draft holds more than it says:\n%s", head)
	}
	if res, _, err := RunImport(context.Background(), Options{Runner: f, ConfigPath: path, Home: "/Users/noa", Sections: "storage"}); err != nil || strings.Contains(res.TOML, "# - [") {
		t.Errorf("a part that nobody asked for is noted: %v\n%s", err, res.TOML)
	}
	f.files[path] = []byte("schema_version = 9")
	if res, code, err := RunImport(context.Background(), Options{Runner: f, ConfigPath: path, Home: "/Users/noa", Sections: "devices"}); err != nil || code != 1 || !strings.Contains(strings.Join(res.Warnings, ""), "cannot be read") || !strings.Contains(res.TOML, "could not be read") {
		t.Errorf("broken settings: %d %v %+v", code, err, res)
	}
	// A file that is there and that nobody may open is no new Mac.
	if res, code, err := RunImport(context.Background(), Options{Runner: &probe.OSRunner{}, ConfigPath: t.TempDir(), Home: "/Users/noa", Sections: "littlesnitch"}); err != nil || code != 1 || !strings.Contains(strings.Join(res.Warnings, ""), "cannot be read") {
		t.Errorf("settings that do not open: %d %v %+v", code, err, res)
	}
}

func TestImport_RenamedJobKeepsItsPlace(t *testing.T) {
	const dir, from, to = "/Library/LaunchDaemons/", "com.noa.host.caddy", "so.console.minihost.caddy"
	folder := t.TempDir()
	if err := os.WriteFile(filepath.Join(folder, jobnames.File), []byte(from+"\t"+to+"\nbroken\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	jobnames.Load(folder)
	defer jobnames.Load(t.TempDir())
	for _, c := range [][2]string{{to, now}, {from, now}, {to, ""}, {from, ""}} { // with the settings of now, and as the first import
		live := c[0]
		f := healthyFake(t, "/repo", "/Users/noa")
		f.files[dir+live+".plist"] = []byte(strings.ReplaceAll(string(f.files[dir+from+".plist"]), from, live))
		f.dirs["/Library/LaunchDaemons"] = []fs.DirEntry{fakeDir{name: live + ".plist"}, fakeDir{name: "com.noa.work.assistant.plist"}}
		res, _, err := RunImport(context.Background(), Options{Runner: f, ConfigPath: c[1], RepoRoot: "/repo", HostTools: hostTools(t), Home: "/Users/noa", Sections: "all"})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(strings.Join(res.Warnings, "\n"), jobnames.File+" is broken in line 2") {
			t.Errorf("import does not say that the job name map is broken: %v", res.Warnings)
		}
		cfg, err := config.Parse(res.TOML)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(cfg.Jobs, func(j config.JobSpec) bool { return j.Label == live })
		if i < 0 {
			t.Fatalf("%s is missing: %+v", live, cfg.Jobs)
		}
		if j := cfg.Jobs[i]; j.Ownership != "managed" || j.SystemID != "net" || j.EstateRootVerb != "caddy-wall" {
			t.Fatalf("%s lost its facts: %+v", live, j)
		}
	}
}

// tailscale serve status takes the services from a map, so their order changes. Under each name stand the addresses of the node.
// A web service and one with Funnel are no "tailnet only" services of kind tcp.
func TestServicesThatImportCannotCarryAreNoted(t *testing.T) {
	f := healthyFake(t, "/repo", "/Users/noa")
	base := f.cmds
	f.cmds = func(n string, a []string) probe.CmdResult {
		if strings.Contains(strings.Join(a, " "), "serve status") {
			return probe.CmdResult{Stdout: "|-- tcp://noa-mini.example:80 (tailnet only)\n|--> tcp://127.0.0.1:980\n\n|-- tcp://noa-mini.example:443 (Funnel on)\n|-- tcp://192.0.2.7:443\n|--> tcp://127.0.0.1:9443\n\nhttps://noa-mini.example:8443 (tailnet only)\n|-- / proxy http://127.0.0.1:3000\n"}
		}
		return base(n, a)
	}
	res, _, err := RunImport(context.Background(), Options{Runner: f, RepoRoot: "/repo", HostTools: hostTools(t), Home: "/Users/noa", Sections: "tailscale"})
	if err != nil || strings.Count(res.TOML, "[[network.tailscale.serve]]") != 1 || !strings.Contains(res.TOML, "listen_port = 80\n") || !strings.Contains(res.TOML, "# - the service on port 443") || !strings.Contains(res.TOML, "# - the web service https://noa-mini.example:8443 ") {
		t.Errorf("%v\n%s", err, res.TOML)
	}
}

// A folder of a user without a number gives no domain, and the file says so.
func TestJobsOfAnUnknownUserHaveNoDomain(t *testing.T) {
	const path, dir = "/x/minihost.toml", "/Users/runner/Library/LaunchAgents"
	f := &fakeRunner{files: map[string][]byte{path: []byte(noaSettings + "[jobs.scopes]\nscan_dirs = [\"" + dir + "\"]\n")}, dirs: map[string][]fs.DirEntry{dir: {fakeDir{name: "lab-job.plist"}}}, stats: map[string]probe.PathStat{"/Users/runner": {Exists: true, IsDir: true}}, cmds: func(string, []string) probe.CmdResult { return probe.CmdResult{} }} // private-data: allow a made-up account
	res, _, err := RunImport(context.Background(), Options{Runner: f, ConfigPath: path, RepoRoot: "/x", Home: "/Users/noa", Sections: "jobs"})
	if err != nil || !strings.Contains(res.TOML, `label = "lab-job"`) || strings.Contains(res.TOML, "gui/") || !strings.Contains(res.TOML, "# - the domain of the jobs of runner:") {
		t.Errorf("%v\n%s", err, res.TOML)
	}
}

func TestEachServiceOfTailscaleKeepsItsTarget(t *testing.T) {
	service := func(port string) string {
		return "|-- tcp://noa-mini.example:" + port + " (tailnet only)\n|-- tcp://192.0.2.7:" + port + "\n|-- tcp://[fd00:115c::80]:" + port + "\n|--> tcp://127.0.0.1:9" + port + "\n" // private-data: allow a made-up private address
	}
	for i := range 100 {
		both := service("80") + "\n" + service("443")
		if i%2 == 1 {
			both = service("443") + "\n" + service("80")
		}
		f := healthyFake(t, "/repo", "/Users/noa")
		base := f.cmds
		f.cmds = func(n string, a []string) probe.CmdResult {
			if strings.Contains(strings.Join(a, " "), "serve status") {
				return probe.CmdResult{Stdout: both}
			}
			return base(n, a)
		}
		res, _, err := RunImport(context.Background(), Options{Runner: f, RepoRoot: "/repo", HostTools: hostTools(t), Home: "/Users/noa", Sections: "tailscale"})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, line := range strings.Split(res.TOML, "\n") {
			if strings.HasPrefix(line, "listen_port") || strings.HasPrefix(line, "target") {
				got = append(got, line)
			}
		}
		if want := `listen_port = 80 target = "tcp://127.0.0.1:980" listen_port = 443 target = "tcp://127.0.0.1:9443"`; strings.Join(got, " ") != want {
			t.Fatalf("run %d: got %q", i, got)
		}
	}
}

// With --section jobs nobody read the users of the Mac, so the settings say who is a tenant.
func TestImportJobsAloneKnowsTheTenant(t *testing.T) {
	const dir = "/Users/runner/Library/LaunchAgents"
	f := healthyFake(t, "/repo", "/Users/noa")
	f.files[now] = bytes.Replace(f.files[now], []byte(`["~/Library/LaunchAgents"`), []byte(`["~/Library/LaunchAgents", "`+dir+`"`), 1)
	f.dirs[dir] = []fs.DirEntry{fakeDir{name: "com.noa.new.plist"}}
	f.files[dir+"/com.noa.new.plist"] = []byte(`<plist><dict><key>Label</key><string>com.noa.new</string></dict></plist>`)
	res, _, err := RunImport(context.Background(), Options{Runner: f, ConfigPath: now, RepoRoot: "/repo", HostTools: hostTools(t), Home: "/Users/noa", Sections: "jobs"})
	if err != nil {
		t.Fatal(err)
	}
	_, job, ok := strings.Cut(res.TOML, `label = "com.noa.new"`)
	job, _, _ = strings.Cut(job, "[[")
	if !ok || !strings.Contains(job, `ownership = "tenant"`) {
		t.Errorf("the job of runner: %v %s", ok, job)
	}
}
