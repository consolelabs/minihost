# Mini Host Flow Map

Written by `sim/flow_map.py`. Never edit it by hand: change `flow_boards.py`, a machine or a test, then run the script.

Every state and every move of every machine, with the board that shows it, the test that covers it and the way a person gets there. A new state without a board, or a new move without a test, fails `flow_map.py --check`.

## Result

| Machine | States | On a board | Not in the app, with a reason | Board missing | Moves | With a test | No test |
|---|---|---|---|---|---|---|---|
| `sm-host` | 8 | 4 | 4 | 0 | 49 | 23 | 26 |
| `sm-job` | 8 | 5 | 3 | 0 | 60 | 16 | 44 |
| `sm-apply` | 9 | 9 | 0 | 0 | 34 | 33 | 1 |
| `sm-device` | 5 | 4 | 1 | 0 | 19 | 19 | 0 |
| `sm-run-state` | 5 | 5 | 0 | 0 | 15 | 14 | 1 |
| `sm-lock` | 2 | 2 | 0 | 0 | 4 | 4 | 0 |
| `sm-restore-phase` | 6 | 1 | 5 | 0 | 14 | 14 | 0 |
| `sm-refresh` | 5 | 5 | 0 | 0 | 8 | 8 | 0 |
| `sm-sheet` | 6 | 6 | 0 | 0 | 15 | 15 | 0 |
| `sm-handoff` | 9 | 9 | 0 | 0 | 114 | 114 | 0 |
| `sm-node` | 6 | 6 | 0 | 0 | 48 | 48 | 0 |
| `sm-setup` | 8 | 8 | 0 | 0 | 57 | 57 | 0 |
| `sm-add` | 6 | 6 | 0 | 0 | 32 | 32 | 0 |
| `sm-thing` | 8 | 8 | 0 | 0 | 29 | 29 | 0 |
| All | 91 | 78 | 13 | 0 | 498 | 426 | 72 |

## Gaps, in order of harm

| # | Kind | Gap | What to do |
|---|---|---|---|
| 1 | Missing data | **The app does not show what the CLI knows about runs.** `minihost status` has `run_count`, `boot_time`, `last_result`, `day_runs` and `failure`. The app reads none of them. A job that failed before a Mac restart is `scheduled` with its old failure in `last_result`, and the app says Never run, with no word about the failure. A crash loop shows as Failed, without its own word. | Read the fields, before the rest of machine 10 is built. Show the last result of a job that did not run yet, and say Crash loop. |
| 2 | Dead end, the app and the boards disagree | **Undo after a good apply is still promised in the app.** The app on main says: You can still undo it with Rollback Latest. `sm-apply` and the CLI say no: `minihost rollback` answers `tx_already_committed`, exit 3, and a Go test holds that. The boards say it right now: Rollback Latest is off when there is nothing to undo. | Take the sentence out of the app, and switch the button off when no change is open. Whether an undo of the last good apply is wanted is a choice for the owner. |
| 3 | Dead end | **A change that is stuck has no way out in the app.** After `partial_failed` every apply is refused. When Rollback Latest fails again, or the journal is from an upgrade or a device change, only `minihost rollback --ack-reset` in Terminal ends it. The boards StuckChange and NeedsYouStuck show that command. | Build the two boards. The CLI has to send the command, the app must not write it by itself. |
| 4 | Nobody is told | **A change that was cut off shows on Setup only.** The Mac dies during an apply. After the next start Overview, the sidebar and the menu bar say nothing about it. Setup says it when it reads the apply preview. | One line on Needs You while a journal is open. |
| 5 | Not proven | **No real packet has gone through bot watch.** The one run of the automation had no packet to take: there is no `taken/` folder. Its text does not know a second packet or several jobs in one packet. The app keeps the newest 200 packets in `taken/`, for 90 days. | Send one real failed job, look at the item in Orca, then change the text of the automation together with the packet. |
| 6 | Missing machine | **Run again and the password step have no state machine.** RunRunning, RunDone, RunFailed, PasswordNeeded and PermissionTerminal are boards without a machine. Nothing says what comes after a script that was opened and failed: the item stays until a `.done` file is there. Run again stops a run in progress, because it uses `kickstart -k`. | Two small machines, with a test per move. |
| 7 | Not in the app yet | **A sheet that cannot run shows the words of the CLI.** The sheet shows the words of the CLI, another minihost run is in progress (apply.lock held), and Cancel only. The boards SheetBlocked and SheetReasons say the reason in words, who runs since when, and offer Try again. The CLI knows the verb and the start time, but `apply` does not send them. | Send both from `apply.lock` with the refusal, then build the two boards. |
| 8 | Nobody is told | **A restore that waits for a hand is not in the app.** The restore stops with exit 5 and prints one command. After a restart that window is gone. The app does not read `restore-state.json`. The board NeedsYouRestore shows the open step and the command to go on. | `minihost status` sends the open gate, and Needs You shows it. |
| 9 | Missing move | **Numbers can get old without a failed read.** After sleep, or when the app hangs, old numbers count as old by their age alone. `sm-refresh` has no move for that. The app does it since PR 7042. | Add `fresh` to `stale` on age, with its test. |

Moves without any test, 72 in all. A test of the simulator, of Go or of Swift counts:

| Machine | Moves |
|---|---|
| `sm-host` | `H1r`, `H2`, `H5`, `H6`, `H6r`, `H7`, `H8`, `H9`, `H9r`, `H10`, `H14`, `H14r`, `H16`, `H17`, `H18`, `H20`, `H20r`, `H21`, `H22`, `H23`, `H24`, `H26r`, `H29`, `H30`, `H33`, `H36` |
| `sm-job` | `J2`, `J3a`, `J3b`, `J3c`, `J4`, `J5`, `J8`, `J9a`, `J9b`, `J10`, `J11`, `J13a`, `J13c`, `J13e`, `J14`, `J15b`, `J16a`, `J16b`, `J16c`, `J16d`, `J16f`, `J17`, `J18`, `J19`, `J20a`, `J20b`, `J21a`, `J21b`, `J21c`, `J21d`, `J21e`, `J21f`, `J22`, `J23`, `J24`, `J25`, `J26a`, `J26b`, `J29a`, `J29b`, `J29c`, `J29d`, `J29e`, `J30` |
| `sm-apply` | `A18` |
| `sm-run-state` | `R12` |

## Journeys

Each one is walked over the machines: a move has to start where the last move of its machine ended. How a person sees it is the design, not always the app of today.

### 1. First start with no helper

| Moves | What a person sees |
|---|---|
| `F1` | Checking this Mac... |
| `F3` | Mini Host cannot find its helper, and where it looked |
| `F1` `F2` | Install it, press Try again, and the numbers come |

Works in the design and in the app.

### 2. A job fails at night, Noa opens the app in the morning

| Moves | What a person sees |
|---|---|
| `R2` `R4` | The menu bar icon has a dot. The app sends nothing to a phone, that is the work of Watchkeeper |
| `W1` | Jobs, the failed job, its log, Hand to agent |
| `W3` `W6` | Send. The agent has it since 07:50, and the number in the sidebar goes down |
| `W37` | Bot watch files an item in Orca and moves the packet |
| `R6` `R3` `W38` | The job runs again and works. Fixed at 08:12 |
| `W59b` | One day later the green row is gone |

Works in the design for a step of a parent. For a whole job the app has to read the run counter first. Gap 1, 5.

### 3. It fails again, and the second try is cancelled

| Moves | What a person sees |
|---|---|
| `W1` `W3` `W6` | The job is with the agent |
| `W39b` | It failed again at 08:12, and it counts again |
| `W49` `W2a` | Send again shows the new packet. Cancel, and it still says failed again |
| `W49` `W3` `W6` `W41c` | Sent again, four hours pass: No news |
| `W43` `W3` `W6` `W38` | Send again from there, and the job works |

Every state has a way out.

### 4. A job of every 2 minutes fails while the agent has just begun

| Moves | What a person sees |
|---|---|
| `W1` `W3` `W6` `W37` | Send at 09:28, and bot watch takes the packet |
| `W39c` | The next run fails 35 seconds after Send. The card stays blue and says so in one line |
| `W38` | The agent repaired the job. The next run works: Fixed at 09:29 |

Works in the design and in the app.

### 5. The Mac restarts while the agent has a job

| Moves | What a person sees |
|---|---|
| `W1` `W3` `W6` | The job is with the agent |
| `R4` `R9` | launchd forgets the failure |
| `W13a` `W40` | The app starts and still says that the agent has it since 07:50. Exit 0 with no run is not Fixed |
| `W41c` | Four hours after Send it is open again, although launchd knows no failure |

Works in the design. A failed job that was not handed over is lost from the screen. Gap 1.

### 6. The app dies during a send, and Noa closes the card

| Moves | What a person sees |
|---|---|
| `W1` `W3` | Sending... |
| `R4` `R9` | The Mac restarts, and launchd forgets the failure |
| `W13g` `W33` | Not sure it was sent. Exit 0 with no run changes nothing |
| `W11` | Close. The job stays open: Not sure the agent has it |
| `W43` `W16` `W2a` | Send again, the job fails once more, Cancel: it says failed again |
| `W49` `W3` `W6` `W38` | Send again, and the job works |

Works in the design. The failure is on the screen until the job works or Noa dismisses it.

### 7. Apply is refused, read again, applied, undone

| Moves | What a person sees |
|---|---|
| `A1b` `C2` `C6` | Setup, Apply Plan, the steps, Run Apply |
| `A2i` `C12` | The plan changed, so nothing ran, and it is read again |
| `C3` `C6` | The new steps are there. Run Apply again |
| `A2h` `A5` `A10` `A13` `C10` | Applied 1 step at 07:53 |
| `C1` `C4` `C9` | The app of today: Rollback Latest, the CLI refuses, `tx_already_committed`. On the boards the button is off |

Works in the design. In the app the last step is a dead end, against its own text. Gap 2.

### 8. The Mac loses power during an apply

| Moves | What a person sees |
|---|---|
| `L1` `A1b` `A2h` `A5` `A12` | Dark |
| `L4` | The lock is free again, the journal stays open |
| `F1` `F2` | The app starts. Setup says that the last change stopped halfway. Overview says nothing |
| `C1` `C4` `C9` | Setup, Apply Plan: The last change stopped halfway. Undo it first |
| `C1` `C3` `C6` `A21` `C10` | Rollback Latest undoes the steps |

Works in the design from Setup on. A rollback that fails again needs one command, on Needs You. Gap 3, 4.

### 9. The Air sleeps during a read

| Moves | What a person sees |
|---|---|
| `N2a` `N8` `N10a` | Overview says Asleep, in gray. The last rows stay and do not count as failed |
| `N17` | Run on the Air: the button is off |
| `N13` `N14` | The Air wakes up, its rows are new |
| `N12a` | It is still view only |

Works in the design. A failed job on the Air cannot be handed to the agent, so it stays open.

### 10. Another run holds the lock

| Moves | What a person sees |
|---|---|
| `L1` | Somebody runs an apply in Terminal |
| `L2` `C1` `C4` | Setup, Apply Plan: Another run is changing the Mini, and since when |
| `C9` | Cancel, or wait and press Try again |
| `L3` `C1` `C3` | Open the sheet again after the other run ended |

Works in the design. The app of today shows the words of the CLI only. Gap 7.

### 11. A password step waits

| Moves | What a person sees |
|---|---|
| `H11` | The plan has a step that only Noa can do |
| `C1` `C4` `C9` | Apply Plan shows the reason, the button is off |
| `H17` | Needs You, Open in Terminal, the password. A `.done` file ends the item, and the plan is clean |

Works when the script works. When it fails or its window is closed, the item just stays, and no machine says so. Gap 6.

### 12. Restore after a restart

| Moves | What a person sees |
|---|---|
| `H3` `P1` `P6` `H34` | Terminal prints one command and stops, exit 5 |
| `H35` `P10` | The Mac restarted. Needs You has the step and the command to go on: `minihost restore --apply` |
| `P5` `P8` `P4` `H31` | It checks the open phase again and goes on to the end |

Works in the design. Nothing in the app of today says that a restore is waiting. Gap 8.

### 13. Somebody else opens Mini Host for the first time

| Moves | What a person sees |
|---|---|
| `S1g` | A small window with one sentence and one button. What it reads is behind a link |
| `S2` `S5` | Look at this Mac. Overview fills part by part, a failed job first, and then everything is there |

Drawn, not in the app yet.

### 14. They only want to see what it is

| Moves | What a person sees |
|---|---|
| `S37` `S38` | Show sample data. Overview with made up data, and the words Sample data on every page. Back to the start |

Drawn, a proposal. Not in the app yet.

### 15. They have one Mac and want no other machine

| Moves | What a person sees |
|---|---|
| `S39` | The last row of Overview says that more machines are possible. Not now, and the row is gone. Settings keeps the way |

Drawn, not in the app yet.

### 16. They want groups, and another name for one job

| Moves | What a person sees |
|---|---|
| `S31` `S34b` | Jobs says that 9 jobs fit into 3 groups. Show, and Back: nothing changed |
| `S31` `S33b` | Show again, and Keep |
| `S29` | The card of a job, Rename, Save name. The label stays |

Drawn, not in the app yet.

### 17. They do not want groups, and later they do

| Moves | What a person sees |
|---|---|
| `S35` | Not now. The line is gone and does not come back |
| `S31` `S33b` | Settings, Propose groups, Keep |

Drawn, not in the app yet.

### 18. One disk does not answer in the first read

| Moves | What a person sees |
|---|---|
| `S2` `S4a` | After 30 seconds everything else is there. The disk says Not read yet and is asked again every 5 minutes |

Drawn, not in the app yet.

### 19. They let it change things, and take that back

| Moves | What a person sees |
|---|---|
| `S17b` | A failed job, Let it run jobs, Allow. The job runs again and works |
| `S21` | Setup, Change: jobs of the whole Mac too. macOS asks for the password each time |
| `S22b` | Only look again. The names stay |

Drawn, not in the app yet. Today a change needs the plan, the root helper and the file of Noa.

### 20. A new Mac

| Moves | What a person sees |
|---|---|
| `S16` | Save profile on the old Mac |
| `S1g` `S3a` `S2` `S5` | On the new Mac: a double click on the file, Look at this Mac. Overview says that 11 of the 14 jobs are here |
| `S27a` | Who pressed the button first opens the file later, in Settings. Where problems would go stays off |

Drawn, not in the app yet.

### 21. They leave, and one thing cannot be removed

| Moves | What a person sees |
|---|---|
| `S18` | Settings, Remove: what goes and what stays |
| `S26` `S45` | 1 thing is left, a password in the Keychain. Leave it there. The last page says what is left and where |

Drawn, not in the app yet.

### 22. They leave, and everything goes

| Moves | What a person sees |
|---|---|
| `S18` `S25` | Settings, Remove. Only the app itself is left, and it goes to the Trash |

Drawn, not in the app yet.

### 23. They want it to start by itself

| Moves | What a person sees |
|---|---|
| `S41` | Setup says Not allowed. Settings, Open at login, on |
| `S43` | The same switch, off again |

Drawn, not in the app yet.

### 24. They stop in the middle of leaving

| Moves | What a person sees |
|---|---|
| `S18` `S26` | Settings, Remove. The profile went, a password in the Keychain is left |
| `S24c` | Start again: the first window, with a line that says what was removed and what is left |

Drawn, not in the app yet.

### 25. The app opens again, and may not change things any more

| Moves | What a person sees |
|---|---|
| `S1i` | The yes is not in the profile any more. Overview says so, and the app only looks |
| `S17b` | Setup, Let it change things: a new yes |
| `S1h` | Later a company manages this Mac. Overview says so, and the app only looks |

Drawn, not in the app yet.

### 26. They add a Linux machine, and the key is refused once

| Moves | What a person sees |
|---|---|
| `M1` `M2` `M3b` | Settings, Add a machine, Garage box, Next. It is a Linux machine, and it needs a key |
| `M7` `M11` | Check now, before the command ran. Garage box refused the key |
| `M7` `M10b` `M13` | The command ran in Terminal. Check now, what it reads, Add. The key can only run the script |

Drawn, not in the app yet.

### 27. A wrong address, a machine that sleeps, and one that is there already

| Moves | What a person sees |
|---|---|
| `M1` `M2` `M5` | No machine has this name |
| `M2` `M6` | The right name, and it sleeps |
| `M2` `M3a` `M15a` | Another address, but this machine stands in the list already. Cancel, nothing is saved |

Drawn, not in the app yet.

### 28. They run the command, and do not want the machine after all

| Moves | What a person sees |
|---|---|
| `M1` `M2` `M3b` `M15c` | The command made a key. Cancel, and the half of the key on this Mac is gone |

Drawn, not in the app yet.

### 29. They add a NAS with a second factor

| Moves | What a person sees |
|---|---|
| `M1` `M2` `M3b` | Backup NAS is a TrueNAS. It needs an API key, and the key does not ask for the second factor |
| `M7` `M10b` `M13` | Check now, the pools and the tasks, Add |

Drawn, not in the app yet.

### 30. Somebody deletes the script on a machine

| Moves | What a person sees |
|---|---|
| `M18` `M7` `M16a` | Its page says that the script is gone. Set up again, Check now before the command ran |
| `M7` `M10a` | The command ran. Check now, and the page has fresh numbers. Names and choices stayed |

Drawn, not in the app yet.

### 31. A machine does not hold the key to one command

| Moves | What a person sees |
|---|---|
| `M1` `M2` `M3b` | A Linux machine, and it needs the key |
| `M7` `M17` | The check could do more than run the script. The app forgets the key |
| `M8` `M24` | Only up or down, Add. No key and no secret is kept |

Drawn, not in the app yet.

### 32. They add a machine that has no place yet

| Moves | What a person sees |
|---|---|
| `M1` `M2` `M4` `M24` | A Windows machine. Up or down works, and Copy the request asks for more |
| `M1` `M2` `M3b` `M8` `M24` | A Linux machine without a key: only up or down |

Drawn, not in the app yet.

### 33. A scan finds the storage box, and later it is silent

| Moves | What a person sees |
|---|---|
| `T1` `T2` | A pale shape with a broken line, then its own drawing |
| `T4` `T7` | The light, the word and the level, then its cable |
| `T10c` | No answer: paler, and the word says how old |
| `T11` `T4` | It is back, and its numbers are read again |

In the app in part: the scan, the shapes, and a storage box that needs a look.

## States and moves

### Host lifecycle (`sm-host`)

| State | Board | How a person gets there |
|---|---|---|
| `fresh` | Not in the app: there is no app on a bare Mac | Before the first install |
| `bootstrapped` | Not in the app: the app is installed later in the restore | Terminal, the bootstrap script |
| `converged` | EmptyPlan (in the app), OverviewLight (in the app in part) | Setup says that this Mac matches the plan |
| `drifted` | SetupLight (in the app in part), PasswordNeeded (in the app) | Setup lists the plan steps, Needs You the ones that only Noa can do |
| `degraded` | OverviewLight (in the app in part), ManyFailedOverview (in the app in part) | Overview says Attention needed |
| `upgrading` | Not in the app: Terminal only, by design: the app cannot start it | Terminal, `minihost upgrade --apply` |
| `restoring` | Not in the app: Terminal only, by design: the app cannot start it | Terminal, `minihost restore --apply` |
| `awaiting_human` | NeedsYouRestore (not in the app yet) | Terminal prints one command and stops with exit 5. Needs You shows it too |

| Move | From | To | Sets it off | Board after it | Test |
|---|---|---|---|---|---|
| `H1` | `fresh` | `bootstrapped` | `bootstrap_ok`: Terminal | Not in the app | TC-HOST-01 |
| `H1r` | `fresh` | `fresh` | `bootstrap_ok`: Terminal | Not in the app | **none** |
| `H2` | `fresh` | `fresh` | `bootstrap_fail`: Terminal | Not in the app | **none** |
| `H3` | `fresh` | `restoring` | `restore_start`: Terminal | Not in the app | TC-HOST-08 and 4 more |
| `H3r` | `fresh` | `fresh` | `restore_start`: Terminal | Not in the app | TC-VERB-06 and 1 more |
| `H4` | `bootstrapped` | `converged` | `plan_clean`: Refresh, or by its pace, 5 minutes with a window open and 60 without | EmptyPlan, OverviewLight | TC-HOST-01 |
| `H5` | `bootstrapped` | `drifted` | `drift_detected`: Refresh, or by its pace, 5 minutes with a window open and 60 without | SetupLight, PasswordNeeded | **none** |
| `H6` | `bootstrapped` | `converged` | `apply_ok`: Run Apply | EmptyPlan, OverviewLight | **none** |
| `H6r` | `bootstrapped` | `bootstrapped` | `apply_ok`: Run Apply | Not in the app | **none** |
| `H7` | `bootstrapped` | `degraded` | `apply_partial_fail`: Run Apply, then a failure | OverviewLight, ManyFailedOverview | **none** |
| `H8` | `bootstrapped` | `degraded` | `health_fail`: By itself | OverviewLight, ManyFailedOverview | **none** |
| `H9` | `bootstrapped` | `restoring` | `restore_start`: Terminal | Not in the app | **none** |
| `H9r` | `bootstrapped` | `bootstrapped` | `restore_start`: Terminal | Not in the app | **none** |
| `H10` | `converged` | `converged` | `plan_clean`: Refresh, or by its pace, 5 minutes with a window open and 60 without | EmptyPlan, OverviewLight | **none** |
| `H11` | `converged` | `drifted` | `drift_detected`: Refresh, or by its pace, 5 minutes with a window open and 60 without | SetupLight, PasswordNeeded | TC-HOST-02 |
| `H12` | `converged` | `degraded` | `health_fail`: By itself | OverviewLight, ManyFailedOverview | TC-HOST-03 |
| `H13` | `converged` | `upgrading` | `upgrade_start`: Terminal | Not in the app | `TestUpgrade_TC_HOST_05_HappyPathWithSnapshot` and 2 more |
| `H13r` | `converged` | `converged` | `upgrade_start`: Terminal | EmptyPlan, OverviewLight | `TestUpgrade_TC_HOST_06_RefusedWithoutSnapshot` and 2 more |
| `H14` | `converged` | `restoring` | `restore_start`: Terminal | Not in the app | **none** |
| `H14r` | `converged` | `converged` | `restore_start`: Terminal | EmptyPlan, OverviewLight | **none** |
| `H15` | `drifted` | `converged` | `apply_ok`: Run Apply | EmptyPlan, OverviewLight | TC-HOST-02 |
| `H15r` | `drifted` | `drifted` | `apply_ok`: Run Apply | SetupLight, PasswordNeeded | TC-HOST-04 |
| `H16` | `drifted` | `degraded` | `apply_partial_fail`: Run Apply, then a failure | OverviewLight, ManyFailedOverview | **none** |
| `H17` | `drifted` | `converged` | `plan_clean`: Refresh, or by its pace, 5 minutes with a window open and 60 without | EmptyPlan, OverviewLight | **none** |
| `H18` | `drifted` | `drifted` | `drift_detected`: Refresh, or by its pace, 5 minutes with a window open and 60 without | SetupLight, PasswordNeeded | **none** |
| `H19` | `drifted` | `degraded` | `health_fail`: By itself | OverviewLight, ManyFailedOverview | TC-HOST-04 |
| `H20` | `drifted` | `restoring` | `restore_start`: Terminal | Not in the app | **none** |
| `H20r` | `drifted` | `drifted` | `restore_start`: Terminal | SetupLight, PasswordNeeded | **none** |
| `H21` | `degraded` | `converged` | `apply_ok`: Run Apply | EmptyPlan, OverviewLight | **none** |
| `H21r` | `degraded` | `degraded` | `apply_ok`: Run Apply | OverviewLight, ManyFailedOverview | TC-HOST-03 |
| `H22` | `degraded` | `degraded` | `apply_partial_fail`: Run Apply, then a failure | OverviewLight, ManyFailedOverview | **none** |
| `H23` | `degraded` | `degraded` | `health_fail`: By itself | OverviewLight, ManyFailedOverview | **none** |
| `H24` | `degraded` | `degraded` | `drift_detected`: Refresh, or by its pace, 5 minutes with a window open and 60 without | OverviewLight, ManyFailedOverview | **none** |
| `H25` | `degraded` | `converged` | `rollback_ok`: Run Rollback, or Terminal | EmptyPlan, OverviewLight | TC-HOST-07 |
| `H26` | `degraded` | `restoring` | `restore_start`: Terminal | Not in the app | TC-HOST-09 |
| `H26r` | `degraded` | `degraded` | `restore_start`: Terminal | OverviewLight, ManyFailedOverview | **none** |
| `H27` | `upgrading` | `converged` | `upgrade_ok`: By itself | EmptyPlan, OverviewLight | `TestUpgrade_TC_HOST_05_HappyPathWithSnapshot` and 1 more |
| `H28` | `upgrading` | `degraded` | `upgrade_fail`: By itself | OverviewLight, ManyFailedOverview | `TestUpgrade_TC_APPLY_11_FirstStepFailRollsBack` and 2 more |
| `H29` | `upgrading` | `converged` | `rollback_ok`: Run Rollback, or Terminal | EmptyPlan, OverviewLight | **none** |
| `H30` | `upgrading` | `degraded` | `health_fail`: By itself | OverviewLight, ManyFailedOverview | **none** |
| `H31` | `restoring` | `converged` | `restore_ok`: By itself | EmptyPlan, OverviewLight | `TestGateWalkResumesFromLastFinishedPhase` and 5 more |
| `H31r` | `restoring` | `restoring` | `restore_ok`: By itself | Not in the app | `TestI9RefusesConvergeWithoutSecretsReady` and 2 more |
| `H32` | `restoring` | `degraded` | `restore_fail`: By itself | OverviewLight, ManyFailedOverview | `TestActionFailureRecordsJournalAndReleasesLock` and 2 more |
| `H33` | `restoring` | `bootstrapped` | `rollback_ok`: Run Rollback, or Terminal | Not in the app | **none** |
| `H34` | `restoring` | `awaiting_human` | `human_gate_hit`: By itself | NeedsYouRestore | `TestGateWalkResumesFromLastFinishedPhase` and 2 more |
| `H35` | `awaiting_human` | `restoring` | `human_gate_cleared`: Terminal, the same command again | Not in the app | `TestGateWalkResumesFromLastFinishedPhase` and 2 more |
| `H36` | `awaiting_human` | `degraded` | `restore_fail`: By itself | OverviewLight, ManyFailedOverview | **none** |
| `H37` | `awaiting_human` | `bootstrapped` | `rollback_ok`: Run Rollback, or Terminal | Not in the app | TC-HOST-14 |
| `H38` | `awaiting_human` | `awaiting_human` | `human_gate_hit`: By itself | NeedsYouRestore | `TestGateWalkResumesFromLastFinishedPhase` and 1 more |

### Job lifecycle (`sm-job`)

| State | Board | How a person gets there |
|---|---|---|
| `absent` | Not in the app: a job that does not exist has no row | Not in `minihost.toml` yet |
| `staged` | Not in the app: it lasts for a moment inside one apply | Setup, Apply Plan |
| `loaded` | JobsLight (in the app in part), FewJobs (in the app in part) | Jobs, the row shows the run state of machine 5 |
| `healthy` | JobsLight (in the app in part) | Jobs, the row |
| `drifted` | SetupLight (in the app in part) | Setup, a plan step for the job |
| `failing` | JobsLight (in the app in part), MotionFailed | Jobs, the row says Failed |
| `rolling_back` | RollbackRunning (in the app) | Setup, Rollback Latest |
| `retired` | Not in the app: a job that was taken out has no row | Taken out of `minihost.toml`, then an apply |

| Move | From | To | Sets it off | Board after it | Test |
|---|---|---|---|---|---|
| `J1a` | `absent` | `absent` | `stage_ok`: Run Apply | Not in the app | `TestApply_PreflightRefusals_TC_APPLY_02_03_04_05_12_14` and 1 more |
| `J1b` | `absent` | `absent` | `stage_ok`: Run Apply | Not in the app | TC-JOB-04 |
| `J1c` | `absent` | `absent` | `stage_ok`: Run Apply | Not in the app | `TestApply_JobGuards_TC_JOB_02_04_05_06_07_10` and 1 more |
| `J1d` | `absent` | `absent` | `stage_ok`: Run Apply | Not in the app | `TestApply_JobGuards_TC_JOB_02_04_05_06_07_10` and 1 more |
| `J1e` | `absent` | `staged` | `stage_ok`: Run Apply | Not in the app | `TestApply_JobGuards_TC_JOB_02_04_05_06_07_10` and 1 more |
| `J2` | `absent` | `absent` | `stage_refused`: Run Apply | Not in the app | **none** |
| `J3a` | `staged` | `staged` | `bootstrap_ok`: Run Apply | Not in the app | **none** |
| `J3b` | `staged` | `staged` | `bootstrap_ok`: Run Apply | Not in the app | **none** |
| `J3c` | `staged` | `staged` | `bootstrap_ok`: Run Apply | Not in the app | **none** |
| `J3d` | `staged` | `loaded` | `bootstrap_ok`: Run Apply | JobsLight, FewJobs | TC-JOB-01 |
| `J4` | `staged` | `failing` | `bootstrap_fail`: Run Apply, then a failure | JobsLight, MotionFailed | **none** |
| `J5` | `staged` | `retired` | `retire`: Run Apply, the job is out of the file | Not in the app | **none** |
| `J6` | `loaded` | `healthy` | `probe_ok`: By itself | JobsLight | TC-JOB-01 and 1 more |
| `J7` | `loaded` | `rolling_back` | `probe_fail`: By itself | RollbackRunning | TC-JOB-08 and 1 more |
| `J8` | `loaded` | `drifted` | `config_drift`: A file changed | SetupLight | **none** |
| `J9a` | `loaded` | `retired` | `retire`: Run Apply, the job is out of the file | Not in the app | **none** |
| `J9b` | `loaded` | `loaded` | `retire`: Run Apply, the job is out of the file | JobsLight, FewJobs | **none** |
| `J10` | `healthy` | `healthy` | `probe_ok`: By itself | JobsLight | **none** |
| `J11` | `healthy` | `failing` | `probe_fail`: By itself | JobsLight, MotionFailed | **none** |
| `J12` | `healthy` | `drifted` | `config_drift`: A file changed | SetupLight | TC-JOB-05 |
| `J13a` | `healthy` | `healthy` | `apply_update`: Run Apply | JobsLight | **none** |
| `J13b` | `healthy` | `healthy` | `apply_update`: Run Apply | JobsLight | `TestApply_JobGuards_TC_JOB_02_04_05_06_07_10` and 1 more |
| `J13c` | `healthy` | `healthy` | `apply_update`: Run Apply | JobsLight | **none** |
| `J13d` | `healthy` | `healthy` | `apply_update`: Run Apply | JobsLight | `TestApply_JobGuards_TC_JOB_02_04_05_06_07_10` |
| `J13e` | `healthy` | `loaded` | `apply_update`: Run Apply | JobsLight, FewJobs | **none** |
| `J13f` | `healthy` | `healthy` | `apply_update`: Run Apply | JobsLight | `TestApply_JobGuards_TC_JOB_02_04_05_06_07_10` |
| `J14` | `healthy` | `healthy` | `update_refused`: Run Apply | JobsLight | **none** |
| `J15a` | `healthy` | `retired` | `retire`: Run Apply, the job is out of the file | Not in the app | `TestApply_JobGuards_TC_JOB_02_04_05_06_07_10` and 1 more |
| `J15b` | `healthy` | `healthy` | `retire`: Run Apply, the job is out of the file | JobsLight | **none** |
| `J16a` | `drifted` | `drifted` | `apply_update`: Run Apply | SetupLight | **none** |
| `J16b` | `drifted` | `drifted` | `apply_update`: Run Apply | SetupLight | **none** |
| `J16c` | `drifted` | `drifted` | `apply_update`: Run Apply | SetupLight | **none** |
| `J16d` | `drifted` | `drifted` | `apply_update`: Run Apply | SetupLight | **none** |
| `J16e` | `drifted` | `loaded` | `apply_update`: Run Apply | JobsLight, FewJobs | `TestApply_JobGuards_TC_JOB_02_04_05_06_07_10` and 1 more |
| `J16f` | `drifted` | `loaded` | `apply_update`: Run Apply | JobsLight, FewJobs | **none** |
| `J17` | `drifted` | `drifted` | `update_refused`: Run Apply | SetupLight | **none** |
| `J18` | `drifted` | `drifted` | `config_drift`: A file changed | SetupLight | **none** |
| `J19` | `drifted` | `failing` | `probe_fail`: By itself | JobsLight, MotionFailed | **none** |
| `J20a` | `drifted` | `retired` | `retire`: Run Apply, the job is out of the file | Not in the app | **none** |
| `J20b` | `drifted` | `drifted` | `retire`: Run Apply, the job is out of the file | SetupLight | **none** |
| `J21a` | `failing` | `failing` | `apply_update`: Run Apply | JobsLight, MotionFailed | **none** |
| `J21b` | `failing` | `failing` | `apply_update`: Run Apply | JobsLight, MotionFailed | **none** |
| `J21c` | `failing` | `failing` | `apply_update`: Run Apply | JobsLight, MotionFailed | **none** |
| `J21d` | `failing` | `failing` | `apply_update`: Run Apply | JobsLight, MotionFailed | **none** |
| `J21e` | `failing` | `loaded` | `apply_update`: Run Apply | JobsLight, FewJobs | **none** |
| `J21f` | `failing` | `loaded` | `apply_update`: Run Apply | JobsLight, FewJobs | **none** |
| `J22` | `failing` | `failing` | `update_refused`: Run Apply | JobsLight, MotionFailed | **none** |
| `J23` | `failing` | `healthy` | `probe_ok`: By itself | JobsLight | **none** |
| `J24` | `failing` | `failing` | `probe_fail`: By itself | JobsLight, MotionFailed | **none** |
| `J25` | `failing` | `healthy` | `rollback_ok`: By itself, or Run Rollback | JobsLight | **none** |
| `J26a` | `failing` | `retired` | `retire`: Run Apply, the job is out of the file | Not in the app | **none** |
| `J26b` | `failing` | `failing` | `retire`: Run Apply, the job is out of the file | JobsLight, MotionFailed | **none** |
| `J27` | `rolling_back` | `healthy` | `rollback_ok`: By itself, or Run Rollback | JobsLight | TC-JOB-08 |
| `J28` | `rolling_back` | `failing` | `rollback_fail`: By itself, or Run Rollback | JobsLight, MotionFailed | TC-JOB-09 |
| `J29a` | `retired` | `retired` | `stage_ok`: Run Apply | Not in the app | **none** |
| `J29b` | `retired` | `retired` | `stage_ok`: Run Apply | Not in the app | **none** |
| `J29c` | `retired` | `retired` | `stage_ok`: Run Apply | Not in the app | **none** |
| `J29d` | `retired` | `retired` | `stage_ok`: Run Apply | Not in the app | **none** |
| `J29e` | `retired` | `staged` | `stage_ok`: Run Apply | Not in the app | **none** |
| `J30` | `retired` | `retired` | `retire`: Run Apply, the job is out of the file | Not in the app | **none** |

### Plan apply transaction (`sm-apply`)

| State | Board | How a person gets there |
|---|---|---|
| `idle` | EmptyPlan (in the app) | Setup |
| `planned` | SetupLight (in the app in part), SheetApplyLight (in the app), ApplyRefused (in the app) | Setup, Preview Plan or Apply Plan. When the plan changed, the sheet says so |
| `preflight_ok` | ApplyRunning (in the app) | Run Apply in the sheet |
| `applying` | ApplyRunning (in the app) | Run Apply in the sheet |
| `verifying` | ApplyRunning (in the app) | Run Apply in the sheet |
| `committed` | ApplyDone (in the app) | The sheet closes, Setup says Applied. Rollback Latest is off, a good apply has no undo |
| `rolling_back` | ApplyRunning (in the app), RollbackRunning (in the app) | A step failed, or Rollback Latest |
| `rolled_back` | ApplyFailed (in the app), RollbackDone (in the app) | The sheet says what was undone |
| `partial_failed` | ApplyCutOff (in the app), RollbackFailed (in the app), StuckChange (in the app), NeedsYouStuck (in the app) | The undo failed, or the Mac died during a change |

| Move | From | To | Sets it off | Board after it | Test |
|---|---|---|---|---|---|
| `A1a` | `idle` | `idle` | `plan_created`: Refresh, or Preview Plan | EmptyPlan | `TestApply_PreflightRefusals_TC_APPLY_02_03_04_05_12_14` and 1 more |
| `A1b` | `idle` | `planned` | `plan_created`: Refresh, or Preview Plan | SetupLight, SheetApplyLight, ApplyRefused | `TestApply_TC_APPLY_01_HappyAndDryRun` and 17 more |
| `A2a` | `planned` | `planned` | `preflight_pass`: Run Apply | SetupLight, SheetApplyLight, ApplyRefused | `TestApply_PreflightRefusals_TC_APPLY_02_03_04_05_12_14` and 8 more |
| `A2b` | `planned` | `planned` | `preflight_pass`: Run Apply | SetupLight, SheetApplyLight, ApplyRefused | `TestApply_PreflightRefusals_TC_APPLY_02_03_04_05_12_14` and 2 more |
| `A2c` | `planned` | `planned` | `preflight_pass`: Run Apply | SetupLight, SheetApplyLight, ApplyRefused | `TestApply_PreflightRefusals_TC_APPLY_02_03_04_05_12_14` and 1 more |
| `A2d` | `planned` | `planned` | `preflight_pass`: Run Apply | SetupLight, SheetApplyLight, ApplyRefused | `TestApply_PreflightRefusals_TC_APPLY_02_03_04_05_12_14` and 2 more |
| `A2e` | `planned` | `planned` | `preflight_pass`: Run Apply | SetupLight, SheetApplyLight, ApplyRefused | `TestApply_PreflightRefusals_TC_APPLY_02_03_04_05_12_14` and 2 more |
| `A2f` | `planned` | `planned` | `preflight_pass`: Run Apply | SetupLight, SheetApplyLight, ApplyRefused | `TestApply_PreflightRefusals_TC_APPLY_02_03_04_05_12_14` and 2 more |
| `A2g` | `planned` | `planned` | `preflight_pass`: Run Apply | SetupLight, SheetApplyLight, ApplyRefused | `TestUpgrade_TC_HOST_06_RefusedWithoutSnapshot` and 2 more |
| `A2i` | `planned` | `planned` | `preflight_pass`: Run Apply | SetupLight, SheetApplyLight, ApplyRefused | TC-APPLY-17 |
| `A2h` | `planned` | `preflight_ok` | `preflight_pass`: Run Apply | ApplyRunning | `TestJournalTransitions_SMApply` and 8 more |
| `A3` | `planned` | `planned` | `preflight_fail`: Run Apply | SetupLight, SheetApplyLight, ApplyRefused | `TestApply_PreflightFailEstateRootDenied_A3` |
| `A4` | `planned` | `idle` | `reset`: By itself. From `partial_failed`: Terminal, `rollback --ack-reset` | EmptyPlan | `TestJournalTransitions_SMApply` |
| `A4k` | `planned` | `idle` | `process_killed`: A power cut, or the run was killed | EmptyPlan | TC-APPLY-15 |
| `A5` | `preflight_ok` | `applying` | `step_ok`: By itself | ApplyRunning | `TestJournalTransitions_SMApply` and 6 more |
| `A6` | `preflight_ok` | `rolling_back` | `step_fail`: By itself | ApplyRunning, RollbackRunning | `TestApply_RollbackPaths_TC_APPLY_06_07_08_11` and 3 more |
| `A7` | `preflight_ok` | `idle` | `reset`: By itself. From `partial_failed`: Terminal, `rollback --ack-reset` | EmptyPlan | `TestJournalTransitions_SMApply` |
| `A8` | `preflight_ok` | `partial_failed` | `process_killed`: A power cut, or the run was killed | ApplyCutOff, RollbackFailed, StuckChange, NeedsYouStuck | `TestJournalTransitions_SMApply` |
| `A9` | `applying` | `applying` | `step_ok`: By itself | ApplyRunning | `TestJournalTransitions_SMApply` |
| `A10` | `applying` | `verifying` | `all_steps_ok`: By itself | ApplyRunning | `TestJournalTransitions_SMApply` and 2 more |
| `A11` | `applying` | `rolling_back` | `step_fail`: By itself | ApplyRunning, RollbackRunning | `TestApply_RollbackPaths_TC_APPLY_06_07_08_11` and 4 more |
| `A12` | `applying` | `partial_failed` | `process_killed`: A power cut, or the run was killed | ApplyCutOff, RollbackFailed, StuckChange, NeedsYouStuck | `TestJournalTransitions_SMApply` and 5 more |
| `A13` | `verifying` | `committed` | `verify_ok`: By itself | ApplyDone | `TestApply_TC_APPLY_01_HappyAndDryRun` and 4 more |
| `A14` | `verifying` | `rolling_back` | `verify_fail`: By itself | ApplyRunning, RollbackRunning | `TestApply_RollbackPaths_TC_APPLY_06_07_08_11` and 2 more |
| `A15` | `verifying` | `partial_failed` | `process_killed`: A power cut, or the run was killed | ApplyCutOff, RollbackFailed, StuckChange, NeedsYouStuck | `TestJournalTransitions_SMApply` |
| `A16` | `rolling_back` | `rolled_back` | `rollback_ok`: By itself, or Run Rollback | ApplyFailed, RollbackDone | `TestApply_RollbackPaths_TC_APPLY_06_07_08_11` and 4 more |
| `A17` | `rolling_back` | `partial_failed` | `rollback_fail`: By itself, or Run Rollback | ApplyCutOff, RollbackFailed, StuckChange, NeedsYouStuck | `TestApply_RollbackPaths_TC_APPLY_06_07_08_11` and 3 more |
| `A18` | `rolling_back` | `partial_failed` | `process_killed`: A power cut, or the run was killed | ApplyCutOff, RollbackFailed, StuckChange, NeedsYouStuck | **none** |
| `A19` | `committed` | `idle` | `reset`: By itself. From `partial_failed`: Terminal, `rollback --ack-reset` | EmptyPlan | `TestJournalTransitions_SMApply` |
| `A20` | `rolled_back` | `idle` | `reset`: By itself. From `partial_failed`: Terminal, `rollback --ack-reset` | EmptyPlan | `TestJournalTransitions_SMApply` |
| `A21r` | `partial_failed` | `partial_failed` | `rollback_ok`: By itself, or Run Rollback | ApplyCutOff, RollbackFailed, StuckChange, NeedsYouStuck | `TestKilledRestoreLeavesBrewAndSaysSo` and 2 more |
| `A21` | `partial_failed` | `rolled_back` | `rollback_ok`: By itself, or Run Rollback | ApplyFailed, RollbackDone | `TestJournalTransitions_SMApply` and 5 more |
| `A22r` | `partial_failed` | `partial_failed` | `reset`: By itself. From `partial_failed`: Terminal, `rollback --ack-reset` | ApplyCutOff, RollbackFailed, StuckChange, NeedsYouStuck | `TestKilledRestoreLeavesBrewAndSaysSo` and 1 more |
| `A22` | `partial_failed` | `idle` | `reset`: By itself. From `partial_failed`: Terminal, `rollback --ack-reset` | EmptyPlan | `TestJournalTransitions_SMApply` and 1 more |

### Device lifecycle (`sm-device`)

| State | Board | How a person gets there |
|---|---|---|
| `planned` | NetworkDevices (not in the app yet) | Network, Fleet Devices. The change itself is Terminal only |
| `joining` | NetworkDevices (not in the app yet) | Network, Fleet Devices, while `device add` runs in Terminal |
| `joined` | NetworkScrolledLight (in the app in part), NetworkDevices (not in the app yet) | Network, Fleet Devices: Online |
| `draining` | NetworkDevices (not in the app yet) | Network, Fleet Devices, while `device remove` runs in Terminal |
| `removed` | Not in the app: a removed device has no row | Terminal, `minihost device remove` |

| Move | From | To | Sets it off | Board after it | Test |
|---|---|---|---|---|---|
| `D1a` | `planned` | `planned` | `join_start`: Terminal, `device add` | NetworkDevices | `TestAddDevice_ADR004IsolationRefusal_TC_DEV_03` and 4 more |
| `D1b` | `planned` | `planned` | `join_start`: Terminal, `device add` | NetworkDevices | `TestDevice_LockAndHumanGateTransitions_D1b_D6b_D7` and 1 more |
| `D1c` | `planned` | `planned` | `join_start`: Terminal, `device add` | NetworkDevices | `TestAddDevice_RawSecretOrMissingOpRef_TC_DEV_04` and 2 more |
| `D1d` | `planned` | `joining` | `join_start`: Terminal, `device add` | NetworkDevices | `TestAddDevice_RunnerpoolHumanGateThenJoin_TC_DEV_02` and 5 more |
| `D2` | `joining` | `joining` | `human_gate_hit`: By itself, exit 5 | NetworkDevices | `TestAddDevice_RunnerpoolHumanGateThenJoin_TC_DEV_02` and 3 more |
| `D3a` | `joining` | `joined` | `join_ok`: By itself | NetworkScrolledLight, NetworkDevices | `TestAddDevice_HappyPath_TC_DEV_01` and 6 more |
| `D3r` | `joining` | `joining` | `join_ok`: By itself | NetworkDevices | `TestSMDevice_AllCases` and 1 more |
| `D4` | `joining` | `planned` | `join_fail`: By itself | NetworkDevices | `TestAddDevice_UnreadyAndPartialRollback_TC_DEV_05_12` and 2 more |
| `D6a` | `joined` | `joined` | `drain_start`: Terminal, `device remove` | NetworkScrolledLight, NetworkDevices | `TestRemoveDevice_ArchiveReplanAndRollback_TC_DEV_08_09_10_11` and 4 more |
| `D6b` | `joined` | `joined` | `drain_start`: Terminal, `device remove` | NetworkScrolledLight, NetworkDevices | `TestDevice_LockAndHumanGateTransitions_D1b_D6b_D7` and 1 more |
| `D6c` | `joined` | `draining` | `drain_start`: Terminal, `device remove` | NetworkDevices | `TestRemoveDevice_BusyThenDrained_TC_DEV_06` and 6 more |
| `D7` | `draining` | `draining` | `human_gate_hit`: By itself, exit 5 | NetworkDevices | `TestDevice_LockAndHumanGateTransitions_D1b_D6b_D7` and 3 more |
| `D8a` | `draining` | `draining` | `drain_ready`: By itself | NetworkDevices | `TestRemoveDevice_BusyThenDrained_TC_DEV_06` and 2 more |
| `D8b` | `draining` | `draining` | `drain_ready`: By itself | NetworkDevices | TC-DEV-08 and 1 more |
| `D9a` | `draining` | `removed` | `revoke_ok`: By itself | Not in the app | `TestRemoveDevice_ArchiveReplanAndRollback_TC_DEV_08_09_10_11` and 7 more |
| `D9r` | `draining` | `draining` | `revoke_ok`: By itself | NetworkDevices | `TestSMDevice_AllCases` and 3 more |
| `D10` | `draining` | `draining` | `revoke_fail`: By itself | NetworkDevices | `TestRemoveDevice_ArchiveReplanAndRollback_TC_DEV_08_09_10_11` and 2 more |
| `D11` | `draining` | `joined` | `rollback_ok`: By itself | NetworkScrolledLight, NetworkDevices | `TestRemoveDevice_ArchiveReplanAndRollback_TC_DEV_08_09_10_11` and 4 more |
| `D12` | `removed` | `planned` | `replan`: Terminal, `device add` again | NetworkDevices | `TestRemoveDevice_ArchiveReplanAndRollback_TC_DEV_08_09_10_11` and 2 more |

### Job run state (`sm-run-state`)

| State | Board | How a person gets there |
|---|---|---|
| `waiting` | JobsNoResult (in the app in part) | Jobs, a job that is not loaded or has no answer |
| `scheduled` | JobsNoResult (in the app in part) | Jobs, a job that never ran |
| `running` | JobsLight (in the app in part) | Jobs |
| `ok` | JobsLight (in the app in part) | Jobs |
| `failed` | JobsLight (in the app in part), MenuBarLight (in the app in part), ManyFailedOverview (in the app in part) | The menu bar, Overview or Jobs |

| Move | From | To | Sets it off | Board after it | Test |
|---|---|---|---|---|---|
| `R1` | `waiting` | `scheduled` | `loaded`: Run Apply, or a login | JobsNoResult | `TestJobRowStateAndAmber` and 1 more |
| `R2` | `scheduled` | `running` | `has_process`: Its schedule, or Run again | JobsLight | `testOneWordPerRunState` |
| `R3` | `running` | `ok` | `exit_zero`: By itself | JobsLight | `TestJobRowStateAndAmber` and 1 more |
| `R4` | `running` | `failed` | `exit_not_zero`: By itself | JobsLight, MenuBarLight, ManyFailedOverview | `TestJobRowStateAndAmber` and 1 more |
| `R5` | `ok` | `running` | `has_process`: Its schedule, or Run again | JobsLight | `TestJobRowStateAndAmber` and 1 more |
| `R6` | `failed` | `running` | `has_process`: Its schedule, or Run again | JobsLight | `TestJobRowStateAndAmber` and 1 more |
| `R7` | `ok` | `waiting` | `unloaded`: Terminal, or an apply | JobsNoResult | `TestJobRowStateAndAmber` and 1 more |
| `R8` | `failed` | `waiting` | `unloaded`: Terminal, or an apply | JobsNoResult | `TestJobRowStateAndAmber` and 1 more |
| `R9` | `failed` | `scheduled` | `mac_restart`: The Mac restarts | JobsNoResult | `TestFailedJobIsNotHealthyAfterARestart` |
| `R10` | `ok` | `scheduled` | `mac_restart`: The Mac restarts | JobsNoResult | `TestFailedJobIsNotHealthyAfterARestart` |
| `R11` | `running` | `scheduled` | `mac_restart`: The Mac restarts | JobsNoResult | `TestFailedJobIsNotHealthyAfterARestart` |
| `R12` | `scheduled` | `waiting` | `unloaded`: Terminal, or an apply | JobsNoResult | **none** |
| `R13` | `running` | `waiting` | `unloaded`: Terminal, or an apply | JobsNoResult | `TestJobIsRemovedAndComesBack` |
| `R14` | `running` | `failed` | `loops`: By itself | JobsLight, MenuBarLight, ManyFailedOverview | `TestCrashLoop` |
| `R15` | `failed` | `running` | `loop_over`: By itself | JobsLight | `TestCrashLoop` |

### Apply lock (`sm-lock`)

| State | Board | How a person gets there |
|---|---|---|
| `free` | SheetApplyLight (in the app) | Setup, Apply Plan |
| `held` | SheetBlocked (in the app), SheetReasons (in the app) | Setup, Apply Plan while another run holds the lock |

| Move | From | To | Sets it off | Board after it | Test |
|---|---|---|---|---|---|
| `L1` | `free` | `held` | `acquire`: Run Apply, Run Rollback, or Terminal | SheetBlocked, SheetReasons | `TestLock_TwoProcessSIGKILLAndNoChildInherit` and 4 more |
| `L2` | `held` | `held` | `acquire`: Run Apply, Run Rollback, or Terminal | SheetBlocked, SheetReasons | `TestApplyRefusedWhileLockHeld` and 6 more |
| `L3` | `held` | `free` | `release`: By itself | SheetApplyLight | `TestStoreLockAndRecovery` and 3 more |
| `L4` | `held` | `free` | `owner_dies`: The run was killed | SheetApplyLight | `TestLock_TwoProcessSIGKILLAndNoChildInherit` and 2 more |

### Restore phase (`sm-restore-phase`)

| State | Board | How a person gets there |
|---|---|---|
| `pending` | Not in the app: Terminal only, by design: the app cannot start it | Terminal, `minihost restore --apply` |
| `checking` | Not in the app: Terminal only, by design: the app cannot start it | Terminal, `minihost restore --apply` |
| `acting` | Not in the app: Terminal only, by design: the app cannot start it | Terminal, `minihost restore --apply` |
| `gated` | NeedsYouRestore (not in the app yet) | Terminal prints one command and stops with exit 5. Needs You shows it too |
| `failed` | Not in the app: Terminal only, by design: the app cannot start it | Terminal, exit 4 |
| `done` | Not in the app: Terminal only, by design: the app cannot start it | Terminal |

| Move | From | To | Sets it off | Board after it | Test |
|---|---|---|---|---|---|
| `P1` | `pending` | `checking` | `phase_start`: Terminal | Not in the app | `TestGateWalkResumesFromLastFinishedPhase` |
| `P2` | `pending` | `pending` | `phase_start`: Terminal | Not in the app | `TestSecretsGateBlocksDaemons` |
| `P3` | `checking` | `checking` | `check_ok`: By itself | Not in the app | `TestGateWalkResumesFromLastFinishedPhase` |
| `P4` | `checking` | `done` | `check_ok`: By itself | Not in the app | `TestGateWalkResumesFromLastFinishedPhase` |
| `P5` | `checking` | `acting` | `check_fail`: By itself | Not in the app | `TestGateWalkResumesFromLastFinishedPhase` |
| `P6` | `checking` | `gated` | `check_fail`: By itself | NeedsYouRestore | `TestGateWalkResumesFromLastFinishedPhase` and 1 more |
| `P7` | `checking` | `failed` | `check_fail`: By itself | Not in the app | `TestBackupCheckMismatchFailsVerify` and 1 more |
| `P8` | `acting` | `checking` | `action_ok`: By itself | Not in the app | `TestGateWalkResumesFromLastFinishedPhase` |
| `P9` | `acting` | `failed` | `action_fail`: By itself | Not in the app | `TestActionFailureRecordsJournalAndReleasesLock` |
| `P10` | `gated` | `checking` | `run_again`: Terminal, the same command again | Not in the app | `TestGateWalkResumesFromLastFinishedPhase` |
| `P11` | `failed` | `checking` | `run_again`: Terminal, the same command again | Not in the app | `TestFailedPhaseResumesOnRunAgain_P11` |
| `P12` | `done` | `done` | `run_again`: Terminal, the same command again | Not in the app | `TestSecurityStepsThatStillHoldLetRestoreGoOn` |
| `P13` | `done` | `gated` | `run_again`: Terminal, the same command again | NeedsYouRestore | `TestUndoneSecurityStepBecomesItsGateAgain` |
| `P14` | `done` | `failed` | `run_again`: Terminal, the same command again | Not in the app | `TestSecurityRecheckProbeFailureStops` |

### App refresh and stale data (`sm-refresh`)

| State | Board | How a person gets there |
|---|---|---|
| `empty` | CliMissing (in the app), FirstLoadOverview (in the app) | The app starts, or its first read failed |
| `loading` | FirstLoadOverview (in the app), FirstLoadJobs (in the app) | The app starts |
| `fresh` | OverviewLight (in the app in part) | Any page after a good read |
| `refreshing` | RefreshingJobs (in the app in part), MotionRefresh | Refresh, or the clock |
| `stale` | StaleOverview (in the app in part), StaleJobs (in the app in part), StaleNetwork (in the app), StaleMenu (in the app in part), CliCrashed (in the app), CliBadJson (in the app) | Any page after a failed read |

| Move | From | To | Sets it off | Board after it | Test |
|---|---|---|---|---|---|
| `F1` | `empty` | `loading` | `read_start`: Start, Refresh, or the clock | FirstLoadOverview, FirstLoadJobs | `testAReadMovesThroughEveryPhase` |
| `F2` | `loading` | `fresh` | `read_ok`: By itself | OverviewLight | `testAReadMovesThroughEveryPhase` |
| `F3` | `loading` | `empty` | `read_fail`: By itself | CliMissing, FirstLoadOverview | `testAReadMovesThroughEveryPhase` |
| `F4` | `fresh` | `refreshing` | `read_start`: Start, Refresh, or the clock | RefreshingJobs, MotionRefresh | `testAReadMovesThroughEveryPhase` |
| `F5` | `refreshing` | `refreshing` | `read_start`: Start, Refresh, or the clock | RefreshingJobs, MotionRefresh | `testAReadMovesThroughEveryPhase` |
| `F6` | `refreshing` | `fresh` | `read_ok`: By itself | OverviewLight | `testAReadMovesThroughEveryPhase` |
| `F7` | `refreshing` | `stale` | `read_fail`: By itself | StaleOverview, StaleJobs, StaleNetwork, StaleMenu, CliCrashed, CliBadJson | `testAReadMovesThroughEveryPhase` |
| `F8` | `stale` | `refreshing` | `read_start`: Start, Refresh, or the clock | RefreshingJobs, MotionRefresh | `testAReadMovesThroughEveryPhase` |

### Confirm sheet (`sm-sheet`)

| State | Board | How a person gets there |
|---|---|---|
| `closed` | SetupLight (in the app in part) | Setup |
| `reading` | SheetReading (in the app) | Setup, Rollback Latest, or Apply Plan before the plan was read |
| `ready` | SheetApplyLight (in the app), SheetRollbackLight (in the app) | Setup, Apply Plan or Rollback Latest |
| `blocked` | SheetBlocked (in the app), SheetReasons (in the app) | Setup, Apply Plan or Rollback Latest when nothing can run |
| `running` | ApplyRunning (in the app), RollbackRunning (in the app) | Run Apply or Run Rollback |
| `failed` | ApplyFailed (in the app), RollbackFailed (in the app) | A step failed, or the CLI gave no answer |

| Move | From | To | Sets it off | Board after it | Test |
|---|---|---|---|---|---|
| `C1` | `closed` | `reading` | `open`: Apply Plan or Rollback Latest | SheetReading | `testEveryMoveOfTheSheet` |
| `C2` | `closed` | `ready` | `open`: Apply Plan or Rollback Latest | SheetApplyLight, SheetRollbackLight | `testEveryMoveOfTheSheet` |
| `C3` | `reading` | `ready` | `preview_ok`: By itself | SheetApplyLight, SheetRollbackLight | `testApplySheetLoadingStateDisablesConfirmUntilLoaded` and 2 more |
| `C4` | `reading` | `blocked` | `preview_ok`: By itself | SheetBlocked, SheetReasons | `testApplySheetLoadingStateDisablesConfirmUntilLoaded` and 2 more |
| `C5` | `reading` | `blocked` | `preview_fail`: By itself | SheetBlocked, SheetReasons | `testApplySheetLoadingStateDisablesConfirmUntilLoaded` and 2 more |
| `C6` | `ready` | `running` | `confirm`: Run Apply or Run Rollback | ApplyRunning, RollbackRunning | `testApplyAndRollbackConfirmationGuards` and 1 more |
| `C7` | `ready` | `closed` | `cancel`: Cancel | SetupLight | `testEveryMoveOfTheSheet` |
| `C8` | `reading` | `closed` | `cancel`: Cancel | SetupLight | `testEveryMoveOfTheSheet` |
| `C9` | `blocked` | `closed` | `cancel`: Cancel | SetupLight | `testEveryMoveOfTheSheet` |
| `C10` | `running` | `closed` | `run_ok`: By itself | SetupLight | `testEveryMoveOfTheSheet` |
| `C11` | `running` | `failed` | `no_answer`: By itself, after 90 seconds | ApplyFailed, RollbackFailed | `testEveryMoveOfTheSheet` |
| `C12` | `running` | `reading` | `refused`: By itself | SheetReading | `testEveryMoveOfTheSheet` |
| `C13` | `running` | `failed` | `run_failed`: By itself | ApplyFailed, RollbackFailed | `testEveryMoveOfTheSheet` |
| `C14` | `failed` | `reading` | `try_again`: Try again | SheetReading | `testEveryMoveOfTheSheet` |
| `C15` | `failed` | `closed` | `cancel`: Cancel | SetupLight | `testEveryMoveOfTheSheet` |

### Hand to agent (`sm-handoff`)

| State | Board | How a person gets there |
|---|---|---|
| `none` | JobsLight (in the app in part) | Jobs, a failed job, Hand to agent |
| `asking` | HandAskLight (in the app in part), HandAskAgain (in the app in part) | Hand to agent |
| `sending` | HandRunningLight (in the app in part), MotionSend | Send |
| `not_sent` | HandFailedLight (in the app in part), HandDismiss (in the app in part) | Orca did not start the automation. After a Mac restart the card has Dismiss in place of Cancel |
| `not_sure` | HandUnsureLight (in the app in part) | No answer in 30 seconds |
| `with_agent` | HandSent (in the app in part), HandDoneLight (in the app in part), OverviewAgent (in the app in part), MenuAgent (in the app in part), IssueFlowLight (in the app in part) | Jobs, the job, after a send that worked. A failure of the first 15 minutes is one quiet line, card 3c of IssueFlowLight |
| `no_news` | HandQuietLight (in the app in part), OverviewQuiet (in the app in part), MenuQuiet (in the app in part), HandClosed (in the app in part) | Jobs, the job, four hours after Send, or after Close on Not sure |
| `failed_again` | HandAgainLight (in the app in part), OverviewAgain (in the app in part) | Jobs, the job, after it ran and failed |
| `fixed` | HandFixedLight (in the app in part), OverviewFixed (in the app in part) | Jobs, the job, for one day after it worked |

| Move | From | To | Sets it off | Board after it | Test |
|---|---|---|---|---|---|
| `W13a` | `none` | `with_agent` | `resume`: The app starts | HandSent, HandDoneLight, OverviewAgent, MenuAgent, IssueFlowLight | `testEveryMoveIsTheOneOfTheDocs` and 3 more |
| `W13b` | `none` | `no_news` | `resume`: The app starts | HandQuietLight, OverviewQuiet, MenuQuiet, HandClosed | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W13c` | `none` | `failed_again` | `resume`: The app starts | HandAgainLight, OverviewAgain | `testEveryMoveIsTheOneOfTheDocs` and 2 more |
| `W13d` | `none` | `fixed` | `resume`: The app starts | HandFixedLight, OverviewFixed | `testEveryMoveIsTheOneOfTheDocs` and 2 more |
| `W13e` | `none` | `not_sent` | `resume`: The app starts | HandFailedLight, HandDismiss | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W13j` | `none` | `with_agent` | `resume`: The app starts | HandSent, HandDoneLight, OverviewAgent, MenuAgent, IssueFlowLight | `testEveryMoveIsTheOneOfTheDocs` and 2 more |
| `W13k` | `none` | `not_sent` | `resume`: The app starts | HandFailedLight, HandDismiss | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W13f` | `none` | `not_sure` | `resume`: The app starts | HandUnsureLight | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W13g` | `none` | `not_sure` | `resume`: The app starts | HandUnsureLight | `testEveryMoveIsTheOneOfTheDocs` and 2 more |
| `W13i` | `none` | `no_news` | `resume`: The app starts | HandQuietLight, OverviewQuiet, MenuQuiet, HandClosed | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W13h` | `none` | `none` | `resume`: The app starts | JobsLight | `testEveryMoveIsTheOneOfTheDocs` and 2 more |
| `W14` | `none` | `none` | `request`: Hand to agent, or Send again | JobsLight | `testEveryMoveIsTheOneOfTheDocs` and 2 more |
| `W1` | `none` | `asking` | `request`: Hand to agent, or Send again | HandAskLight, HandAskAgain | `testEveryMoveIsTheOneOfTheDocs` and 7 more |
| `W2a` | `asking` | `failed_again` | `cancel`: Cancel or Close | HandAgainLight, OverviewAgain | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W2b` | `asking` | `no_news` | `cancel`: Cancel or Close | HandQuietLight, OverviewQuiet, MenuQuiet, HandClosed | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W2c` | `asking` | `asking` | `cancel`: Cancel or Close | HandAskLight, HandAskAgain | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W2` | `asking` | `none` | `cancel`: Cancel or Close | JobsLight | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W3` | `asking` | `sending` | `confirm`: Send, or Try again | HandRunningLight, MotionSend | `testEveryMoveIsTheOneOfTheDocs` and 12 more |
| `W15a` | `asking` | `fixed` | `run_ok`: The schedule, Run again, or an agent | HandFixedLight, OverviewFixed | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W15b` | `asking` | `none` | `run_ok`: The schedule, Run again, or an agent | JobsLight | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W16` | `asking` | `asking` | `run_failed`: The schedule, Run again, or an agent | HandAskLight, HandAskAgain | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W17` | `asking` | `asking` | `ok_without_run`: The Mac restarts | HandAskLight, HandAskAgain | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W18` | `asking` | `asking` | `packet_taken`: Bot watch | HandAskLight, HandAskAgain | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W19a` | `asking` | `asking` | `job_gone`: An apply or an agent took the job out | HandAskLight, HandAskAgain | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W19b` | `asking` | `none` | `job_gone`: An apply or an agent took the job out | JobsLight | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W61a` | `asking` | `asking` | `dismiss`: Dismiss | HandAskLight, HandAskAgain | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W61b` | `asking` | `none` | `dismiss`: Dismiss | JobsLight | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W4a` | `sending` | `with_agent` | `write_fail`: By itself | HandSent, HandDoneLight, OverviewAgent, MenuAgent, IssueFlowLight | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W4` | `sending` | `not_sent` | `write_fail`: By itself | HandFailedLight, HandDismiss | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W5a` | `sending` | `with_agent` | `send_fail`: By itself | HandSent, HandDoneLight, OverviewAgent, MenuAgent, IssueFlowLight | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W5` | `sending` | `not_sent` | `send_fail`: By itself | HandFailedLight, HandDismiss | `testEveryMoveIsTheOneOfTheDocs` and 3 more |
| `W6` | `sending` | `with_agent` | `send_ok`: By itself | HandSent, HandDoneLight, OverviewAgent, MenuAgent, IssueFlowLight | `testEveryMoveIsTheOneOfTheDocs` and 6 more |
| `W10a` | `sending` | `with_agent` | `send_timeout`: By itself, after 30 seconds | HandSent, HandDoneLight, OverviewAgent, MenuAgent, IssueFlowLight | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W10` | `sending` | `not_sure` | `send_timeout`: By itself, after 30 seconds | HandUnsureLight | `testEveryMoveIsTheOneOfTheDocs` and 3 more |
| `W20` | `sending` | `sending` | `packet_taken`: Bot watch | HandRunningLight, MotionSend | `testEveryMoveIsTheOneOfTheDocs` and 4 more |
| `W21` | `sending` | `sending` | `run_ok`: The schedule, Run again, or an agent | HandRunningLight, MotionSend | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W22` | `sending` | `sending` | `run_failed`: The schedule, Run again, or an agent | HandRunningLight, MotionSend | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W23` | `sending` | `sending` | `ok_without_run`: The Mac restarts | HandRunningLight, MotionSend | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W24` | `sending` | `sending` | `job_gone`: An apply or an agent took the job out | HandRunningLight, MotionSend | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W7` | `not_sent` | `sending` | `confirm`: Send, or Try again | HandRunningLight, MotionSend | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W8a` | `not_sent` | `failed_again` | `cancel`: Cancel or Close | HandAgainLight, OverviewAgain | `testEveryMoveIsTheOneOfTheDocs` and 2 more |
| `W8b` | `not_sent` | `no_news` | `cancel`: Cancel or Close | HandQuietLight, OverviewQuiet, MenuQuiet, HandClosed | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W8c` | `not_sent` | `not_sent` | `cancel`: Cancel or Close | HandFailedLight, HandDismiss | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W8` | `not_sent` | `none` | `cancel`: Cancel or Close | JobsLight | `testEveryMoveIsTheOneOfTheDocs` and 2 more |
| `W25a` | `not_sent` | `not_sent` | `packet_taken`: Bot watch | HandFailedLight, HandDismiss | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W25b` | `not_sent` | `with_agent` | `packet_taken`: Bot watch | HandSent, HandDoneLight, OverviewAgent, MenuAgent, IssueFlowLight | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W26a` | `not_sent` | `fixed` | `run_ok`: The schedule, Run again, or an agent | HandFixedLight, OverviewFixed | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W26b` | `not_sent` | `none` | `run_ok`: The schedule, Run again, or an agent | JobsLight | `testEveryMoveIsTheOneOfTheDocs` and 2 more |
| `W27` | `not_sent` | `not_sent` | `run_failed`: The schedule, Run again, or an agent | HandFailedLight, HandDismiss | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W28` | `not_sent` | `not_sent` | `ok_without_run`: The Mac restarts | HandFailedLight, HandDismiss | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W29a` | `not_sent` | `not_sent` | `job_gone`: An apply or an agent took the job out | HandFailedLight, HandDismiss | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W29b` | `not_sent` | `none` | `job_gone`: An apply or an agent took the job out | JobsLight | `testEveryMoveIsTheOneOfTheDocs` and 2 more |
| `W62a` | `not_sent` | `not_sent` | `dismiss`: Dismiss | HandFailedLight, HandDismiss | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W62b` | `not_sent` | `none` | `dismiss`: Dismiss | JobsLight | `testEveryMoveIsTheOneOfTheDocs` and 2 more |
| `W11a` | `not_sure` | `failed_again` | `cancel`: Cancel or Close | HandAgainLight, OverviewAgain | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W11b` | `not_sure` | `no_news` | `cancel`: Cancel or Close | HandQuietLight, OverviewQuiet, MenuQuiet, HandClosed | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W11` | `not_sure` | `no_news` | `cancel`: Cancel or Close | HandQuietLight, OverviewQuiet, MenuQuiet, HandClosed | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W12` | `not_sure` | `not_sure` | `confirm`: Send, or Try again | HandUnsureLight | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W30a` | `not_sure` | `not_sure` | `packet_taken`: Bot watch | HandUnsureLight | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W30b` | `not_sure` | `with_agent` | `packet_taken`: Bot watch | HandSent, HandDoneLight, OverviewAgent, MenuAgent, IssueFlowLight | `testEveryMoveIsTheOneOfTheDocs` and 2 more |
| `W31` | `not_sure` | `fixed` | `run_ok`: The schedule, Run again, or an agent | HandFixedLight, OverviewFixed | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W32a` | `not_sure` | `not_sure` | `run_failed`: The schedule, Run again, or an agent | HandUnsureLight | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W32b` | `not_sure` | `failed_again` | `run_failed`: The schedule, Run again, or an agent | HandAgainLight, OverviewAgain | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W33` | `not_sure` | `not_sure` | `ok_without_run`: The Mac restarts | HandUnsureLight | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W34a` | `not_sure` | `not_sure` | `time_up`: Time | HandUnsureLight | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W34b` | `not_sure` | `not_sure` | `time_up`: Time | HandUnsureLight | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W34d` | `not_sure` | `failed_again` | `time_up`: Time | HandAgainLight, OverviewAgain | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W34c` | `not_sure` | `no_news` | `time_up`: Time | HandQuietLight, OverviewQuiet, MenuQuiet, HandClosed | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W35a` | `not_sure` | `not_sure` | `job_gone`: An apply or an agent took the job out | HandUnsureLight | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W35b` | `not_sure` | `none` | `job_gone`: An apply or an agent took the job out | JobsLight | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W63a` | `not_sure` | `not_sure` | `dismiss`: Dismiss | HandUnsureLight | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W63b` | `not_sure` | `none` | `dismiss`: Dismiss | JobsLight | `testEveryMoveIsTheOneOfTheDocs` and 2 more |
| `W36` | `with_agent` | `with_agent` | `request`: Hand to agent, or Send again | HandSent, HandDoneLight, OverviewAgent, MenuAgent, IssueFlowLight | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W37` | `with_agent` | `with_agent` | `packet_taken`: Bot watch | HandSent, HandDoneLight, OverviewAgent, MenuAgent, IssueFlowLight | `testEveryMoveIsTheOneOfTheDocs` and 2 more |
| `W38` | `with_agent` | `fixed` | `run_ok`: The schedule, Run again, or an agent | HandFixedLight, OverviewFixed | `testEveryMoveIsTheOneOfTheDocs` and 5 more |
| `W39a` | `with_agent` | `with_agent` | `run_failed`: The schedule, Run again, or an agent | HandSent, HandDoneLight, OverviewAgent, MenuAgent, IssueFlowLight | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W39c` | `with_agent` | `with_agent` | `run_failed`: The schedule, Run again, or an agent | HandSent, HandDoneLight, OverviewAgent, MenuAgent, IssueFlowLight | `testEveryMoveIsTheOneOfTheDocs` and 6 more |
| `W39b` | `with_agent` | `failed_again` | `run_failed`: The schedule, Run again, or an agent | HandAgainLight, OverviewAgain | `testEveryMoveIsTheOneOfTheDocs` and 4 more |
| `W40` | `with_agent` | `with_agent` | `ok_without_run`: The Mac restarts | HandSent, HandDoneLight, OverviewAgent, MenuAgent, IssueFlowLight | `testEveryMoveIsTheOneOfTheDocs` and 2 more |
| `W41a` | `with_agent` | `with_agent` | `time_up`: Time | HandSent, HandDoneLight, OverviewAgent, MenuAgent, IssueFlowLight | `testEveryMoveIsTheOneOfTheDocs` and 2 more |
| `W41b` | `with_agent` | `with_agent` | `time_up`: Time | HandSent, HandDoneLight, OverviewAgent, MenuAgent, IssueFlowLight | `testEveryMoveIsTheOneOfTheDocs` and 2 more |
| `W41d` | `with_agent` | `failed_again` | `time_up`: Time | HandAgainLight, OverviewAgain | `testEveryMoveIsTheOneOfTheDocs` and 3 more |
| `W41c` | `with_agent` | `no_news` | `time_up`: Time | HandQuietLight, OverviewQuiet, MenuQuiet, HandClosed | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W42a` | `with_agent` | `with_agent` | `job_gone`: An apply or an agent took the job out | HandSent, HandDoneLight, OverviewAgent, MenuAgent, IssueFlowLight | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W42b` | `with_agent` | `none` | `job_gone`: An apply or an agent took the job out | JobsLight | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W43r` | `no_news` | `no_news` | `request`: Hand to agent, or Send again | HandQuietLight, OverviewQuiet, MenuQuiet, HandClosed | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W43` | `no_news` | `asking` | `request`: Hand to agent, or Send again | HandAskLight, HandAskAgain | `testEveryMoveIsTheOneOfTheDocs` and 3 more |
| `W44` | `no_news` | `no_news` | `packet_taken`: Bot watch | HandQuietLight, OverviewQuiet, MenuQuiet, HandClosed | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W45` | `no_news` | `fixed` | `run_ok`: The schedule, Run again, or an agent | HandFixedLight, OverviewFixed | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W46a` | `no_news` | `no_news` | `run_failed`: The schedule, Run again, or an agent | HandQuietLight, OverviewQuiet, MenuQuiet, HandClosed | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W46b` | `no_news` | `failed_again` | `run_failed`: The schedule, Run again, or an agent | HandAgainLight, OverviewAgain | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W47` | `no_news` | `no_news` | `ok_without_run`: The Mac restarts | HandQuietLight, OverviewQuiet, MenuQuiet, HandClosed | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W48a` | `no_news` | `no_news` | `job_gone`: An apply or an agent took the job out | HandQuietLight, OverviewQuiet, MenuQuiet, HandClosed | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W48b` | `no_news` | `none` | `job_gone`: An apply or an agent took the job out | JobsLight | `testEveryMoveIsTheOneOfTheDocs` and 2 more |
| `W64a` | `no_news` | `no_news` | `dismiss`: Dismiss | HandQuietLight, OverviewQuiet, MenuQuiet, HandClosed | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W64b` | `no_news` | `none` | `dismiss`: Dismiss | JobsLight | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W49r` | `failed_again` | `failed_again` | `request`: Hand to agent, or Send again | HandAgainLight, OverviewAgain | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W49` | `failed_again` | `asking` | `request`: Hand to agent, or Send again | HandAskLight, HandAskAgain | `testEveryMoveIsTheOneOfTheDocs` and 6 more |
| `W50` | `failed_again` | `failed_again` | `packet_taken`: Bot watch | HandAgainLight, OverviewAgain | `testEveryMoveIsTheOneOfTheDocs` and 2 more |
| `W51` | `failed_again` | `fixed` | `run_ok`: The schedule, Run again, or an agent | HandFixedLight, OverviewFixed | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W52` | `failed_again` | `failed_again` | `run_failed`: The schedule, Run again, or an agent | HandAgainLight, OverviewAgain | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W53` | `failed_again` | `failed_again` | `ok_without_run`: The Mac restarts | HandAgainLight, OverviewAgain | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W54a` | `failed_again` | `failed_again` | `job_gone`: An apply or an agent took the job out | HandAgainLight, OverviewAgain | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W54b` | `failed_again` | `none` | `job_gone`: An apply or an agent took the job out | JobsLight | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W65a` | `failed_again` | `failed_again` | `dismiss`: Dismiss | HandAgainLight, OverviewAgain | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W65b` | `failed_again` | `none` | `dismiss`: Dismiss | JobsLight | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W55` | `fixed` | `fixed` | `packet_taken`: Bot watch | HandFixedLight, OverviewFixed | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W56` | `fixed` | `fixed` | `run_ok`: The schedule, Run again, or an agent | HandFixedLight, OverviewFixed | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W57` | `fixed` | `failed_again` | `run_failed`: The schedule, Run again, or an agent | HandAgainLight, OverviewAgain | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W58` | `fixed` | `fixed` | `ok_without_run`: The Mac restarts | HandFixedLight, OverviewFixed | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W59a` | `fixed` | `fixed` | `time_up`: Time | HandFixedLight, OverviewFixed | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W59b` | `fixed` | `none` | `time_up`: Time | JobsLight | `testEveryMoveIsTheOneOfTheDocs` and 2 more |
| `W60a` | `fixed` | `fixed` | `job_gone`: An apply or an agent took the job out | HandFixedLight, OverviewFixed | `testEveryMoveIsTheOneOfTheDocs` and 1 more |
| `W60b` | `fixed` | `none` | `job_gone`: An apply or an agent took the job out | JobsLight | `testEveryMoveIsTheOneOfTheDocs` and 1 more |

### Node (`sm-node`)

| State | Board | How a person gets there |
|---|---|---|
| `unread` | NodeStates (in the app in part) | The first start, before any answer of that node |
| `up` | OverviewLight (in the app in part), NodeStates (in the app in part) | Overview, All machines |
| `away` | NodesAsleep (in the app in part), NodeStates (in the app in part) | Jobs or Overview while the Air sleeps |
| `old` | NodeStates (in the app in part) | Any page while a node does not answer |
| `refused` | NodesNeedsYou (in the app in part), NodeStates (in the app in part) | Needs You, one line per node |
| `isolated` | NodeStates (in the app in part), OverviewLight (in the app in part) | Overview, the row of the work gateway |

| Move | From | To | Sets it off | Board after it | Test |
|---|---|---|---|---|---|
| `N1` | `unread` | `isolated` | `mark_isolated`: `minihost.toml` | NodeStates, OverviewLight | `TestAirIsolatedNodeNeverRead` and 3 more |
| `N2a` | `unread` | `up` | `resume`: Every read | OverviewLight, NodeStates | `TestAirAnswersAfterEveryState` and 3 more |
| `N2b` | `unread` | `away` | `resume`: Every read | NodesAsleep, NodeStates | `TestAirAnswersAfterEveryState` and 3 more |
| `N2c` | `unread` | `old` | `resume`: Every read | NodeStates | `TestAirAnswersAfterEveryState` and 3 more |
| `N2d` | `unread` | `refused` | `resume`: Every read | NodesNeedsYou, NodeStates | `TestAirAnswersAfterEveryState` and 3 more |
| `N2e` | `unread` | `unread` | `resume`: Every read | NodeStates | `TestUnusableNodeFileIsUnread` and 1 more |
| `N3` | `unread` | `unread` | `read_start`: Start, Refresh, or every fifth minute | NodeStates | `TestAirAnswersAfterEveryState` and 3 more |
| `N4` | `unread` | `up` | `read_ok`: By itself | OverviewLight, NodeStates | `TestAirAnswersAfterEveryState` and 2 more |
| `N5a` | `unread` | `away` | `no_answer`: By itself | NodesAsleep, NodeStates | `TestAirAsleepOrInTrouble` and 3 more |
| `N5b` | `unread` | `old` | `no_answer`: By itself | NodeStates | `TestAirAsleepOrInTrouble` and 2 more |
| `N5c` | `unread` | `old` | `no_answer`: By itself | NodeStates | `TestAirAsleepOrInTrouble` and 5 more |
| `N6` | `unread` | `refused` | `denied`: By itself | NodesNeedsYou, NodeStates | `TestAirRefusedAfterEveryState` and 2 more |
| `N7a` | `unread` | `unread` | `action_request`: Run again, Apply Plan or Hand to agent | NodeStates | TC-NODE-11 |
| `N7b` | `unread` | `unread` | `action_request`: Run again, Apply Plan or Hand to agent | NodeStates | TC-NODE-24 |
| `N8` | `up` | `up` | `read_start`: Start, Refresh, or every fifth minute | OverviewLight, NodeStates | `TestAirAnswersAfterEveryState` and 2 more |
| `N9` | `up` | `up` | `read_ok`: By itself | OverviewLight, NodeStates | `TestAirAnswersAfterEveryState` and 3 more |
| `N10a` | `up` | `away` | `no_answer`: By itself | NodesAsleep, NodeStates | `TestAirAsleepOrInTrouble` and 4 more |
| `N10b` | `up` | `old` | `no_answer`: By itself | NodeStates | `TestAirAsleepOrInTrouble` and 2 more |
| `N10c` | `up` | `old` | `no_answer`: By itself | NodeStates | `TestAirAsleepOrInTrouble` and 7 more |
| `N11` | `up` | `refused` | `denied`: By itself | NodesNeedsYou, NodeStates | `TestAirRefusedAfterEveryState` and 3 more |
| `N12a` | `up` | `up` | `action_request`: Run again, Apply Plan or Hand to agent | OverviewLight, NodeStates | TC-NODE-10 |
| `N12b` | `up` | `up` | `action_request`: Run again, Apply Plan or Hand to agent | OverviewLight, NodeStates | TC-NODE-01 |
| `N13` | `away` | `away` | `read_start`: Start, Refresh, or every fifth minute | NodesAsleep, NodeStates | `TestAirAnswersAfterEveryState` and 2 more |
| `N14` | `away` | `up` | `read_ok`: By itself | OverviewLight, NodeStates | `TestAirAnswersAfterEveryState` and 2 more |
| `N15a` | `away` | `away` | `no_answer`: By itself | NodesAsleep, NodeStates | `TestAirAsleepOrInTrouble` and 3 more |
| `N15b` | `away` | `away` | `no_answer`: By itself | NodesAsleep, NodeStates | `TestAirAsleepOrInTrouble` and 3 more |
| `N15c` | `away` | `old` | `no_answer`: By itself | NodeStates | `TestAirAsleepOrInTrouble` and 4 more |
| `N16` | `away` | `refused` | `denied`: By itself | NodesNeedsYou, NodeStates | `TestAirRefusedAfterEveryState` and 2 more |
| `N17` | `away` | `away` | `action_request`: Run again, Apply Plan or Hand to agent | NodesAsleep, NodeStates | TC-NODE-13 |
| `N18` | `old` | `old` | `read_start`: Start, Refresh, or every fifth minute | NodeStates | `TestAirAnswersAfterEveryState` and 2 more |
| `N19` | `old` | `up` | `read_ok`: By itself | OverviewLight, NodeStates | `TestAirAnswersAfterEveryState` and 2 more |
| `N20a` | `old` | `away` | `no_answer`: By itself | NodesAsleep, NodeStates | `TestAirAsleepOrInTrouble` and 2 more |
| `N20b` | `old` | `old` | `no_answer`: By itself | NodeStates | `TestAirAsleepOrInTrouble` and 4 more |
| `N20c` | `old` | `old` | `no_answer`: By itself | NodeStates | `TestAirAsleepOrInTrouble` and 4 more |
| `N21` | `old` | `refused` | `denied`: By itself | NodesNeedsYou, NodeStates | `TestAirRefusedAfterEveryState` and 2 more |
| `N22a` | `old` | `old` | `action_request`: Run again, Apply Plan or Hand to agent | NodeStates | TC-NODE-12 |
| `N22b` | `old` | `old` | `action_request`: Run again, Apply Plan or Hand to agent | NodeStates | TC-NODE-25 |
| `N23` | `refused` | `refused` | `read_start`: Start, Refresh, or every fifth minute | NodesNeedsYou, NodeStates | `TestAirAnswersAfterEveryState` and 3 more |
| `N24` | `refused` | `up` | `read_ok`: By itself | OverviewLight, NodeStates | `TestAirAnswersAfterEveryState` and 2 more |
| `N25` | `refused` | `refused` | `no_answer`: By itself | NodesNeedsYou, NodeStates | `TestAirAsleepOrInTrouble` and 6 more |
| `N26` | `refused` | `refused` | `denied`: By itself | NodesNeedsYou, NodeStates | `TestAirRefusedAfterEveryState` and 2 more |
| `N27` | `refused` | `refused` | `action_request`: Run again, Apply Plan or Hand to agent | NodesNeedsYou, NodeStates | TC-NODE-14 |
| `N28a` | `isolated` | `isolated` | `read_start`: Start, Refresh, or every fifth minute | NodeStates, OverviewLight | `TestAirIsolatedNodeNeverRead` and 2 more |
| `N29a` | `isolated` | `isolated` | `watch_ok`: By itself | NodeStates, OverviewLight | `TestWatchAnswers` and 1 more |
| `N29b` | `isolated` | `isolated` | `watch_ok`: By itself | NodeStates, OverviewLight | `TestWatchAnswers` and 1 more |
| `N30` | `isolated` | `isolated` | `watch_fail`: By itself | NodeStates, OverviewLight | `TestWatchNoAnswerKeepsTheLastWord` and 1 more |
| `N31a` | `isolated` | `isolated` | `watch_denied`: By itself | NodeStates, OverviewLight | `TestWatchNoAnswerKeepsTheLastWord` and 1 more |
| `N32` | `isolated` | `isolated` | `action_request`: Run again, Apply Plan or Hand to agent | NodeStates, OverviewLight | TC-NODE-19 |

### First start (`sm-setup`)

| State | Board | How a person gets there |
|---|---|---|
| `welcome` | FirstScreen (not in the app yet), FirstReads (not in the app yet), FirstProfile (not in the app yet), FirstBadFile (not in the app yet), FirstFailed (in the app in part), FirstRemoved (not in the app yet) | The first start, also with a profile. Again after a read that got nothing, or a removal that stopped halfway |
| `sample` | FirstSample (not in the app yet) | The first window, Show sample data. A proposal |
| `scanning` | FirstFilling (not in the app yet), FirstFillingMore (not in the app yet) | Look at this Mac, or Try again. Overview fills part by part |
| `watching` | FirstOverview (in the app in part), FirstNone (in the app in part), FirstMany (not in the app yet), FirstLate (not in the app yet), FirstRefused (not in the app yet), FirstJobs (not in the app yet), FirstJobsPlain (not in the app yet), FirstJobsMany (not in the app yet), FirstKept (not in the app yet), FirstPane (not in the app yet), FirstName (not in the app yet), FirstNamed (not in the app yet), FirstSettings (not in the app yet), MoveArrived (not in the app yet), MoveOpen (not in the app yet), MoreNotNow (not in the app yet), MoreTwo (not in the app yet), OtherOverview (not in the app yet), OtherJobs (not in the app yet), OtherNetwork (not in the app yet), OtherSetup (not in the app yet), OtherNeedsYou (not in the app yet), OtherSettings (not in the app yet), OtherCommand (not in the app yet), OtherSettingsCommand (not in the app yet), EdgeCompanyDay (not in the app yet), EdgeCompanySetup (not in the app yet), EdgeYesGone (not in the app yet), EdgeCompanyNow (not in the app yet), SettingsFive (not in the app yet), MachOverview (not in the app yet), MoveNeedsYou (not in the app yet) | By itself, when the first read ends |
| `trying` | FirstGroups (not in the app yet) | Jobs, Show in the line above the list. Later Settings, Propose groups |
| `managing` | ManageFirst (not in the app yet), ManageRun (not in the app yet), ManageJob (not in the app yet), ManageChanged (not in the app yet), ManageOn (not in the app yet), ManageBack (not in the app yet), ManageTaken (not in the app yet), ManageMore (not in the app yet), ManageMoreOn (not in the app yet), ManageWholeOn (not in the app yet), ManageJobs (not in the app yet), ManageWhole (not in the app yet), ManageRestart (not in the app yet), ManagePassword (not in the app yet), ManageRestarted (not in the app yet) | Setup, Let it change things. It is a yes of its own |
| `leaving` | LeaveList (not in the app yet), LeaveLeft (not in the app yet) | Settings, Remove |
| `left` | LeaveDone (not in the app yet), LeaveKept (not in the app yet) | Remove, when everything is gone. Or Leave it there: the page names what is left |

| Move | From | To | Sets it off | Board after it | Test |
|---|---|---|---|---|---|
| `S1c` | `welcome` | `watching` | `resume`: The app opens | FirstOverview, FirstNone, FirstMany, FirstLate, FirstRefused, FirstJobs, FirstJobsPlain, FirstJobsMany, FirstKept, FirstPane, FirstName, FirstNamed, FirstSettings, MoveArrived, MoveOpen, MoreNotNow, MoreTwo, OtherOverview, OtherJobs, OtherNetwork, OtherSetup, OtherNeedsYou, OtherSettings, OtherCommand, OtherSettingsCommand, EdgeCompanyDay, EdgeCompanySetup, EdgeYesGone, EdgeCompanyNow, SettingsFive, MachOverview, MoveNeedsYou | TC-SETUP-29 and 2 more |
| `S1e` | `welcome` | `leaving` | `resume`: The app opens | LeaveList, LeaveLeft | TC-SETUP-31 and 2 more |
| `S1d` | `welcome` | `managing` | `resume`: The app opens | ManageFirst, ManageRun, ManageJob, ManageChanged, ManageOn, ManageBack, ManageTaken, ManageMore, ManageMoreOn, ManageWholeOn, ManageJobs, ManageWhole, ManageRestart, ManagePassword, ManageRestarted | TC-SETUP-30 and 2 more |
| `S1h` | `welcome` | `watching` | `resume`: The app opens | FirstOverview, FirstNone, FirstMany, FirstLate, FirstRefused, FirstJobs, FirstJobsPlain, FirstJobsMany, FirstKept, FirstPane, FirstName, FirstNamed, FirstSettings, MoveArrived, MoveOpen, MoreNotNow, MoreTwo, OtherOverview, OtherJobs, OtherNetwork, OtherSetup, OtherNeedsYou, OtherSettings, OtherCommand, OtherSettingsCommand, EdgeCompanyDay, EdgeCompanySetup, EdgeYesGone, EdgeCompanyNow, SettingsFive, MachOverview, MoveNeedsYou | TC-SETUP-41 and 1 more |
| `S1i` | `welcome` | `watching` | `resume`: The app opens | FirstOverview, FirstNone, FirstMany, FirstLate, FirstRefused, FirstJobs, FirstJobsPlain, FirstJobsMany, FirstKept, FirstPane, FirstName, FirstNamed, FirstSettings, MoveArrived, MoveOpen, MoreNotNow, MoreTwo, OtherOverview, OtherJobs, OtherNetwork, OtherSetup, OtherNeedsYou, OtherSettings, OtherCommand, OtherSettingsCommand, EdgeCompanyDay, EdgeCompanySetup, EdgeYesGone, EdgeCompanyNow, SettingsFive, MachOverview, MoveNeedsYou | TC-SETUP-40 and 1 more |
| `S1f` | `welcome` | `welcome` | `resume`: The app opens | FirstScreen, FirstReads, FirstProfile, FirstBadFile, FirstFailed, FirstRemoved | TC-SETUP-33 and 1 more |
| `S1g` | `welcome` | `welcome` | `resume`: The app opens | FirstScreen, FirstReads, FirstProfile, FirstBadFile, FirstFailed, FirstRemoved | TC-SETUP-32 and 2 more |
| `S2` | `welcome` | `scanning` | `look`: Look at this Mac, or Try again | FirstFilling, FirstFillingMore | TC-SETUP-01 and 9 more |
| `S37` | `welcome` | `sample` | `show_sample`: Show sample data | FirstSample | TC-SETUP-47 and 2 more |
| `S38` | `sample` | `welcome` | `leave_sample`: Back to the start | FirstScreen, FirstReads, FirstProfile, FirstBadFile, FirstFailed, FirstRemoved | TC-SETUP-47 and 2 more |
| `S3a` | `welcome` | `welcome` | `bring_profile`: A double click on the saved file, or Open profile in Settings | FirstScreen, FirstReads, FirstProfile, FirstBadFile, FirstFailed, FirstRemoved | TC-SETUP-25 and 1 more |
| `S3b` | `welcome` | `welcome` | `bring_profile`: A double click on the saved file, or Open profile in Settings | FirstScreen, FirstReads, FirstProfile, FirstBadFile, FirstFailed, FirstRemoved | TC-SETUP-26 and 1 more |
| `S4a` | `scanning` | `watching` | `scan_slow`: 30 seconds are over | FirstOverview, FirstNone, FirstMany, FirstLate, FirstRefused, FirstJobs, FirstJobsPlain, FirstJobsMany, FirstKept, FirstPane, FirstName, FirstNamed, FirstSettings, MoveArrived, MoveOpen, MoreNotNow, MoreTwo, OtherOverview, OtherJobs, OtherNetwork, OtherSetup, OtherNeedsYou, OtherSettings, OtherCommand, OtherSettingsCommand, EdgeCompanyDay, EdgeCompanySetup, EdgeYesGone, EdgeCompanyNow, SettingsFive, MachOverview, MoveNeedsYou | TC-SETUP-04 and 1 more |
| `S4b` | `scanning` | `scanning` | `scan_slow`: 30 seconds are over | FirstFilling, FirstFillingMore | TC-SETUP-05 and 2 more |
| `S5` | `scanning` | `watching` | `scan_ok`: The first read ended | FirstOverview, FirstNone, FirstMany, FirstLate, FirstRefused, FirstJobs, FirstJobsPlain, FirstJobsMany, FirstKept, FirstPane, FirstName, FirstNamed, FirstSettings, MoveArrived, MoveOpen, MoreNotNow, MoreTwo, OtherOverview, OtherJobs, OtherNetwork, OtherSetup, OtherNeedsYou, OtherSettings, OtherCommand, OtherSettingsCommand, EdgeCompanyDay, EdgeCompanySetup, EdgeYesGone, EdgeCompanyNow, SettingsFive, MachOverview, MoveNeedsYou | TC-SETUP-01 and 6 more |
| `S6` | `scanning` | `welcome` | `scan_fail`: Nothing could be read | FirstScreen, FirstReads, FirstProfile, FirstBadFile, FirstFailed, FirstRemoved | TC-SETUP-06 and 2 more |
| `S46` | `watching` | `watching` | `bring_profile`: A double click on the saved file, or Open profile in Settings | FirstOverview, FirstNone, FirstMany, FirstLate, FirstRefused, FirstJobs, FirstJobsPlain, FirstJobsMany, FirstKept, FirstPane, FirstName, FirstNamed, FirstSettings, MoveArrived, MoveOpen, MoreNotNow, MoreTwo, OtherOverview, OtherJobs, OtherNetwork, OtherSetup, OtherNeedsYou, OtherSettings, OtherCommand, OtherSettingsCommand, EdgeCompanyDay, EdgeCompanySetup, EdgeYesGone, EdgeCompanyNow, SettingsFive, MachOverview, MoveNeedsYou | TC-SETUP-59 |
| `S27a` | `watching` | `watching` | `bring_profile`: A double click on the saved file, or Open profile in Settings | FirstOverview, FirstNone, FirstMany, FirstLate, FirstRefused, FirstJobs, FirstJobsPlain, FirstJobsMany, FirstKept, FirstPane, FirstName, FirstNamed, FirstSettings, MoveArrived, MoveOpen, MoreNotNow, MoreTwo, OtherOverview, OtherJobs, OtherNetwork, OtherSetup, OtherNeedsYou, OtherSettings, OtherCommand, OtherSettingsCommand, EdgeCompanyDay, EdgeCompanySetup, EdgeYesGone, EdgeCompanyNow, SettingsFive, MachOverview, MoveNeedsYou | TC-SETUP-27 and 1 more |
| `S27b` | `watching` | `watching` | `bring_profile`: A double click on the saved file, or Open profile in Settings | FirstOverview, FirstNone, FirstMany, FirstLate, FirstRefused, FirstJobs, FirstJobsPlain, FirstJobsMany, FirstKept, FirstPane, FirstName, FirstNamed, FirstSettings, MoveArrived, MoveOpen, MoreNotNow, MoreTwo, OtherOverview, OtherJobs, OtherNetwork, OtherSetup, OtherNeedsYou, OtherSettings, OtherCommand, OtherSettingsCommand, EdgeCompanyDay, EdgeCompanySetup, EdgeYesGone, EdgeCompanyNow, SettingsFive, MachOverview, MoveNeedsYou | TC-SETUP-45 and 1 more |
| `S47` | `managing` | `managing` | `bring_profile`: A double click on the saved file, or Open profile in Settings | ManageFirst, ManageRun, ManageJob, ManageChanged, ManageOn, ManageBack, ManageTaken, ManageMore, ManageMoreOn, ManageWholeOn, ManageJobs, ManageWhole, ManageRestart, ManagePassword, ManageRestarted | TC-SETUP-60 |
| `S28a` | `managing` | `managing` | `bring_profile`: A double click on the saved file, or Open profile in Settings | ManageFirst, ManageRun, ManageJob, ManageChanged, ManageOn, ManageBack, ManageTaken, ManageMore, ManageMoreOn, ManageWholeOn, ManageJobs, ManageWhole, ManageRestart, ManagePassword, ManageRestarted | TC-SETUP-44 and 1 more |
| `S28b` | `managing` | `managing` | `bring_profile`: A double click on the saved file, or Open profile in Settings | ManageFirst, ManageRun, ManageJob, ManageChanged, ManageOn, ManageBack, ManageTaken, ManageMore, ManageMoreOn, ManageWholeOn, ManageJobs, ManageWhole, ManageRestart, ManagePassword, ManageRestarted | TC-SETUP-28 and 1 more |
| `S29` | `watching` | `watching` | `rename`: Rename on the card of a job, then Save name | FirstOverview, FirstNone, FirstMany, FirstLate, FirstRefused, FirstJobs, FirstJobsPlain, FirstJobsMany, FirstKept, FirstPane, FirstName, FirstNamed, FirstSettings, MoveArrived, MoveOpen, MoreNotNow, MoreTwo, OtherOverview, OtherJobs, OtherNetwork, OtherSetup, OtherNeedsYou, OtherSettings, OtherCommand, OtherSettingsCommand, EdgeCompanyDay, EdgeCompanySetup, EdgeYesGone, EdgeCompanyNow, SettingsFive, MachOverview, MoveNeedsYou | TC-SETUP-03 and 2 more |
| `S30` | `managing` | `managing` | `rename`: Rename on the card of a job, then Save name | ManageFirst, ManageRun, ManageJob, ManageChanged, ManageOn, ManageBack, ManageTaken, ManageMore, ManageMoreOn, ManageWholeOn, ManageJobs, ManageWhole, ManageRestart, ManagePassword, ManageRestarted | TC-SETUP-36 and 1 more |
| `S31` | `watching` | `trying` | `show_groups`: Show above the list, or Propose groups in Settings | FirstGroups | TC-SETUP-02 and 5 more |
| `S32` | `managing` | `trying` | `show_groups`: Show above the list, or Propose groups in Settings | FirstGroups | TC-SETUP-12 and 4 more |
| `S33a` | `trying` | `managing` | `take_groups`: Keep | ManageFirst, ManageRun, ManageJob, ManageChanged, ManageOn, ManageBack, ManageTaken, ManageMore, ManageMoreOn, ManageWholeOn, ManageJobs, ManageWhole, ManageRestart, ManagePassword, ManageRestarted | TC-SETUP-12 and 1 more |
| `S33b` | `trying` | `watching` | `take_groups`: Keep | FirstOverview, FirstNone, FirstMany, FirstLate, FirstRefused, FirstJobs, FirstJobsPlain, FirstJobsMany, FirstKept, FirstPane, FirstName, FirstNamed, FirstSettings, MoveArrived, MoveOpen, MoreNotNow, MoreTwo, OtherOverview, OtherJobs, OtherNetwork, OtherSetup, OtherNeedsYou, OtherSettings, OtherCommand, OtherSettingsCommand, EdgeCompanyDay, EdgeCompanySetup, EdgeYesGone, EdgeCompanyNow, SettingsFive, MachOverview, MoveNeedsYou | TC-SETUP-02 and 4 more |
| `S34a` | `trying` | `managing` | `stop`: Back, Cancel, Start again, or another page while the groups are only shown | ManageFirst, ManageRun, ManageJob, ManageChanged, ManageOn, ManageBack, ManageTaken, ManageMore, ManageMoreOn, ManageWholeOn, ManageJobs, ManageWhole, ManageRestart, ManagePassword, ManageRestarted | TC-SETUP-13 and 2 more |
| `S34b` | `trying` | `watching` | `stop`: Back, Cancel, Start again, or another page while the groups are only shown | FirstOverview, FirstNone, FirstMany, FirstLate, FirstRefused, FirstJobs, FirstJobsPlain, FirstJobsMany, FirstKept, FirstPane, FirstName, FirstNamed, FirstSettings, MoveArrived, MoveOpen, MoreNotNow, MoreTwo, OtherOverview, OtherJobs, OtherNetwork, OtherSetup, OtherNeedsYou, OtherSettings, OtherCommand, OtherSettingsCommand, EdgeCompanyDay, EdgeCompanySetup, EdgeYesGone, EdgeCompanyNow, SettingsFive, MachOverview, MoveNeedsYou | TC-SETUP-08 and 2 more |
| `S35` | `watching` | `watching` | `leave_groups`: Not now | FirstOverview, FirstNone, FirstMany, FirstLate, FirstRefused, FirstJobs, FirstJobsPlain, FirstJobsMany, FirstKept, FirstPane, FirstName, FirstNamed, FirstSettings, MoveArrived, MoveOpen, MoreNotNow, MoreTwo, OtherOverview, OtherJobs, OtherNetwork, OtherSetup, OtherNeedsYou, OtherSettings, OtherCommand, OtherSettingsCommand, EdgeCompanyDay, EdgeCompanySetup, EdgeYesGone, EdgeCompanyNow, SettingsFive, MachOverview, MoveNeedsYou | TC-SETUP-10 and 2 more |
| `S36` | `managing` | `managing` | `leave_groups`: Not now | ManageFirst, ManageRun, ManageJob, ManageChanged, ManageOn, ManageBack, ManageTaken, ManageMore, ManageMoreOn, ManageWholeOn, ManageJobs, ManageWhole, ManageRestart, ManagePassword, ManageRestarted | TC-SETUP-36 and 1 more |
| `S39` | `watching` | `watching` | `leave_machine_row`: Not now, in the row Another machine? | FirstOverview, FirstNone, FirstMany, FirstLate, FirstRefused, FirstJobs, FirstJobsPlain, FirstJobsMany, FirstKept, FirstPane, FirstName, FirstNamed, FirstSettings, MoveArrived, MoveOpen, MoreNotNow, MoreTwo, OtherOverview, OtherJobs, OtherNetwork, OtherSetup, OtherNeedsYou, OtherSettings, OtherCommand, OtherSettingsCommand, EdgeCompanyDay, EdgeCompanySetup, EdgeYesGone, EdgeCompanyNow, SettingsFive, MachOverview, MoveNeedsYou | TC-SETUP-50 and 1 more |
| `S40` | `managing` | `managing` | `leave_machine_row`: Not now, in the row Another machine? | ManageFirst, ManageRun, ManageJob, ManageChanged, ManageOn, ManageBack, ManageTaken, ManageMore, ManageMoreOn, ManageWholeOn, ManageJobs, ManageWhole, ManageRestart, ManagePassword, ManageRestarted | TC-SETUP-51 and 1 more |
| `S41` | `watching` | `watching` | `login_on`: Settings, Open at login, on | FirstOverview, FirstNone, FirstMany, FirstLate, FirstRefused, FirstJobs, FirstJobsPlain, FirstJobsMany, FirstKept, FirstPane, FirstName, FirstNamed, FirstSettings, MoveArrived, MoveOpen, MoreNotNow, MoreTwo, OtherOverview, OtherJobs, OtherNetwork, OtherSetup, OtherNeedsYou, OtherSettings, OtherCommand, OtherSettingsCommand, EdgeCompanyDay, EdgeCompanySetup, EdgeYesGone, EdgeCompanyNow, SettingsFive, MachOverview, MoveNeedsYou | TC-SETUP-52 and 3 more |
| `S42` | `managing` | `managing` | `login_on`: Settings, Open at login, on | ManageFirst, ManageRun, ManageJob, ManageChanged, ManageOn, ManageBack, ManageTaken, ManageMore, ManageMoreOn, ManageWholeOn, ManageJobs, ManageWhole, ManageRestart, ManagePassword, ManageRestarted | TC-SETUP-53 and 1 more |
| `S43` | `watching` | `watching` | `login_off`: Settings, Open at login, off | FirstOverview, FirstNone, FirstMany, FirstLate, FirstRefused, FirstJobs, FirstJobsPlain, FirstJobsMany, FirstKept, FirstPane, FirstName, FirstNamed, FirstSettings, MoveArrived, MoveOpen, MoreNotNow, MoreTwo, OtherOverview, OtherJobs, OtherNetwork, OtherSetup, OtherNeedsYou, OtherSettings, OtherCommand, OtherSettingsCommand, EdgeCompanyDay, EdgeCompanySetup, EdgeYesGone, EdgeCompanyNow, SettingsFive, MachOverview, MoveNeedsYou | TC-SETUP-54 and 1 more |
| `S44` | `managing` | `managing` | `login_off`: Settings, Open at login, off | ManageFirst, ManageRun, ManageJob, ManageChanged, ManageOn, ManageBack, ManageTaken, ManageMore, ManageMoreOn, ManageWholeOn, ManageJobs, ManageWhole, ManageRestart, ManagePassword, ManageRestarted | TC-SETUP-53 and 1 more |
| `S16` | `watching` | `watching` | `save_profile_file`: Save profile | FirstOverview, FirstNone, FirstMany, FirstLate, FirstRefused, FirstJobs, FirstJobsPlain, FirstJobsMany, FirstKept, FirstPane, FirstName, FirstNamed, FirstSettings, MoveArrived, MoveOpen, MoreNotNow, MoreTwo, OtherOverview, OtherJobs, OtherNetwork, OtherSetup, OtherNeedsYou, OtherSettings, OtherCommand, OtherSettingsCommand, EdgeCompanyDay, EdgeCompanySetup, EdgeYesGone, EdgeCompanyNow, SettingsFive, MachOverview, MoveNeedsYou | TC-SETUP-23 and 1 more |
| `S17a` | `watching` | `watching` | `allow_changes`: Allow | FirstOverview, FirstNone, FirstMany, FirstLate, FirstRefused, FirstJobs, FirstJobsPlain, FirstJobsMany, FirstKept, FirstPane, FirstName, FirstNamed, FirstSettings, MoveArrived, MoveOpen, MoreNotNow, MoreTwo, OtherOverview, OtherJobs, OtherNetwork, OtherSetup, OtherNeedsYou, OtherSettings, OtherCommand, OtherSettingsCommand, EdgeCompanyDay, EdgeCompanySetup, EdgeYesGone, EdgeCompanyNow, SettingsFive, MachOverview, MoveNeedsYou | TC-SETUP-15 and 1 more |
| `S17b` | `watching` | `managing` | `allow_changes`: Allow | ManageFirst, ManageRun, ManageJob, ManageChanged, ManageOn, ManageBack, ManageTaken, ManageMore, ManageMoreOn, ManageWholeOn, ManageJobs, ManageWhole, ManageRestart, ManagePassword, ManageRestarted | TC-SETUP-14 and 2 more |
| `S18` | `watching` | `leaving` | `leave`: Settings, Remove | LeaveList, LeaveLeft | TC-SETUP-19 and 4 more |
| `S20` | `managing` | `managing` | `save_profile_file`: Save profile | ManageFirst, ManageRun, ManageJob, ManageChanged, ManageOn, ManageBack, ManageTaken, ManageMore, ManageMoreOn, ManageWholeOn, ManageJobs, ManageWhole, ManageRestart, ManagePassword, ManageRestarted | TC-SETUP-24 and 1 more |
| `S21a` | `managing` | `watching` | `allow_changes`: Allow | FirstOverview, FirstNone, FirstMany, FirstLate, FirstRefused, FirstJobs, FirstJobsPlain, FirstJobsMany, FirstKept, FirstPane, FirstName, FirstNamed, FirstSettings, MoveArrived, MoveOpen, MoreNotNow, MoreTwo, OtherOverview, OtherJobs, OtherNetwork, OtherSetup, OtherNeedsYou, OtherSettings, OtherCommand, OtherSettingsCommand, EdgeCompanyDay, EdgeCompanySetup, EdgeYesGone, EdgeCompanyNow, SettingsFive, MachOverview, MoveNeedsYou | TC-SETUP-42 and 1 more |
| `S21` | `managing` | `managing` | `allow_changes`: Allow | ManageFirst, ManageRun, ManageJob, ManageChanged, ManageOn, ManageBack, ManageTaken, ManageMore, ManageMoreOn, ManageWholeOn, ManageJobs, ManageWhole, ManageRestart, ManagePassword, ManageRestarted | TC-SETUP-14 and 1 more |
| `S22a` | `managing` | `managing` | `only_look`: Only look again | ManageFirst, ManageRun, ManageJob, ManageChanged, ManageOn, ManageBack, ManageTaken, ManageMore, ManageMoreOn, ManageWholeOn, ManageJobs, ManageWhole, ManageRestart, ManagePassword, ManageRestarted | TC-SETUP-17 and 1 more |
| `S22b` | `managing` | `watching` | `only_look`: Only look again | FirstOverview, FirstNone, FirstMany, FirstLate, FirstRefused, FirstJobs, FirstJobsPlain, FirstJobsMany, FirstKept, FirstPane, FirstName, FirstNamed, FirstSettings, MoveArrived, MoveOpen, MoreNotNow, MoreTwo, OtherOverview, OtherJobs, OtherNetwork, OtherSetup, OtherNeedsYou, OtherSettings, OtherCommand, OtherSettingsCommand, EdgeCompanyDay, EdgeCompanySetup, EdgeYesGone, EdgeCompanyNow, SettingsFive, MachOverview, MoveNeedsYou | TC-SETUP-16 and 2 more |
| `S23a` | `managing` | `managing` | `leave`: Settings, Remove | ManageFirst, ManageRun, ManageJob, ManageChanged, ManageOn, ManageBack, ManageTaken, ManageMore, ManageMoreOn, ManageWholeOn, ManageJobs, ManageWhole, ManageRestart, ManagePassword, ManageRestarted | TC-SETUP-18 and 1 more |
| `S23b` | `managing` | `leaving` | `leave`: Settings, Remove | LeaveList, LeaveLeft | TC-SETUP-20 and 3 more |
| `S24c` | `leaving` | `welcome` | `stop`: Back, Cancel, Start again, or another page while the groups are only shown | FirstScreen, FirstReads, FirstProfile, FirstBadFile, FirstFailed, FirstRemoved | TC-SETUP-37 and 1 more |
| `S24d` | `leaving` | `managing` | `stop`: Back, Cancel, Start again, or another page while the groups are only shown | ManageFirst, ManageRun, ManageJob, ManageChanged, ManageOn, ManageBack, ManageTaken, ManageMore, ManageMoreOn, ManageWholeOn, ManageJobs, ManageWhole, ManageRestart, ManagePassword, ManageRestarted | TC-SETUP-39 and 1 more |
| `S24e` | `leaving` | `watching` | `stop`: Back, Cancel, Start again, or another page while the groups are only shown | FirstOverview, FirstNone, FirstMany, FirstLate, FirstRefused, FirstJobs, FirstJobsPlain, FirstJobsMany, FirstKept, FirstPane, FirstName, FirstNamed, FirstSettings, MoveArrived, MoveOpen, MoreNotNow, MoreTwo, OtherOverview, OtherJobs, OtherNetwork, OtherSetup, OtherNeedsYou, OtherSettings, OtherCommand, OtherSettingsCommand, EdgeCompanyDay, EdgeCompanySetup, EdgeYesGone, EdgeCompanyNow, SettingsFive, MachOverview, MoveNeedsYou | TC-SETUP-38 and 1 more |
| `S24a` | `leaving` | `managing` | `stop`: Back, Cancel, Start again, or another page while the groups are only shown | ManageFirst, ManageRun, ManageJob, ManageChanged, ManageOn, ManageBack, ManageTaken, ManageMore, ManageMoreOn, ManageWholeOn, ManageJobs, ManageWhole, ManageRestart, ManagePassword, ManageRestarted | TC-SETUP-20 and 2 more |
| `S24b` | `leaving` | `watching` | `stop`: Back, Cancel, Start again, or another page while the groups are only shown | FirstOverview, FirstNone, FirstMany, FirstLate, FirstRefused, FirstJobs, FirstJobsPlain, FirstJobsMany, FirstKept, FirstPane, FirstName, FirstNamed, FirstSettings, MoveArrived, MoveOpen, MoreNotNow, MoreTwo, OtherOverview, OtherJobs, OtherNetwork, OtherSetup, OtherNeedsYou, OtherSettings, OtherCommand, OtherSettingsCommand, EdgeCompanyDay, EdgeCompanySetup, EdgeYesGone, EdgeCompanyNow, SettingsFive, MachOverview, MoveNeedsYou | TC-SETUP-19 and 1 more |
| `S25` | `leaving` | `left` | `leave_ok`: Remove or Try again in the sheet, and all is gone | LeaveDone, LeaveKept | TC-SETUP-21 and 3 more |
| `S26` | `leaving` | `leaving` | `leave_fail`: Remove in the sheet, and a thing is left | LeaveList, LeaveLeft | TC-SETUP-22 and 6 more |
| `S45` | `leaving` | `left` | `leave_there`: Leave it there | LeaveDone, LeaveKept | TC-SETUP-57 and 1 more |

### Add a machine (`sm-add`)

| State | Board | How a person gets there |
|---|---|---|
| `closed` | OtherSettings (not in the app yet), SettingsFive (not in the app yet), MachList (not in the app yet), MachRemoved (not in the app yet), LinScriptGone (not in the app yet), LinScriptChanged (not in the app yet), LinScriptOld (not in the app yet), LinLineGone (not in the app yet) | Settings, or its page Machines. Also the page of a machine whose script or line is wrong |
| `address` | AddAddress (not in the app yet), AddWrong (not in the app yet), AddAsleep (not in the app yet), AddTwice (not in the app yet) | Add a machine. Again after an address that did not work |
| `asking` | AddAsking (not in the app yet) | Next |
| `needs` | AddLinuxNeeds (not in the app yet), AddScript (not in the app yet), AddMacNeeds (not in the app yet), AddNasNeeds (not in the app yet), AddTrueNeeds (not in the app yet), AddKeyRefused (not in the app yet), AddNotHeld (not in the app yet), AddNasRefused (not in the app yet), AddAgain (not in the app yet) | The machine said what it is. Again after a refusal, and with Set up again |
| `checking` | AddChecking (not in the app yet), AddAgainChecking (not in the app yet) | Check now |
| `ready` | AddLinuxReady (not in the app yet), AddMacReady (not in the app yet), AddNasReady (not in the app yet), AddTrueReady (not in the app yet), AddUpOnly (not in the app yet), AddNoPlace (not in the app yet), AddCopied (not in the app yet) | The key works, or the machine has no place yet |

| Move | From | To | Sets it off | Board after it | Test |
|---|---|---|---|---|---|
| `M1` | `closed` | `address` | `open`: Settings, Add a machine | AddAddress, AddWrong, AddAsleep, AddTwice | TC-ADD-01 and 1 more |
| `M2` | `address` | `asking` | `ask`: Next | AddAsking | TC-ADD-01 and 7 more |
| `M3a` | `asking` | `address` | `known_kind`: The machine says that it is a Mac, a Linux machine or a NAS | AddAddress, AddWrong, AddAsleep, AddTwice | TC-ADD-04 and 1 more |
| `M3b` | `asking` | `needs` | `known_kind`: The machine says that it is a Mac, a Linux machine or a NAS | AddLinuxNeeds, AddScript, AddMacNeeds, AddNasNeeds, AddTrueNeeds, AddKeyRefused, AddNotHeld, AddNasRefused, AddAgain | TC-ADD-01 and 2 more |
| `M19` | `asking` | `address` | `other_kind`: It is something else, or it does not say | AddAddress, AddWrong, AddAsleep, AddTwice | TC-ADD-26 and 1 more |
| `M4` | `asking` | `ready` | `other_kind`: It is something else, or it does not say | AddLinuxReady, AddMacReady, AddNasReady, AddTrueReady, AddUpOnly, AddNoPlace, AddCopied | TC-ADD-05 and 1 more |
| `M5` | `asking` | `address` | `no_name`: Nobody has this name or address | AddAddress, AddWrong, AddAsleep, AddTwice | TC-ADD-02 and 1 more |
| `M6` | `asking` | `address` | `no_answer`: It is silent for 10 seconds | AddAddress, AddWrong, AddAsleep, AddTwice | TC-ADD-03 and 1 more |
| `M7` | `needs` | `checking` | `check`: Check now | AddChecking, AddAgainChecking | TC-ADD-01 and 7 more |
| `M20` | `needs` | `closed` | `up_or_down`: Only up or down | OtherSettings, SettingsFive, MachList, MachRemoved, LinScriptGone, LinScriptChanged, LinScriptOld, LinLineGone | TC-ADD-27 and 1 more |
| `M8` | `needs` | `ready` | `up_or_down`: Only up or down | AddLinuxReady, AddMacReady, AddNasReady, AddTrueReady, AddUpOnly, AddNoPlace, AddCopied | TC-ADD-08 and 3 more |
| `M21` | `needs` | `closed` | `back`: Back | OtherSettings, SettingsFive, MachList, MachRemoved, LinScriptGone, LinScriptChanged, LinScriptOld, LinLineGone | TC-ADD-28 and 1 more |
| `M9` | `needs` | `address` | `back`: Back | AddAddress, AddWrong, AddAsleep, AddTwice | TC-ADD-09 and 2 more |
| `M10a` | `checking` | `closed` | `check_ok`: The read worked, in whole or in part | OtherSettings, SettingsFive, MachList, MachRemoved, LinScriptGone, LinScriptChanged, LinScriptOld, LinLineGone | TC-ADD-22 and 1 more |
| `M10b` | `checking` | `ready` | `check_ok`: The read worked, in whole or in part | AddLinuxReady, AddMacReady, AddNasReady, AddTrueReady, AddUpOnly, AddNoPlace, AddCopied | TC-ADD-01 and 2 more |
| `M11` | `checking` | `needs` | `denied`: The key, the reader or the API key was refused | AddLinuxNeeds, AddScript, AddMacNeeds, AddNasNeeds, AddTrueNeeds, AddKeyRefused, AddNotHeld, AddNasRefused, AddAgain | TC-ADD-06 and 2 more |
| `M12` | `checking` | `needs` | `no_answer`: It is silent for 10 seconds | AddLinuxNeeds, AddScript, AddMacNeeds, AddNasNeeds, AddTrueNeeds, AddKeyRefused, AddNotHeld, AddNasRefused, AddAgain | TC-ADD-07 and 1 more |
| `M16a` | `checking` | `needs` | `script_wrong`: The script there is gone, changed or too old | AddLinuxNeeds, AddScript, AddMacNeeds, AddNasNeeds, AddTrueNeeds, AddKeyRefused, AddNotHeld, AddNasRefused, AddAgain | TC-ADD-17 |
| `M16b` | `checking` | `needs` | `script_wrong`: The script there is gone, changed or too old | AddLinuxNeeds, AddScript, AddMacNeeds, AddNasNeeds, AddTrueNeeds, AddKeyRefused, AddNotHeld, AddNasRefused, AddAgain | TC-ADD-18 |
| `M16c` | `checking` | `needs` | `script_wrong`: The script there is gone, changed or too old | AddLinuxNeeds, AddScript, AddMacNeeds, AddNasNeeds, AddTrueNeeds, AddKeyRefused, AddNotHeld, AddNasRefused, AddAgain | TC-ADD-19 and 1 more |
| `M17` | `checking` | `needs` | `not_held`: The machine does not hold the key to one command | AddLinuxNeeds, AddScript, AddMacNeeds, AddNasNeeds, AddTrueNeeds, AddKeyRefused, AddNotHeld, AddNasRefused, AddAgain | TC-ADD-20 and 3 more |
| `M18` | `closed` | `needs` | `repair`: Set up again, on the page of a machine | AddLinuxNeeds, AddScript, AddMacNeeds, AddNasNeeds, AddTrueNeeds, AddKeyRefused, AddNotHeld, AddNasRefused, AddAgain | TC-ADD-22 and 6 more |
| `M13` | `ready` | `closed` | `add`: Add | OtherSettings, SettingsFive, MachList, MachRemoved, LinScriptGone, LinScriptChanged, LinScriptOld, LinLineGone | TC-ADD-01 and 1 more |
| `M24` | `ready` | `closed` | `add`: Add | OtherSettings, SettingsFive, MachList, MachRemoved, LinScriptGone, LinScriptChanged, LinScriptOld, LinLineGone | TC-ADD-05 and 3 more |
| `M14` | `ready` | `address` | `back`: Back | AddAddress, AddWrong, AddAsleep, AddTwice | TC-ADD-10 and 1 more |
| `M15a` | `address` | `closed` | `cancel`: Cancel | OtherSettings, SettingsFive, MachList, MachRemoved, LinScriptGone, LinScriptChanged, LinScriptOld, LinLineGone | TC-ADD-10 and 1 more |
| `M15b` | `asking` | `closed` | `cancel`: Cancel | OtherSettings, SettingsFive, MachList, MachRemoved, LinScriptGone, LinScriptChanged, LinScriptOld, LinLineGone | TC-ADD-11 and 1 more |
| `M22` | `needs` | `closed` | `cancel`: Cancel | OtherSettings, SettingsFive, MachList, MachRemoved, LinScriptGone, LinScriptChanged, LinScriptOld, LinLineGone | TC-ADD-24 and 1 more |
| `M23` | `checking` | `closed` | `cancel`: Cancel | OtherSettings, SettingsFive, MachList, MachRemoved, LinScriptGone, LinScriptChanged, LinScriptOld, LinLineGone | TC-ADD-29 and 1 more |
| `M15c` | `needs` | `closed` | `cancel`: Cancel | OtherSettings, SettingsFive, MachList, MachRemoved, LinScriptGone, LinScriptChanged, LinScriptOld, LinLineGone | TC-ADD-12 and 1 more |
| `M15d` | `checking` | `closed` | `cancel`: Cancel | OtherSettings, SettingsFive, MachList, MachRemoved, LinScriptGone, LinScriptChanged, LinScriptOld, LinLineGone | TC-ADD-13 and 1 more |
| `M15e` | `ready` | `closed` | `cancel`: Cancel | OtherSettings, SettingsFive, MachList, MachRemoved, LinScriptGone, LinScriptChanged, LinScriptOld, LinLineGone | TC-ADD-14 and 1 more |

### A thing at home (`sm-thing`)

| State | Board | How a person gets there |
|---|---|---|
| `not_seen` | WideStates (not in the app yet), WideScan (not in the app yet), WideFirst (in the app in part) | Nothing answered. The first scan starts here |
| `seen` | WideStates (not in the app yet), WideScan (not in the app yet), WideScanHome (in the app in part), WideSeen (in the app in part), WidePale (in the app in part), WideNewThing (in the app in part) | A scan found an address, and nothing says yet what it is |
| `known` | WideStates (not in the app yet), WideScan (not in the app yet), WideSeen (in the app in part) | It said what it is, or you said it, or it is back after a silence |
| `read` | WideStates (not in the app yet), WideScan (not in the app yet), WidePlaces (not in the app yet), WideMap (in the app in part) | Its numbers were read |
| `linked` | WideStates (not in the app yet), WideScan (not in the app yet), WideMap (in the app in part), WideBroken (in the app in part), WideMapList (in the app in part) | The router, or the thing itself, says what it hangs on |
| `old` | WideStates (not in the app yet), WideMapOld (in the app in part) | It does not answer, or Mini Host was closed for a time |
| `gone` | WideStates (not in the app yet) | Silent for 14 days. In the list, under Gone |
| `not_ours` | WideStates (not in the app yet), WideMap (in the app in part) | Not Mine, Hide It, in the panel of a thing |

| Move | From | To | Sets it off | Board after it | Test |
|---|---|---|---|---|---|
| `T1` | `not_seen` | `seen` | `answers`: Each scan, by itself | WideStates, WideScan, WideScanHome, WideSeen, WidePale, WideNewThing | TC-THING-01 and 3 more |
| `T2` | `seen` | `known` | `says_what`: Each scan, by itself | WideStates, WideScan, WideSeen | TC-THING-01 and 1 more |
| `T20` | `seen` | `known` | `told`: One press in the panel of the pale one: AI Computer, Small PC, Server | WideStates, WideScan, WideSeen | TC-THING-30 and 2 more |
| `T3` | `seen` | `not_seen` | `silent`: Each scan, by itself | WideStates, WideScan, WideFirst | TC-THING-02 and 1 more |
| `T19a` | `known` | `known` | `answers`: Each scan, by itself | WideStates, WideScan, WideSeen | TC-THING-28 and 1 more |
| `T4` | `known` | `read` | `numbers`: Each scan, by itself, with the right that was given | WideStates, WideScan, WidePlaces, WideMap | TC-THING-01 and 2 more |
| `T5` | `known` | `linked` | `cable`: Each scan, by itself | WideStates, WideScan, WideMap, WideBroken, WideMapList | TC-THING-03 and 3 more |
| `T6` | `read` | `read` | `numbers`: Each scan, by itself, with the right that was given | WideStates, WideScan, WidePlaces, WideMap | TC-THING-05 and 1 more |
| `T7` | `read` | `linked` | `cable`: Each scan, by itself | WideStates, WideScan, WideMap, WideBroken, WideMapList | TC-THING-01 and 1 more |
| `T19b` | `linked` | `linked` | `answers`: Each scan, by itself | WideStates, WideScan, WideMap, WideBroken, WideMapList | TC-THING-29 and 1 more |
| `T8` | `linked` | `linked` | `numbers`: Each scan, by itself, with the right that was given | WideStates, WideScan, WideMap, WideBroken, WideMapList | TC-THING-04 and 1 more |
| `T9a` | `linked` | `read` | `cable_gone`: Each scan, by itself | WideStates, WideScan, WidePlaces, WideMap | TC-THING-06 and 1 more |
| `T9b` | `linked` | `known` | `cable_gone`: Each scan, by itself | WideStates, WideScan, WideSeen | TC-THING-07 and 1 more |
| `T10a` | `known` | `old` | `silent`: Each scan, by itself | WideStates, WideMapOld | TC-THING-08 and 2 more |
| `T10b` | `read` | `old` | `silent`: Each scan, by itself | WideStates, WideMapOld | TC-THING-09 and 1 more |
| `T10c` | `linked` | `old` | `silent`: Each scan, by itself | WideStates, WideMapOld | TC-THING-10 and 1 more |
| `T11` | `old` | `known` | `answers`: Each scan, by itself | WideStates, WideScan, WideSeen | TC-THING-11 and 3 more |
| `T12` | `old` | `old` | `silent`: Each scan, by itself | WideStates, WideMapOld | TC-THING-10 and 1 more |
| `T13` | `old` | `gone` | `too_long`: 14 days are over | WideStates | TC-THING-13 and 1 more |
| `T14` | `gone` | `known` | `answers`: Each scan, by itself | WideStates, WideScan, WideSeen | TC-THING-14 and 1 more |
| `T15` | `gone` | `not_seen` | `remove`: Remove, in the list under Gone | WideStates, WideScan, WideFirst | TC-THING-15 and 2 more |
| `T16a` | `seen` | `not_ours` | `not_mine`: Not Mine, Hide It | WideStates, WideMap | TC-THING-17 and 1 more |
| `T16b` | `known` | `not_ours` | `not_mine`: Not Mine, Hide It | WideStates, WideMap | TC-THING-18 and 1 more |
| `T16c` | `read` | `not_ours` | `not_mine`: Not Mine, Hide It | WideStates, WideMap | TC-THING-19 and 1 more |
| `T16d` | `linked` | `not_ours` | `not_mine`: Not Mine, Hide It | WideStates, WideMap | TC-THING-20 and 1 more |
| `T16e` | `old` | `not_ours` | `not_mine`: Not Mine, Hide It | WideStates, WideMap | TC-THING-21 and 1 more |
| `T16f` | `gone` | `not_ours` | `not_mine`: Not Mine, Hide It | WideStates, WideMap | TC-THING-22 and 1 more |
| `T17` | `not_ours` | `not_ours` | `answers`: Each scan, by itself | WideStates, WideMap | TC-THING-20 and 1 more |
| `T18` | `not_ours` | `seen` | `mine`: A machine of mine, or A thing of my home | WideStates, WideScan, WideScanHome, WideSeen, WidePale, WideNewThing | TC-THING-23 and 1 more |
