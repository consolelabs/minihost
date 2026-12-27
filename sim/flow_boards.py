"""Where a person sees each state of every machine, and how they get there. `flow_map.py` checks it.

STATES  machine -> state -> one of
          On(boards, how)       the canvas boards that show it, and how a person gets there
          Hidden(reason, how)   never in the app, and why
          Missing(gap, how)     it should be on a board and is not: a key of GAPS
EVENTS  machine -> event -> what sets it off
MOVES   move id -> gap: the board after the move does not show what happened
ENDS    machine -> the states that nothing has to leave
UNTESTED  machine -> the moves that no test covers. A new one fails the check, and so does one that has a test now
GAPS    in order of harm, the number of a gap is its place
JOURNEYS  each step names its moves. Moves of one machine have to follow each other
"""

from __future__ import annotations

from dataclasses import dataclass


@dataclass(frozen=True)
class On:
    boards: str
    how: str


@dataclass(frozen=True)
class Hidden:
    reason: str
    how: str


@dataclass(frozen=True)
class Missing:
    gap: str
    how: str


@dataclass(frozen=True)
class Gap:
    kind: str
    title: str
    what: str
    fix: str


@dataclass(frozen=True)
class Journey:
    title: str
    steps: tuple[tuple[str, str], ...]
    end: str
    gaps: str = ""


TERMINAL = "Terminal only, by design: the app cannot start it"

STATES: dict[str, dict[str, On | Hidden | Missing]] = {
    "sm-host": {
        "fresh": Hidden("there is no app on a bare Mac", "Before the first install"),
        "bootstrapped": Hidden("the app is installed later in the restore", "Terminal, the bootstrap script"),
        "converged": On("EmptyPlan OverviewLight", "Setup says that this Mac matches the plan"),
        "drifted": On("SetupLight PasswordNeeded", "Setup lists the plan steps, Needs You the ones that only Noa can do"),
        "degraded": On("OverviewLight ManyFailedOverview", "Overview says Attention needed"),
        "upgrading": Hidden(TERMINAL, "Terminal, `minihost upgrade --apply`"),
        "restoring": Hidden(TERMINAL, "Terminal, `minihost restore --apply`"),
        "awaiting_human": On("NeedsYouRestore", "Terminal prints one command and stops with exit 5. Needs You shows it too"),
    },
    "sm-job": {
        "absent": Hidden("a job that does not exist has no row", "Not in `minihost.toml` yet"),
        "staged": Hidden("it lasts for a moment inside one apply", "Setup, Apply Plan"),
        "loaded": On("JobsLight FewJobs", "Jobs, the row shows the run state of machine 5"),
        "healthy": On("JobsLight", "Jobs, the row"),
        "drifted": On("SetupLight", "Setup, a plan step for the job"),
        "failing": On("JobsLight MotionFailed", "Jobs, the row says Failed"),
        "rolling_back": On("RollbackRunning", "Setup, Rollback Latest"),
        "retired": Hidden("a job that was taken out has no row", "Taken out of `minihost.toml`, then an apply"),
    },
    "sm-apply": {
        "idle": On("EmptyPlan", "Setup"),
        "planned": On("SetupLight SheetApplyLight ApplyRefused", "Setup, Preview Plan or Apply Plan. When the plan changed, the sheet says so"),
        "preflight_ok": On("ApplyRunning", "Run Apply in the sheet"),
        "applying": On("ApplyRunning", "Run Apply in the sheet"),
        "verifying": On("ApplyRunning", "Run Apply in the sheet"),
        "committed": On("ApplyDone", "The sheet closes, Setup says Applied. Rollback Latest is off, a good apply has no undo"),
        "rolling_back": On("ApplyRunning RollbackRunning", "A step failed, or Rollback Latest"),
        "rolled_back": On("ApplyFailed RollbackDone", "The sheet says what was undone"),
        "partial_failed": On("ApplyCutOff RollbackFailed StuckChange NeedsYouStuck", "The undo failed, or the Mac died during a change"),
    },
    "sm-device": {
        "planned": On("NetworkDevices", "Network, Fleet Devices. The change itself is Terminal only"),
        "joining": On("NetworkDevices", "Network, Fleet Devices, while `device add` runs in Terminal"),
        "joined": On("NetworkScrolledLight NetworkDevices", "Network, Fleet Devices: Online"),
        "draining": On("NetworkDevices", "Network, Fleet Devices, while `device remove` runs in Terminal"),
        "removed": Hidden("a removed device has no row", "Terminal, `minihost device remove`"),
    },
    "sm-run-state": {
        "waiting": On("JobsNoResult", "Jobs, a job that is not loaded or has no answer"),
        "scheduled": On("JobsNoResult", "Jobs, a job that never ran"),
        "running": On("JobsLight", "Jobs"),
        "ok": On("JobsLight", "Jobs"),
        "failed": On("JobsLight MenuBarLight ManyFailedOverview", "The menu bar, Overview or Jobs"),
    },
    "sm-lock": {
        "free": On("SheetApplyLight", "Setup, Apply Plan"),
        "held": On("SheetBlocked SheetReasons", "Setup, Apply Plan while another run holds the lock"),
    },
    "sm-restore-phase": {
        "pending": Hidden(TERMINAL, "Terminal, `minihost restore --apply`"),
        "checking": Hidden(TERMINAL, "Terminal, `minihost restore --apply`"),
        "acting": Hidden(TERMINAL, "Terminal, `minihost restore --apply`"),
        "gated": On("NeedsYouRestore", "Terminal prints one command and stops with exit 5. Needs You shows it too"),
        "failed": Hidden(TERMINAL, "Terminal, exit 4"),
        "done": Hidden(TERMINAL, "Terminal"),
    },
    "sm-refresh": {
        "empty": On("CliMissing FirstLoadOverview", "The app starts, or its first read failed"),
        "loading": On("FirstLoadOverview FirstLoadJobs", "The app starts"),
        "fresh": On("OverviewLight", "Any page after a good read"),
        "refreshing": On("RefreshingJobs MotionRefresh", "Refresh, or the clock"),
        "stale": On("StaleOverview StaleJobs StaleNetwork StaleMenu CliCrashed CliBadJson", "Any page after a failed read"),
    },
    "sm-sheet": {
        "closed": On("SetupLight", "Setup"),
        "reading": On("SheetReading", "Setup, Rollback Latest, or Apply Plan before the plan was read"),
        "ready": On("SheetApplyLight SheetRollbackLight", "Setup, Apply Plan or Rollback Latest"),
        "blocked": On("SheetBlocked SheetReasons", "Setup, Apply Plan or Rollback Latest when nothing can run"),
        "running": On("ApplyRunning RollbackRunning", "Run Apply or Run Rollback"),
        "failed": On("ApplyFailed RollbackFailed", "A step failed, or the CLI gave no answer"),
    },
    "sm-handoff": {
        "none": On("JobsLight", "Jobs, a failed job, Hand to agent"),
        "asking": On("HandAskLight HandAskAgain", "Hand to agent"),
        "sending": On("HandRunningLight MotionSend", "Send"),
        "not_sent": On("HandFailedLight HandDismiss", "Orca did not start the automation. After a Mac restart the card has Dismiss in place of Cancel"),
        "not_sure": On("HandUnsureLight", "No answer in 30 seconds"),
        "with_agent": On("HandSent HandDoneLight OverviewAgent MenuAgent IssueFlowLight", "Jobs, the job, after a send that worked. A failure of the first 15 minutes is one quiet line, card 3c of IssueFlowLight"),
        "no_news": On("HandQuietLight OverviewQuiet MenuQuiet HandClosed", "Jobs, the job, four hours after Send, or after Close on Not sure"),
        "failed_again": On("HandAgainLight OverviewAgain", "Jobs, the job, after it ran and failed"),
        "fixed": On("HandFixedLight OverviewFixed", "Jobs, the job, for one day after it worked"),
    },
    "sm-node": {
        "unread": On("NodeStates", "The first start, before any answer of that node"),
        "up": On("OverviewLight NodeStates", "Overview, All machines"),
        "away": On("NodesAsleep NodeStates", "Jobs or Overview while the Air sleeps"),
        "old": On("NodeStates", "Any page while a node does not answer"),
        "refused": On("NodesNeedsYou NodeStates", "Needs You, one line per node"),
        "isolated": On("NodeStates OverviewLight", "Overview, the row of the work gateway"),
    },
    "sm-setup": {
        "welcome": On("FirstScreen FirstReads FirstProfile FirstBadFile FirstFailed FirstRemoved", "The first start, also with a profile. Again after a read that got nothing, or a removal that stopped halfway"),
        "sample": On("FirstSample", "The first window, Show sample data. A proposal"),
        "scanning": On("FirstFilling FirstFillingMore", "Look at this Mac, or Try again. Overview fills part by part"),
        "watching": On("FirstOverview FirstNone FirstMany FirstLate FirstRefused FirstJobs FirstJobsPlain FirstJobsMany FirstKept FirstPane FirstName FirstNamed FirstSettings MoveArrived MoveOpen MoreNotNow MoreTwo OtherOverview OtherJobs OtherNetwork OtherSetup OtherNeedsYou OtherSettings OtherCommand OtherSettingsCommand EdgeCompanyDay EdgeCompanySetup EdgeYesGone EdgeCompanyNow SettingsFive MachOverview MoveNeedsYou", "By itself, when the first read ends"),
        "trying": On("FirstGroups", "Jobs, Show in the line above the list. Later Settings, Propose groups"),
        "managing": On("ManageFirst ManageRun ManageJob ManageChanged ManageOn ManageBack ManageTaken ManageMore ManageMoreOn ManageWholeOn ManageJobs ManageWhole ManageRestart ManagePassword ManageRestarted", "Setup, Let it change things. It is a yes of its own"),
        "leaving": On("LeaveList LeaveLeft", "Settings, Remove"),
        "left": On("LeaveDone LeaveKept", "Remove, when everything is gone. Or Leave it there: the page names what is left"),
    },
    "sm-add": {
        "closed": On("OtherSettings SettingsFive MachList MachRemoved LinScriptGone LinScriptChanged LinScriptOld LinLineGone", "Settings, or its page Machines. Also the page of a machine whose script or line is wrong"),
        "address": On("AddAddress AddWrong AddAsleep AddTwice", "Add a machine. Again after an address that did not work"),
        "asking": On("AddAsking", "Next"),
        "needs": On("AddLinuxNeeds AddScript AddMacNeeds AddNasNeeds AddTrueNeeds AddKeyRefused AddNotHeld AddNasRefused AddAgain", "The machine said what it is. Again after a refusal, and with Set up again"),
        "checking": On("AddChecking AddAgainChecking", "Check now"),
        "ready": On("AddLinuxReady AddMacReady AddNasReady AddTrueReady AddUpOnly AddNoPlace AddCopied", "The key works, or the machine has no place yet"),
    },
    "sm-thing": {
        "not_seen": On("WideStates WideScan WideFirst", "Nothing answered. The first scan starts here"),
        "seen": On("WideStates WideScan WideScanHome WideSeen WidePale WideNewThing", "A scan found an address, and nothing says yet what it is"),
        "known": On("WideStates WideScan WideSeen", "It said what it is, or you said it, or it is back after a silence"),
        "read": On("WideStates WideScan WidePlaces WideMap", "Its numbers were read"),
        "linked": On("WideStates WideScan WideMap WideBroken WideMapList", "The router, or the thing itself, says what it hangs on"),
        "old": On("WideStates WideMapOld", "It does not answer, or Mini Host was closed for a time"),
        "gone": On("WideStates", "Silent for 14 days. In the list, under Gone"),
        "not_ours": On("WideStates WideMap", "Not Mine, Hide It, in the panel of a thing"),
    },
}

EVENTS: dict[str, dict[str, str]] = {
    "sm-host": {
        "bootstrap_ok": "Terminal",
        "bootstrap_fail": "Terminal",
        "plan_clean": "Refresh, or by its pace, 5 minutes with a window open and 60 without",
        "drift_detected": "Refresh, or by its pace, 5 minutes with a window open and 60 without",
        "apply_ok": "Run Apply",
        "apply_partial_fail": "Run Apply, then a failure",
        "health_fail": "By itself",
        "upgrade_start": "Terminal",
        "upgrade_ok": "By itself",
        "upgrade_fail": "By itself",
        "restore_start": "Terminal",
        "restore_ok": "By itself",
        "restore_fail": "By itself",
        "rollback_ok": "Run Rollback, or Terminal",
        "human_gate_hit": "By itself",
        "human_gate_cleared": "Terminal, the same command again",
    },
    "sm-job": {
        "stage_ok": "Run Apply",
        "stage_refused": "Run Apply",
        "bootstrap_ok": "Run Apply",
        "bootstrap_fail": "Run Apply, then a failure",
        "probe_ok": "By itself",
        "probe_fail": "By itself",
        "config_drift": "A file changed",
        "apply_update": "Run Apply",
        "update_refused": "Run Apply",
        "rollback_ok": "By itself, or Run Rollback",
        "rollback_fail": "By itself, or Run Rollback",
        "retire": "Run Apply, the job is out of the file",
    },
    "sm-apply": {
        "plan_created": "Refresh, or Preview Plan",
        "preflight_pass": "Run Apply",
        "preflight_fail": "Run Apply",
        "step_ok": "By itself",
        "all_steps_ok": "By itself",
        "step_fail": "By itself",
        "verify_ok": "By itself",
        "verify_fail": "By itself",
        "rollback_ok": "By itself, or Run Rollback",
        "rollback_fail": "By itself, or Run Rollback",
        "process_killed": "A power cut, or the run was killed",
        "reset": "By itself. From `partial_failed`: Terminal, `rollback --ack-reset`",
    },
    "sm-device": {
        "join_start": "Terminal, `device add`",
        "human_gate_hit": "By itself, exit 5",
        "join_ok": "By itself",
        "join_fail": "By itself",
        "drain_start": "Terminal, `device remove`",
        "drain_ready": "By itself",
        "revoke_ok": "By itself",
        "revoke_fail": "By itself",
        "rollback_ok": "By itself",
        "replan": "Terminal, `device add` again",
    },
    "sm-run-state": {
        "loaded": "Run Apply, or a login",
        "has_process": "Its schedule, or Run again",
        "exit_zero": "By itself",
        "exit_not_zero": "By itself",
        "unloaded": "Terminal, or an apply",
        "mac_restart": "The Mac restarts",
        "loops": "By itself",
        "loop_over": "By itself",
    },
    "sm-lock": {
        "acquire": "Run Apply, Run Rollback, or Terminal",
        "release": "By itself",
        "owner_dies": "The run was killed",
    },
    "sm-restore-phase": {
        "phase_start": "Terminal",
        "check_ok": "By itself",
        "check_fail": "By itself",
        "action_ok": "By itself",
        "action_fail": "By itself",
        "run_again": "Terminal, the same command again",
    },
    "sm-refresh": {
        "read_start": "Start, Refresh, or the clock",
        "read_ok": "By itself",
        "read_fail": "By itself",
    },
    "sm-sheet": {
        "open": "Apply Plan or Rollback Latest",
        "preview_ok": "By itself",
        "preview_fail": "By itself",
        "confirm": "Run Apply or Run Rollback",
        "cancel": "Cancel",
        "run_ok": "By itself",
        "run_failed": "By itself",
        "refused": "By itself",
        "no_answer": "By itself, after 90 seconds",
        "try_again": "Try again",
    },
    "sm-handoff": {
        "resume": "The app starts",
        "request": "Hand to agent, or Send again",
        "cancel": "Cancel or Close",
        "confirm": "Send, or Try again",
        "write_fail": "By itself",
        "send_fail": "By itself",
        "send_ok": "By itself",
        "send_timeout": "By itself, after 30 seconds",
        "packet_taken": "Bot watch",
        "run_ok": "The schedule, Run again, or an agent",
        "run_failed": "The schedule, Run again, or an agent",
        "ok_without_run": "The Mac restarts",
        "time_up": "Time",
        "job_gone": "An apply or an agent took the job out",
        "dismiss": "Dismiss",
    },
    "sm-node": {
        "mark_isolated": "`minihost.toml`",
        "resume": "Every read",
        "read_start": "Start, Refresh, or every fifth minute",
        "read_ok": "By itself",
        "no_answer": "By itself",
        "denied": "By itself",
        "watch_ok": "By itself",
        "watch_fail": "By itself",
        "watch_denied": "By itself",
        "action_request": "Run again, Apply Plan or Hand to agent",
    },
    "sm-setup": {
        "resume": "The app opens",
        "look": "Look at this Mac, or Try again",
        "bring_profile": "A double click on the saved file, or Open profile in Settings",
        "scan_slow": "30 seconds are over",
        "scan_ok": "The first read ended",
        "scan_fail": "Nothing could be read",
        "show_groups": "Show above the list, or Propose groups in Settings",
        "take_groups": "Keep",
        "leave_groups": "Not now",
        "show_sample": "Show sample data",
        "leave_sample": "Back to the start",
        "leave_machine_row": "Not now, in the row Another machine?",
        "rename": "Rename on the card of a job, then Save name",
        "stop": "Back, Cancel, Start again, or another page while the groups are only shown",
        "save_profile_file": "Save profile",
        "allow_changes": "Allow",
        "only_look": "Only look again",
        "leave": "Settings, Remove",
        "leave_ok": "Remove or Try again in the sheet, and all is gone",
        "leave_fail": "Remove in the sheet, and a thing is left",
        "leave_there": "Leave it there",
        "login_on": "Settings, Open at login, on",
        "login_off": "Settings, Open at login, off",
    },
    "sm-add": {
        "open": "Settings, Add a machine",
        "ask": "Next",
        "known_kind": "The machine says that it is a Mac, a Linux machine or a NAS",
        "other_kind": "It is something else, or it does not say",
        "no_name": "Nobody has this name or address",
        "no_answer": "It is silent for 10 seconds",
        "check": "Check now",
        "up_or_down": "Only up or down",
        "check_ok": "The read worked, in whole or in part",
        "denied": "The key, the reader or the API key was refused",
        "script_wrong": "The script there is gone, changed or too old",
        "not_held": "The machine does not hold the key to one command",
        "repair": "Set up again, on the page of a machine",
        "add": "Add",
        "back": "Back",
        "cancel": "Cancel",
    },
    "sm-thing": {
        "answers": "Each scan, by itself",
        "says_what": "Each scan, by itself",
        "told": "One press in the panel of the pale one: AI Computer, Small PC, Server",
        "numbers": "Each scan, by itself, with the right that was given",
        "cable": "Each scan, by itself",
        "cable_gone": "Each scan, by itself",
        "silent": "Each scan, by itself",
        "too_long": "14 days are over",
        "remove": "Remove, in the list under Gone",
        "not_mine": "Not Mine, Hide It",
        "mine": "A machine of mine, or A thing of my home",
    },
}

MOVES: dict[str, str] = {}

# An isolated node stays so until Noa takes the rule out of minihost.toml. The next read then starts from the beginning.
ENDS: dict[str, str] = {"sm-restore-phase": "done", "sm-node": "isolated", "sm-setup": "left", "sm-add": "closed"}

UNTESTED: dict[str, str] = {
    "sm-host": "H1r H2 H5 H6 H6r H7 H8 H9 H9r H10 H14 H14r H16 H17 H18 H20 H20r H21 H22 H23 H24 H26r H29 H30 H33 H36",
    "sm-job": "J2 J3a J3b J3c J4 J5 J8 J9a J9b J10 J11 J13a J13c J13e J14 J15b J16a J16b J16c J16d J16f J17 J18 J19 J20a J20b "
    "J21a J21b J21c J21d J21e J21f J22 J23 J24 J25 J26a J26b J29a J29b J29c J29d J29e J30",
    "sm-apply": "A18",
    "sm-run-state": "R12",
}

GAPS: dict[str, Gap] = {
    "app-reads-runs": Gap(
        "Missing data",
        "The app does not show what the CLI knows about runs",
        "`minihost status` has `run_count`, `boot_time`, `last_result`, `day_runs` and `failure`. The app reads none of them. A job that failed before a Mac restart is `scheduled` with its old failure in `last_result`, and the app says Never run, with no word about the failure. A crash loop shows as Failed, without its own word.",
        "Read the fields, before the rest of machine 10 is built. Show the last result of a job that did not run yet, and say Crash loop.",
    ),
    "undo-after-apply": Gap(
        "Dead end, the app and the boards disagree",
        "Undo after a good apply is still promised in the app",
        "The app on main says: You can still undo it with Rollback Latest. `sm-apply` and the CLI say no: `minihost rollback` answers `tx_already_committed`, exit 3, and a Go test holds that. The boards say it right now: Rollback Latest is off when there is nothing to undo.",
        "Take the sentence out of the app, and switch the button off when no change is open. Whether an undo of the last good apply is wanted is a choice for the owner.",
    ),
    "stuck-change": Gap(
        "Dead end",
        "A change that is stuck has no way out in the app",
        "After `partial_failed` every apply is refused. When Rollback Latest fails again, or the journal is from an upgrade or a device change, only `minihost rollback --ack-reset` in Terminal ends it. The boards StuckChange and NeedsYouStuck show that command.",
        "Build the two boards. The CLI has to send the command, the app must not write it by itself.",
    ),
    "cut-off-change": Gap(
        "Nobody is told",
        "A change that was cut off shows on Setup only",
        "The Mac dies during an apply. After the next start Overview, the sidebar and the menu bar say nothing about it. Setup says it when it reads the apply preview.",
        "One line on Needs You while a journal is open.",
    ),
    "no-real-packet": Gap(
        "Not proven",
        "No real packet has gone through bot watch",
        "The one run of the automation had no packet to take: there is no `taken/` folder. Its text does not know a second packet or several jobs in one packet. The app keeps the newest 200 packets in `taken/`, for 90 days.",
        "Send one real failed job, look at the item in Orca, then change the text of the automation together with the packet.",
    ),
    "run-again-machine": Gap(
        "Missing machine",
        "Run again and the password step have no state machine",
        "RunRunning, RunDone, RunFailed, PasswordNeeded and PermissionTerminal are boards without a machine. Nothing says what comes after a script that was opened and failed: the item stays until a `.done` file is there. Run again stops a run in progress, because it uses `kickstart -k`.",
        "Two small machines, with a test per move.",
    ),
    "blocked-sheet": Gap(
        "Not in the app yet",
        "A sheet that cannot run shows the words of the CLI",
        "The sheet shows the words of the CLI, another minihost run is in progress (apply.lock held), and Cancel only. The boards SheetBlocked and SheetReasons say the reason in words, who runs since when, and offer Try again. The CLI knows the verb and the start time, but `apply` does not send them.",
        "Send both from `apply.lock` with the refusal, then build the two boards.",
    ),
    "restore-gate": Gap(
        "Nobody is told",
        "A restore that waits for a hand is not in the app",
        "The restore stops with exit 5 and prints one command. After a restart that window is gone. The app does not read `restore-state.json`. The board NeedsYouRestore shows the open step and the command to go on.",
        "`minihost status` sends the open gate, and Needs You shows it.",
    ),
    "old-without-error": Gap(
        "Missing move",
        "Numbers can get old without a failed read",
        "After sleep, or when the app hangs, old numbers count as old by their age alone. `sm-refresh` has no move for that. The app does it since PR 7042.",
        "Add `fresh` to `stale` on age, with its test.",
    ),
}

JOURNEYS: tuple[Journey, ...] = (
    Journey(
        "First start with no helper",
        (
            ("F1", "Checking this Mac..."),
            ("F3", "Mini Host cannot find its helper, and where it looked"),
            ("F1 F2", "Install it, press Try again, and the numbers come"),
        ),
        "Works in the design and in the app.",
    ),
    Journey(
        "A job fails at night, Noa opens the app in the morning",
        (
            ("R2 R4", "The menu bar icon has a dot. The app sends nothing to a phone, that is the work of Watchkeeper"),
            ("W1", "Jobs, the failed job, its log, Hand to agent"),
            ("W3 W6", "Send. The agent has it since 07:50, and the number in the sidebar goes down"),
            ("W37", "Bot watch files an item in Orca and moves the packet"),
            ("R6 R3 W38", "The job runs again and works. Fixed at 08:12"),
            ("W59b", "One day later the green row is gone"),
        ),
        "Works in the design for a step of a parent. For a whole job the app has to read the run counter first.",
        "app-reads-runs no-real-packet",
    ),
    Journey(
        "It fails again, and the second try is cancelled",
        (
            ("W1 W3 W6", "The job is with the agent"),
            ("W39b", "It failed again at 08:12, and it counts again"),
            ("W49 W2a", "Send again shows the new packet. Cancel, and it still says failed again"),
            ("W49 W3 W6 W41c", "Sent again, four hours pass: No news"),
            ("W43 W3 W6 W38", "Send again from there, and the job works"),
        ),
        "Every state has a way out.",
    ),
    Journey(
        "A job of every 2 minutes fails while the agent has just begun",
        (
            ("W1 W3 W6 W37", "Send at 09:28, and bot watch takes the packet"),
            ("W39c", "The next run fails 35 seconds after Send. The card stays blue and says so in one line"),
            ("W38", "The agent repaired the job. The next run works: Fixed at 09:29"),
        ),
        "Works in the design and in the app.",
    ),
    Journey(
        "The Mac restarts while the agent has a job",
        (
            ("W1 W3 W6", "The job is with the agent"),
            ("R4 R9", "launchd forgets the failure"),
            ("W13a W40", "The app starts and still says that the agent has it since 07:50. Exit 0 with no run is not Fixed"),
            ("W41c", "Four hours after Send it is open again, although launchd knows no failure"),
        ),
        "Works in the design. A failed job that was not handed over is lost from the screen.",
        "app-reads-runs",
    ),
    Journey(
        "The app dies during a send, and Noa closes the card",
        (
            ("W1 W3", "Sending..."),
            ("R4 R9", "The Mac restarts, and launchd forgets the failure"),
            ("W13g W33", "Not sure it was sent. Exit 0 with no run changes nothing"),
            ("W11", "Close. The job stays open: Not sure the agent has it"),
            ("W43 W16 W2a", "Send again, the job fails once more, Cancel: it says failed again"),
            ("W49 W3 W6 W38", "Send again, and the job works"),
        ),
        "Works in the design. The failure is on the screen until the job works or Noa dismisses it.",
    ),
    Journey(
        "Apply is refused, read again, applied, undone",
        (
            ("A1b C2 C6", "Setup, Apply Plan, the steps, Run Apply"),
            ("A2i C12", "The plan changed, so nothing ran, and it is read again"),
            ("C3 C6", "The new steps are there. Run Apply again"),
            ("A2h A5 A10 A13 C10", "Applied 1 step at 07:53"),
            ("C1 C4 C9", "The app of today: Rollback Latest, the CLI refuses, `tx_already_committed`. On the boards the button is off"),
        ),
        "Works in the design. In the app the last step is a dead end, against its own text.",
        "undo-after-apply",
    ),
    Journey(
        "The Mac loses power during an apply",
        (
            ("L1 A1b A2h A5 A12", "Dark"),
            ("L4", "The lock is free again, the journal stays open"),
            ("F1 F2", "The app starts. Setup says that the last change stopped halfway. Overview says nothing"),
            ("C1 C4 C9", "Setup, Apply Plan: The last change stopped halfway. Undo it first"),
            ("C1 C3 C6 A21 C10", "Rollback Latest undoes the steps"),
        ),
        "Works in the design from Setup on. A rollback that fails again needs one command, on Needs You.",
        "stuck-change cut-off-change",
    ),
    Journey(
        "The Air sleeps during a read",
        (
            ("N2a N8 N10a", "Overview says Asleep, in gray. The last rows stay and do not count as failed"),
            ("N17", "Run on the Air: the button is off"),
            ("N13 N14", "The Air wakes up, its rows are new"),
            ("N12a", "It is still view only"),
        ),
        "Works in the design. A failed job on the Air cannot be handed to the agent, so it stays open.",
    ),
    Journey(
        "Another run holds the lock",
        (
            ("L1", "Somebody runs an apply in Terminal"),
            ("L2 C1 C4", "Setup, Apply Plan: Another run is changing the Mini, and since when"),
            ("C9", "Cancel, or wait and press Try again"),
            ("L3 C1 C3", "Open the sheet again after the other run ended"),
        ),
        "Works in the design. The app of today shows the words of the CLI only.",
        "blocked-sheet",
    ),
    Journey(
        "A password step waits",
        (
            ("H11", "The plan has a step that only Noa can do"),
            ("C1 C4 C9", "Apply Plan shows the reason, the button is off"),
            ("H17", "Needs You, Open in Terminal, the password. A `.done` file ends the item, and the plan is clean"),
        ),
        "Works when the script works. When it fails or its window is closed, the item just stays, and no machine says so.",
        "run-again-machine",
    ),
    Journey(
        "Restore after a restart",
        (
            ("H3 P1 P6 H34", "Terminal prints one command and stops, exit 5"),
            ("H35 P10", "The Mac restarted. Needs You has the step and the command to go on: `minihost restore --apply`"),
            ("P5 P8 P4 H31", "It checks the open phase again and goes on to the end"),
        ),
        "Works in the design. Nothing in the app of today says that a restore is waiting.",
        "restore-gate",
    ),
    Journey(
        "Somebody else opens Mini Host for the first time",
        (
            ("S1g", "A small window with one sentence and one button. What it reads is behind a link"),
            ("S2 S5", "Look at this Mac. Overview fills part by part, a failed job first, and then everything is there"),
        ),
        "Drawn, not in the app yet.",
    ),
    Journey(
        "They only want to see what it is",
        (
            ("S37 S38", "Show sample data. Overview with made up data, and the words Sample data on every page. Back to the start"),
        ),
        "Drawn, a proposal. Not in the app yet.",
    ),
    Journey(
        "They have one Mac and want no other machine",
        (
            ("S39", "The last row of Overview says that more machines are possible. Not now, and the row is gone. Settings keeps the way"),
        ),
        "Drawn, not in the app yet.",
    ),
    Journey(
        "They want groups, and another name for one job",
        (
            ("S31 S34b", "Jobs says that 9 jobs fit into 3 groups. Show, and Back: nothing changed"),
            ("S31 S33b", "Show again, and Keep"),
            ("S29", "The card of a job, Rename, Save name. The label stays"),
        ),
        "Drawn, not in the app yet.",
    ),
    Journey(
        "They do not want groups, and later they do",
        (
            ("S35", "Not now. The line is gone and does not come back"),
            ("S31 S33b", "Settings, Propose groups, Keep"),
        ),
        "Drawn, not in the app yet.",
    ),
    Journey(
        "One disk does not answer in the first read",
        (
            ("S2 S4a", "After 30 seconds everything else is there. The disk says Not read yet and is asked again every 5 minutes"),
        ),
        "Drawn, not in the app yet.",
    ),
    Journey(
        "They let it change things, and take that back",
        (
            ("S17b", "A failed job, Let it run jobs, Allow. The job runs again and works"),
            ("S21", "Setup, Change: jobs of the whole Mac too. macOS asks for the password each time"),
            ("S22b", "Only look again. The names stay"),
        ),
        "Drawn, not in the app yet. Today a change needs the plan, the root helper and the file of Noa.",
    ),
    Journey(
        "A new Mac",
        (
            ("S16", "Save profile on the old Mac"),
            ("S1g S3a S2 S5", "On the new Mac: a double click on the file, Look at this Mac. Overview says that 11 of the 14 jobs are here"),
            ("S27a", "Who pressed the button first opens the file later, in Settings. Where problems would go stays off"),
        ),
        "Drawn, not in the app yet.",
    ),
    Journey(
        "They leave, and one thing cannot be removed",
        (
            ("S18", "Settings, Remove: what goes and what stays"),
            ("S26 S45", "1 thing is left, a password in the Keychain. Leave it there. The last page says what is left and where"),
        ),
        "Drawn, not in the app yet.",
    ),
    Journey(
        "They leave, and everything goes",
        (
            ("S18 S25", "Settings, Remove. Only the app itself is left, and it goes to the Trash"),
        ),
        "Drawn, not in the app yet.",
    ),
    Journey(
        "They want it to start by itself",
        (
            ("S41", "Setup says Not allowed. Settings, Open at login, on"),
            ("S43", "The same switch, off again"),
        ),
        "Drawn, not in the app yet.",
    ),
    Journey(
        "They stop in the middle of leaving",
        (
            ("S18 S26", "Settings, Remove. The profile went, a password in the Keychain is left"),
            ("S24c", "Start again: the first window, with a line that says what was removed and what is left"),
        ),
        "Drawn, not in the app yet.",
    ),
    Journey(
        "The app opens again, and may not change things any more",
        (
            ("S1i", "The yes is not in the profile any more. Overview says so, and the app only looks"),
            ("S17b", "Setup, Let it change things: a new yes"),
            ("S1h", "Later a company manages this Mac. Overview says so, and the app only looks"),
        ),
        "Drawn, not in the app yet.",
    ),
    Journey(
        "They add a Linux machine, and the key is refused once",
        (
            ("M1 M2 M3b", "Settings, Add a machine, Garage box, Next. It is a Linux machine, and it needs a key"),
            ("M7 M11", "Check now, before the command ran. Garage box refused the key"),
            ("M7 M10b M13", "The command ran in Terminal. Check now, what it reads, Add. The key can only run the script"),
        ),
        "Drawn, not in the app yet.",
    ),
    Journey(
        "A wrong address, a machine that sleeps, and one that is there already",
        (
            ("M1 M2 M5", "No machine has this name"),
            ("M2 M6", "The right name, and it sleeps"),
            ("M2 M3a M15a", "Another address, but this machine stands in the list already. Cancel, nothing is saved"),
        ),
        "Drawn, not in the app yet.",
    ),
    Journey(
        "They run the command, and do not want the machine after all",
        (
            ("M1 M2 M3b M15c", "The command made a key. Cancel, and the half of the key on this Mac is gone"),
        ),
        "Drawn, not in the app yet.",
    ),
    Journey(
        "They add a NAS with a second factor",
        (
            ("M1 M2 M3b", "Backup NAS is a TrueNAS. It needs an API key, and the key does not ask for the second factor"),
            ("M7 M10b M13", "Check now, the pools and the tasks, Add"),
        ),
        "Drawn, not in the app yet.",
    ),
    Journey(
        "Somebody deletes the script on a machine",
        (
            ("M18 M7 M16a", "Its page says that the script is gone. Set up again, Check now before the command ran"),
            ("M7 M10a", "The command ran. Check now, and the page has fresh numbers. Names and choices stayed"),
        ),
        "Drawn, not in the app yet.",
    ),
    Journey(
        "A machine does not hold the key to one command",
        (
            ("M1 M2 M3b", "A Linux machine, and it needs the key"),
            ("M7 M17", "The check could do more than run the script. The app forgets the key"),
            ("M8 M24", "Only up or down, Add. No key and no secret is kept"),
        ),
        "Drawn, not in the app yet.",
    ),
    Journey(
        "They add a machine that has no place yet",
        (
            ("M1 M2 M4 M24", "A Windows machine. Up or down works, and Copy the request asks for more"),
            ("M1 M2 M3b M8 M24", "A Linux machine without a key: only up or down"),
        ),
        "Drawn, not in the app yet.",
    ),
    Journey(
        "A scan finds the storage box, and later it is silent",
        (
            ("T1 T2", "A pale shape with a broken line, then its own drawing"),
            ("T4 T7", "The light, the word and the level, then its cable"),
            ("T10c", "No answer: paler, and the word says how old"),
            ("T11 T4", "It is back, and its numbers are read again"),
        ),
        "In the app in part: the scan, the shapes, and a storage box that needs a look.",
    ),
)
