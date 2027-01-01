# Verification: the new window of Mini Host

The whole plan of the new window in one pull request, so that one build can be tried before the merge: six pages in a sidebar of macOS, Apps, your machines, Nearby devices, Add Machine, Settings, light, dark and glass, the panel of the menu bar, the Dock icon, faster Activity and the disk image. The helper got `apps`, `add` and `added` for it.

```
Command: swift build --package-path app --build-tests
Exit: 0
Output:
Build complete!
Verdict: PASS
```

```
Command: TZ=UTC xcrun xctest app/.build/debug/MiniHostCoreTests.xctest
Exit: 0
Output:
Executed 711 tests, with 1 test skipped and 0 failures (0 unexpected)
Verdict: PASS
```

```
Command: TZ=UTC xcrun xctest app/.build/debug/MiniHostAppTests.xctest
Exit: 0
Output:
Executed 235 tests, with 0 failures (0 unexpected)
Verdict: PASS
```

```
Command: bash app/scripts/test-mini-host-start.sh app/.build/debug/MiniHostApp
Exit: 0
Output:
PASS it reads without a window
Verdict: PASS
```

```
Command: bash app/scripts/test-mini-host-app.sh
Exit: 0
Output:
PASS=203 FAIL=0
Verdict: PASS
```

```
Command: go vet ./... && go test -count=1 -race ./...
Exit: 0
Output:
34 packages ok, none failed
Verdict: PASS
```

```
Command: bash app/scripts/build.sh --out app/.build/test --bundle-id so.console.minihost.test --identity - --new-starter
Exit: 0
Output:
build.sh: size: 17693662 bytes of 17789000, window program 7269568, helper 10169968
Verdict: PASS
```

```
Command: TZ=UTC app/.build/debug/MiniHostApp --render-screenshots DIR --fixture-dir app/Tests/MiniHostCoreTests/Fixtures
Exit: 0
Output:
638 pictures, each state in light and in dark
Verdict: PASS
```

The first test on a real Mac showed that those drawn pictures were not enough: each view had one drawing for a picture and another one for the window, and only the first was looked at. So the buttons, tabs, cards, rows and the panes of Settings now have one drawing for both, and the pictures below come from the window that macOS draws, off screen, with `--capture-window`, which only a debug build has.

The agent that made the change laid 24 of these windows beside the pages of the design: Overview, Apps with and without details, Jobs with the day, the map, open ports, web addresses, Activity, Maintenance, a machine, Nearby devices, five parts of Settings, the panel of the menu bar and the first screen, most in light and in dark, two in glass, and four in a window 2304 points wide.

What this found, and what is there now:

| Before | After |
|---|---|
| The program named the SDK of macOS 14, so macOS 27 drew old gray controls | It names the SDK that built it, and `build.sh` stops when it does not |
| Rows went over the full width of a large screen | A page is at most 1120 points wide |
| A blur of the toolbar lay over the tabs of Jobs | The chart and the tabs stand still, and only the list scrolls |
| Jobs were folded into groups | One list, with the group in each row |
| Most apps had the same gray tile | Their own icon, or a colour for their kind |
| Raw ids such as a reverse address, and "Failed --:--" | Words, and no time when there is none |
| Each job with a plan said "Scheduled" | "Every day at 07:34" or "Every 15 minutes", from the new field `daily_at` and from `interval_sec` |

Then the build ran on a second Mac with its own data, in a window 2304 points wide. That showed what made-up data did not: Overview said 4 where the sidebar said 5, a MacBook was drawn as a Mac mini in Activity, the tabs of Network and Nearby devices stood left of their lists, and 45 machines without a name filled a page. All four are fixed. The fixes were seen in wide windows over made-up data, not yet on that Mac.

The test after that, by hand on the second Mac, found what still did not look right. Settings was then built again like the Settings of Rex, whose window was measured on that Mac:

| Before | After |
|---|---|
| Settings was a list of panes with large switches | This Mac on top with its state, a search, back and forward, panes in groups, About at the foot, and small switches |
| The title bar had another gray than the page | One ground from the title bar down |
| The details of an app or a job stood in a gray column | A card beside the list, like the one on the map |
| Tabs stood loose, some in the title bar and some above the list | One row of tabs under the title on each page, and a small menu at its end |
| The button hid the sidebar | It leaves the icons, with their dots |
| Rows and buttons were large | Rows of 40 in lists and 26 in the sidebar, buttons of 22 |
| An app whose icon is an empty white sheet showed that sheet | The drawn sign |

The agent looked at each page and each pane of Settings with `--capture-window`, in light and dark, beside the changed design, and switched the sidebar to icons and back in the running window.

That build then ran on the second Mac. The title bar, the tabs, Overview, Jobs, Maintenance, the sidebar with only icons, and the blue switches were right there. Four things were not. The first and the last cannot be seen in a picture off screen. The two between them could, and were missed when the pages were laid beside the design:

| Seen there | Cause | Now |
|---|---|---|
| Settings had its title in the middle and the two arrows in a second row, in a window 36 points too tall | macOS forces that bar on the scene `Settings` | A window of its own, 740 by 540, with arrows and title in one row. Settings in the menu and Command and comma open it |
| "Internet" stood beside a line that the tabs cut off | The page left out the strip above the map | The word stands above its line, as on the board |
| "Nearby devices" was cut off, and it and Settings were larger than the rows above | macOS gives small rows of a list a smaller font of its own | 13 points in every row, and the narrowest sidebar is 198 wide |
| A job of an app without an icon showed an empty tile | That tile is not quite flat | It is compared with the general icon of macOS. The nearest real app differs four times as much |

The new Settings was opened in the running app here, with its own home and a stand-in for the helper, from its menu item: 740 by 540, one bar, and not open at the start. The map was looked at in nine homes. These four were not yet seen on the second Mac.

## In the running app

This was done with the first three changes, before the new window. A copy of the app with its own id, an empty home and a made-up helper was opened, and a small library inside it pressed the keys and asked macOS where the app stands. This tool is not in the repo.

| Step | In the Dock | Menu bar belongs to |
|---|---|---|
| Open, Reports, Settings | yes | Mini Host |
| Minimised, and back | yes | Mini Host |
| Hidden | yes | the other app |
| Shown again | yes | Mini Host |
| Closed with Command W, still running | no | the other app |
| Opened again | yes | Mini Host |
| Quit with Command Q | ended | |

A copy of the app with an empty home got two clicks on Reports, as the page Activity was called then:

```
Command: /usr/bin/log show --last 3m --style compact --predicate 'subsystem == "MiniHost" AND category == "timing"'
Exit: 0
Output:
Reports: click heard 11 ms
Reports: drawn without rows 44 ms
Reports: click heard 6 ms
Reports: drawn without rows 32 ms
(times and process names are cut)
Verdict: PASS
```

## Why Activity was slow

A real Mac with this timing, 17 clicks on Reports: the click was heard after 1 to 4 ms, and the page was drawn after 802 to 1341 ms. Each time the page was worked out, its rows took about 105 ms and its times about 310 ms, and that ran two or three times before the page was there. The files took 1 to 11 ms.

The cause: `UseWeek` made the name of each day again for each thing it compared. The sample has 17 things and a real Mac has hundreds. Now the name is made once for a day. With 250 more programs in the sample, five runs each, in a throwaway test:

| | Before | After |
|---|---|---|
| The times that can be picked | 333 ms | 2 ms |
| The rows | 111 ms | 2 ms |

```
Command: bash app/scripts/test-dmg.sh
Exit: 0
Output:
14 passed, 0 failed
Verdict: PASS
```

```
Command: bash app/scripts/test-release.sh
Exit: 0
Output:
PASS=69 FAIL=0
Verdict: PASS
```

## What runs on this Mac: `minihost apps`

`minihost apps` gives one row for each app that runs, with its programs, ports, jobs and web addresses. It only looks.

```
Command: go vet ./... && go test -race -count=1 ./internal/apps ./internal/things/... ./internal/probe ./cmd/minihost .
Exit: 0
Output:
ok  	github.com/consolelabs/minihost/internal/apps
ok  	github.com/consolelabs/minihost/internal/things/ports
ok  	github.com/consolelabs/minihost/internal/things/use
ok  	github.com/consolelabs/minihost/internal/probe
ok  	github.com/consolelabs/minihost/cmd/minihost
Verdict: PASS

Command: minihost apps --json on a real Mac with about 900 processes, five times
Exit: 0
Output:
0.5 seconds the first time after a build, then 0.07 to 0.09 seconds. No home path and no name of the user in the answer.
Verdict: PASS
```

The other packages passed `go test ./...` without `-race`.

### The tests can fail

Each negative control breaks one rule in the code, and each break was taken back.

```
Broken: A parent that is younger than its child still counts (`q.start.After(p.start)` taken out)
Command: go test -count=1 -run TestEachProgram ./internal/apps
Exit: 1
Output:
--- FAIL: TestEachProgramStandsInItsApp
Verdict: RED, as expected

Broken: A new terminal session does not end the search (`p.tty != q.tty` taken out)
Command: go test -count=1 -run TestEachProgram ./internal/apps
Exit: 1
Output:
--- FAIL: TestEachProgramStandsInItsApp
Verdict: RED, as expected

Broken: Nobody asks which program started a program
Command: go test -count=1 -run TestEachProgram ./internal/apps
Exit: 1
Output:
--- FAIL: TestEachProgramStandsInItsApp
Verdict: RED, as expected

Broken: The name of a helper keeps its arguments (`return rest` in `nameOf`)
Command: go test -count=1 -run TestEachProgram ./internal/apps
Exit: 1
Output:
apps_test.go: "SECRET" came out
Verdict: RED, as expected

Broken: The search for a project looks outside the home folder
Command: go test -count=1 -run TestTheProject ./internal/apps
Exit: 1
Output:
apps_test.go: nobody may look at /opt/elsewhere/.git
Verdict: RED, as expected

Broken: A disk that was not read is no gap
Command: go test -count=1 -run TestAFailedSource ./internal/apps
Exit: 1
Output:
--- FAIL: TestAFailedSourceIsAGap
Verdict: RED, as expected
```

### Not proven

- Helpers that macOS itself starts for an app, such as the web pages of Safari, stand under macOS: `ps` does not say for whom they work.
- Ports of root and of other users are not seen, so a Caddy that runs as root has no port and no web address here.
- An app whose `Info.plist` is not text has the name of its folder in its ID.
- The sites were read from made-up files only. The Mac of the real run has none in its settings.

## Another machine: `minihost add`

This Mac reads another machine over SSH, with a key that can run one reading script and nothing else.

```
Command: go test -race -count=1 ./internal/addmachine ./cmd/minihost ./internal/gate ./internal/testenv
Exit: 0
Output:
ok  	github.com/consolelabs/minihost/internal/addmachine	22.161s
ok  	github.com/consolelabs/minihost/cmd/minihost	23.825s
ok  	github.com/consolelabs/minihost/internal/gate	4.168s
ok  	github.com/consolelabs/minihost/internal/testenv	1.421s
Verdict: PASS
```

### Against a real SSH server

The tests in `server_test.go` start `/usr/sbin/sshd` as the user who runs them, on 127.0.0.1 with a free port. Its host key, settings, `authorized_keys` and home are in a temp folder. sshd starts each login in the home folder that the system knows, so the test sends it to the temp home, and first asks with a harmless command where it landed. When that is another place the test is skipped before anything of Mini Host runs there.

- `add` puts the script and one line there, and a second run leaves the file byte for byte as it was.
- The key asks for another command and gets only the script.
- A line without `command=` is `not_held`, and our half of the key is deleted. `added` finds it too.
- A changed script, a script that is gone, a line that is gone and another host key each have their own word, and the last answer stays.
- In a terminal ssh asks about the host key. "no" puts nothing there and leaves no key, "yes" goes on.
- The words that a program was started with, and those in a job file, are not in the answer.

### The negative control

Each change below was made in a copy of the repo, and the tests named went red.

```
Command: go test ./internal/addmachine, with one guard taken out at a time
Exit: 1
Output:
the answer of another command counts as good: FAIL TestJudge, TestWhatIsWrongThere
the line has no command=: FAIL TestTheLineInAuthorizedKeys, TestAddOnARealServer
a wrong line is kept and a new one is added: FAIL TestTheLineInAuthorizedKeys
a script with another sum counts as good: FAIL TestJudge, TestWhatIsWrongThere
a name that leads to a barred address passes: FAIL TestTheSettingsAreAskedFirst
the host key is asked for and not held: FAIL TestTheWordsForSSH
the key stays after not_held: FAIL TestAReadFindsAKeyThatIsNotHeld
Verdict: RED
```

### Not tried

- A real Linux machine. The script for Linux ran in `sh` and `dash` on a Mac, with made-up programs and a made-up `/proc`.
- A password. No test has one: ssh asks for it itself, in the same terminal as for the host key.
- A second real machine, a name that Bonjour finds, and a Mac on which nobody is logged in.

## Negative control

The first four below were run on the branch of their own change, before they were put together. Each file was restored after it, and the tests are green again.

The icon listens to minimise in place of close (`willCloseNotification` changed in `DockIcon.swift`):

```
Command: swift test --package-path app --filter DockIconTests
Exit: 1
Output:
testItIsInTheDockFromOpenToClose : XCTAssertTrue failed - minimised
testItIsInTheDockFromOpenToClose : XCTAssertFalse failed - closed
testItIsInTheDockFromOpenToClose : XCTAssertFalse failed - the note that comes after the close
(paths and the other lines are cut)
Verdict: RED, as expected
```

One page is light again (`MHTheme(.light)` in `FirstWindow.swift`):

```
Command: swift test --package-path app --filter AppearanceTests
Exit: 1
Output:
testNoPageChoosesLightOrDarkItself : XCTAssertEqual failed: ("["FirstWindow.swift:10 let t = MHTheme(.light)"]") is not equal to ("[]")
(paths and the other lines are cut)
Verdict: RED, as expected
```

A click on Reports no longer starts the clock (the call in `HostStore.swift` taken out):

```
Command: swift test --package-path app --filter TimingTests
Exit: 1
Output:
testOnlyReportsStartsTheClock : XCTAssertEqual failed: ("0") is not equal to ("1")
(paths and the other lines are cut)
Verdict: RED, as expected
```

The name of the day is made for each thing again (`UseWeek.swift` as it was before):

```
Command: TZ=UTC swift test --package-path app --filter UseRowsTests
Exit: 1
Output:
testManyProgramsDoNotSlowTheWeek : XCTAssertLessThan failed: ("1.283056333 seconds") is not less than ("0.2 seconds")
Executed 14 tests, with 1 failure (0 unexpected)
(paths and the other lines are cut)
Verdict: RED, as expected
```

The folder stands where the app stands (`APP` in place of `FOLDER` in `layout.py`):

```
Command: bash app/scripts/test-dmg.sh
Exit: 1
Output:
  FAIL the window is as drawn
11 passed, 3 failed
(the other lines are cut)
Verdict: RED, as expected
```

Four rules of the new window at once: a new computer is never asked about, the glass goes on over Reduce Transparency, a host name may start with a dash, and the sample of the helper calls the disk by another name:

```
Command: TZ=UTC xcrun xctest -XCTest AppsTests app/.build/debug/MiniHostCoreTests.xctest, then LookTests of MiniHostAppTests
Exit: 1
Output:
testAnUnknownComputerIsNotMineUntilThePersonSaysIt : XCTUnwrap failed
testOnlyAPlainAddressBecomesACommand : XCTAssertFalse failed - -oProxyCommand=x
testTheAnswerOfTheToolIsRead : XCTAssertEqual failed
testReduceTransparencyIsStronger : XCTAssertFalse failed
(paths and the other lines are cut)
Verdict: RED, as expected
```

## Not proven

- The keyboard, VoiceOver, a second screen and full screen, by hand.
- How smooth scrolling and the sidebar are. Nothing was measured.
- Glass over a real desktop. A picture off screen cannot show what stands behind the window.
- Add Machine against a second real machine, or a real Linux machine. The sheet was drawn in each step, and the command ran against a throwaway SSH server on this Mac.
- A line that keeps `command=` but lost `restrict` is not found: that key could open a forwarding. Running `add` again puts it right.
- The number on the Dock icon was tested, but not seen.
- Quit while Clean Up runs was not tried.
- The clicks on Activity after the repair, on the Mac where they were slow. The goal is 100 ms.
- How Finder shows the disk image.
- The size with a real signature. The limit in `build.sh` is calculated from two builds without one.
- The new bar of Settings, the word above the map, the rows of the sidebar and the sign of an app without an icon, on the second Mac. Also the panel of the menu bar and light mode there.
