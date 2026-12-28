# Verification: Clean Up in the card Storage

The button on the card, the sheet (check, list, run, result) and the setting. The command behind it has its own proof in `storage-clean.md`.

```
Command: TZ=UTC swift test --package-path app
Exit: 0
Output:
Executed 736 tests, with 1 test skipped and 0 failures (0 unexpected)
Executed 221 tests, with 0 failures (0 unexpected)
Verdict: PASS

Command: bash app/scripts/build.sh --out DIR --team TEAM --new-starter
Exit: 0
Output:
build.sh: size: 16905532 bytes of 16910000, window program 6767104, helper 9867056
Verdict: PASS

Command: bash app/scripts/test-mini-host-app.sh
Exit: 1
Output:
FAIL canvas first: this branch: got 'no merge base with origin/main, run git fetch', want ''
PASS=203 FAIL=1
Verdict: one FAIL that main has too
```

The one FAIL is not of this change. The script looks for the repo three folders above `app`, where it was before this repo was public. The rule itself holds: this branch changes the boards and names them in a commit line.

## What the tests hold

- Every word of the six drawn states of the sheet stands on its board: title, text, rows, sums, hints and buttons. The states add up from the made-up folders.
- Nothing is removed without a press on the button of a list, one press is one run, and only the things with a check go. Without a check nothing can start.
- A list keeps its way when the setting changes. A setting that nobody knows means the Trash.
- Cancel ends the check, and a late list opens nothing. During a run the sheet stays, and Stop asks the command to end after its folder.
- The result comes from the record on the disk. A run without an end says "Clean Up ended early" and shows no free space. A record that cannot be read, or of a version that nobody knows, is not a result.
- Before a list looked into the folders the card says "Up to" and promises nothing about them. Show in Finder opens the folder around them and marks nothing.
- A row is as high as its words need, also when there is no room: 50 points with two lines and 40 with one, as on the boards, and more with four reasons.
- Quit during a run waits for the folder on its way out, at most 60 seconds, and then the app ends a helper that does not react. A second press changes nothing. Stop alone gives the folder all its time.
- The sheet in a real window that nobody sees: from the check to the list, the run and the result, with 2 and 60 things, one and four reasons, in the smallest window of the app and in a large one. It is as high as its content, up to the window, and the rows can be seen.
- Nothing starts before a row that can go was on the screen.
- What a run that broke off had moved, and of which nothing was removed, goes back with the next list: broken off at three points before the first removal, with the old place taken, locked or gone, a link in place of the folder around it, and two commands at once. Nothing is written over. After the line that says "checked" it never goes back.

## Negative control

The sheet lets a run start without a thing that is picked (`!picked.isEmpty` taken out of `StorageClean.swift`):

```
Command: swift test --package-path app --filter StorageCleanTests
Exit: 1
Output:
StorageCleanTests.swift:75: error: testOnlyWhatIsPickedGoes : XCTAssertNil failed: "(id: "K7Q2M4X9T1BC", only: [])" - without a pick nothing may start, because no name would mean all
Executed 7 tests, with 1 failure (0 unexpected)
Verdict: RED, as expected
```

A row may be pressed to 36 points, as before the walk, and the app may quit at any time:

```
Command: xcrun xctest -XCTest CleanUpStoreTests app/.build/debug/MiniHostAppTests.xctest
Exit: 1
Output:
CleanUpStoreTests.swift:113: error: testQuitWaitsForTheFolderOnItsWayOut : XCTAssertFalse failed
CleanUpStoreTests.swift:133: error: testARowIsAsHighAsItsWords : XCTAssertGreaterThan failed: ("36.0") is not greater than ("80.0") - three lines of reasons
Executed 8 tests, with 8 failures (0 unexpected)
Verdict: RED, as expected
```

The tests of the review on the code before the repair: 9 failures in `testStopAndWhatIsLeft` and `testTheRecordSaysWhatHappened`. `TestStopDuringTheLook` on the old command: "work/a unsure", want "work/a stopped".

The layout before this repair, and a Quit without a limit. 68 failures, these are the kinds:

```
Command: swift test --package-path app --filter CleanUpStoreTests
Exit: 1
Output:
XCTAssertGreaterThanOrEqual failed: ("0.0") is less than ("100.0") - 2 rows, 1 reasons, room 580.0, list: rows can be seen
XCTAssertNotNil failed - 60 rows, 4 reasons, room 1200.0: its rows were seen
XCTAssertLessThan failed: ("27.402421951293945") is not less than ("10.0") - it needs 30 seconds by itself
Verdict: RED, as expected
```

The tests of the put back on the command before it, and then with a move that may write over an empty folder:

```
Command: go test -count=1 -run 'TestAKillBefore|TestAListThat|TestAPlaceThat|TestTwoAtOnce|TestACopyWith' ./internal/storage
Exit: 1
Output:
back_test.go:195: got  ["cache ready" "left unsure" "work/b ready"] want ["cache ready" "work/a ready" "work/b ready"]
back_test.go:121: an empty folder: 1, <nil>
Verdict: RED, as expected
```

**The cause of "could not be checked".** `mayRead` keeps git out of each folder that is never cleaned, and the state folder is one of them. With only that rule taken out, the same copy was "left ready" in place of "left unsure". The rule stays, and the folder goes back to its place.

## On a virtual machine

Two builds before this one were walked on a clean Mac with macOS 27.2.1. Nothing was lost that should stay, and each walk found repairs. This one was walked there too, in the light and the dark look, in the smallest and in a large window: the list with one and with four reasons, the run, the result of both ways.

- Two copies with git that the walk before had left in `cleaning` went back with the first list.
- Cmd-Q in a folder with 250,000 files: the app was gone after 26 seconds, with the folder done and the others whole.
- Cmd-Q with a helper that was held with `kill -STOP`, before the first removal and in the middle of one, and a second Cmd-Q in between: gone after 61 seconds. The first folder went back with the next list. The second one stood there as "Left from last time" and could be cleaned.
- With its old place taken or locked the folder waited, and Show in Finder selected it. After that it went back.

## Not proved

macOS 14, a power loss, VoiceOver itself.
