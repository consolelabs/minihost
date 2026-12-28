# Verification: Clean Up in the card Storage

The button on the card, the sheet (check, list, run, result) and the setting. The command behind it has its own proof in `storage-clean.md`.

```
Command: TZ=UTC swift test --package-path app
Exit: 0
Output:
Executed 734 tests, with 1 test skipped and 0 failures (0 unexpected)
Executed 218 tests, with 0 failures (0 unexpected)
Verdict: PASS

Command: bash app/scripts/build.sh --out DIR --team TEAM --new-starter
Exit: 0
Output:
build.sh: size: 16886028 bytes of 16910000, window program 6747632, helper 9867024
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
- A row is as high as its words need, also when there is no room: 55 points with two lines and 44 with one, as on the boards, and more with four reasons.
- Quit during a run waits for the folder on its way out. A second press does not kill it.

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

## On a virtual machine

The first build of this page was walked on a clean Mac with macOS 27.2.1: the list, both ways, Stop, a locked folder, a killed helper, Open Trash, and Put Back in Finder. Nothing was lost that should stay. The walk found seven things in the look and the words, and the repairs above came after it.

## Not proved

The repaired build was not walked yet: the rows on the screen, and Cmd-Q with the open sheet. The tests hold what the app answers to Quit, and that the window of the sheet allows it. A real Cmd-Q nobody pressed yet. No picture was drawn on this Mac. macOS 14, the dark look and a power loss.
