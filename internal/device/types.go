package device

import (
	"errors"
	"time"

	"github.com/consolelabs/minihost/internal/probe"
)

const (
	ExitOK                = 0
	ExitDriftOrWarn       = 1
	ExitUsageOrConfig     = 2
	ExitRefused           = 3
	ExitPartialOrRollback = 4
	ExitHumanGate         = 5

	tailscaleMachinesURL = "https://login.tailscale.com/admin/machines"
	tailscaleACLsURL     = "https://login.tailscale.com/admin/acls"
)

var (
	ErrApplyLockHeld = errors.New("apply_lock_held")
	ErrUnfinishedTx  = errors.New("unfinished_tx_exists")
)

type State string

const (
	StatePlanned  State = "planned"
	StateJoining  State = "joining"
	StateJoined   State = "joined"
	StateDraining State = "draining"
	StateRemoved  State = "removed"
)

type Event string

const (
	EventJoinStart    Event = "join_start"
	EventHumanGateHit Event = "human_gate_hit"
	EventJoinOK       Event = "join_ok"
	EventJoinFail     Event = "join_fail"
	EventDrainStart   Event = "drain_start"
	EventDrainReady   Event = "drain_ready"
	EventRevokeOK     Event = "revoke_ok"
	EventRevokeFail   Event = "revoke_fail"
	EventRollbackOK   Event = "rollback_ok"
	EventReplan       Event = "replan"
)

type SMContext struct {
	DeviceIsolationViolation bool
	MinihostLockHeld         bool
	UnfinishedTx             bool
	DeviceAuthOpRef          bool
	DeviceTailscaleReady     bool
	DeviceSSHReady           bool
	DeviceRunnerpoolRequired bool
	DeviceRunnerpoolReady    bool
	DeviceIsPrimaryHost      bool
	DeviceBusy               bool
	DeviceTailscaleRevoked   bool
	DeviceSSHRevoked         bool
}

type StepResult struct {
	TID        string
	Before     State
	Event      Event
	After      State
	Action     string
	Impossible bool
	Reason     string
	Violations []string
}

type PlanStep struct {
	Name        string `json:"name"`
	Status      string `json:"status"`
	Detail      string `json:"detail,omitempty"`
	HumanGate   bool   `json:"human_gate,omitempty"`
	CommandHint string `json:"command_hint,omitempty"`
}

type HumanGateInfo struct {
	Step    string `json:"step"`
	Reason  string `json:"reason"`
	Command string `json:"command"`
	URL     string `json:"url,omitempty"`
}

type OpResult struct {
	SchemaVersion int            `json:"schema_version"`
	Verb          string         `json:"verb"`
	DeviceID      string         `json:"device_id"`
	DryRun        bool           `json:"dry_run"`
	PlanID        string         `json:"plan_id,omitempty"`
	InitialState  State          `json:"initial_state,omitempty"`
	FinalState    State          `json:"final_state,omitempty"`
	ErrorCode     string         `json:"error_code,omitempty"`
	Message       string         `json:"message,omitempty"`
	Steps         []PlanStep     `json:"steps"`
	Warnings      []string       `json:"warnings,omitempty"`
	Reverted      []string       `json:"reverted,omitempty"`
	HumanGate     *HumanGateInfo `json:"human_gate,omitempty"`
}

type AddOptions struct {
	Runner            probe.CmdRunner
	Writer            Writer
	Tx                TxManager
	ConfigPath        string
	RepoRoot          string
	Home              string
	StateDir          string
	TailscaleAdminBin string
	ID                string
	Role              string
	TailscaleName     string
	TailscaleIP       string
	Tailnet           string
	SSHAlias          string
	SSHUser           string
	SSHKeyRef         string
	AuthKeyRef        string
	HubURL            string
	Tags              []string
	RunnerpoolJoin    bool
	DryRun            bool
	Apply             bool
	Now               time.Time
}

type RemoveOptions struct {
	Runner            probe.CmdRunner
	Writer            Writer
	Tx                TxManager
	ConfigPath        string
	RepoRoot          string
	Home              string
	StateDir          string
	TailscaleAdminBin string
	ID                string
	ForceDrainTimeout time.Duration
	DryRun            bool
	Apply             bool
	Now               time.Time
}
