package importer

import (
	"context"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/probe"
	_ "github.com/consolelabs/minihost/internal/testenv"
)

func TestImport_DiskLinksNotRead(t *testing.T) {
	f := healthyFake(t, "/repo", "/Users/noa")
	base := f.cmds
	f.cmds = func(n string, a []string) probe.CmdResult {
		if strings.Contains(strings.Join(a, " "), "disk-link-check") {
			return probe.CmdResult{ExitCode: 2}
		}
		return base(n, a)
	}
	res, _, err := RunImport(context.Background(), Options{Runner: f, RepoRoot: "/repo", HostTools: hostTools(t), Home: "/Users/noa", Sections: "storage"})
	if err != nil || !strings.Contains(strings.Join(res.Warnings, ";"), "disk links not read") {
		t.Fatalf("err=%v res=%+v", err, res)
	}
}
