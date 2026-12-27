package gate_test

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/noa"
	"github.com/consolelabs/minihost/internal/planner"
	"github.com/consolelabs/minihost/internal/probe"
)

// oneScript runs one script for real, with the runner of Mini Host, and answers nothing to all else.
type oneScript struct{ path string }

func (o oneScript) Run(ctx context.Context, name string, args ...string) probe.CmdResult {
	if len(args) > 0 && args[0] == o.path {
		return (&probe.OSRunner{}).Run(ctx, name, args...)
	}
	return probe.CmdResult{ExitCode: 1}
}
func (oneScript) HTTPGetStatus(context.Context, string) (int, error) { return 0, os.ErrNotExist }
func (oneScript) ReadFile(string) ([]byte, error)                    { return nil, os.ErrNotExist }
func (oneScript) ReadDir(string) ([]fs.DirEntry, error)              { return nil, os.ErrNotExist }
func (oneScript) Stat(string) (probe.PathStat, error)                { return probe.PathStat{}, nil }

// status, plan and doctor hand peer_probe_ip to a script of the host. It does not start with a barred address, and the answer says that nobody was asked.
func TestTheTailnetScriptGetsNoBarredAddress(t *testing.T) {
	cfg, err := config.Load(noa.Dir(t) + "/minihost.toml")
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	script, mark := filepath.Join(home, "tailnet"), filepath.Join(home, "asked")
	if err := os.WriteFile(script, []byte("echo \"$@\" >> "+mark+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg.HostTools.Root, cfg.HostTools.Run["tailnet"], cfg.HostTools.Gone = home, "tailnet", nil
	if cfg.Tool("tailnet") != script {
		t.Fatalf("the script is %s", cfg.Tool("tailnet"))
	}
	r := oneScript{script}
	for verb, run := range map[string]func() (errs []string){
		"status": func() []string {
			rep, _ := probe.CollectStatus(context.Background(), cfg, probe.StatusOptions{Runner: r, Home: home, RepoRoot: home, Now: time.Now()})
			return rep.Errors
		},
		"doctor": func() []string {
			rep, _, _ := probe.CollectDoctor(context.Background(), cfg, probe.DoctorOptions{Runner: r, Home: home, RepoRoot: home, Section: "tailnet", NoSudo: true})
			return rep.Errors
		},
		"plan": func() []string {
			rep, _, _ := planner.BuildPlan(context.Background(), cfg, planner.Options{Runner: r, Home: home, RepoRoot: home, Target: "network", ConfigPath: home + "/minihost.toml"})
			return rep.Errors
		},
	} {
		for ip, isFree := range map[string]bool{"198.51.100.12": true, "203.0.113.7": false, "::ffff:203.0.113.7": false, "work-gateway": false} {
			os.Remove(mark)
			cfg.Network.Tailscale.PeerProbeIP = ip
			errs := strings.Join(run(), "\n")
			_, err := os.Stat(mark)
			if asked := err == nil; asked != isFree || strings.Contains(errs, "tailnet-doctor") == isFree {
				t.Errorf("%s with %s: asked %v, says %q", verb, ip, asked, errs)
			}
		}
	}
}
