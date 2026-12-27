package upgrade

import (
	"context"
	"strings"
	"testing"
)

func TestPreflight_DiskLinksNotRead(t *testing.T) {
	r := newFakeReader()
	r.diskLink, r.diskLinkExit = "", 2
	pf := runPreflight(context.Background(), r, nil, testConfig(t), "/repo", &CheckReport{}, nil, false)
	if pf.OK || pf.RefusalCode != "disk_links_not_read" {
		t.Fatalf("%+v", pf)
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
		cfg, r := testConfig(t), newFakeReader()
		cfg.HostTools.Say["thunderbolt_disk"], cfg.HostTools.Say["thunderbolt_volume"] = "Desk box", "Projects"
		r.diskLink, r.diskLinkExit = tc.out, tc.exit
		pf := runPreflight(context.Background(), r, nil, cfg, "/repo", &CheckReport{}, nil, false)
		if pf.OK || pf.DisksOK || pf.RefusalCode != tc.code || strings.Join(pf.Reasons, ";") != tc.text {
			t.Errorf("%q: %+v", tc.out, pf)
		}
	}
}
