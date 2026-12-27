package probe

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/consolelabs/minihost/internal/config"
)

// DiskLinks is one run of disk-link-check. NotRead is empty when the script answered.
// A link that was not read says nothing about a disk: never report a wrong bus from it.
type DiskLinks struct {
	Table    map[string][2]string // volume name to bus and link
	Output   string               // stdout and stderr, for the lines with the verdict
	ExitCode int
	NotRead  string // "disk links not read: <reason>"
	NotSetUp bool   // this host has no such script, so nothing was run
}

var diskNotFound = regexp.MustCompile(`(?m)^FLAG: .+ not found\b`)

// NotFound is true when the script misses the disk that needs Thunderbolt.
func (d DiskLinks) NotFound() bool { return diskNotFound.MatchString(d.Output) }

// ThunderboltDisk is the disk that the script judges: its id, and its name for a person. The settings name it with its volume or id
// in thunderbolt_volume. Without that word it is the only disk that needs Thunderbolt. Both are empty when no disk is named.
func ThunderboltDisk(cfg *config.Config) (id, name string) {
	word, found := cfg.Say("thunderbolt_volume", ""), 0
	for _, d := range cfg.Storage.External {
		if word == "" && strings.EqualFold(d.RequiredBus, "Thunderbolt") || word != "" && (d.Volume == word || d.ID == word) {
			found++
			id, name = d.ID, strings.TrimSpace(cfg.Say("thunderbolt_disk", "")+" "+d.Volume)
		}
	}
	if found != 1 {
		return "", ""
	}
	return id, name
}

func needsThunderbolt(cfg *config.Config) bool {
	for _, d := range cfg.Storage.External {
		if strings.EqualFold(d.RequiredBus, "Thunderbolt") {
			return true
		}
	}
	return false
}

// Fault says what is wrong with the disk that the script judges, with an error code. Both are empty when the script found no fault.
// Call it only for an answer that was read.
func (d DiskLinks) Fault(cfg *config.Config) (code, text string) {
	_, name := ThunderboltDisk(cfg)
	if name == "" {
		name = "disk"
	}
	switch {
	case d.NotFound():
		return "disk_missing", name + " volume not found"
	case strings.Contains(d.Output, "links over USB"):
		return "disk_usb_fallback", name + " linked over USB instead of Thunderbolt"
	case d.ExitCode != 0:
		if out := strings.TrimSpace(d.Output); out != "" {
			return "disk_missing", out
		}
		return "disk_missing", fmt.Sprintf("disk-link-check exit %d", d.ExitCode)
	}
	return "", ""
}

// Judged is true when the table says how each disk is linked.
func (d DiskLinks) Judged() bool { return d.NotRead == "" && !d.NotSetUp }

// Link is the cable of a volume. It is empty when nobody could read it, which is not the same as nobody asked.
func (d DiskLinks) Link(volume string) string {
	if d.NotSetUp {
		return "not set up"
	}
	return d.Table[volume][1]
}

// HostDiskLinks asks the script of this host. One that is gone is not read.
func HostDiskLinks(ctx context.Context, run func(context.Context, string, ...string) CmdResult, cfg *config.Config) DiskLinks {
	if gone := cfg.Gone("disk_links"); len(gone) > 0 {
		return DiskLinks{NotRead: "disk links not read: " + gone[0]}
	}
	return ReadDiskLinks(ctx, run, cfg.Tool("disk_links"))
}

// ReadDiskLinks runs disk-link-check, the tool disk_links. Exit 0 and 1 are answers; all else is not read.
func ReadDiskLinks(ctx context.Context, run func(context.Context, string, ...string) CmdResult, script string) DiskLinks {
	if script == "" {
		return DiskLinks{NotSetUp: true}
	}
	res := run(ctx, "/bin/bash", script)
	d := DiskLinks{Table: map[string][2]string{}, Output: res.Stdout + res.Stderr, ExitCode: res.ExitCode}
	reason := ""
	switch {
	case res.Err != nil:
		reason = res.Err.Error()
	case res.ExitCode != 0 && res.ExitCode != 1:
		reason = fmt.Sprintf("disk-link-check exit %d", res.ExitCode)
		if line, _, _ := strings.Cut(strings.TrimSpace(res.Stderr), "\n"); line != "" {
			reason += ": " + line
		}
	default:
		d.Table = parseDiskLinkTable(res.Stdout)
		return d
	}
	d.NotRead = "disk links not read: " + reason
	return d
}
