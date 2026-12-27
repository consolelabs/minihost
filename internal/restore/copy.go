package restore

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/tx"
)

// Copy says that the settings come from the file of another Mac (minihost copy). Then only the steps that such a file can ask for run.
type Copy struct {
	ID       string                  // the sum of the file, so the place of one file never counts for another
	HasPower bool                    // the file says when the Mac sleeps
	Jobs     func() []config.JobSpec // the jobs whose files are here. Asked when their step comes
	SignedIn bool                    // the person said that 1Password is open. Mini Host never asks 1Password
}

// Of buildSteps a copy takes these alone. Not taken: the name of the host, its root helper, its dotfiles, its 1Password Connect.
var stepsOfACopy = []string{"sys-timezone", "sys-power", "sys-power-autorestart", "sys-autologin", "usr-sshd-keys-only", "net-tailscale-app",
	"net-node-this Mac", "pkg-free-space", "pkg-brew-bundle", "dmn-jobs", "vfy-doctor"}

// LoadState reads where restore stands.
func LoadState(s *tx.Store) (*State, error) { return loadState(s) }

// Reopen takes one phase out of the finished ones, so the next run does it again.
func Reopen(r tx.Runner, s *tx.Store, phase string, now time.Time) error {
	st, err := loadState(s)
	if err != nil {
		return err
	}
	st.CompletedPhases = slices.DeleteFunc(st.CompletedPhases, func(p string) bool { return p == phase })
	st.HostState, st.PendingGate = StateRestoring, nil
	st.DoctorOK, st.SecretsReady = false, st.SecretsReady && phase != "secrets"
	return saveState(r, s, st, now)
}

func (o Options) copyID() string {
	if o.Copy == nil {
		return ""
	}
	return o.Copy.ID
}

func (x *run) steps(phase string) []step {
	all := buildSteps(x, phase)
	if x.opts.Copy == nil {
		return all
	}
	c := x.cfg
	if phase == "daemons" {
		c.Jobs = x.opts.Copy.Jobs()
	}
	steps := slices.DeleteFunc(all, func(s step) bool {
		return !slices.Contains(stepsOfACopy, s.id) && phase != "disks" ||
			strings.HasPrefix(s.id, "sys-power") && !x.opts.Copy.HasPower ||
			phase == "network" && c.Network.Tailscale.Tailnet == "" || s.id == "dmn-jobs" && len(c.Jobs) == 0
	})
	switch phase {
	case "users":
		for _, u := range c.UserList {
			if u.Role != "tenant" { // the person who set this Mac up is there already, with a name of their own choice
				continue
			}
			steps = append(steps, step{id: "usr-" + u.Name, phase: phase, name: "account " + u.Name, gate: "HG-03", security: true,
				check:   x.hasCheck(fmt.Sprintf("UniqueID: %d", u.UID), fmt.Sprintf("the account %s is missing", u.Name), "the account "+u.Name+" has another number (%s)", "dscl", ".", "-read", "/Users/"+u.Name, "UniqueID"),
				command: typed("the user", fmt.Sprintf("sudo sysadminctl -addUser %%s -UID %d -password -", u.UID), u.Name)})
		}
	case "secrets":
		steps = []step{{id: "sec-1password", phase: phase, name: "sign-in to 1Password", gate: "HG-17", command: "open -a 1Password",
			check: func(context.Context) (bool, string) {
				if x.opts.Copy.SignedIn {
					return true, "you said that you are signed in"
				}
				return false, "sign in to 1Password, then run this again with --signed-in: Mini Host never asks 1Password itself"
			}}}
	case "daemons":
		if len(steps) == 0 {
			break
		}
		steps = append([]step{{id: "dmn-home-files", phase: phase, name: "scripts of the home", gate: "HG-18",
			command: "Put the folder with the settings and scripts of your home on this Mac, then run this again",
			check: func(context.Context) (bool, string) {
				if err := c.Need("disk_links", "duplicate_jobs", "jobs", "tailnet"); err != nil {
					return false, err.Error()
				}
				return true, "the scripts of the home are here"
			}}}, steps...)
	case "verify":
		if x.opts.DryRun {
			steps[0].check, steps[0].plan = nil, "compares this Mac with the file"
		}
	}
	return steps
}
