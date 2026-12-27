package topology

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/probe"
)

// networkQuality writes the time of this Mac without its zone.
func TestSpeedTestTimeIsOfTheLocalZone(t *testing.T) {
	zone := time.Local
	time.Local = time.FixedZone("home", 7*3600)
	t.Cleanup(func() { time.Local = zone })
	now := time.Date(2026, 12, 24, 16, 58, 0, 0, time.UTC)
	for end, want := range map[string]string{
		"2026-12-24 23:57:25.163": "2026-12-24T16:57:25Z false",
		"2026-12-24 23:57:25":     "2026-12-24T16:57:25Z false",
		"2026-12-21 23:57:25.163": "2026-12-21T16:57:25Z true",
		"2026-12-24T16:57:25Z":    "2026-12-24T16:57:25Z false",
		"yesterday":               "yesterday true",
	} {
		sp, ok := parseNetworkQuality([]byte(`{"dl_throughput":4e8,"end_date":"`+end+`"}`), now, true, "cached_6h")
		if got := fmt.Sprintf("%s %v", sp.CachedAt, sp.Stale); !ok || got != want {
			t.Errorf("%s: got %q, want %q", end, got, want)
		}
	}
}

// A disk of Time Machine fills on purpose, so its own level is no news. An old backup is.
func TestDisksSayWhenTheyAreTooFull(t *testing.T) {
	now := time.Date(2026, 12, 21, 8, 45, 0, 0, time.UTC)
	backup := func(age time.Duration) probe.CmdResult {
		return probe.CmdResult{Stdout: "/Volumes/.timemachine/A/" + now.Add(-age).In(time.Local).Format("2006-01-02-150405") + ".backup\n"}
	}
	good := probe.CmdResult{Stdout: "Name          : TimeMachine\nKind          : Local\nMount Point   : /Volumes/TimeMachine\nID            : A\n"}
	for name, tc := range map[string]struct {
		disks, last probe.CmdResult
		own         int // max_used_pct of the settings
		want        string
	}{
		"backs up":                   {good, backup(time.Hour), 0, "98 "},
		"the settings have a target": {good, backup(time.Hour), 90, "90 "},
		"an old backup":              {good, backup(100 * time.Hour), 0, "98 The last backup is 4 days old"},
		"nobody may see the backup":  {good, probe.CmdResult{ExitCode: 1, Stderr: "tmutil: latestbackup requires Full Disk Access"}, 0, "98 "},
		"no Time Machine here":       {probe.CmdResult{Stderr: "No destinations configured."}, probe.CmdResult{}, 0, "80 "},
		"tmutil is silent":           {probe.CmdResult{ExitCode: 1}, probe.CmdResult{}, 0, "98 "}, // quota_gb in the settings names the disk
	} {
		cfg := testCfg(t)
		for i := range cfg.Storage.External {
			if cfg.Storage.External[i].Volume == "TimeMachine" {
				cfg.Storage.External[i].MaxUsedPct = tc.own
			}
		}
		cfg.Storage.Internal.MaxUsedPct = 85
		f := healthyFake(t, "/repo", "/home/user", "/state")
		base := f.cmds
		f.cmds = func(n string, a []string) probe.CmdResult {
			switch strings.Join(a, " ") {
			case "destinationinfo":
				return tc.disks
			case "latestbackup":
				return tc.last
			}
			return base(n, a)
		}
		rep, _, _ := CollectTopology(context.Background(), cfg, Options{Runner: f, RepoRoot: "/repo", Home: "/home/user", StateDir: "/state", Now: now})
		for _, d := range rep.Disks {
			want := map[string]string{"/": "85 ", "TimeMachine": tc.want}[d.Volume]
			if got := fmt.Sprintf("%d %s", d.MaxUsedPct, d.BackupLate); got != probe.DefStr(want, "80 ") {
				t.Errorf("%s: %s: got %q, want %q", name, d.Volume, got, want)
			}
		}
	}
}
