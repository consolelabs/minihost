# Verification: the card Storage on Setup

The card shows the answer of `minihost storage`: the whole disk in one bar, the groups by kind, one next step, all the rest, and what is not measured. "See What Fills the Disk" opens it, and Home has one line when the disk is too full. The reader has its own proof in `storage-reader.md`.

```
Command: go vet ./...
Exit: 0
Output:
(nothing, no finding)
Verdict: PASS

Command: go test -race -count=1 ./internal/storage ./internal/config ./cmd/minihost .
Exit: 0
Output:
ok  	github.com/consolelabs/minihost/internal/storage	4.671s
ok  	github.com/consolelabs/minihost/internal/config	3.537s
ok  	github.com/consolelabs/minihost/cmd/minihost	24.145s
ok  	github.com/consolelabs/minihost	1.334s
Verdict: PASS

Command: swift build --package-path app
Exit: 0
Output:
Build complete!
Verdict: PASS

Command: TZ=UTC swift test --package-path app
Exit: 0
Output:
Executed 727 tests, with 1 test skipped and 0 failures (0 unexpected)
Executed 209 tests, with 0 failures (0 unexpected)
Verdict: PASS

Command: TZ=Asia/Ho_Chi_Minh xcrun xctest app/.build/debug/MiniHostCoreTests.xctest
Exit: 0
Output:
Executed 727 tests, with 1 test skipped and 0 failures (0 unexpected)
Verdict: PASS

Command: bash scripts/check.sh
Exit: 0
Output:
pr-shape: 0 failed
check: all clear
Verdict: PASS

Command: bash app/scripts/build.sh --out DIR --team TEAM --new-starter
Exit: 0
Output:
build.sh: size: 16548748 bytes of 16550000, window program 6527328, helper 9750048
Verdict: PASS
```

This is measured on a signed build, not calculated. The build of main before it had 16340452 bytes, so both pull requests of Storage together add 208296: 119760 in the window program and 134224 in the helper, less 45663 of a smaller icon, and 25 in small files. Every pixel of the icon is the same. The app was not installed.

All 32 packages pass `go test -race ./...` when it runs alone. One earlier run, at the same time as the Swift tests, was red: `TestOneSourceBad` in `internal/things/inside` got "it did not answer in time" in place of "it could not be started". That test gives a program 50 ms. Storage does not change that package.

## What the tests hold

- The words of each state: nearly full, first measurement, all fine, a part that is not measured, and "Use not checked" when nobody could ask.
- To open the card starts no measurement. One starts only when it is due, and one that failed is tried again after an hour, also when another one ran meanwhile, when Setup stays closed, and when the clock was wrong.
- "Nothing to do." stands only when the map, the status or the free space of the report says that there is room.
- Without `in_use`, `unused_bytes` and `unused_paths` a row says "Use not checked", and there is no step about what nobody uses.
- The sample times mean the same day in UTC and in Vietnam. Before, two tests failed in UTC.
- "See What Fills the Disk" opens the card, and not the settings of macOS.

The drawn states (`storage-full`, `storage-first`, `storage-fine`, `storage-unread`, `storage-home`) were drawn off screen on a virtual machine with the made-up home, and looked at.

## Together with the private networks

The foot of Home has one place for a sentence. `testTheDiskHidesNoOtherSentence` holds that none is lost: on "From the internet" it says that nobody asked the router, on all other pages that the disk is too full, and "stays here now" goes before both.

The runs of the reader on a real Mac and on a virtual machine are in `storage-reader.md`.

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

The disk goes before the sentence about the router (`disk ?? notAsked` in `HomeWords.swift`):

```
Command: swift test --package-path app --filter testTheDiskHidesNoOtherSentence
Exit: 1
Output:
Test Case '-[MiniHostCoreTests.HomeModesTests testTheDiskHidesNoOtherSentence]' failed
Executed 1 test, with 1 failure (0 unexpected)
(times and the lines with the other suites are cut)
Verdict: RED, as expected
```

Each file was restored, and the tests are green again.

## Not proven

- Nobody opened the installed app with this card.
- The drawn states were not drawn again after the private networks came in. The words of the card did not change.
