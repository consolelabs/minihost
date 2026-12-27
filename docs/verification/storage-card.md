# Verification: the card Storage on Setup

The card shows the answer of `minihost storage`: the whole disk in one bar, the groups by kind, one next step, all the rest, and what is not measured. "See What Fills the Disk" opens it, and Home has one line when the disk is too full. The reader has its own proof in `storage-reader.md`.

```
Command: go vet ./...
Exit: 0
Output:
(nothing, no finding)
Verdict: PASS

Command: swift build --package-path app
Exit: 0
Output:
Build complete!
Verdict: PASS

Command: TZ=UTC swift test --package-path app
Exit: 0
Output:
Executed 708 tests, with 1 test skipped and 0 failures (0 unexpected)
Executed 207 tests, with 0 failures (0 unexpected)
Verdict: PASS

Command: TZ=Asia/Ho_Chi_Minh xcrun xctest app/.build/debug/MiniHostCoreTests.xctest
Exit: 0
Output:
Executed 708 tests, with 1 test skipped and 0 failures (0 unexpected)
Verdict: PASS

Command: bash scripts/check.sh
Exit: 0
Output:
pr-shape: 0 failed
check: all clear
Verdict: PASS

Command: bash app/scripts/build.sh --out DIR --identity - --new-starter
Exit: 0
Output:
build.sh: size: 16221538 bytes of 16290000, window program 6320560, helper 9648160
Verdict: PASS
```

Before both pull requests the same build had 16029873 bytes. A signed app is about 54858 bytes larger. That is a calculation, nobody signed this build. The final number comes after the last change of the reader. The icon is 46 KB smaller, and every pixel of it is the same.

## What the tests hold

- The words of each state: nearly full, first measurement, all fine, a part that is not measured, and "Use not checked" when nobody could ask.
- To open the card starts no measurement. One starts only when it is due, and one that failed is tried again after an hour, also when another one ran meanwhile, when Setup stays closed, and when the clock was wrong.
- "Nothing to do." stands only when the map, the status or the free space of the report says that there is room.
- Without `in_use`, `unused_bytes` and `unused_paths` a row says "Use not checked", and there is no step about what nobody uses.
- The sample times mean the same day in UTC and in Vietnam. Before, two tests failed in UTC.
- "See What Fills the Disk" opens the card, and not the settings of macOS.

The drawn states (`storage-full`, `storage-first`, `storage-fine`, `storage-unread`, `storage-home`) were drawn off screen on a virtual machine with the made-up home, and looked at.

## Negative control

The title promises more time after 8 minutes too (`< 480` became `<= 480` in `StorageReport.swift`):

```
Command: swift test --package-path app --filter StorageCardTests
Exit: 1
Output:
Test Suite 'StorageCardTests' failed
Executed 8 tests, with 2 failures (0 unexpected)
(the lines with the other suites are cut)
Verdict: RED, as expected
```

After a failure the app does not read the report again (the read after a failure and the read in `tick` while one runs taken out of `HostStore.swift`):

```
Command: swift test --package-path app --filter AFailedMeasurementIsTriedAgain
Exit: 1
Output:
testAFailedMeasurementIsTriedAgainAfterAnHour : failed - waited 20 seconds for: a read after the failure, and another one runs still
testAFailedMeasurementIsTriedAgainAfterAnHour : failed - waited 20 seconds for: the second try
(paths and the other lines are cut)
Verdict: RED, as expected
```

Each file was restored, and the tests are green again.

## Not proven

- Nobody opened the installed app with this card.
- The signed size is a calculation.
