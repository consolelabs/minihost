package copyhome

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"maps"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/importer"
	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/things"
	"github.com/consolelabs/minihost/internal/things/home"
	"github.com/consolelabs/minihost/internal/tx"
)

// Options is one call. Own are the settings of this Mac, nil when it has none.
type Options struct {
	Runner           tx.Runner
	Own              *config.Config
	ConfigPath, Home string
	Parts            []string
	Now              time.Time

	// For the new Mac.
	Store                 *tx.Store
	Apply, Undo, SignedIn bool
	VMTarget              string // the name of the guest. It opens nothing by itself
	ProbeTimeout          time.Duration
	Progress              io.Writer
	ApplyJobs             func(context.Context) (int, *tx.HumanGate, string) // a test has its own
}

// LeftOut are the jobs that stay for one reason. They are for the screen and not in the file.
type LeftOut struct {
	Reason string   `json:"reason"`
	Names  []string `json:"names"`
}

// Part is one row of "Take along".
type Part struct {
	Part    string `json:"part"`
	IsTaken bool   `json:"is_taken"`
	Count   int    `json:"count"`
	LeftOut int    `json:"left_out"`
	NotRead string `json:"not_read,omitempty"` // what of it nobody could read
}

// Made is the answer of `copy make`.
type Made struct {
	SchemaVersion int       `json:"schema_version"`
	From          string    `json:"from"`
	Parts         []Part    `json:"parts"`
	LeftOut       []LeftOut `json:"left_out"`
	SavedTo       string    `json:"saved_to,omitempty"`
	Files         Files     `json:"files"`
	Stops         int       `json:"stops"` // how often the new Mac waits for a person
	Text          string    `json:"-"`
}

// Files counts the jobs that go along by the place where their files come from.
type Files struct {
	FromGit    int `json:"from_git"`
	FromBackup int `json:"from_backup"`
}

const (
	ownDisk    = "it uses a disk of this Mac"
	ownAddress = "it uses an address of this Mac"
	ownName    = "it uses the name of this Mac"
	notOurs    = "another program installs it"
	noPlist    = "its file was not read"
	noFile     = "a file that it starts is not on this Mac"
	badSign    = "it has a sign that the file does not take"
)

// ownOnly is the whole rule for what stays on this Mac, in this order. It looks at what a job does, never at its label.
var ownOnly = []string{ownDisk, ownAddress, ownName}

// about says what each part of the file is, for a person who reads it.
var about = map[string]string{
	"tools": "[packages]: programs from Homebrew and from the lists of other installers", "services": "[[services]]: jobs that always run. They have the fields of a job",
	"jobs":  "[[jobs]]: jobs that start at a time or after an event. needs = the files that must be there first. No text of a file is in here",
	"macos": "[host], [system_settings], [[users]]: time zone, sleep, sign-in and accounts", "names": "[network.tailscale]: the private network, without a name or an address of a Mac",
	"web": "[[network.caddy.sites]]: names of the web pages, without their settings",
}

// sections are the parts of the importer behind each part of a file. One run for each, so a warning belongs to its part.
var sections = map[string]string{"self": "host", "tools": "packages", "jobs": "jobs,users", "macos": "system,users", "names": "tailscale", "web": "caddy"}

// collect reads this Mac with the importer. raw has every part in the shape of the file, and mine has the words of each rule of ownOnly.
func collect(ctx context.Context, o Options) (raw map[string]any, notRead map[string]string, mine map[string][]string, err error) {
	raw, notRead = map[string]any{}, map[string]string{}
	miss := func(part, why string) { notRead[part] = strings.TrimPrefix(notRead[part]+"; "+why, "; ") }
	var tools *config.HostTools
	if o.Own != nil {
		tools = o.Own.HostTools
	}
	for _, part := range slices.Sorted(maps.Keys(sections)) {
		res, _, err := importer.RunImport(ctx, importer.Options{Runner: o.Runner, ConfigPath: o.ConfigPath, Home: o.Home, Sections: sections[part], HostTools: tools, Now: o.Now})
		if err != nil {
			return nil, nil, nil, err
		}
		got, err := config.ParseTOML(res.TOML)
		if err != nil {
			return nil, nil, nil, err
		}
		merge(raw, got)
		for _, w := range res.Warnings {
			if !strings.HasPrefix(w, config.NotSetUp) {
				miss(part, w)
			}
		}
	}
	system, host, tailscale := dig(raw, "system_settings"), dig(raw, "host"), dig(raw, "network", "tailscale")
	// The importer writes 0 when pmset gives no answer, and 0 means "never sleep".
	if res := o.Runner.Run(ctx, "/usr/bin/pmset", "-g"); !strings.Contains(res.Stdout, "sleep") {
		delete(system, "power")
		miss("macos", "pmset gave no answer")
	}
	security := dig(system, "security")
	maps.DeleteFunc(security, func(_ string, v any) bool { return v == false }) // also the answer when nobody could read it
	if security["sshd_keys_only"] == nil {
		delete(security, "sshd_key_path")
	}
	for _, dir := range []string{filepath.Join(o.Home, "Library/LaunchAgents"), "/Library/LaunchDaemons"} {
		if _, err := o.Runner.ReadDir(dir); err != nil && !errors.Is(err, fs.ErrNotExist) {
			miss("jobs", dir+" was not read")
		}
	}
	if len(tables(raw["users"])) == 0 {
		miss("macos", "the users were not read")
	}
	if str(tailscale["tailnet"]) == "" {
		miss("names", "the network of Tailscale is not known")
	}
	if o.Own != nil && o.Own.Things.Caddyfile != "" {
		delete(notRead, "web") // the importer looks for another file
		o.sites(ctx, raw, miss)
	} else if o.Own.Path("caddyfile") == "" {
		miss("web", "no Caddyfile is named in the settings")
	}
	notRead["services"] = notRead["jobs"]

	mine = map[string][]string{ownDisk: {"/Volumes/"}, ownAddress: {str(host["lan_ip"])}, ownName: {str(host["name"]), str(host["local_hostname"])}}
	for _, n := range tables(tailscale["nodes"]) {
		mine[ownAddress], mine[ownName] = append(mine[ownAddress], str(n["expected_ip"])), append(mine[ownName], str(n["name"]))
	}
	if o.Own != nil {
		for _, link := range o.Own.Storage.Symlinks {
			if strings.HasPrefix(link.Target, "/Volumes/") {
				mine[ownDisk] = append(mine[ownDisk], probe.ExpandPath(link.Path, o.Home), link.Path)
			}
		}
	}
	return raw, notRead, mine, nil
}

// sites are the web addresses as the page Network reads them.
func (o Options) sites(ctx context.Context, raw map[string]any, miss func(part, why string)) {
	res, err := home.Reader("ports", o.Own.Things, o.Home).Read(ctx, things.Env{Run: o.Runner.Run, File: o.Runner.ReadFile, Now: time.Now, Home: o.Home})
	if err != nil {
		miss("web", "the web addresses were not read")
	}
	sites := []map[string]any{}
	for _, t := range res.Things {
		if t.Kind == "site" {
			sites = append(sites, map[string]any{"host": t.Name})
		}
	}
	for _, g := range res.Gaps {
		if strings.Contains(g.What, "Caddyfile") || o.Own.Things.Cloudflared != "" && strings.Contains(g.What, "tunnel") {
			miss("web", g.What+": "+g.Why)
		}
	}
	merge(raw, map[string]any{"network": map[string]any{"caddy": map[string]any{"sites": sites}}})
}

func str(v any) string { s, _ := v.(string); return s }

func tables(v any) []map[string]any {
	if both, ok := v.(*config.TableArray); ok {
		return both.Items
	}
	t, _ := v.([]map[string]any)
	return t
}

func merge(into, from map[string]any) {
	for k, v := range from {
		if more, ok := v.(map[string]any); ok && dig(into, k) != nil {
			merge(dig(into, k), more)
		} else {
			into[k] = v
		}
	}
}

// plist reads the file that launchd has for a job.
func (o Options) plist(job map[string]any) []byte {
	dirs := []string{"/Library/LaunchDaemons"}
	if job["domain"] != "system" {
		dirs = []string{filepath.Join(o.Home, "Library/LaunchAgents"), "/Library/LaunchAgents", filepath.Join("/Users", str(job["user"]), "Library/LaunchAgents")}
	}
	for _, dir := range dirs {
		if b, err := o.Runner.ReadFile(filepath.Join(dir, str(job["label"])+".plist")); err == nil {
			return b
		}
	}
	return nil
}

// stays gives the reason why a job belongs to this Mac only, empty when it can go along.
func stays(job map[string]any, plist []byte, mine map[string][]string) string {
	if job["ownership"] == "tenant" {
		return notOurs
	}
	words, ok := plistTexts(plist)
	if !ok {
		return noPlist
	}
	for _, reason := range ownOnly {
		for _, mark := range mine[reason] {
			if mark == "" {
				continue
			}
			end := `($|[^A-Za-z0-9-])` // a whole word: 192.0.2.1 is not in 192.0.2.10
			if strings.HasSuffix(mark, "/") {
				end = ""
			}
			if slices.ContainsFunc(words, regexp.MustCompile(`(?i)(^|[^A-Za-z0-9-])`+regexp.QuoteMeta(mark)+end).MatchString) {
				return reason
			}
		}
	}
	return ""
}

var labelRe, textRe = regexp.MustCompile(`(?s)<key>Label</key>\s*<string>.*?</string>`), regexp.MustCompile(`(?s)<string>(.*?)</string>`)

// plistTexts are the texts of a job file without its label. ok is false when it is no readable plist. No text leaves this package.
func plistTexts(data []byte) (words []string, ok bool) {
	for _, m := range textRe.FindAllStringSubmatch(labelRe.ReplaceAllString(string(data), ""), -1) {
		words = append(words, html.UnescapeString(m[1]))
	}
	return words, bytes.Contains(data, []byte("<dict>")) && bytes.Contains(data, []byte("</plist>"))
}

// keep takes the fields of one part that a file may hold. drop gets the name of each entry with a sign that is not allowed.
func keep(v any, at, part string, drop func(string)) any {
	if f, ok := fields[at]; ok {
		if f.part != part {
			return nil
		}
		if all, isList := v.([]any); isList {
			good := []any{}
			for _, one := range all {
				if f.ok([]any{one}) {
					good = append(good, one)
				} else {
					drop(fmt.Sprint(one))
				}
			}
			v = good
		}
		if f.ok(v) {
			return v
		}
		return nil
	}
	switch t := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, one := range t {
			if got := keep(one, strings.TrimPrefix(at+"."+k, "."), part, drop); count(got) > 0 {
				out[k] = got
			}
		}
		return out
	case []map[string]any:
		out := []map[string]any{}
		for _, one := range t {
			known := maps.Clone(one)
			maps.DeleteFunc(known, func(k string, v any) bool {
				f, ok := fields[at+"[]."+k]
				return !ok || f.part != part || v == ""
			})
			if len(known) == 0 {
				continue
			}
			// Half an entry is worse than none.
			if check(known, at+"[]", map[string]bool{}) != nil || !ownPlist(known) {
				drop(str(one["label"]) + str(one["name"]) + str(one["host"]))
				continue
			}
			out = append(out, known)
		}
		return out
	}
	return nil
}

// Make reads this Mac and gives the text of the file. It writes nothing.
func Make(ctx context.Context, o Options) (*Made, error) {
	raw, notRead, mine, err := collect(ctx, o)
	if err != nil {
		return nil, err
	}
	if mine[ownAddress][0] == "" {
		for _, part := range []string{"services", "jobs"} {
			notRead[part] = strings.TrimPrefix(notRead[part]+"; the address of this Mac was not read, so one that uses it may be in the file", "; ")
		}
	}
	made := &Made{SchemaVersion: 1, From: cmp.Or(str(dig(raw, "host")["local_hostname"]), str(dig(raw, "host")["name"])), Parts: []Part{}, LeftOut: []LeftOut{}}
	body, left, taken, unread := map[string]any{}, map[string][]string{}, []any{}, []any{}
	for _, part := range o.Parts {
		taken = append(taken, part) // Read refuses one that does not exist
	}
	jobs, tools := tables(raw["jobs"]), append(texts(dig(raw, "packages")["brew_casks"]), texts(dig(raw, "packages")["mas_apps"])...)
	if both, ok := raw["jobs"].(*config.TableArray); ok { // the importer keeps the jobs of an app in a list of names
		for _, name := range texts(dig(both.Table, "unmanaged_allowlist")["labels"]) {
			jobs = append(jobs, map[string]any{"label": name, "ownership": "tenant"})
		}
	}
	for _, part := range AllParts {
		p := Part{Part: part, IsTaken: slices.Contains(o.Parts, part), NotRead: notRead[part]}
		leave := func(reason, name string) {
			p.LeftOut++
			if p.IsTaken {
				left[reason] = append(left[reason], name)
			}
		}
		delete(raw, "jobs")
		if part == "services" || part == "jobs" {
			raw[part] = slices.DeleteFunc(slices.Clone(jobs), func(j map[string]any) bool {
				file := o.plist(j)
				if (probe.ReadPlistMeta(file).StartMode() == "always_on") != (part == "services") {
					return true
				}
				reason := stays(j, file, mine)
				runs, isGone := o.runs(str(j["label"]), file)
				if reason == "" && o.broughtByAnother(str(j["label"]), file, runs, tools) {
					reason = notOurs
				}
				if reason == "" && isGone {
					reason = noFile
				}
				if reason != "" {
					leave(reason, str(j["label"]))
					return true
				}
				isInGit := false
				if j["needs"], isInGit = o.needs(ctx, str(j["plist_source"]), runs); p.IsTaken && isInGit {
					made.Files.FromGit++
				} else if p.IsTaken {
					made.Files.FromBackup++
				}
				return false
			})
		}
		got, _ := keep(raw, "", part, func(name string) { leave(badSign, name) }).(map[string]any)
		p.Count = count(got)
		if p.IsTaken {
			merge(body, got)
			if p.NotRead != "" {
				unread = append(unread, part)
			}
		}
		made.Parts = append(made.Parts, p)
	}
	head := map[string]any{"format": int64(Format), "from": made.From, "date": o.Now.Format(time.DateOnly), "parts": taken, "not_read": unread}
	if o.Own != nil {
		for _, d := range o.Own.Storage.External {
			if strings.HasPrefix(o.Own.Backup.ResticRepo, "/Volumes/"+d.Volume+"/") {
				head["backup_disks"] = []any{d.Volume}
			}
		}
	}
	body["copy"] = head
	for _, reason := range slices.Sorted(maps.Keys(left)) {
		made.LeftOut = append(made.LeftOut, LeftOut{reason, slices.Sorted(slices.Values(left[reason]))})
	}
	made.Text = "# Mini Host: what another Mac needs to become like this one. No password, no key and no file of yours is in it.\n# [copy]: where this file comes from, and what nobody could read there\n"
	for _, part := range AllParts {
		if slices.Contains(o.Parts, part) {
			made.Text += "# " + about[part] + "\n"
		}
	}
	made.Text += render(body)
	doc, err := Read(made.Text) // the same checks as on the new Mac, the secret scan first
	if err == nil {
		made.Stops = doc.stops()
	}
	return made, err
}

// count is the number of single things below v.
func count(v any) (n int) {
	switch t := v.(type) {
	case nil:
		return 0
	case map[string]any:
		for _, one := range t {
			n += count(one)
		}
		return n
	case []map[string]any, []any:
		return reflect.ValueOf(t).Len()
	}
	return 1
}

// Print says what goes along, what stays and why.
func (m *Made) Print(w io.Writer) {
	for _, p := range m.Parts {
		n := fmt.Sprint(p.Count)
		if p.NotRead != "" {
			n = fmt.Sprintf("Not read in full (%d found): %s", p.Count, p.NotRead)
		}
		fmt.Fprintf(w, "%-4s %-9s %s\n", map[bool]string{true: "yes", false: "no"}[p.IsTaken], p.Part, n)
	}
	for _, l := range m.LeftOut {
		fmt.Fprintf(w, "stays here, %s: %s\n", l.Reason, strings.Join(l.Names, ", "))
	}
	fmt.Fprintf(w, "the files of the jobs are not in it: %d come from a git repo, %d from your backup (nobody looked into the backup)\n", m.Files.FromGit, m.Files.FromBackup)
	fmt.Fprintln(w, "never in the file: passwords, keys and your own files\n"+cmp.Or(strings.TrimSuffix("saved to "+m.SavedTo, "saved to "), "nothing was written: add --out FILE.minihost"))
}
