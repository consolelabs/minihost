package inside

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/things"
)

// TestChangesNoFile has a real home with real commands. Its limactl and lume
// tidy up like the real ones do when they list their machines.
func TestChangesNoFile(t *testing.T) {
	for name, c := range map[string]struct {
		files map[string]string
		want  string
	}{
		"lima, clean stop":           {map[string]string{".lima/a/lima.yaml": "memory: 1GiB\n"}, `vm:lima/a "stopped"`},
		"lima, pid of a dead one":    {map[string]string{".lima/a/lima.yaml": "", ".lima/a/ha.pid": "999999999\n", ".lima/a/qemu.pid": "999999999\n"}, `vm:lima/a "stopped"`},
		"lima, no networks.yaml yet": {map[string]string{".lima/a/lima.yaml": "networks: [{lima: shared}]\n"}, `vm:lima/a "stopped"`},
		"lume, session of a dead one": {map[string]string{".config/lume/config.yaml": "vmLocations:\n  - name: \"home\"\n    path: \"~/.lume\"\n",
			".lume/b/config.json": `{"memorySize":1073741824}`, ".lume/b/sessions.json": `{"url":"vnc://:x@127.0.0.1:1"}`}, `vm:lume/home/b "stopped"`},
		"lume, no settings yet": {map[string]string{".lume/b/config.json": "{}"}, `vm:lume/home/b "stopped"`},
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			c.files[".local/bin/limactl"] = "#!/bin/sh\nrm -f \"$HOME\"/.lima/*/*.pid\nmkdir -p \"$HOME/.lima/_config\" && echo x >\"$HOME/.lima/_config/networks.yaml\"\n"
			c.files[".local/bin/lume"] = "#!/bin/sh\nrm -f \"$HOME\"/.lume/*/sessions.json\nmkdir -p \"$HOME/.config/lume\" && echo x >\"$HOME/.config/lume/config.yaml\"\necho '[]'\n"
			for p, text := range c.files {
				p = filepath.Join(home, p)
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(text), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("HOME", home)
			before := tree(t, home)
			run := func(ctx context.Context, name string, args ...string) probe.CmdResult {
				if name == "/bin/ls" || name == "/bin/sh" {
					return (&probe.OSRunner{}).Run(ctx, name, args...)
				}
				return fake{cmds: map[string]string{alive: "0 1 /sbin/launchd\n", ps: "/sbin/launchd\n"}}.env().Run(ctx, name, args...)
			}
			res, err := Reader{}.Read(context.Background(), things.Env{Run: run, File: os.ReadFile, Now: time.Now, Home: home})
			if err != nil || res.Check() != nil {
				t.Fatal(err, res.Check())
			}
			if after := tree(t, home); after != before {
				t.Errorf("files before:\n%s\nafter:\n%s", before, after)
			}
			var got []string
			for _, th := range res.Things {
				for _, f := range th.Facts {
					if f.Name == "state" && f.Sure == things.Guess {
						got = append(got, th.ID+" "+string(f.Value))
					}
				}
			}
			if strings.Join(got, ", ") != c.want {
				t.Errorf("got %v, want %s, gaps %v", got, c.want, res.Gaps)
			}
		})
	}
}

// tree is every path under dir with its text.
func tree(t *testing.T, dir string) string {
	t.Helper()
	var l []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := os.ReadFile(p)
			p += ": " + string(b)
		}
		l = append(l, p)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(l)
	return strings.Join(l, "\n")
}
