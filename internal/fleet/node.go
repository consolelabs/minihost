package fleet

import (
	"strings"
	"time"

	"github.com/consolelabs/minihost/internal/config"
)

// Node is one machine of the fleet, as the config names it.
type Node struct {
	ID, Name string
	Access   Access
}

// Nodes lists the joined devices, then the isolated hosts. An isolation rule beats every other key.
func Nodes(cfg *config.Config) []Node {
	isolated := map[string]bool{}
	for _, rule := range cfg.DeviceIsolation {
		isolated[rule.To] = true
	}
	var out []Node
	for _, d := range cfg.Devices {
		if d.State != "joined" || isolated[d.ID] {
			continue
		}
		n := Node{ID: d.ID, Name: d.ID, Access: AccessNone}
		if !strings.Contains(d.ID, "-") {
			n.Name = capital(d.ID)
		}
		if d.PrimaryHost {
			n.Access = AccessFull
		} else if d.FleetAccess != "" {
			n.Access = Access(d.FleetAccess)
		}
		out = append(out, n)
	}
	for _, rule := range cfg.DeviceIsolation {
		if isolated[rule.To] {
			isolated[rule.To] = false // two rules may name one host
			out = append(out, Node{ID: rule.To, Name: capital(rule.To[strings.LastIndex(rule.To, "-")+1:]), Access: AccessLiveness})
		}
	}
	return out
}

func capital(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// State is a state of sm-node, docs/design/STATE-MACHINES.md section 11.
type State string

const (
	Unread   State = "unread"
	Up       State = "up"
	Away     State = "away"
	Old      State = "old"
	Refused  State = "refused"
	Isolated State = "isolated"
)

const (
	reasonHubNotConnected    = "hub_not_connected"
	reasonNoNewContact       = "no_new_contact"
	reasonAwakeNoAnswer      = "awake_no_answer"
	reasonHubSilent          = "hub_silent"
	reasonNoAnswer           = "no_answer"
	reasonKeyRefused         = "key_refused"
	reasonHostKeyChanged     = "host_key_changed"
	reasonHubRefused         = "hub_refused"
	reasonWatchKeyRefused    = "watch_key_refused"
	reasonSchemaDiffers      = "schema_differs"
	reasonAnswerTooLarge     = "answer_too_large"
	reasonCLIMissing         = "cli_missing"
	reasonConnectUnreachable = "connect_unreachable"
)

// reasons is the fixed list of docs/design/FLEET-DESIGN.md. Raw error text is never a reason.
var reasons = map[string]bool{
	"": true, reasonHubNotConnected: true, reasonNoNewContact: true, reasonAwakeNoAnswer: true, reasonHubSilent: true,
	reasonNoAnswer: true, reasonKeyRefused: true, reasonHostKeyChanged: true, reasonHubRefused: true, reasonWatchKeyRefused: true,
	reasonSchemaDiffers: true, reasonAnswerTooLarge: true, reasonCLIMissing: true, reasonConnectUnreachable: true,
}

// resume starts a run from the state that the last run saved.
func resume(saved State) State {
	switch saved {
	case Up, Away, Old, Refused:
		return saved
	}
	return Unread
}

// afterRead gives the state after an answer, or after none from a node that never sleeps. Only a good read ends a refusal.
func afterRead(s State, answered bool) State {
	if answered {
		return Up
	}
	next, _ := afterNoAnswer(s, "", false, time.Time{}, hubNode{}, false, reasonNoAnswer)
	return next
}

// afterNoAnswer applies the sm-node no_answer transitions, including the Hub sleep table for a node that may sleep.
func afterNoAnswer(saved State, savedReason string, maySleep bool, readStarted time.Time, hub hubNode, hubAnswered bool, fallbackReason string) (State, string) {
	if saved == Refused {
		return Refused, savedReason
	}
	if !maySleep {
		if fallbackReason == "" {
			fallbackReason = reasonNoAnswer
		}
		return Old, fallbackReason
	}
	if !hubAnswered {
		if saved == Away {
			return Away, reasonHubSilent
		}
		return Old, reasonHubSilent
	}
	if !hub.Runner.Connected {
		return Away, reasonHubNotConnected
	}
	if hub.LastSeen.IsZero() || !hub.LastSeen.After(readStarted) {
		return Away, reasonNoNewContact
	}
	return Old, reasonAwakeNoAnswer
}
