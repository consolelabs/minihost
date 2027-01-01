package upgrade

import (
	"context"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/testenv"
)

func TestTheTailscaleAppIsAskedAsACommandLine(t *testing.T) {
	if res := runCmdWithPgid(context.Background(), nil, testenv.TailscaleApp(t), "set", "--accept-routes=false"); res.Err != nil || !strings.HasPrefix(res.Stdout, "asked\n") {
		t.Errorf("err %v, answer %q", res.Err, res.Stdout)
	}
}
