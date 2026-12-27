package minihost

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	_ "github.com/consolelabs/minihost/internal/testenv"
)

// PRIVACY.md says that it names every address on the internet in the code. An address at home, in Tailscale or of an XML name is none.
func TestPrivacyNamesEachAddress(t *testing.T) {
	page, err := os.ReadFile("PRIVACY.md")
	if err != nil {
		t.Fatal(err)
	}
	address := regexp.MustCompile(`https?://([A-Za-z0-9][A-Za-z0-9.-]*)`)
	home := regexp.MustCompile(`^(127\.0\.0\.1|100\.|localhost$|www\.w3\.org$)`)
	seen := 0
	for _, dir := range []string{"cmd", "internal", "app/Sources"} {
		err := filepath.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error {
			if err != nil || !strings.HasSuffix(path, ".swift") && (!strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go")) {
				return err
			}
			text, err := os.ReadFile(path)
			for _, m := range address.FindAllStringSubmatch(string(text), -1) {
				if seen++; !home.MatchString(m[1]) && !strings.Contains(string(page), m[1]) {
					t.Errorf("%s: PRIVACY.md does not name %s", path, m[1])
				}
			}
			return err
		})
		if err != nil {
			t.Error(err)
		}
	}
	if seen < 5 {
		t.Errorf("only %d addresses found, so this test reads the wrong files", seen)
	}
}
