package importer

import (
	"fmt"
	"slices"
	"strings"

	"github.com/consolelabs/minihost/internal/config"
)

func (d *draft) note(text string) {
	if !slices.Contains(d.notes, text) {
		d.notes = append(d.notes, text)
	}
}

// beats notes a value of the settings that the draft keeps although the Mac says another one.
func (d *draft) beats(what, settings, mac string) {
	if settings != "" && mac != "" && settings != mac {
		d.note(fmt.Sprintf("%s: the settings say %q and the Mac says %q. The draft keeps the settings", what, settings, mac))
	}
}

// head is the start of the file. It says there what a person loses who writes the draft over the settings.
func (d *draft) head() string {
	head := ""
	if d.noPrior || d.priorRaw != nil {
		head = "# A draft. Compare it with minihost.toml, do not write it over that file: import reads it.\n"
	}
	if d.noPrior {
		head += "# minihost.toml is there and could not be read, so what only it knows is missing here.\n"
	}
	if len(d.notes) > 0 {
		head += "# Not in this draft, or not as the Mac says:\n"
	}
	for _, n := range d.notes {
		head += "# - " + strings.ReplaceAll(n, "\n", " ") + "\n"
	}
	return head
}

// noteLost notes each setting of now that has no place in the draft. A part that nobody asked for does not count.
func (d *draft) noteLost(rendered string) {
	raw, err := config.ParseTOML(rendered)
	if err != nil {
		return // RunImport checks the draft itself
	}
	was, is := map[string]bool{}, map[string]bool{}
	settingPaths(d.priorRaw, "", was)
	settingPaths(raw, "", is)
	for _, path := range sortedKeys(was) {
		isTable := was[path]
		parent := path[:max(0, strings.LastIndex(path, "."))]
		if _, ok := is[path]; ok || isTable && !d.wantAll {
			continue
		}
		if _, ok := is[parent]; !ok {
			continue // the part above it is noted
		}
		path = strings.ReplaceAll(path, "[]", "")
		if isTable {
			path = "[" + path + "]"
		}
		d.note(path + " of minihost.toml")
	}
	if d.selected["jobs"] {
		for what, lists := range map[string][2][]string{"prefixes": {d.prior.UnmanagedAllowlist.Prefixes, d.cfg.UnmanagedAllowlist.Prefixes}, "labels": {d.prior.UnmanagedAllowlist.Labels, d.cfg.UnmanagedAllowlist.Labels}} {
			if own := slices.DeleteFunc(slices.Clone(lists[0]), func(s string) bool { return slices.Contains(lists[1], s) }); len(own) > 0 {
				d.note("jobs.unmanaged_allowlist." + what + " of minihost.toml: " + strings.Join(own, ", "))
			}
		}
	}
	slices.Sort(d.notes)
}

// settingPaths collects the path of each setting, and if it is a table. "jobs[]" is each [[jobs]].
func settingPaths(v any, path string, out map[string]bool) {
	switch t := v.(type) {
	case map[string]any:
		out[path] = true
		for k, child := range t {
			settingPaths(child, strings.TrimPrefix(path+"."+k, "."), out)
		}
	case []map[string]any:
		out[path+"[]"] = true
		for _, child := range t {
			settingPaths(child, path+"[]", out)
		}
	case *config.TableArray:
		settingPaths(t.Table, path, out)
		settingPaths(t.Items, path, out)
	default:
		out[path] = false
	}
}
