package executor

import (
	"context"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/probe"
)

func TestPreflight_DiskLinksNotRead(t *testing.T) {
	e := newEnv(t)
	base := e.fr.OnRun
	e.fr.OnRun = func(n string, a []string) (probe.CmdResult, bool) {
		if strings.Contains(strings.Join(a, " "), "disk-link-check") {
			return probe.CmdResult{ExitCode: 2}, true
		}
		return base(n, a)
	}
	code, msg := checkHostPreflight(context.Background(), e.fr, e.cfg, e.brewLocks)
	if code != "disk_links_not_read" || !strings.Contains(msg, "disk links not read") {
		t.Fatalf("code=%q msg=%q", code, msg)
	}
}

// The texts for a person when the script found a fault. Each exit code but 0 stops the change.
var diskFaults = []struct {
	out        string
	exit       int
	code, text string
}{
	{"FLAG: Desk box not found (no disk holds volume Projects).\n", 1, "disk_missing", "Desk box Projects volume not found"},
	{"FLAG: Desk box (disk6) links over USB\n", 1, "disk_usb_fallback", "Desk box Projects linked over USB instead of Thunderbolt"},
	{"FLAG: Desk box (disk6) links over SATA\n", 1, "disk_missing", "FLAG: Desk box (disk6) links over SATA"},
	{"", 1, "disk_missing", "disk-link-check exit 1"},
}

func TestPreflight_DiskFaults(t *testing.T) {
	for _, tc := range diskFaults {
		e := newEnv(t)
		e.cfg.HostTools.Say["thunderbolt_disk"], e.cfg.HostTools.Say["thunderbolt_volume"] = "Desk box", "Projects"
		base := e.fr.OnRun
		e.fr.OnRun = func(n string, a []string) (probe.CmdResult, bool) {
			if strings.Contains(strings.Join(a, " "), "disk-link-check") {
				return probe.CmdResult{Stdout: tc.out, ExitCode: tc.exit}, true
			}
			return base(n, a)
		}
		if code, text := checkHostPreflight(context.Background(), e.fr, e.cfg, e.brewLocks); code != tc.code || text != tc.text {
			t.Errorf("%q: got %q %q", tc.out, code, text)
		}
	}
}
