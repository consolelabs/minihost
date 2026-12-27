# Verification: the reader of what fills the disk

`minihost storage` tells the kept sizes of a fixed list of places, and `minihost storage measure` reads them once a day. Both only look.

```
Command: go test -race -count=1 ./internal/storage ./internal/config ./cmd/minihost .
Exit: 0
Output:
ok  	github.com/consolelabs/minihost/internal/storage	3.132s
ok  	github.com/consolelabs/minihost/internal/config	4.290s
ok  	github.com/consolelabs/minihost/cmd/minihost	30.996s
ok  	github.com/consolelabs/minihost	1.057s
Verdict: PASS

Command: go vet ./... && GOOS=darwin go vet ./internal/storage ./cmd/minihost && scripts/private-facts --shapes-only && bash scripts/check.sh
Exit: 0
Output:
private-facts: 1687 files, 0 on the list, ok
check: all clear
Verdict: PASS
```

All packages pass `go test -race ./...` too.

## On a real Mac

The reader ran twice on one Mac with macOS 27.3, as a normal user without Full Disk Access. The whole measurement took 2:53 minutes at the lowest priority. Three groups were compared with `du -skx`: each matches within 0.1 percent. After these runs the way sizes are added up changed in one point: a file with names in two places counts once. The kinds are simpler too, and a place that ran out of time gets more at the next try.

A later run on a real Mac had the log of macOS recorded live from start to end: the reader made no permission request. Three groups matched `du` within 0.1 percent, and `lsof` found a shell in folders with composed and with separate Vietnamese accents. This run was made with the version before git was removed.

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
```

The breaks were made in a copy. The tests here are green.

## Not proven

- The steps of 2, 4 and 8 minutes ran in tests with a very short limit, not on a real slow folder.
- With Full Disk Access only the tests ran, not a real Mac. The kinds of today and the test for guarded folders ran on Linux only.
- When a measurement stops and goes on later the same day, a file with names in two places can count twice.
- The change since yesterday and since 7 days is proven with made-up days only.
