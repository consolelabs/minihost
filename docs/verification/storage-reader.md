# Verification: the reader of what fills the disk

`minihost storage` tells the kept sizes of a fixed list of places, and `minihost storage measure` reads them once a day. Both only look.

```
Command: go test -race -count=1 ./internal/storage ./internal/config ./cmd/minihost .
Exit: 0
Output:
ok  	github.com/consolelabs/minihost/internal/storage	2.760s
ok  	github.com/consolelabs/minihost/internal/config	2.980s
ok  	github.com/consolelabs/minihost/cmd/minihost	23.696s
ok  	github.com/consolelabs/minihost	1.097s
Verdict: PASS

Command: go vet ./... && GOOS=darwin go vet ./... && scripts/private-facts --shapes-only && bash scripts/check.sh
Exit: 0
Output:
private-facts: 1712 files, 0 on the list, ok
check: all clear
Verdict: PASS
```

All 32 packages pass `go test -race ./...` too, with the private networks of main in it.

## On two real systems

The first two runs were on one Mac with macOS 27.3. This page once said that they ran "without Full Disk Access" and that the log had "no permission question". Both were wrong. The program that started them has Full Disk Access. The reader did not see it, because it looked at a file that macOS 27 does not have any more. And the log of the first run held only its last seconds, the log of the next one began some seconds late.

The runs that count had the check repaired:

- **The same Mac, with Full Disk Access.** The measurement took 3:43 minutes at the lowest priority. No place was "no access", and one ran out of its 60 seconds. Three groups match `du -skx` within 0.1 percent. The permission log was recorded live from before the start to the end: macOS looked up Full Disk Access for the reader 11 times and allowed it by itself. There is no other request from the reader, and nobody was asked.
- **A virtual machine with macOS 27.2, started by launchd, so without any right.** 10 protected places are "no access", among them Documents, Desktop, Downloads and Mail. The log has one check of Full Disk Access by the reader. macOS answered no by itself, because this right "does not allow prompting", so nobody was asked. There is no request for Documents, contacts, calendars or photos.
- `lsof` found a shell in folders with composed and with separate Vietnamese accents. This was tried with an earlier build, and tests hold it.

After these runs only two things changed: how a home folder with accents in its own name is known, and that a folder which can be listed and not entered counts as not seen.

## Negative control

Each block breaks one rule.

```
Broken: `measure` in `store.go` starts `git status` in each part
Command: go test -count=1 -run TestTheOnlyProgramIsLsof ./internal/storage
Exit: 1
Output:
--- FAIL: TestTheOnlyProgramIsLsof (0.11s)
    looks_test.go:53: started: ["/usr/bin/git -C .../work/tree status" "/usr/bin/env LC_ALL=en_US.UTF-8 /usr/sbin/lsof -b -w -n -P -u 0 -Fn"]
    looks_test.go:56: a program that the folder names ran
Verdict: RED, as expected

Broken: `measure` in `store.go` starts `git status` in each part. The same with "documents" taken out of the guarded folders in `places.go`
Command: go test -count=1 -run TestNothingInAGuardedFolderIsOpened ./internal/storage
Exit: 1
Output:
--- FAIL: TestNothingInAGuardedFolderIsOpened (0.07s)
    looks_linux_test.go:30: something below Documents was opened: ...
Verdict: RED, as expected

Broken: The work folders in the fixed list are `Again` in `places.go`
Command: go test -count=1 -run TestTheKindOfAPlace ./internal/storage
Exit: 1
Output:
--- FAIL: TestTheKindOfAPlace (0.12s)
    storage_test.go:322: Codex: [{ID:Work folders@Codex/again Name:Work folders By:app Maker:Codex Kind:again ...}]
    (the same for Cursor, Conductor and Orca)
Verdict: RED, as expected

Broken: A place inside another one is counted twice (`w.others[s.ino]` taken out of `walk.go`)
Command: go test -count=1 -run TestNestedPlacesAndLinksCountOnce ./internal/storage
Exit: 1
Output:
--- FAIL: TestNestedPlacesAndLinksCountOnce (0.04s)
    storage_test.go:112: outer: got 8019968, want about 3000000
    storage_test.go:114: rest: got 46974720, want about 52000000
Verdict: RED, as expected

Broken: A place that ran out of time gets no more at the next try (`2*r.Times` became `r.Times` in `store.go`)
Command: go test -count=1 -run TestMoreTimeAtTheNextTry ./internal/storage
Exit: 1
Output:
--- FAIL: TestMoreTimeAtTheNextTry (0.01s)
    storage_test.go:209: want a try of 120 seconds: [{Name:slow By:you Maker: Why:time Limit:60 Last:0 LastAt:}]
    (the same for 240, 480 and 480)
    storage_test.go:219: {ranOut:true took:120 times:2 next:4}: next is 2
Verdict: RED, as expected

Broken: A home folder with accents gets the name of the disk (`at = e.Home` taken out of `walk.go`), so Documents is read
Command: go test -count=1 -run TestAHomeFolderWithAnAccentKeepsItsGuard ./internal/storage
Exit: 1
Output:
--- FAIL: TestAHomeFolderWithAnAccentKeepsItsGuard (0.02s)
    storage_test.go:383: "~/" in "HOME/Ng\u1ecdc": got 10010624, want about 2000000
    storage_test.go:383: "HOME/Ng\u1ecdc" in "HOME/Ng\u1ecdc": got 10010624, want about 2000000
    storage_test.go:383: "HOME/Ngo\u0323c" in "HOME/Ng\u1ecdc": got 10010624, want about 2000000
    (more lines of this kind are cut)
Verdict: RED, as expected

Broken: Any error counts as gone since in `add` of `walk.go`
Command: go test -count=1 -run TestAPlaceOfTheSettingsWithSomethingElseInIt ./internal/storage
Exit: 1
Output:
--- FAIL: TestAPlaceOfTheSettingsWithSomethingElseInIt (0.02s)
    storage_test.go:303: shown in Finder: map[a copy with logs:[c/two] free:[g] not entered:[h]], want map[a copy with logs:[c/two] free:[g]]
Verdict: RED, as expected

Broken: A folder that holds something else is shown in Finder (`!part.Holds` became `true` in `report.go`)
Command: go test -count=1 -run TestAPlaceOfTheSettingsWithSomethingElseInIt ./internal/storage
Exit: 1
Output:
--- FAIL: TestAPlaceOfTheSettingsWithSomethingElseInIt (0.02s)
    storage_test.go:303: shown in Finder: map[a copy with logs:[c/one c/two] closed in it:[e] costly in it:[b] free:[g] guarded in it:[d] later:[f] logs in it:[a] not entered:[h]], want map[a copy with logs:[c/two] free:[g]]
Verdict: RED, as expected

Broken: The name of the disk is not used (`onDisk` in `look` of `walk.go`)
Command: go test -count=1 -run TestTheSettingsWriteAnAccentInTheOtherWay ./internal/storage
Exit: 1
Output:
--- FAIL: TestTheSettingsWriteAnAccentInTheOtherWay (0.01s)
    storage_test.go:360: a shell stands in it: {ID:x/again Name:x By:you Maker: Kind:again Bytes:2002944 Change:<nil> Copies:0 InUse:0 Unused:2002944 Paths:[HOME/thư/mục]}
Verdict: RED, as expected
```

Each break was taken back. The tests here are green.

## Not proven

- The steps of 2, 4 and 8 minutes ran in tests with a very short limit, not on a real slow folder.
- `TestNothingInAGuardedFolderIsOpened` runs on Linux only. The tests with accents need a disk where both ways to write a name are one folder, so they skip on Linux.
- No test holds the check of Full Disk Access, because it asks macOS itself.
- When a measurement stops and goes on later the same day, a file with names in two places can count twice.
- The change since yesterday and since 7 days is proven with made-up days only.
