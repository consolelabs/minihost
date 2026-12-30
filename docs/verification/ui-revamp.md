# Verification: Dock icon, one appearance, Reports timing

Three changes of the window in one pull request, so that one build can be tried before the merge. Mini Host stands in the Dock while its window is open, each page follows light and dark, and a click on Reports writes to the log of the Mac how long each step takes. The timing repairs nothing yet.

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
Executed 736 tests, with 1 test skipped and 0 failures (0 unexpected)
Verdict: PASS
```

```
Command: TZ=UTC xcrun xctest app/.build/debug/MiniHostAppTests.xctest
Exit: 0
Output:
Executed 232 tests, with 0 failures (0 unexpected)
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
PASS=204 FAIL=0
Verdict: PASS
```

```
Command: go vet ./...
Exit: 0
Output:
(nothing, no finding)
Verdict: PASS
```

```
Command: bash app/scripts/build.sh --out app/.build/test --bundle-id so.console.minihost.test --identity - --new-starter
Exit: 0
Output:
build.sh: size: 16870743 bytes of 16950000, window program 6769024, helper 9848896
Verdict: PASS
```

```
Command: TZ=UTC app/.build/debug/MiniHostApp --render-screenshots DIR --fixture-dir app/Tests/MiniHostCoreTests/Fixtures
Exit: 0
Output:
596 pictures (459 on main, 137 new dark ones)
Verdict: PASS
```

The agent that made the change looked at all 137 new dark pictures. The light ones are the same as on main but for rounding (2 of 255 at most) and `menu-no-answer-light`, which differs in the menu bar corner between two runs of main as well.

## In the running app

A copy of the app with its own id, an empty home and a made-up helper was opened, and a small library inside it pressed the keys and asked macOS where the app stands. This tool is not in the repo.

| Step | In the Dock | Menu bar belongs to |
|---|---|---|
| Open, Reports, Settings | yes | Mini Host |
| Minimised, and back | yes | Mini Host |
| Hidden | yes | the other app |
| Shown again | yes | Mini Host |
| Closed with Command W, still running | no | the other app |
| Opened again | yes | Mini Host |
| Quit with Command Q | ended | |

A copy of the app with an empty home got two clicks on Reports:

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

## Negative control

Each was run on the branch of its own change, before the three were put together. Each file was restored after it, and the tests are green again.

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

## Not proven

- Nobody clicked the icon in the Dock or used the menus with a mouse.
- The number on the Dock icon was tested, but not seen: nothing needed a look in the empty home.
- Quit while Clean Up runs was not tried.
- Nobody switched macOS between light and dark with the window open on Home, on Network and on a sheet.
- The cause of the wait on Reports. It needs this build on a Mac where it happens.
- The size with a real signature. The limit in `build.sh` is calculated: main and this branch, both built ad hoc, differ by 38 KB.
- `bash scripts/check.sh` and the git hooks were not run here: they need the repokit engine, which is not on this Mac.
