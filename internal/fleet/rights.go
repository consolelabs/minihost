// Package fleet reports the state of every node: this Mac, the other Macs, and the isolated hosts.
package fleet

// Access says how much of a node may be read.
type Access string

const (
	AccessNone       Access = "none"
	AccessFull       Access = "full"
	AccessJobs       Access = "jobs"
	AccessRunnerpool Access = "runnerpool"
	AccessLiveness   Access = "liveness"
)

// Action is one row of the rights table in docs/design/FLEET-DESIGN.md. Its first row is split by what may be seen.
type Action string

const (
	SeeJobs      Action = "see_jobs" // with load and disks
	SeeRunner    Action = "see_runner"
	SeeAlive     Action = "see_alive"
	ReadLog      Action = "read_log"
	RunJob       Action = "run_job"
	ChangeHost   Action = "change_host" // apply, roll back, upgrade, restore
	ChangeCINode Action = "change_ci_node"
	HandToAgent  Action = "hand_to_agent"
	OpenSSH      Action = "open_ssh"
	CopyCLI      Action = "copy_cli"
	SeeUse       Action = "see_use" // processor and network of each program, yes of 26 December 2026
)

// rights is fixed: the config picks a row and can never add a right.
var rights = map[Access]map[Action]bool{
	AccessFull:       {SeeJobs: true, ReadLog: true, RunJob: true, ChangeHost: true, HandToAgent: true},
	AccessJobs:       {SeeJobs: true, OpenSSH: true, CopyCLI: true, SeeUse: true},
	AccessRunnerpool: {SeeRunner: true},
	AccessLiveness:   {SeeAlive: true},
}

// Allow says whether a node with this access permits the action. Anything unknown is refused.
func Allow(access Access, action Action) bool { return rights[access][action] }
