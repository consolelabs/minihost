package fleet

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/probe"
)

const (
	miniLimit        = 25 * time.Second
	miniStatusMax    = 1 << 20 // bytes. probe keeps its answer under half of that
	stdinLimit       = 2 * time.Second
	miniStatusMaxAge = 5 * time.Minute
)

// readMini returns the answer of this Mac, or nil when it gave none in time.
func readMini(ctx context.Context, cfg *config.Config, opts Options) *probe.HostStatus {
	if s := givenStatus(cfg, opts); s != nil {
		return s
	}
	ctx, cancel := context.WithTimeout(ctx, miniLimit)
	defer cancel()
	s, _ := probe.CollectStatus(ctx, cfg, probe.StatusOptions{
		Runner: opts.Runner, ConfigPath: opts.ConfigPath, Home: opts.Home, IncludeStages: true, Now: opts.Now, RunsPath: probe.RunsPath(opts.Home),
	})
	if ctx.Err() != nil || !hasRows(s) {
		return nil
	}
	return s
}

// hasRows is false when the job list itself could not be read. Such an answer would wipe the last good rows.
func hasRows(s *probe.HostStatus) bool {
	return s.Groups != nil && (len(s.Groups) > 0 || len(s.Errors) == 0)
}

// givenStatus is the answer of `minihost status` that the app hands over, or nil when it cannot be used.
func givenStatus(cfg *config.Config, opts Options) *probe.HostStatus {
	if opts.MiniStatus == nil {
		return nil
	}
	got := make(chan []byte, 1)
	go func() {
		b, err := io.ReadAll(io.LimitReader(opts.MiniStatus, miniStatusMax+1))
		if err != nil || len(b) > miniStatusMax {
			b = nil
		}
		got <- b
	}()
	var s probe.HostStatus
	select {
	case b := <-got:
		if json.Unmarshal(b, &s) != nil {
			return nil
		}
	case <-time.After(stdinLimit): // the writer never closed its end
		return nil
	}
	at, err := time.Parse(time.RFC3339, s.CheckedAt)
	age := opts.Now.Sub(at)
	if err != nil || age < 0 || age >= miniStatusMaxAge || s.SchemaVersion != 1 || s.Host != cfg.Host.Name || !hasRows(&s) {
		return nil
	}
	return &s
}

// miniAnswer keeps the part of a status answer that a node file and the fleet answer hold.
func miniAnswer(s *probe.HostStatus, version string) *Answer {
	a := &Answer{CLIVersion: version, Groups: s.Groups}
	if s.Metrics != (probe.SystemMetrics{}) {
		a.Load = &Load{Load1: s.Metrics.Load1, Cores: s.CoreCount}
	}
	for _, d := range s.Disks {
		var pct int
		// Only the start disk has a fill level. The status answer writes it as "61% used".
		if n, _ := fmt.Sscanf(d.Link, "%d%% used", &pct); d.ID == "internal" && n == 1 {
			a.Disks = append(a.Disks, Disk{Mount: d.Volume, UsedPct: pct})
		}
	}
	return a
}
