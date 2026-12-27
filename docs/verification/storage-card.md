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
ok  	github.com/consolelabs/minihost/internal/storage	3.677s
ok  	github.com/consolelabs/minihost/internal/config	4.868s
ok  	github.com/consolelabs/minihost/cmd/minihost	27.346s
ok  	github.com/consolelabs/minihost	1.370s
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
build.sh: size: 16221602 bytes of 16290000, window program 6320560, helper 9648224
Verdict: PASS
```

Before both pull requests the same build had 16029873 bytes. A signed app is about 54858 bytes larger. That is a calculation, nobody signed this build. With it this build would have 16276460 bytes, which leaves 13540 below the limit. The icon is 46 KB smaller, and every pixel of it is the same.

## What the tests hold

- The words of each state: nearly full, first measurement, all fine, a part that is not measured, and "Use not checked" when nobody could ask.
- To open the card starts no measurement. One starts only when it is due, and one that failed is tried again after an hour, also when another one ran meanwhile, when Setup stays closed, and when the clock was wrong.
- "Nothing to do." stands only when the map, the status or the free space of the report says that there is room.
- Without `in_use`, `unused_bytes` and `unused_paths` a row says "Use not checked", and there is no step about what nobody uses.
- The sample times mean the same day in UTC and in Vietnam. Before, two tests failed in UTC.
- "See What Fills the Disk" opens the card, and not the settings of macOS.

The drawn states (`storage-full`, `storage-first`, `storage-fine`, `storage-unread`, `storage-home`) were drawn off screen on a virtual machine with the made-up home, and looked at.

## On two real systems

One Mac with macOS 27.3, started from a program that has Full Disk Access, read only, with the final code:

- The measurement took 3:43 minutes at the lowest priority. No place was "no access", and one ran out of its 60 seconds.
- Three groups match `du -skx` within 0.1 percent.
- `lsof` finds a shell that stands in a folder with a Vietnamese name, once with composed and once with separate accents. This was tried with an earlier build, and a test holds it.
- The permission log was recorded live from before the start to the end. macOS looked up Full Disk Access for the reader 11 times and allowed it each time by itself. There is no other request from the reader, and nobody was asked.

A virtual machine with macOS 27.2, the reader started by launchd, so without any right:

- 10 protected places are "no access", among them Documents, Desktop, Downloads and Mail.
- The log has one check of Full Disk Access by the reader. macOS answered no by itself: this right "does not allow prompting", so nobody was asked. There is no request for Documents, contacts, calendars or photos.

This corrects earlier words. The check of Full Disk Access looked at a file that macOS 27 does not have any more, so it always said no, also on the Mac that has the right. "Without Full Disk Access" in `storage-reader.md` means that. "No permission request" there is too strong as well: one of these logs held only the last seconds, and the other one began some seconds late.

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

The same with a place from the settings that has logs, a costly place, a protected or a closed folder in it, or a place that came into the settings later:

```
Command: go test -count=1 -run TestAPlaceOfTheSettingsWithSomethingElseInIt ./internal/storage
Exit: 1
Output:
storage_test.go:300: shown in Finder: map[a copy with logs:[c/one c/two] closed in it:[e] costly in it:[b] free:[g] guarded in it:[d] later:[f] logs in it:[a]], want map[a copy with logs:[c/two] free:[g]]
Verdict: RED, as expected
```

The settings write a name with accents in another way than the disk (`onDisk` taken out of `walk.go`):

```
Command: go test -count=1 -run TestTheSettingsWriteAnAccentInTheOtherWay ./internal/storage
Exit: 1
Output:
--- FAIL: TestTheSettingsWriteAnAccentInTheOtherWay (0.00s)
    storage_test.go:357: a shell stands in it: InUse:0
(the rest of the line has a path and is cut)
Verdict: RED, as expected
```

Each file was restored, and the tests are green again.

## Not proven

- Nobody opened the installed app with this card.
- The signed size is a calculation.
- No test holds the check of Full Disk Access, because it asks macOS itself. It was tried on the two systems above.
