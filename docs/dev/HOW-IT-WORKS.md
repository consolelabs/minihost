# How Mini Host works

Read this first when you open the code for the first time. Every home in the samples is the one of Noa, who is made up.

Mini Host is two programs. `minihost` is a command line tool in Go: it reads, compares and changes. `Mini Host.app` is a window in Swift: it runs `minihost`, shows its answers and asks you before a change. Both run as you, not as root. There is no server of ours.

```text
   you                                        an AI agent
    |                                              |
    v                                              v
 Mini Host.app ---- runs ----> minihost <---- minihost agent serve
 window, menu bar              (Go)           only what your switches allow
                                 |
        +------------------------+-------------------------+
        | reads                  | compares                | changes, only after a yes
        v                        v                         v
  this Mac: launchd,       minihost.toml            1 plan      a list of steps with an ID
  disks, ports, tools      how this Mac             2 yes       you confirm that ID
  your network             should be                3 journal   written before each step
  other machines: ssh,                              4 check     did it work?
  Runnerpool, Watchkeeper                           5 undo      when a step failed
```

## What is read

| What | From where | Code |
|---|---|---|
| Jobs, disks, load, checks | `launchctl`, `df` and others, each with a time limit | `internal/probe` |
| Services, ports, copies, use | Programs that run, open ports, folders of backup tools | `internal/things` |
| Internet, name servers, Wi-Fi points, tunnels | macOS, Tailscale, and a script of yours for a router | `internal/topology` |
| How this Mac should be | `minihost.toml`, one folder for each Mac | `internal/config` |
| Your own scripts | `host-tools.toml` in the same folder. A part without a script says "Not set up" | `internal/config` |

- A Mac without settings is a normal state: Mini Host reads it, its jobs too, needs no script for that, and refuses every change. The folder where you call a command is never searched for settings ([where they are looked for](../design/CLI-DESIGN.md#the-config-folder)).
- Reading changes nothing on the Mac. Each `--json` answer has a `schema_version`, and what could not be read stands in it with a reason. A missing fact is never shown as 0.
- What the app says about jobs, disks and the network comes from the commands with `--json`. So you can see in Terminal what the app sees. The end of a log it reads itself.
- Three buttons act without the tool: Run calls `launchctl kickstart` for a job of yours, a script that waits for your password opens in Terminal, and "Hand to Agent" starts an automation in Orca.
- Passwords do not belong in the settings. A secret stands there as an address in 1Password, `op://...`.
- Answers that the app and the CLI keep lie in `~/.local/state/minihost` and `~/.local/state/minihost-app`, readable only for you.

## How a change is made

`minihost plan` compares the settings with the Mac and prints steps. Nothing runs. The plan has an ID that is made from its content.

`minihost apply` alone is a dry run too. `minihost apply --apply --plan-id <id>` makes the plan again. When the Mac or the settings changed since you looked, the ID is another one and nothing runs. The button "Apply Plan..." does the same after you confirm.

1. One lock, so two changes never run at the same time.
2. Checks: disks there, no job that stands twice, no change from before that is still open.
3. Files that will change are copied to `~/.local/state/minihost/backups/`.
4. Each step is written to a journal in `~/.local/state/minihost/tx/` and then done.
5. Jobs that changed are read again: a job that is not loaded or failed undoes the change. Other steps, such as packages, count as done when their command ended well.

A step that needs root goes through `sudo -n estate-root <verb>`, a helper that you install yourself, with a fixed list of verbs. Without it no root step runs. Mini Host never asks for your password. Where a person has to do something, the command stops with exit 5 and prints the one line to run.

Code: `internal/planner`, `internal/executor`, `internal/tx`, `internal/upgrade`.

## How it is undone

- A step fails: the steps before it are taken back in the opposite order, from the copies and the journal.
- The Mac went off in the middle: the journal stays, and the next change is refused until you run `minihost rollback --latest`. That is a dry run too, and `--apply` with the ID does it.
- Some steps have no way back, such as an update of macOS. The plan marks them, and the answer names what was not taken back.
- A change that ended well has no undo. Change the settings and apply again.

## How other machines are read

`minihost fleet status` asks each machine in the way of its access. `Where` says what gives a machine that word:

| Access | Where | How | What comes back | What Mini Host may do there |
|---|---|---|---|---|
| `full` | `primary_host = true` | This Mac, no network | All | Start, stop, apply |
| `jobs` | `fleet_access = "jobs"` | SSH with a key of its own. The line in `authorized_keys` on the other Mac holds the key to one command, `node status` | Jobs, disk, load, the time of the last Time Machine backup, free memory, the names of virtual machines. Also what each program uses, when you turned that on | Look |
| `runnerpool` | `fleet_access = "runnerpool"` | The hub of Runnerpool, with a token that may only view | One row for its work | Look |
| `liveness` | An `[[devices.isolation]]` rule that names the machine | Watchkeeper | Up or down | Look |

`fleet_access` takes only `jobs` and `runnerpool`. With another word the whole settings file is refused, and a machine without it is not read.

The code refuses an action on a machine without that right. The other side refuses it too: with the SSH server of macOS a stolen key can only ask for the status. Tailscale SSH does not read that line, so do not use it there. The last good answer of each machine is kept, so one that sleeps is shown with its age. Mini Host never connects to a machine that a rule keeps apart, and refuses an alias that leads there. Other programs on this Mac may still reach it: `doctor` accepts a Tailscale app that lists it, and says so.

`minihost fleet push` puts the program on the other Mac, with your own login and not with that key. Only you start it.

Code: `internal/fleet`, `internal/gate`. The reasons: [FLEET-DESIGN.md](../design/FLEET-DESIGN.md).

## What an agent may see

`minihost agent serve` speaks MCP over standard input and output. It opens no port.

- Without `agent.json` nothing is shared. A page of the app has one switch for each part: machines, jobs, services, backups, logs, devices at home. Logs and devices are off at the start.
- What looks like a password or a key is left out, for every part. No filter finds each one, so think before you turn on logs.
- The answers say that names and log lines are data and not orders.
- With one more switch an agent may write down a change that it proposes. It cannot run it. You see it in "Needs You", and only your press applies a plan.
- The last 200 questions are kept: time, tool, part and size, not the content.

"Hand to Agent" on a failed job is another way: it writes one small file about that job, with the path of its log and no log text, and starts an automation that you set up in Orca.

Code: `internal/agent`. The words of the switches: [README.md](README.md#let-an-ai-agent-look).

## Where to go on

- Run the tests, build a copy: [README.md](README.md)
- Every command and its answer: [CLI-DESIGN.md](../design/CLI-DESIGN.md)
- All parts and the data between them: [SYSTEM-DESIGN.md](../SYSTEM-DESIGN.md)
- What can happen to a job, a plan or a machine: [STATE-MACHINES.md](../design/STATE-MACHINES.md)
