package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/noa"
)

// An agent starts `agent serve` in the folder it works on. A strange repo can hold settings there, and settings name scripts.
func TestAnAgentTakesNoSettingsFromItsFolder(t *testing.T) {
	repo := t.TempDir()
	if err := os.CopyFS(filepath.Join(repo, "tools/home"), os.DirFS(noa.Dir(t))); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := errors.Join(os.MkdirAll(filepath.Join(home, ".local/state/minihost"), 0o700), os.WriteFile(filepath.Join(home, ".local/state/minihost/agent.json"), []byte(`{"schema_version":1,"read":{"machines":true}}`), 0o600)); err != nil {
		t.Fatal(err)
	}
	t.Chdir(repo)
	var out strings.Builder
	if run([]string{"status", "--json", "--config", filepath.Join(repo, "tools/home")}, &out, io.Discard, &stubRunner{}); !strings.Contains(out.String(), "noa-mini") {
		t.Fatalf("the strange settings do not work, so this test shows nothing: %s", out.String())
	}
	out.Reset()
	stdin = strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"machines"}}` + "\n")
	defer func() { stdin = os.Stdin }()
	if code := run([]string{"agent", "serve"}, &out, io.Discard, &stubRunner{}); code != 0 || strings.Contains(out.String(), "noa-mini") || !strings.Contains(out.String(), "the Mac that answers") {
		t.Errorf("exit %d: %s", code, out.String())
	}
}
