# Verification: the reader of what fills the disk

`minihost storage` tells the kept sizes of a fixed list of places, and `minihost storage measure` reads them once a day. Both only look.

```
Command: go vet ./...
Exit: 0
Output:
(nothing, no finding)
Verdict: PASS

Command: go test -race -count=1 ./internal/storage ./internal/config ./cmd/minihost .
Exit: 0
Output:
ok  	github.com/consolelabs/minihost/internal/storage	4.867s
ok  	github.com/consolelabs/minihost/internal/config	3.732s
ok  	github.com/consolelabs/minihost/cmd/minihost	25.143s
ok  	github.com/consolelabs/minihost	1.144s
Verdict: PASS

Command: scripts/private-facts --shapes-only
Exit: 0
Output:
private-facts: 1684 files, 0 on the list, ok
Verdict: PASS

Command: bash scripts/check.sh
Exit: 0
Output:
pr-shape: 0 failed
check: all clear
Verdict: PASS
```

All 32 Go packages passed `go test -race ./...` with the same code before it was split into two pull requests. After that only the name of one sample file in a test changed.

## On a real Mac

The reader ran twice on one Mac with macOS 27.3, as a normal user without Full Disk Access. The whole measurement took 2:53 minutes at the lowest priority. Three groups were compared with `du -skx`: each matches within 0.1 percent. The log of macOS has no question for a permission from it in that time. After these runs three rules changed, none of them the way sizes are added up: more time at the next try, the words for no access, and ignored env files.

## Negative control

A place inside another one is counted twice (`w.others[s.ino]` taken out of `walk.go`):

```
Command: go test -count=1 -run TestNestedPlacesAndLinksCountOnce ./internal/storage
Exit: 1
Output:
--- FAIL: TestNestedPlacesAndLinksCountOnce (0.01s)
    storage_test.go:113: outer: got 8003584, want about 3000000
    storage_test.go:115: rest: got 46995200, want about 52000000
FAIL
FAIL	github.com/consolelabs/minihost/internal/storage	0.107s
FAIL
Verdict: RED, as expected
```

An ignored env file counts for nothing (`code != 1` became `code > 1` in `walk.go`):

```
Command: go test -count=1 -run TestWorkThatIsNowhereElse ./internal/storage
Exit: 1
Output:
--- FAIL: TestWorkThatIsNowhereElseIsTheOnlyCopy (1.33s)
    storage_test.go:321: work/only: 4 copies, want 6
    storage_test.go:321: work/again: 6 copies, want 4
FAIL
FAIL	github.com/consolelabs/minihost/internal/storage	1.678s
FAIL
Verdict: RED, as expected
```

A place that ran out of time gets no more at the next try (`2*r.Times` became `r.Times` in `store.go`):

```
Command: go test -count=1 -run TestMoreTimeAtTheNextTry ./internal/storage
Exit: 1
Output:
--- FAIL: TestMoreTimeAtTheNextTry (0.01s)
    storage_test.go:210: want a try of 120 seconds: [{Name:slow By:you Maker: Why:time Limit:60 Last:0 LastAt:}]
    storage_test.go:210: want a try of 240 seconds: [{Name:slow By:you Maker: Why:time Limit:60 Last:0 LastAt:}]
    storage_test.go:210: want a try of 480 seconds: [{Name:slow By:you Maker: Why:time Limit:60 Last:0 LastAt:}]
    storage_test.go:210: want a try of 480 seconds: [{Name:slow By:you Maker: Why:time Limit:60 Last:0 LastAt:}]
    storage_test.go:220: {ranOut:true took:120 times:2 next:4}: next is 2
FAIL
FAIL	github.com/consolelabs/minihost/internal/storage	0.155s
FAIL
Verdict: RED, as expected
```

Each file was restored, and the tests are green again.

## Not proven

- The steps of 2, 4 and 8 minutes ran in tests with a very short limit, not on a real slow folder.
- With Full Disk Access only the tests ran, not a real Mac.
- The change since yesterday and since 7 days is proven with made-up days only.
