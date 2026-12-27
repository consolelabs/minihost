// Package noa gives the tests the made-up home of examples/noa. No product code uses it.
package noa

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// off is a line that examples/noa turned off, because it names a file that does not come with Mini Host.
var off = regexp.MustCompile(`(?m)^# (\w+ = )`)

// Dir is a copy of examples/noa with each line on: the tests have stand-ins for the files.
func Dir(t testing.TB) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("../../examples/noa")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"minihost.toml", "host-tools.toml"} {
		path := filepath.Join(dir, name)
		text, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, off.ReplaceAll(text, []byte("$1")), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}
