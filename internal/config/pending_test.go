package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestThePendingFolderIsAWholePath(t *testing.T) {
	const src, home = "schema_version = 1\n[host]\nname = \"mini-noa\"\nsystems_file = \"systems.json\"\n[storage.internal]\nmount = \"/\"\nmax_used_pct = 90\n[root_wall]\nlibexec_dir = \"/x\"\nlog_dir = \"/x\"\nestate_root_bin = \"/x\"\nrequired_team = \"TEAM000000\"\n[app]\n", "/Users/noa"
	for dir, want := range map[string]string{
		"": home + "/.local/state/minihost-app/minihost-root", "/steps": "/steps", "~/steps": home + "/steps",
		".": "", "steps": "", "../steps": "", "~": "", "~other/steps": "", " ": "", " /steps": "",
	} {
		path := filepath.Join(t.TempDir(), ManifestFile)
		if err := os.WriteFile(path, []byte(src+`pending_dir = "`+dir+`"`), 0o600); err != nil {
			t.Fatal(err)
		}
		c, err := Load(path)
		if want == "" {
			if err == nil || !strings.Contains(err.Error(), "app.pending_dir must start with / or ~/") {
				t.Errorf("%q: want it refused, got %v", dir, err)
			}
		} else if err != nil || c.PendingDir(home) != want {
			t.Errorf("%q: want %s, got %v", dir, want, err)
		}
	}
}
