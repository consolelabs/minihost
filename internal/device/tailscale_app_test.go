package device

import (
	"context"
	"io/fs"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/testenv"
)

func TestTheTailscaleAppIsAskedAsACommandLine(t *testing.T) {
	if res := runWithProcessGroup(context.Background(), nil, testenv.TailscaleApp(t), "set", "--accept-routes=false"); res.Err != nil || !strings.HasPrefix(res.Stdout, "asked\n") {
		t.Errorf("err %v, answer %q", res.Err, res.Stdout)
	}
}

type saysApp string

func (s saysApp) Run(_ context.Context, name string, _ ...string) probe.CmdResult {
	if name == appTailscaleBin {
		return probe.CmdResult{Stdout: string(s)}
	}
	return probe.CmdResult{Stdout: `{"Peer":{}}`}
}
func (saysApp) HTTPGetStatus(context.Context, string) (int, error) { return 0, fs.ErrNotExist }
func (saysApp) ReadFile(string) ([]byte, error)                    { return nil, fs.ErrNotExist }
func (saysApp) ReadDir(string) ([]fs.DirEntry, error)              { return nil, fs.ErrNotExist }
func (saysApp) Stat(string) (probe.PathStat, error)                { return probe.PathStat{}, nil }

// A machine that joined again leaves an entry with an ended key behind. That one counts only alone: device remove must still see it.
func TestALiveEntryWinsOverAnExpiredOne(t *testing.T) {
	const (
		old = `"a":{"DNSName":"build-mini.noa-other.ts.net.","TailscaleIPs":["198.51.100.90"],"Expired":true}`
		up  = `"b":{"DNSName":"build-mini.work-team.ts.net.","TailscaleIPs":["198.51.100.20"],"Online":true}`
	)
	for range 20 { // the order of a Go map is not fixed
		if found, online, ip := probeTailscalePeer(context.Background(), saysApp(`{"Peer":{`+old+`,`+up+`}}`), "", "build-mini", ""); !found || !online || ip != "198.51.100.20" {
			t.Fatalf("both: found %v, online %v, %s", found, online, ip)
		}
	}
	if found, online, ip := probeTailscalePeer(context.Background(), saysApp(`{"Peer":{`+old+`}}`), "", "build-mini", ""); !found || online || ip != "198.51.100.90" {
		t.Errorf("only the old one: found %v, online %v, %s", found, online, ip)
	}
}
