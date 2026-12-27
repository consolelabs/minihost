package fleet

import (
	"net/http"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/config"
)

const gateway = "work-gateway"

func gatewayPeer(ip string) string {
	return `{"BackendState":"Running","Self":{"DNSName":"example-mini.example.ts.net."},"Peer":{"a":{"HostName":"` + gateway + `","DNSName":"` + gateway + `.example.ts.net.","TailscaleIPs":["` + ip + `"]}}}`
}

// An address that leads to an isolated host is not connected to, whether the file or Tailscale says that it is its own.
func TestGuardedDialerRefusesTheIsolatedAddress(t *testing.T) {
	for name, tc := range map[string]struct {
		from, to string
		change   func(*fakeMac, *config.Config)
	}{
		"a name that resolves to an address in also_named": {"127.0.0.1", "localhost", func(_ *fakeMac, cfg *config.Config) {
			cfg.DeviceIsolation[0].AlsoNamed = []string{"127.0.0.1", "::1"}
		}},
		"an address that Tailscale lists under its name": {"", "", func(m *fakeMac, _ *config.Config) { m.brew = gatewayPeer("127.0.0.1") }},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMac(t)
			hub, hits := newAuthHub(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`[]`)) })
			writeHubFiles(t, m.home, []byte("hub-token\n"), 0o600, certPEM(t, hub))
			cfg := hubConfig(t, strings.Replace(hub.URL, tc.from, tc.to, 1))
			tc.change(m, cfg)
			rep, _ := fleetRun(t, m, cfg, func(o *Options) { o.NodeID = "build-mini" })
			if got := node(t, rep, "build-mini"); hits.Load() != 0 || text(got.Reason) != reasonHubSilent {
				t.Errorf("hits=%d node=%+v reason=%s", hits.Load(), got, text(got.Reason))
			}
		})
	}
}
