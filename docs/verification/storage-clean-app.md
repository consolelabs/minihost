# Verification: Clean Up in the card Storage

The button on the card, the sheet (check, list, run, result) and the setting. The command behind it has its own proof in `storage-clean.md`.

```
Command: TZ=UTC swift test --package-path app
Exit: 0
Output:
Executed 734 tests, with 1 test skipped and 0 failures (0 unexpected)
Executed 214 tests, with 0 failures (0 unexpected)
Verdict: PASS

Command: bash app/scripts/build.sh --out DIR --team TEAM --new-starter
Exit: 0
Output:
build.sh: size: 16869308 bytes of 16871000, window program 6747360, helper 9850576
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
- The result comes from the record on the disk. Without a run in the record the sheet says that nothing was changed.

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

## Not proved

No picture was drawn on this Mac. The look in light and dark, a real press on each button, Open Trash and Put Back in Finder need the walk on a virtual machine.
