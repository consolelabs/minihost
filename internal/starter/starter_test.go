package starter

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/probe"
	_ "github.com/consolelabs/minihost/internal/testenv"
	"github.com/consolelabs/minihost/internal/tx"
)

const team = "NOATEAM123"

func validDVOutput(team string) string {
	return "Executable=/Applications/Mini Host.app/Contents/MacOS/minihost\n" +
		"Identifier=com.noa.minihost.starter\n" +
		"Format=Mach-O thin (arm64)\n" +
		"CodeDirectory v=20500 size=291 flags=0x10000(runtime) hashes=3+2 location=embedded\n" +
		"Authority=Developer ID Application: Noa Works (" + team + ")\n" +
		"Authority=Developer ID Certification Authority\n" +
		"Authority=Apple Root CA\n" +
		"TeamIdentifier=" + team + "\n"
}

func TestVerifyStarter_TC_JOB_02(t *testing.T) {
	root := t.TempDir()
	bin := filepath.Join(root, "minihost-starter")
	_ = os.WriteFile(bin, []byte("fake-macho"), 0o755)
	sym := filepath.Join(root, "symlink-starter")
	_ = os.Symlink(bin, sym)

	cases := []struct {
		name      string
		path      string
		strictRC  int
		dvOut     string
		reqRC     int
		wantError bool
	}{
		{"valid developer id", bin, 0, validDVOutput(team), 0, false},
		{"symlink rejected", sym, 0, validDVOutput(team), 0, true},
		{"strict verify fails", bin, 1, validDVOutput(team), 0, true},
		{"adhoc rejected", bin, 0, "Format=Mach-O thin (arm64)\nSignature=adhoc\nTeamIdentifier=not set\n", 0, true},
		{"wrong team rejected", bin, 0, validDVOutput("OTHER12345"), 0, true},
		{"missing dev id authority rejected", bin, 0, "Format=Mach-O thin (arm64)\nAuthority=Apple Development: Test\nTeamIdentifier=" + team + "\n", 0, true},
		{"non macho rejected", bin, 0, "Format=script\nAuthority=Developer ID Application: X (" + team + ")\nTeamIdentifier=" + team + "\n", 0, true},
		{"requirement check fails", bin, 0, validDVOutput(team), 1, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fr := tx.NewFakeRunner(root)
			fr.OnRun = func(name string, args []string) (probe.CmdResult, bool) {
				if name != "/usr/bin/codesign" {
					return probe.CmdResult{}, false
				}
				j := strings.Join(args, " ")
				switch {
				case strings.Contains(j, "--test-requirement"):
					return probe.CmdResult{ExitCode: tc.reqRC}, true
				case strings.Contains(j, "-dvv"):
					return probe.CmdResult{Stderr: tc.dvOut}, true
				case strings.Contains(j, "--verify --strict"):
					return probe.CmdResult{ExitCode: tc.strictRC}, true
				}
				return probe.CmdResult{}, false
			}
			err := VerifyStarter(context.Background(), fr, tc.path, team)
			if tc.wantError {
				if !errors.Is(err, ErrBadCodesign) {
					t.Fatalf("expected ErrBadCodesign, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
		})
	}
}

func TestStageUserStarter_DirectWrapperSymlinkAndIdempotent(t *testing.T) {
	root := t.TempDir()
	starterBytes := []byte("\xcf\xfa\xed\xfe-signed-starter-bytes-exact")
	wantSum := sha256.Sum256(starterBytes)
	wantHex := hex.EncodeToString(wantSum[:])

	starterSrc := filepath.Join(root, "MiniHostStarter")
	if err := os.WriteFile(starterSrc, starterBytes, 0o755); err != nil {
		t.Fatal(err)
	}
	jobsDir := filepath.Join(root, "libexec", "jobs")
	laDir := filepath.Join(root, "LaunchAgents")
	_ = os.MkdirAll(jobsDir, 0o755)
	_ = os.MkdirAll(laDir, 0o755)

	setupRunner := func() *tx.FakeRunner {
		fr := tx.NewFakeRunner(root)
		fr.OnRun = func(name string, args []string) (probe.CmdResult, bool) {
			if name == "/usr/bin/codesign" {
				if strings.Contains(strings.Join(args, " "), "-dvv") {
					return probe.CmdResult{Stderr: validDVOutput(team)}, true
				}
				return probe.CmdResult{ExitCode: 0}, true
			}
			return probe.CmdResult{}, false
		}
		return fr
	}

	t.Run("direct plist", func(t *testing.T) {
		fr := setupRunner()
		st := tx.NewStore(filepath.Join(root, "home-direct"))
		plistPath := filepath.Join(laDir, "com.noa.direct.plist")
		orig := `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>com.noa.direct</string>
  <key>ProgramArguments</key>
  <array>
    <string>/opt/homebrew/bin/house-bot</string>
    <string>--serve</string>
  </array>
  <key>EnvironmentVariables</key>
  <dict>
    <key>PATH</key>
    <string>/opt/homebrew/bin:/usr/bin:/bin</string>
  </dict>
  <key>KeepAlive</key>
  <true/>
</dict>
</plist>
`
		_ = os.WriteFile(plistPath, []byte(orig), 0o644)
		res, err := StageUserStarter(context.Background(), fr, st, "plan-direct", StageOptions{
			Label: "com.noa.direct", StarterSrc: starterSrc, RequiredTeam: team,
			BundleID: DefaultBundleID, JobsDir: jobsDir, PlistPath: plistPath,
		})
		if err != nil {
			t.Fatalf("StageUserStarter direct: %v", err)
		}
		if res.StarterSHA256 != wantHex || res.RealProgram != "/opt/homebrew/bin/house-bot" {
			t.Fatalf("unexpected res: %+v", res)
		}
		writtenStarter, _ := os.ReadFile(res.StarterDest)
		if string(writtenStarter) != string(starterBytes) {
			t.Fatalf("starter bytes mutated!")
		}
		newPlist, _ := os.ReadFile(plistPath)
		meta := probe.ReadPlistMeta(newPlist)
		if len(meta.ProgramArguments) != 3 || meta.ProgramArguments[0] != res.StarterDest || meta.ProgramArguments[1] != "/opt/homebrew/bin/house-bot" || meta.ProgramArguments[2] != "--serve" {
			t.Fatalf("bad ProgramArguments: %v\nplist:\n%s", meta.ProgramArguments, string(newPlist))
		}
		if len(meta.AssociatedBundleIdentifiers) != 1 || meta.AssociatedBundleIdentifiers[0] != DefaultBundleID {
			t.Fatalf("bad AssociatedBundleIdentifiers: %v", meta.AssociatedBundleIdentifiers)
		}
		if !strings.Contains(string(newPlist), "<key>PATH</key>") || !strings.Contains(string(newPlist), "<true/>") {
			t.Fatalf("nested dict or KeepAlive lost:\n%s", string(newPlist))
		}
		// Restore backups and verify exact rollback.
		for _, bk := range res.Backups {
			if err := st.RestoreUserFile("plan-direct", bk, fr); err != nil {
				t.Fatalf("restore failed: %v", err)
			}
		}
		restored, _ := os.ReadFile(plistPath)
		if string(restored) != orig {
			t.Fatalf("plist did not restore cleanly")
		}
		if _, err := os.Lstat(res.StarterDest); !os.IsNotExist(err) {
			t.Fatalf("starter dest should be deleted on restore")
		}
	})

	t.Run("two line exec wrapper", func(t *testing.T) {
		fr := setupRunner()
		st := tx.NewStore(filepath.Join(root, "home-wrap"))
		label := "com.noa.wrapper"
		wrapPath := filepath.Join(jobsDir, label)
		_ = os.WriteFile(wrapPath, []byte("#!/bin/bash\nexec \"/opt/homebrew/bin/tool\" \"$@\"\n"), 0o755)
		plistPath := filepath.Join(laDir, label+".plist")
		_ = os.WriteFile(plistPath, []byte(`<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>com.noa.wrapper</string>
  <key>ProgramArguments</key>
  <array>
    <string>`+wrapPath+`</string>
    <string>--flag</string>
  </array>
  <key>AssociatedBundleIdentifiers</key>
  <string>old.bundle.id</string>
</dict>
</plist>
`), 0o644)
		res, err := StageUserStarter(context.Background(), fr, st, "plan-wrap", StageOptions{
			Label: label, StarterSrc: starterSrc, RequiredTeam: team,
			BundleID: DefaultBundleID, JobsDir: jobsDir, PlistPath: plistPath,
		})
		if err != nil {
			t.Fatalf("StageUserStarter wrapper: %v", err)
		}
		newPlist, _ := os.ReadFile(plistPath)
		meta := probe.ReadPlistMeta(newPlist)
		if len(meta.ProgramArguments) != 3 || meta.ProgramArguments[0] != wrapPath || meta.ProgramArguments[1] != "/opt/homebrew/bin/tool" || meta.ProgramArguments[2] != "--flag" {
			t.Fatalf("bad ProgramArguments: %v", meta.ProgramArguments)
		}
		if len(meta.AssociatedBundleIdentifiers) != 1 || meta.AssociatedBundleIdentifiers[0] != DefaultBundleID {
			t.Fatalf("bad AssociatedBundleIdentifiers: %v", meta.AssociatedBundleIdentifiers)
		}
		for _, bk := range res.Backups {
			if err := st.RestoreUserFile("plan-wrap", bk, fr); err != nil {
				t.Fatalf("restore wrapper failed: %v", err)
			}
		}
		restoredWrap, _ := os.ReadFile(wrapPath)
		if !strings.Contains(string(restoredWrap), `exec "/opt/homebrew/bin/tool" "$@"`) {
			t.Fatalf("wrapper not restored: %q", string(restoredWrap))
		}
	})

	t.Run("symlink wrapper", func(t *testing.T) {
		fr := setupRunner()
		st := tx.NewStore(filepath.Join(root, "home-sym"))
		label := "com.noa.sym"
		wrapPath := filepath.Join(jobsDir, label)
		_ = os.Symlink("/opt/homebrew/bin/sym-real", wrapPath)
		plistPath := filepath.Join(laDir, label+".plist")
		_ = os.WriteFile(plistPath, []byte(`<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
  <key>Label</key><string>com.noa.sym</string>
  <key>ProgramArguments</key><array><string>`+wrapPath+`</string><string>serve</string></array>
</dict></plist>`), 0o644)
		res, err := StageUserStarter(context.Background(), fr, st, "plan-sym", StageOptions{
			Label: label, StarterSrc: starterSrc, RequiredTeam: team,
			BundleID: DefaultBundleID, JobsDir: jobsDir, PlistPath: plistPath,
		})
		if err != nil {
			t.Fatalf("StageUserStarter symlink: %v", err)
		}
		if res.RealProgram != "/opt/homebrew/bin/sym-real" {
			t.Fatalf("RealProgram=%q", res.RealProgram)
		}
		newPlist, _ := os.ReadFile(plistPath)
		meta := probe.ReadPlistMeta(newPlist)
		if len(meta.ProgramArguments) != 3 || meta.ProgramArguments[1] != "/opt/homebrew/bin/sym-real" {
			t.Fatalf("bad ProgramArguments: %v", meta.ProgramArguments)
		}
	})

	t.Run("xml escaping and already starter idempotent", func(t *testing.T) {
		out, err := RewritePlistForStarter([]byte(`<plist version="1.0"><dict><key>Label</key><string>x</string><key>ProgramArguments</key><array><string>/a</string></array></dict></plist>`),
			"/jobs/x", "/bin/run", []string{"a&b<c>"}, "com.noa.minihost")
		if err != nil {
			t.Fatalf("RewritePlistForStarter: %v", err)
		}
		meta := probe.ReadPlistMeta(out)
		if len(meta.ProgramArguments) != 3 || meta.ProgramArguments[2] != "a&b<c>" {
			t.Fatalf("xml escaping failed: %v\n%s", meta.ProgramArguments, string(out))
		}
		fr := setupRunner()
		label := "com.noa.already"
		sDest := filepath.Join(jobsDir, label)
		_ = os.WriteFile(sDest, starterBytes, 0o755)
		real, extra, err := ExtractRealProgram([]byte(`<plist><dict><key>ProgramArguments</key><array><string>`+sDest+`</string><string>/opt/real</string><string>--x</string></array></dict></plist>`), label, jobsDir, fr)
		if err != nil || real != "/opt/real" || len(extra) != 1 || extra[0] != "--x" {
			t.Fatalf("ExtractRealProgram already starter: real=%q extra=%v err=%v", real, extra, err)
		}
	})
}

// A host that names no team gets no starter, whoever signed it.
func TestVerifyStarterWithoutATeam(t *testing.T) {
	if err := VerifyStarter(context.Background(), &probe.OSRunner{}, "/nowhere", ""); !errors.Is(err, ErrBadCodesign) || !strings.Contains(err.Error(), "required_team") {
		t.Fatal(err)
	}
}
