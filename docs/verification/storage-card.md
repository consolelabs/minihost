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
ok  	github.com/consolelabs/minihost/internal/storage	26.493s
ok  	github.com/consolelabs/minihost/internal/config	6.109s
ok  	github.com/consolelabs/minihost/cmd/minihost	29.720s
ok  	github.com/consolelabs/minihost	1.375s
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
build.sh: size: 16238290 bytes of 16290000, window program 6320560, helper 9664912
Verdict: PASS
```

Before both pull requests the same build had 16029873 bytes. A signed app is about 54858 bytes larger. That is a calculation, nobody signed this build. With it this build would have 16293148 bytes. The final number and the limit come after the last change of the reader. The icon is 46 KB smaller, and every pixel of it is the same.

## What the tests hold

- The words of each state: nearly full, first measurement, all fine, a part that is not measured, and "Use not checked" when nobody could ask.
- To open the card starts no measurement. One starts only when it is due, and one that failed is tried again after an hour, also when another one ran meanwhile, when Setup stays closed, and when the clock was wrong.
- "Nothing to do." stands only when the map, the status or the free space of the report says that there is room.
- Without `in_use`, `unused_bytes` and `unused_paths` a row says "Use not checked", and there is no step about what nobody uses.
- The sample times mean the same day in UTC and in Vietnam. Before, two tests failed in UTC.
- "See What Fills the Disk" opens the card, and not the settings of macOS.

The drawn states (`storage-full`, `storage-first`, `storage-fine`, `storage-unread`, `storage-home`) were drawn off screen on a virtual machine with the made-up home, and looked at.

## On a real Mac

The joined reader measured one Mac twice, read only, as a normal user without Full Disk Access.

- Three groups match `du -skx` within 0.1 percent.
- `lsof` finds a shell that stands in a folder with a Vietnamese name, once with composed and once with separate accents, also without a language in the environment. A third such folder that nobody uses is not found.
- The permission log of macOS was recorded during the whole second run. It has no request from the reader. The first entry came 13 seconds after the start, so the recording may miss the first moments. An earlier proof took the log after the run, and macOS keeps only its last seconds, so that one showed less than it said.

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

A folder that holds another place is shown as unused (`!part.Holds` became `true` in `report.go`):

```
Command: go test -count=1 -run TestAPlaceThatHoldsAnotherOneIsNotShown ./internal/storage
Exit: 1
Output:
--- FAIL: TestAPlaceThatHoldsAnotherOneIsNotShown (0.01s)
    storage_test.go:260: caches/again: got 4005888, want about 2000000
    storage_test.go:260: copies/again: got 4005888, want about 2000000
(two lines with paths are cut)
FAIL
Verdict: RED, as expected
```

Each file was restored, and the tests are green again.

## Not proven

- Nobody opened the installed app with this card.
- The signed size is a calculation.
