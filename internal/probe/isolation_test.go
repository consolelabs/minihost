package probe

import (
	"context"
	"io/fs"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/testenv"
)

// The four answers of the two Tailscale clients. Only the service client can fail the check.
func TestCollectDoctor_Isolation(t *testing.T) {
	const (
		none    = `{"BackendState":"Running","Peer":{"a":{"HostName":"example-air","DNSName":"example-air.example.ts.net.","TailscaleIPs":["198.51.100.2"]}}}`
		gateway = `{"BackendState":"Running","Peer":{"b":{"HostName":"box","DNSName":"work-gateway.example.ts.net.","TailscaleIPs":["198.51.100.9"]}}}`
	)
	for _, tc := range []struct {
		name, service, app, want string
	}{
		{"neither lists it", none, none, "isolation=pass"},
		{"only the app lists it", none, gateway, "isolation=pass isolation-app=pass/known_exception"},
		{"only the service lists it", gateway, none, "isolation=fail/device_isolation_violation"},
		{"both list it", gateway, gateway, "isolation=fail/device_isolation_violation isolation-app=pass/known_exception"},
		{"the service gives no answer", "", gateway, "isolation=warn isolation-app=pass/known_exception"},
		{"the app answers as an app", none, testenv.GUILine, "isolation=pass isolation-app=skip"},
		{"the service answers no JSON", testenv.GUILine, none, "isolation=warn"},
		{"nobody installed the app", none, "gone", "isolation=pass"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newDocFake()
			f.cmds = func(n string, a []string) CmdResult {
				switch line := n + " " + strings.Join(a, " "); {
				case strings.Contains(line, "tailscaled.socket status"):
					return CmdResult{Stdout: tc.service}
				case strings.HasSuffix(line, "/Tailscale status --json") && tc.app == "gone":
					return CmdResult{ExitCode: 2, Err: fs.ErrNotExist}
				case strings.HasSuffix(line, "/Tailscale status --json"):
					return CmdResult{Stdout: tc.app}
				}
				return CmdResult{}
			}
			rep, _, err := CollectDoctor(context.Background(), testCfg(t), DoctorOptions{Runner: f, RepoRoot: "/repo", Home: "/home/user", Section: "tailnet"})
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, fn := range rep.Findings {
				if strings.HasPrefix(fn.Name, "isolation") {
					got = append(got, strings.TrimSuffix(fn.Name+"="+fn.Status+"/"+fn.Code, "/"))
					if isUnread := fn.Status == "warn" || fn.Status == "skip"; isUnread != strings.HasPrefix(fn.Message, "not read: ") {
						t.Errorf("%s is %s and says %q", fn.Name, fn.Status, fn.Message)
					}
				}
			}
			if strings.Join(got, " ") != tc.want {
				t.Errorf("got %q, want %q", strings.Join(got, " "), tc.want)
			}
		})
	}
}
