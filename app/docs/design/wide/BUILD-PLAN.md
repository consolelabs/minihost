# The plan to build the wider app

State of 24 December 2026. The owner said yes to two things: the app is built from the boards of the pages `10 Wider`, and Home takes the place of the old map page. All 14 slices are built.

**Since 30 December 2026 the pages have another order.** The map of Home stands on Network. Machines is a row for each machine in the sidebar. Reports is called Activity, and Setup is called Maintenance. All groups is gone. The boards below still show the pages of before, and the names in this file are those of before.

The boards are the truth for the look. They are light. The dark look comes from the theme, and has no boards. The stories stand in [PLACES.md](PLACES.md), the kinds in [KINDS.md](KINDS.md).
This file says how to build it. It has no app code. All examples are the made-up home of Noa.

**Rules for every slice**

- At most 600 changed lines, tests and samples included. A moved file counts only its changed lines.
- The app reads. No page changes a machine, a setting or a file of somebody else.
- A number that nobody read is never drawn, also not as 0. A guess says that it is a guess.
- What can be decided without a window (state, words, layout, order) is in `MiniHostCore` with a test. A view only draws it.

**Words used below.** "Things" is the answer of `minihost things --json`. "Map answer" is `minihost topology --json`, which the app reads today.

## 1. The 20 stories

New views stand in `Sources/MiniHostApp/Wide/`. In the last three columns: **there** = in things today; **other name** = there, but in another form or in another answer; **missing** = nobody reads it, and what the page shows until then.

| # | Board | View | There | Other name | Missing, and what the page shows |
|---|---|---|---|---|---|
| 1 | WideFirst | `FirstWindow` new, comes before the first read | nothing needed | | Nothing |
| 2 | WideScanHome | `HomeView` new, state first scan | things of `found`, `ports`, `inside` | "Reading 3 more things": things gives one answer at the end. The app starts one read for each reader (part 3), so shapes come in steps, not one by one | How many are still to come. The line says "Looking..." without a number |
| 3 | WideSeen | `HomeView` | kind, name, `known`, `this_mac`, needs of a site | Internet up: `network.wan.state` in the map answer. Apps on the shelf: services in the map answer | Cables: only the router knows them. Every line is dotted, as on the board |
| 4 | WidePale | `ThingPanel` new | kind `machine` with sure `guess`, `maker`, `address` | | What the person said. The app keeps it itself (part 3) |
| 5 | WideWayIn | `HomeView`, mode "From the internet" | site: `reach` (always a guess), `leads_to`, needs a port | The app behind a port: service with the same port in the map answer | "Tried from outside". It says "A guess", as on the board |
| 6 | WideRight | `RouterPanel` new | router: name, address | Points and devices: `network.mesh` in the map answer, only with a router that is set up there | The login for any router. The panel shows the text of the board, and the button is as in part 3 |
| 7 | WideBackups | `MachinesView`, tab Backups, new | copy: `last_good`, `complete`, `last_failed`, `tested`, `machine`, `place` | "None": a place with no copy in an answer of `copies` that worked | Copies of other machines, "there is room", "takes 2 hours". Only the row of this Mac is drawn. The others have no row, their reason stands below the table. Never "never had a backup" |
| 8 | WideVm | `MachinePanel` new | vm: `state`, `memory`; this Mac: `memory_total`, `memory_free` (percent), `memory_room` | Jobs: status answer. Disk: volume | macOS version; virtual machines of OrbStack and UTM. No bar part for them. "One of 16 GB fits" only from `memory_room`, with "a guess" |
| 9 | WideUps | `MachinePanel`, kind ups | `on_battery`, `charge`, `minutes_left` (guess), `load` | | What hangs on it, watts, the order of going off. These three groups are left out |
| 10 | WideMenu | menu in `MiniHostApp` changes | `look` of every fact, times | Jobs that need a look: Needs You of today | Nothing. The sentence "Everything at home is fine" only when every reader but `use` is fresh, else the time of the old one |
| 11 | WideUpdates | `SetupView` gets `UpdatesPart` | update: `from`, `to`, `group` (guess) | Leftover helper: finding of `doctor` | Age, security hole, "Updated lately", Go Back, containers. The group "Updated lately" is left out |
| 12 | WideCertificate | `NetworkView` gets `WaysInPart`; a row in Needs You | site: `days_left`, `issuer`, `reach`; port: `port`, `reach` | Speed and delay: `network.speed`, `network.latency` in the map answer, with their own time | The reason why it could not renew. The row says when it ends, without a reason |
| 13 | WideUse | `ReportsView` new | `cpu_time`, `gpu_time`, network, `_measured` for the last hour and day; program: the same | Runs of a job: status answer | Other machines, watts, price. Week works for the network, Month also for the time of each program |
| 14 | WideBroken | `HomeView` + `ThingPanel` | `look` on a fact is the one sentence | A job that failed: Needs You | Disk health, "Seen by" of another machine, "11 more things: 2 TVs" only from `found`. No look, no panel text |
| 15 | WideStops | `HomeView`, mode "If this stops" | site needs port | Links in the map answer (job, port, tunnel) | Links between apps and between machines. The text of the board stays true: it counts only links that were seen. With no link at all: "No link was seen", no cable is pulled out |
| 16 | WideWifi | `NetworkView`, `InternetPart` + `RouterPart` | | Internet, speed: map answer. Points: `network.mesh` | Speed from a point to the router. Without `mesh`: the row of the router and "Not connected" from WideRight |
| 17 | WideGoodCopy | `MachinesView`, tab Backups | `last_good` (look after 2 days), `tested`, `place` | | Another machine as in story 7. For this Mac the card works in full |
| 18 | WidePowerCut | `HomeView`, scene power | `on_battery`, `charge`, `minutes_left` | "Since 21:12": the app keeps the first time it saw `on_battery` true, and says "seen since" | The order, what is off by it, what is not on the battery. Left out. See the text below |
| 19 | WideHub | `MachinePanel`, kind hub | hub: name, `services` | | Rooms, silent things, "hang on the same plug". The panel says "Not connected", with the frame of WideRight |
| 20 | WideNewThing | `HomeView` + `ThingPanel` | `first_seen` with its `look`, `maker`, kind | | Yes and No of the person: kept by the app. A thing known only by its address has no `first_seen`: it is drawn pale, and the question is not asked |

Four rules come out of the table:

- **A kind that no reader found is not drawn.** No empty UPS, no empty server. Osaka box (rented server) has no reader, so the group Rented and the far left place stay empty.
- **"None" and "not read" are two things.** "None" needs an answer that worked. All else is "Not read" or the state board of the page (WidePortsNone, WideReportNotMeasured, WideReportGap, WideMapOne, WideMapNoRouter, WideServerAway, WideMemoryFull).
- **WidePowerCut says "Mini Host turns the machines off in your order".** That is not true in an app that only reads. The first version leaves out this sentence and the list "Goes off in this order". The card shows "On battery", the charge and the minutes left. The difference is named in [PENDING.md](../canvas/PENDING.md) until board and app say the same.
- **Next readers for the CLI**, most stories first: other machines (7, 8, 13, 17), router (6, 12, 16), links between apps (5, 15), UPS list (9, 18), hub (19). They are their own work and not in this plan.

## 2. The state of a page

Each reader has one `ReadTrack` (exists: empty, loading, fresh, refreshing, stale). The state of a page is **computed** from the tracks of the readers it needs, never stored. So it cannot be wrong after a crash or a lost event.

```
             Look Around            first answer
  invite ------------> first scan ---------------> fresh <-----------+
                          |                        |  ^              |
                          | all ended,      too old|  | answer       | answer
                          | no answer              v  |              |
                          +-------> no answer     old +              |
                                       |                             |
                                       +-----------------------------+
  Two states lie over "fresh": one reader failed, only this Mac (no permission?)
```

New in Core: `enum PageState { invite, firstScan(waiting), fresh(at), old(at, reading), partial(at, failed), onlyThisMac(at), noAnswer(error), noHelper }` and one pure function `PageState.of(needs:tracks:things:asked:now:)`.
The first rule that fits wins:

| Order | State | When | What the person sees |
|---|---|---|---|
| 1 | no helper | `CLIError.Kind.missing`, and nothing is kept | `PageCover.noHelper` of today (Cli boards) |
| 2 | invite | the person did not press Look Around yet, and there is no kept answer | WideFirst |
| 3 | first scan | a needed track never had an answer and reads now. What the others gave is shown already | WideScanHome |
| 4 | no answer | no answer in any needed track, and no read runs | `PageCover.nothing` with Try Again |
| 5 | old | every needed answer that is there is older than its limit | WideMapOld: pale, no levels, the time in words |
| 6 | one reader failed | one needed track has an error, never answered, or is older than its limit, and another is fresh | The page as fresh. The things of that reader are pale with their age. One `PageLine` names it |
| 7 | only this Mac | `found` worked, nothing but this Mac and the router is in it, and the gap has the right "Local Network" | WideMapOne: "Only this Mac so far" |
| 8 | fresh | all else | The page |

- The limit is the one of `HostReads.maxAge` today: the larger of 15 minutes and three times the pace of the reader. UPS facts carry their own `max_age_ns` of one minute: after it the minutes go away, not the UPS.
- State 7 never says "you did not allow it". macOS does not tell this for sure, and a quiet network looks the same.
- What each page needs: Home `found ports inside` + map answer; Machines `inside found copies`; Network `ports` + map answer; Reports `use`; Setup (updates) `copies`; menu bar all but `use`, because nobody reads `use` with a closed window.

**Test cases, written before any view** (`PageStateTests`, all on Linux, time is given in):

| Test | Given | Expect |
|---|---|---|
| PS-01 | nothing asked, nothing kept | invite |
| PS-02 | nothing asked, but a kept answer of 04:50, now 07:50 | old(04:50), no invite again |
| PS-03 | asked, all loading | firstScan(waiting all) |
| PS-04 | `ports` ended, `found` loads | Home: firstScan(waiting `found`), not partial, with the things of `ports` |
| PS-05 | all ended, all with an error | noAnswer with the first error |
| PS-06 | helper missing, kept answer there | old, and the `PageLine` says that the helper is missing, as today |
| PS-07 | all fresh | fresh with the oldest of the times |
| PS-08 | `found` failed, the rest fresh | partial(`found`), other pages without `found` stay fresh |
| PS-09 | `found` failed two times, last good is 16 minutes old, rest fresh | partial, never fresh |
| PS-10 | everything older than the limit, a read runs | old(reading true) |
| PS-11 | the same, the read ends well | fresh |
| PS-12 | `found` gives only `machine:this` and the gap with the right | onlyThisMac |
| PS-13 | the same without the gap | fresh, with one Mac |
| PS-14 | exit 4 with JSON, one `ok: false` in `readers` | the JSON is used, that track has the error |
| PS-15 | `stopped` in the answer | the track keeps its old value and gets `stopped` |
| PS-16 | `schema_version` 2 | noAnswer with `wrongVersion`, the kept answer is not touched |
| PS-17 | clock was set back: `at` is in the future | fresh for one limit, then read again, no negative age in words |
| PS-18 | Stop pressed on WideMapOld | old(reading false) |

**The state of one thing** is a second machine and exists: `sm-thing` in `docs/design/STATE-MACHINES.md` (not seen, seen, known, read, linked, old, gone, not ours). `ThingState` in Core follows it. Its tests carry the names of all `TC-THING` cases of `sim/cases.py`, and one test compares the two lists, so a new case there fails here.

## 3. The way of the data

```
 minihost things --only <reader> --json     (one process for each reader)
        |  answer or error
        v
 ReadTrack x5 --> merge --> ThingsHome --> PageState --> view
        |                       ^
        v                       |
 things.json (last good) -------+--- told.json (what the person said)
```

**Who runs it.** The app, with its `minihost` helper, as today. One call for each reader, not one for all: the first scan comes in steps, each reader has its own pace, and one that hangs stops nothing. There is no new background job.

- `runJSON` takes every JSON as a good answer, also with exit 4 (no reader worked, or stopped). The things call must look into `readers` and `stopped` before it counts as an answer.
- Time limit 55 s, because one reader may use 45 s and gets 3 s to end. `SystemProcessRunner` waits 0.5 s between stop and kill today. This call needs 4 s, or the part that was read is lost.
- Merge in Core does what `join` in `internal/things/home/home.go` does: same ID, the first fact wins, in the order ports, found, inside, copies, use.
- **A trap:** each separate answer may add an empty `machine:this` with the name "This machine". The merge must skip a machine without facts when another answer has the same ID, or this Mac loses its name. This is a named test.

**How often.** `ReadEvery` of the settings stays the lowest pace.

| Reader | Window open | Window closed | On battery (UPS) |
|---|---|---|---|
| `inside` | 5 min | 5 min | 1 min |
| `found` | 5 min | 30 min | 15 min |
| `ports` | 5 min | 30 min | 15 min |
| `machines` | 5 min | 5 min | 15 min |
| `links` | 5 min | 30 min | 15 min |
| `copies` | 1 h, and when the tab opens | 1 h | 1 h |
| `use` | 5 min, only while Reports is open | never | never |
| `things sample`, no reader | 5 min | 5 min | 15 min |

Opening the window reads at once what is older than 5 minutes. Never two reads of the same reader at once. Starts are 2 s apart, so the processes do not start together. `links` needs 10 reads before it can say "seen x of 10 times".
No reader runs by itself before Look Around was pressed.

**Processor.** The target for a menu bar app: below 1% of one core over an hour, helpers included, so 36 s of processor time in an hour. Measured on 24 December 2026 on a Mac mini, two runs each, all helpers included:

| Reader | Processor time of one read | Closed, in an hour | Open, in an hour | On battery, in an hour |
|---|---|---|---|---|
| `ports` | 0.13 s | 0.3 s | 1.6 s | 0.5 s |
| `found` | 0.13 s, and 13 s of waiting | 0.3 s | 1.6 s | 0.5 s |
| `inside` | 0.10 s | 1.2 s | 1.2 s | 6.0 s |
| `copies` | 1.0 s, and 132 MB | 1.0 s | 1.0 s | 1.0 s |
| `links` | 0.32 s | 0.6 s | 3.8 s | 1.3 s |
| `machines` | 0.15 s | 1.8 s | 1.8 s | 0.6 s |
| `use` | 0.02 s | never | 0.2 s, with Reports open | the same |
| `things sample` | 0.23 s, and 5.2 s of waiting, 27 MB, measured on an M4 Pro | 2.8 s | 2.8 s | 0.9 s |
| **Sum** | | **7.9 s** | **14.0 s** | **10.8 s**, 11.1 s with Reports open |

The work of macOS itself for the network question (`mDNSResponder`) is not in it. `testTheReadersStayUnderTheLimit` turns red when the pace goes over the target. With the reads of the older pages the sum is above the target, so `found`, `ports` and `links` went to 30 minutes with a closed window. Those reads have their own pace, `HostPace`, see `docs/design/STATE-MACHINES.md`, section 8. With a closed window no view is drawn and no animation runs.

**`use` is empty without samples.** They come from `minihost things sample`. The app starts it by itself while it runs, after Look Around was pressed once and while "Measure use for Reports" is on in Settings. `UseSampling` in Core decides when. A sample never runs beside a read or another sample, none starts while the Mac sleeps, and one comes after it wakes. After three failures in a row Reports says why. No job and no daemon does this, so a time without the app is a gap. This is a decision of the lead, not words of the owner.

**Sleep.** The app has no handling of sleep today. New: listen to `willSleep` and `didWake` of `NSWorkspace`.

- An answer whose read has a sleep in it is dropped, its times are not true.
- After waking, the page is old at once if the limit is over. The first read starts after 10 s, because the network needs a moment.
- A thing is not "silent" because the Mac slept. Only a read that worked can make a thing old.

**The last answer.** `~/.local/state/minihost-app/things.json`, mode 0600, written as a whole and swapped, as `IssueFile` does. It has its own version number, the last good answer of each reader, and for each thing the last time it was seen. The CLI keeps only the first time, so old and gone (14 days) come from here.
A damaged file is put aside and the app starts with a first scan. A thing known only by its address is not kept, its ID is not stable.
`told.json` beside it keeps the answers of the person: kind, mine, not mine. It holds only what the person pressed. Remove it and the app asks again. The CLI does not know these answers and still names such a thing, the app must say so in the panel.

**Buttons.** The names stay as on the boards. In this version they do this and nothing else:

| Button | What it does now |
|---|---|
| Look Around, Look for More at Home..., Try Again, Look Again, Stop | Starts or stops a read. macOS may ask for the local network |
| Pick a kind, Yes, It Is Mine, Not Mine, Hide It, Put It Back, Leave It | Writes only `told.json` |
| It Is Fine, and Put It Back of a port | Writes only `ports.json`, the ports that were seen: program, port, reach, first seen, and the answer. At most 1000, and none that was gone for 90 days |
| Open Photos, Open Jobs, Look at node-14, Look at It | Opens the site in the browser, or another page of the app |
| Update These... | A sheet with the commands and Copy. The app does not run them |
| Read | Opens the page of the release in the browser, only when an address is known |
| Look with Your Password... | A sheet with the `sudo` command and Copy |
| Try It from Outside, Try It | A sheet: open this address on a phone without Wi-Fi. No outside service is asked |
| Show How to Fix, Show How to Close It, Show How to Make Room, Set Up a Backup..., Get Files Back... | Opens the guide page, or a sheet with the steps |
| Connect, View Only; Connect the Router...; Connect Little Snitch... | Not drawn until a reader takes the login. No form that leads nowhere |
| Go Back..., Turn Off Studio mini Now..., Show the Disk to Order..., Show a Better Place | Not drawn: their facts are missing |

## 4. Home in the place of the old map page

Built. The app has no page for the map any more. Where its facts stand now:

| Fact | Where |
|---|---|
| All machines and services | Home, Map and List |
| Router, Wi-Fi points, cables | The top of Home, and the rows of Network |
| Which service runs where | The app icons on the shelf under each machine |
| Disks and what they hold | Setup, Storage. The boards also draw levels in the bays of a storage box, the app does not |
| What stops with it | Home, mode "If this stops" |
| A site that is open to the internet | Network, "Ways in from the internet". Its way through the home: Home, "From the internet" |
| Every other address, and the search for one | The list "All addresses", with its groups, its search and its pane |
| Ports of this Mac | Network, "Ports on this Mac" |

- The list opens from Network, with the row "All addresses" right below "All ports of this Mac". The link "Back to Network" in its head and "Open Network" in its pane lead back. The lead decided this as designer on 24 December.
- Its boards: AllAddressesLight, ManyAddresses, NoAddresses and CliBadJson. The row stands on WideCertificate, WideWifi and WideTunnels.
- The command `minihost topology` and its read stay: disks, internet and tunnels come from it.
- What each place of the app did with the old page is in the pull requests of slice 14.

## 5. The slices

`Linux` = a cloud machine can write it and prove it. `Mac` = it can write the code, but only a Mac can build it and see it.

```
 1 Linux cut
 |-- 2 models, merge, state ---+
 |-- 3 sample home, shapes ----+--> 4 store and frame --> 5 picture test
                                                              |
     +---------+----------+-----------+-----------+-----------+
     6 map     8 Machines 10 Network  11 Reports  12 Updates  13 First, menu
     7 modes   9 Backups
     +---------+----------+-----------+-----------+-----------+
                                                              |
                                                       14 Home for the map
```

Slices 4 and 6 are the largest. If one goes over 600 lines, it goes in two pull requests: Core first, then the app.

Side by side: 2 and 3; then 6, 8, 10, 11, 12, 13. Slice 7 waits for 6, slice 9 for 8. No two that run together touch the same file, because slice 4 puts an empty view for each page in place and makes all changes to `AppSection`, `MainWindowView` and `HostStore`.

| # | Files | Boards | Tests | How the lead sees it | Cloud |
|---|---|---|---|---|---|
| 1 Linux cut | See below | none | All tests of today, the same number on the Mac | Nothing changes in the app | Linux, then one build on a Mac |
| 2 Models | Core `Things`, `ThingsMerge`, `PageState`, `ThingState` | none | PS-01 to PS-18, TC-THING, merge with the empty `machine:this`, dates with nine digits | Test output | Linux |
| 3 Noa and shapes | `Fixtures/noa/*.json` (one answer for each reader and scene), Core `DeviceShape`, `./sync` for the `device` and `level` colours | WideDevices, WideLevels, WideStates | Every sample decodes; the shapes are equal to a list written by `wide-boards`; no name outside Noa's home | `wide-boards --shapes` (new, writes `sign()` as numbers) gives the same list | Linux |
| 4 Store and frame | App `ThingsStore`, Core `ThingsKept`, `ReadPace`, `ProcessRunner`; `AppSection`, `MainWindowView`, `HostStore`, `Info.plist` in `build.sh`; empty pages | WideMapOne (frame) | Pace, sleep in a read, damaged file, exit 4, kill after 4 s | New sidebar, empty pages. On a Mac: processor time and the question of macOS | Core on Linux, rest Mac |
| 5 Picture test | `StateFixture` (key `things`), `OffscreenSnapshotRenderer`, new script `wide-compare` | all of section 1 | Every sample decodes; every story board has a sample | A sheet with app and board side by side | Script on Linux, pictures Mac |
| 6 Home map | Core `HomeLayout`, `HomeWords`, `HomeRows`; App `HomeView`, `DeviceView`, `ThingPanel` | WideScanHome, WideSeen, WidePale, WideBroken, WideNewThing, WideMapOne, WideMapOld, WideMapNoRouter, WideMapTwelve, WideMapList | Places of 1, 5 and 12 things; no cable crosses a word; words of each state | `home-seen`, `home-scan`, `home-old`, `home-one` | Core on Linux, view Mac |
| 7 Home modes | Core `Stops`, `WayIn`; App `HomeModes`, `RouterPanel` | WideWayIn, WideRight, WideStops, WidePowerCut, WideMapService | A ring of links ends; no link gives "No link was seen"; a guess stays a guess on the whole way | `home-stops`, `home-way-in`, `home-power` | Core on Linux, view Mac |
| 8 Machines | Core `MachineRows`; App `MachinesView`, `MachinePanel` | WideVm, WideUps, WideHub, WideMemoryFull, WideServerAway | Free memory from percent; no UPS, no row; minutes go away after one minute | `machines`, `machines-ups` | the same |
| 9 Backups | Core `CopyRows`; App `BackupsPart` | WideBackups, WideGoodCopy | "None" and "Not read"; a test older than 90 days; newest good copy | `machines-backups`, `machines-old-copy` | the same |
| 10 Network | Core `WaysIn`, `PortRows`; App `NetworkWide` | WideCertificate, WideWifi, WidePorts, WidePortsNone | Ring at 14, 7 and 0 days; unknown days give no ring; port of another user | `network-wide`, `network-cert`, `network-none` | the same |
| 11 Reports | Core `UseRows`; App `ReportsView` | WideUse, WideReport, WideReportNetwork, WideReportProtection, WideReportFirstWeek, WideReportGap, WideReportNotMeasured | Part of a day measured; a gap is not 0; Week has no time of a program; the rule for an odd day is in `UseMonth` | `reports-first-week`, `reports-day`, `reports-none`, `reports-gap` | the same |
| 12 Updates | Core `UpdateRows`, `SetupRow`; App `UpdatesPart`, `SetupCards` under "This Mac" in `SetupView` | WideUpdates, WideUpdatesOpen | Three groups; nothing to update; copied command has only known names | `setup-updates` | the same |
| 13 First and menu | Core `MenuSentence`; App `FirstWindow`, `MiniHostApp` | WideFirst, WideMenu | "Fine" only if all is fresh; the first of many troubles | `first`, `menu-fine`, `menu-old` | the same |
| 14 Home in the place of the map | Built in three pull requests: the ways, then the app with its tests and samples, then boards and documents. The setting that hid the new pages is gone | AllAddressesLight, WideTunnels | No page for the map is left in the app; its links open Home or Network; the search finds a VPN address from Network | The normal app | Core on Linux, rest Mac |

Before each merge of a view slice a Mac runs `scripts/test-mini-host-app.sh` and draws the pictures.

**The Linux cut (slice 1).** Checked on 24 December with Swift 6.0.3 on Ubuntu, in a copy. As it is, Core does not build there: `no such module 'Darwin'`. With this cut it builds, and 148 of 151 Core tests pass in 24 s:

- `IssueFile`, `AppInfo`, `ProcessRunner`, `HostActions`, `AgentHandoff`: `#if canImport(Darwin)` else `Glibc`, and no `Darwin.` before `open`, `close`, `rename`, `kill`, `read`, `realpath`.
- `AppInfo`: IOKit, the name of the Mac and its chip only `#if os(macOS)`, else a plain word.
- One use of `abbreviatingWithTildeInPath` becomes a small function.
- `Package.swift`: the app and its tests only on macOS. The 10 test files that need the app move to `Tests/MiniHostAppTests`. The samples stay with the Core tests, both find them by their path.
- One test uses `chflags`: only on macOS.

The three that fail: one looked for a file that was not in the copy; one ran as root, and root can read every file (skip it for root); one shows a real difference: with a pipe left open, the end comes 1.5 s late on Linux. It stays a Mac test, with the reason in the code. **Not checked:** that the cut still builds on a Mac.

## 6. The picture test

**Today:** `MiniHostApp --render-screenshots <out> --fixture-dir <Fixtures> --states-only` draws every file of `Fixtures/states` off screen, 1060 x 720, double size, light and dark. Each file names its `board`.

**Missing today:**

| Gap | What comes in slice 5 |
|---|---|
| No test opens the state files, a broken one is found only when someone draws | A test decodes all of them |
| Nobody checks that each board has a state | A test reads the story table of PLACES.md: each board has one state file |
| `things` is not in a state file | Key `things`: the name of a scene in `Fixtures/noa`, and `now` |
| No picture stands beside its board | `wide-compare`: draws the board with `canvas-render`, puts app and board side by side on one light page, and lists what has no partner |
| Dark is drawn too | Each state is drawn in light and in dark. Only the menu is drawn in light |
| Scroll views and the real menu cannot be drawn off screen | The content is drawn without the scroll view. The menu needs one picture by hand on a Mac |

Each new view is drawn in the 8 states of part 2, and in the scenes of its boards. A person compares: order, words, sizes, colours, what is pale. No automatic pixel compare: the boards are HTML, the text falls a little different, and such a test would fail each day.
The proof of a view slice is this sheet, and one line for each difference that stays, with its reason. Where a fact is missing, the picture is compared with the state board, not with the full one.

## 7. Risks, and what is left out

**The three biggest risks**

1. **The pages are emptier than the boards.** Most facts about other machines, the router, the hub and the UPS list are missing. A true home looks like WideSeen, not like WideBroken. Plan: the lead looks at slice 6 with real reads before slices 7 to 13 are finished, and the next readers of the CLI start at the same time.
2. **Never tried on a real Mac: the question for the local network, and the cost.** The helper is started by the app, so macOS may ask in the name of the app, ask each time, or give nothing without a word. `Info.plist` has no text for this question today. macOS ties the answer to the signature of the app, so test builds need one fixed signature. Slice 4 tries it first, before any page is built. If it fails, the pages work without `found`, as WideMapOne.
3. **A thing changes its face.** Phones change their hardware address, and a thing known only by address has no steady ID. Then "New machine" is asked again and again, or a "not mine" comes back. Plan: ask only for a thing with a steady ID, one question at a time, and the rest is counted in "More things at home".

**Left out on purpose**

- Every change by the app: update, sign in, turn off, protect, close a port.
- Logins for router, NAS and hub, and every fact that needs them. New readers in the CLI.
- The job that takes samples, and the report for a month.
- Dark boards for the wider pages. The owner ordered the dark look on 30 December 2026, made from the colours of the theme.
- A new search in ways in and ports (the one of Routes stays), and messages of macOS for a new thing.
- `HostStore` (855 lines) is not cleaned up. New state goes to `ThingsStore`, so it does not grow.
