package planner

import (
	"context"
	"io/fs"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/noa"
	"github.com/consolelabs/minihost/internal/probe"
)

func TestRootWallTexts(t *testing.T) {
	r := newFake()
	cfg := &config.Config{}
	cfg.RootWall.LibexecDir, cfg.RootWall.LogDir, cfg.RootWall.EstateRootBin = "/usr/local/libexec/noa's", "/var/log/noa", "/usr/local/libexec/noa-root"
	r.stats[cfg.RootWall.LibexecDir] = probe.PathStat{Exists: true, IsDir: true, Mode: 0o777, UID: 501}
	r.stats[cfg.RootWall.LogDir] = probe.PathStat{Exists: true, IsSymlink: true, Mode: 0o755}
	hints := func() string {
		var out []string
		planRootWall(r, cfg, func(s PlanStep) { out = append(out, s.CommandHint) })
		return strings.Join(out, "\n")
	}
	want := `sudo chown root:wheel '/usr/local/libexec/noa'\''s' && sudo chmod go-w '/usr/local/libexec/noa'\''s'
Put the real file or folder in place of the link /var/log/noa, owned by root:wheel and not writable by others
Put the root helper of this Mac at /usr/local/libexec/noa-root, owned by root:wheel with mode 0755. Until then Mini Host changes nothing that needs root`
	if got := hints(); got != want {
		t.Errorf("without texts: got\n%s\nwant\n%s", got, want)
	}
	// A name in the folder that would run a line of its own when it is pasted.
	bad := "x\x15id\n"
	r.dirs = map[string][]fs.DirEntry{cfg.RootWall.LibexecDir: {fakeDir{name: bad}}}
	r.stats[cfg.RootWall.LibexecDir+"/"+bad] = probe.PathStat{Exists: true, Mode: 0o777}
	if got := hints(); !strings.Contains(got, "\nThis path has a control character in its name, so no command is shown.") || strings.Contains(got, "id\n") {
		t.Errorf("a bad name: %q", got)
	}
	r.stats[cfg.RootWall.LibexecDir+"/"+bad] = probe.PathStat{Exists: true, IsSymlink: true, Mode: 0o755}
	if got := hints(); strings.Count(got, "This path has a control character") != 1 || strings.Contains(got, "id\n") {
		t.Errorf("a link with a bad name: %q", got)
	}
	cfg.HostTools, _ = config.ReadHostTools(noa.Dir(t))
	want = `sudo bash tools/home/close-root-folders --apply
sudo bash tools/home/close-root-folders --apply
sudo bash tools/home/close-root-folders --apply
sudo bash tools/home/root-helper/install`
	if got := hints(); got != want {
		t.Errorf("with texts: got\n%s\nwant\n%s", got, want)
	}
}

// The hint for a full disk is a script of the settings, or a place that every Mac has.
func TestFullDiskText(t *testing.T) {
	cfg, repo, home := testCfg(t), "/repo", "/home/user"
	for _, want := range []string{"/repo/tools/home/free-space", "See what takes the space in System Settings, General, Storage"} {
		f := convergedFake(t, cfg, repo, home)
		cfg.Storage.Internal.MaxUsedPct = 1
		p, _, err := BuildPlan(context.Background(), cfg, Options{Runner: f, RepoRoot: repo, Home: home, Target: "disks"})
		if err != nil || len(p.Steps) == 0 || p.Steps[0].CommandHint != want {
			t.Errorf("want %q, got %v %+v", want, err, p.Steps)
		}
		cfg.HostTools.Say = nil
	}
}
