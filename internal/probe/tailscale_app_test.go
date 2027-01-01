package probe

import (
	"context"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/testenv"
)

// The binary of the Tailscale app is the app and its command line in one. Without a word it starts as the app, and its answer is no status.
func TestTheTailscaleAppIsAskedAsACommandLine(t *testing.T) {
	t.Setenv("MINIHOST_KEPT", "as it was")
	res := (&OSRunner{}).Run(context.Background(), testenv.TailscaleApp(t), "status", "--json")
	if res.Err != nil || !strings.HasPrefix(res.Stdout, "asked\n") || !strings.Contains(res.Stdout, "MINIHOST_KEPT=as it was\n") {
		t.Errorf("err %v, answer %q", res.Err, res.Stdout)
	}
	if res = (&OSRunner{}).Run(context.Background(), "/usr/bin/printenv"); res.Err != nil || strings.Contains(res.Stdout, "TAILSCALE_BE_CLI") {
		t.Errorf("another program got the word too: err %v, %q", res.Err, res.Stdout)
	}
}
