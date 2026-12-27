// Package copyhome carries a home to another Mac in one readable file. The importer makes it and restore uses it, so this package holds only
// the format, the rule for what belongs to one Mac alone, and the words for a person. A file is data from outside: nothing in it is ever run.
package copyhome

import (
	"errors"
	"fmt"
	"maps"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/consolelabs/minihost/internal/config"
)

const (
	Format  = 1         // the number in the head of a file. A file with another number is refused
	MaxFile = 128 << 10 // a home with hundreds of jobs has about a third of it
)

var (
	AllParts     = []string{"tools", "services", "jobs", "macos", "names", "web"}
	DefaultParts = AllParts[:5]
)

// Head says where a file comes from.
type Head struct {
	From, Date  string
	Parts       []string
	NotRead     []string // parts that the other Mac could not read in full
	BackupDisks []string
}

// Doc is a file that passed every check. body has the shape of minihost.toml, and services stand beside jobs.
type Doc struct {
	Head
	body map[string]any
}

type field struct {
	part string
	ok   func(any) bool
}

func text(pattern string) func(any) bool {
	re := regexp.MustCompile(`^(?:` + pattern + `)$`)
	return func(v any) bool { s, ok := v.(string); return ok && len(s) <= 600 && re.MatchString(s) }
}

func list(pattern string) func(any) bool {
	one := text(pattern)
	bad := func(v any) bool { return !one(v) }
	return func(v any) bool { all, ok := v.([]any); return ok && !slices.ContainsFunc(all, bad) }
}

func number(low, high int64) func(any) bool {
	return func(v any) bool { n, ok := v.(int64); return ok && n >= low && n <= high }
}

func isFlag(v any) bool { _, ok := v.(bool); return ok }

const (
	word    = `[A-Za-z0-9][A-Za-z0-9@+._-]*`
	account = `[a-z_][a-z0-9_-]{0,30}`
	label   = `[A-Za-z0-9][A-Za-z0-9._-]*`
	file    = `(~/|/)?[A-Za-z0-9._@+-]+(/[A-Za-z0-9._@+-][A-Za-z0-9 ._@+-]*)*`
	volume  = `[\pL\pN][\pL\pN _-]*`
)

// fields is all that a file may hold. What is not in this list is refused when a file is read, and never written.
var fields = map[string]field{
	"copy.format": {"", number(Format, Format)}, "copy.from": {"", text(`[\pL\pN][\pL\pN ._'-]*`)}, "copy.date": {"", text(`\d{4}-\d{2}-\d{2}`)},
	"copy.parts": {"", list(strings.Join(AllParts, "|"))}, "copy.not_read": {"", list(strings.Join(AllParts, "|"))}, "copy.backup_disks": {"", list(volume)},

	"packages.brew_taps": {"tools", list(word + "/" + word)}, "packages.brew_formulae": {"tools", list(`(` + word + `/){0,2}` + word)},
	"packages.brew_casks": {"tools", list(`(` + word + `/){0,2}` + word)}, "packages.mas_apps": {"tools", list(`[\pL\pN][\pL\pN .,:&+()-]*=[0-9]+`)},
	"packages.uv_tools": {"tools", list(word)}, "packages.cargo_crates": {"tools", list(word)}, "packages.npm_globals": {"tools", list(`(@` + word + `/)?` + word)},

	"host.timezone":               {"macos", text(`[A-Za-z][A-Za-z0-9_+-]*(/[A-Za-z0-9_+-]+)*`)},
	"system_settings.power.sleep": {"macos", number(0, 1440)}, "system_settings.power.disksleep": {"macos", number(0, 1440)},
	"system_settings.power.powernap": {"macos", number(0, 1)}, "system_settings.power.autorestart": {"macos", number(0, 1)},
	"system_settings.security.autologin_user": {"macos", text(account)}, "system_settings.security.softwareupdate_auto_os": {"macos", isFlag},
	"system_settings.security.sshd_keys_only": {"macos", isFlag}, "system_settings.security.sshd_key_path": {"macos", text(`~/\.ssh/` + word)},
	"users[].name": {"macos", text(account)}, "users[].uid": {"macos", number(501, 599)}, "users[].role": {"macos", text(`operator|tenant`)},
	"users[].group": {"macos", text(account)}, "users[].gid": {"macos", number(20, 599)}, "users[].hidden": {"macos", isFlag},

	"network.tailscale.tailnet": {"names", text(`[A-Za-z0-9][A-Za-z0-9.-]*`)},

	"network.caddy.sites[].host": {"web", text(`(https?://)?[*A-Za-z0-9][A-Za-z0-9.-]*(:[0-9]+)?`)},
}

func init() {
	for _, part := range []string{"services", "jobs"} { // one shape: a service is a job that always runs
		for name, ok := range map[string]func(any) bool{
			"label": text(label), "domain": text(`system|gui/[0-9]{1,5}`), "user": text(account), "ownership": text("managed"), "system_id": text(label),
			"packaging": text(`direct|app-starter|stage`), "plist_source": text(`(~/|/)?[A-Za-z0-9._-]+(/[A-Za-z0-9 ._-]+)*\.plist`), "active_guard": isFlag,
			"needs": list(file + ` from (Homebrew|your backup|https://[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+/[A-Za-z0-9._/-]+, ` + file + `)`),
		} {
			fields[part+"[]."+name] = field{part, ok}
		}
	}
}

// Read takes a file apart and refuses it as a whole when one thing in it is not in the list of fields.
func Read(src string) (*Doc, error) {
	if len(src) > MaxFile {
		return nil, fmt.Errorf("the file is larger than %d KB, so it is no file of Mini Host", MaxFile>>10)
	}
	// Both say the line at most, and never the text.
	if err := config.ScanSecretsString(src); err != nil {
		return nil, fmt.Errorf("stopped, a secret may be in the file: %w", err)
	}
	if strings.Contains(src, "op://") {
		return nil, errors.New("stopped, the file names a place in 1Password, and no secret and no such place belongs in it")
	}
	root, err := config.ParseTOML(src)
	if err != nil {
		return nil, fmt.Errorf("the file cannot be read: %q", err.Error())
	}
	head := dig(root, "copy")
	if head["format"] != int64(Format) {
		return nil, fmt.Errorf("this Mini Host reads only files with [copy] and format = %d, and this one has %.20q", Format, fmt.Sprint(head["format"]))
	}
	d := &Doc{body: root}
	used := map[string]bool{}
	if err := check(root, "", used); err != nil {
		return nil, err
	}
	d.From, d.Date = str(head["from"]), str(head["date"])
	d.Parts, d.NotRead, d.BackupDisks = texts(head["parts"]), texts(head["not_read"]), texts(head["backup_disks"])
	if d.From == "" || d.Date == "" || len(d.Parts) == 0 {
		return nil, errors.New("the head [copy] needs from, date and parts")
	}
	for _, part := range slices.Sorted(maps.Keys(used)) {
		if part != "" && !slices.Contains(d.Parts, part) {
			return nil, fmt.Errorf("the file holds the part %q, and its head does not say so", part)
		}
	}
	for _, j := range d.jobs() {
		if !ownPlist(j) {
			return nil, fmt.Errorf("the job %q has a file in a place that is not its own", j["label"])
		}
	}
	_, err = d.Config(nil)
	return d, err
}

func check(v any, at string, used map[string]bool) error {
	if f, ok := fields[at]; ok {
		used[f.part] = true
		if !f.ok(v) {
			return fmt.Errorf("the value of %s is not allowed", at)
		}
		return nil
	}
	switch t := v.(type) {
	case map[string]any:
		for _, k := range slices.Sorted(maps.Keys(t)) {
			if err := check(t[k], strings.TrimPrefix(at+"."+k, "."), used); err != nil {
				return err
			}
		}
		if len(t) > 0 {
			return nil
		}
	case []map[string]any:
		for _, one := range t {
			if err := check(one, at+"[]", used); err != nil {
				return err
			}
		}
		return nil
	}
	return fmt.Errorf("the file has a field that this Mini Host does not know: %.80q", at)
}

// ownPlist: the file of a job stands in the repo of the home, or where launchd looks for this very job. No path goes up.
func ownPlist(job map[string]any) bool {
	for _, need := range texts(job["needs"]) {
		if slices.Contains(strings.FieldsFunc(need, func(c rune) bool { return c == '/' || c == ' ' }), "..") {
			return false
		}
	}
	src, name := str(job["plist_source"]), str(job["label"])+".plist"
	if src == "" || !strings.HasPrefix(src, "/") && !strings.HasPrefix(src, "~/") && filepath.IsLocal(src) && path.Clean(src) == src {
		return true
	}
	return slices.Contains([]string{"~/Library/LaunchAgents/" + name, "/Library/LaunchAgents/" + name, "/Library/LaunchDaemons/" + name}, src)
}

func texts(v any) []string {
	out := []string{}
	all, _ := v.([]any)
	for _, one := range all {
		out = append(out, str(one))
	}
	return out
}

func (d *Doc) jobs() []map[string]any {
	services, _ := d.body["services"].([]map[string]any)
	jobs, _ := d.body["jobs"].([]map[string]any)
	return slices.Concat(services, jobs)
}

// Config is the file as the settings of a Mac, through every check of minihost.toml. What a file may not say stands here with a harmless value,
// or comes from own, the settings of this Mac: its scripts and its programs of root. own is nil on a Mac without settings.
func (d *Doc) Config(own *config.Config) (*config.Config, error) {
	all := maps.Clone(d.body)
	for _, name := range []string{"copy", "services", "jobs"} {
		delete(all, name)
	}
	if jobs := d.jobs(); len(jobs) > 0 {
		for i, j := range jobs {
			jobs[i] = maps.Clone(j)
			delete(jobs[i], "needs") // minihost.toml has no such line
		}
		all["jobs"] = jobs
	}
	host := map[string]any{"name": "new-mac", "systems_file": "systems.json", "filevault": true} // true: restore does not ask to turn it off
	maps.Copy(host, dig(all, "host"))
	all["host"], all["schema_version"] = host, int64(2)
	disks := []map[string]any{}
	for _, name := range d.BackupDisks {
		disks = append(disks, map[string]any{"id": name, "volume": name, "mount": "/Volumes/" + name, "required_bus": "any"})
	}
	all["storage"] = map[string]any{"internal": map[string]any{"mount": "/", "max_used_pct": int64(80)}, "external": disks}
	all["root_wall"] = map[string]any{"libexec_dir": "/usr/local/libexec/mini-root", "log_dir": "/var/log/mini-root", "estate_root_bin": "/usr/local/libexec/estate-root", "required_team": "TODO"}
	cfg, err := config.Parse(render(all))
	if err != nil {
		return nil, fmt.Errorf("the file does not pass the checks of minihost.toml: %q", err.Error())
	}
	if ts := &cfg.Network.Tailscale; ts.Tailnet != "" {
		ts.Nodes = slices.Grow(ts.Nodes, 1)[:1]
		// Nobody knows the new address before the sign-in. Each address of Tailscale starts like this.
		ts.Nodes[0].Name, ts.Nodes[0].Kind, ts.Nodes[0].ExpectedIP = "this Mac", "app", "100."
	}
	if own != nil {
		cfg.HostTools, cfg.RootWall, cfg.App, cfg.DeviceIsolation, cfg.UnmanagedAllowlist = own.HostTools, own.RootWall, own.App, own.DeviceIsolation, own.UnmanagedAllowlist
	}
	return cfg, nil
}

func dig(v any, keys ...string) map[string]any {
	for _, k := range keys {
		m, _ := v.(map[string]any)
		v = m[k]
	}
	m, _ := v.(map[string]any)
	return m
}

// render writes tables as TOML, always in the same order.
func render(root map[string]any) string {
	var b strings.Builder
	renderOne(&b, "", "", root)
	return b.String()
}

func renderOne(b *strings.Builder, at, key string, v any) {
	switch t := v.(type) {
	case map[string]any:
		isTable := func(k string) bool { _, many := t[k].([]map[string]any); return many || dig(t, k) != nil }
		keys := slices.Sorted(maps.Keys(t))
		if at != "" && slices.ContainsFunc(keys, func(k string) bool { return !isTable(k) }) {
			fmt.Fprintf(b, "\n[%s]\n", at)
		}
		for _, wantTable := range []bool{false, true} { // TOML wants the plain values first
			for _, k := range keys {
				if isTable(k) != wantTable {
					continue
				}
				if wantTable {
					renderOne(b, strings.TrimPrefix(at+"."+k, "."), k, t[k])
				} else {
					renderOne(b, at, k, t[k])
				}
			}
		}
	case []map[string]any:
		for _, one := range t { // the tables of a file have no table inside
			fmt.Fprintf(b, "\n[[%s]]\n", at)
			for _, k := range slices.Sorted(maps.Keys(one)) {
				renderOne(b, at, k, one[k])
			}
		}
	case []any:
		words := []string{}
		for _, one := range t {
			words = append(words, strconv.Quote(str(one)))
		}
		fmt.Fprintf(b, "%s = [%s]\n", key, strings.Join(words, ", "))
	case string:
		fmt.Fprintf(b, "%s = %q\n", key, t)
	default:
		fmt.Fprintf(b, "%s = %v\n", key, t)
	}
}
