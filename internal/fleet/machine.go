package fleet

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/gate"
	"github.com/consolelabs/minihost/internal/probe"
)

// checkMachine compares the names in the config with what this Mac knows. It asks the local Tailscale clients and
// `ssh -G`, which prints its settings and connects to nothing. It returns the clients that did not count, and why,
// and the addresses that no reader may connect to.
func checkMachine(ctx context.Context, r probe.CmdRunner, cfg *config.Config) (silent []string, barred func(netip.Addr) bool, err error) {
	f, silent := gate.AskClients(ctx, r)
	for _, d := range cfg.Devices {
		if d.State == "removed" || d.SSHAlias == "" {
			continue
		}
		f.SSHHosts[d.ID] = gate.SSHHost(ctx, r, d.SSHAlias, d.SSHUser) // CheckMachine refuses an alias without a host
	}
	if len(f.SelfNames) == 0 {
		return silent, nil, fmt.Errorf("cannot tell if this is the primary host. %s", strings.Join(silent, ". "))
	}
	if err := cfg.CheckMachine(f); err != nil {
		return silent, nil, errors.New(strings.Join(append([]string{err.Error()}, silent...), ". "))
	}
	return silent, cfg.Barred(f.Peers), nil
}
