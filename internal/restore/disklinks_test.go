package restore

import (
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/probe"
)

func TestRestore_DiskLinksNotRead(t *testing.T) {
	h, cfg := newHost(t)
	next := h.f.OnRun
	h.f.OnRun = func(n string, a []string) (probe.CmdResult, bool) {
		if strings.HasSuffix(strings.Join(a, " "), "disk-link-check") {
			return probe.CmdResult{ExitCode: 2}, true
		}
		return next(n, a)
	}
	res, code := h.run(t, cfg, false, "disks", "")
	for _, c := range res.Checks {
		if c.ID == "dsk-projects" && c.Status == StatusFail && strings.Contains(c.Detail, "disk links not read") {
			return
		}
	}
	t.Fatalf("code=%d checks=%+v", code, res.Checks)
}
