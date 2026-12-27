# Verification: the reader of what fills the disk

`minihost storage` tells the kept sizes of a fixed list of places, and `minihost storage measure` reads them once a day. Both only look.

```
Command: go test -race -count=1 ./internal/storage ./internal/config ./cmd/minihost .
Exit: 0
Output:
ok  	github.com/consolelabs/minihost/internal/storage	9.778s
ok  	github.com/consolelabs/minihost/internal/config	4.925s
ok  	github.com/consolelabs/minihost/cmd/minihost	31.450s
ok  	github.com/consolelabs/minihost	1.100s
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

The reader ran twice on one Mac with macOS 27.3, as a normal user without Full Disk Access. The whole measurement took 2:53 minutes at the lowest priority. Three groups were compared with `du -skx`: each matches within 0.1 percent. The log of macOS has no question for a permission from it in that time. After these runs three rules changed, none of them the way sizes are added up: more time at the next try, the words for no access, and ignored env files.

## Negative control

Each block breaks one rule. The last three belong to the review of 27 Dec.

```
Broken: A place inside another one is counted twice (`w.others[s.ino]` taken out of `walk.go`)
Command: go test -count=1 -run TestNestedPlacesAndLinksCountOnce ./internal/storage
Exit: 1
Output:
--- FAIL: TestNestedPlacesAndLinksCountOnce (0.01s)
    storage_test.go:113: outer: got 8003584, want about 3000000
    storage_test.go:115: rest: got 46995200, want about 52000000
Verdict: RED, as expected

Broken: An ignored env file counts for nothing (`code != 1` became `code > 1`, now in `git.go`)
Command: go test -count=1 -run TestWorkThatIsNowhereElse ./internal/storage
Exit: 1
Output:
--- FAIL: TestWorkThatIsNowhereElseIsTheOnlyCopy (0.64s)
    storage_test.go:336: work/only: 4 copies, want 6
    storage_test.go:336: work/again: 6 copies, want 4
Verdict: RED, as expected

Broken: A place that ran out of time gets no more at the next try (`2*r.Times` became `r.Times` in `store.go`)
Command: go test -count=1 -run TestMoreTimeAtTheNextTry ./internal/storage
Exit: 1
Output:
--- FAIL: TestMoreTimeAtTheNextTry (0.01s)
    storage_test.go:210: want a try of 120 seconds: [{Name:slow By:you Maker: Why:time Limit:60 Last:0 LastAt:}]
    (the same for 240, 480 and 480)
    storage_test.go:220: {ranOut:true took:120 times:2 next:4}: next is 2
Verdict: RED, as expected

Broken: A file with a filter is no doubt (`len(files) > 0` taken out of `git.go`)
Command: go test -count=1 -run TestNoFilterRuns ./internal/storage
Exit: 1
Output:
    git_test.go:172: clean in .gitconfig: ran is true, [{ID:work/again Name:work ...}]
    git_test.go:172: process in .gitconfig: ran is true, [{ID:work/again Name:work ...}]
Verdict: RED, as expected

Broken: Git data in a guarded folder is no doubt (`isNear` and `isPlain` in `git.go` do not ask the guard)
Command: go test -count=1 -run 'TestADoubt.*/guarded' ./internal/storage
Exit: 1
Output:
    --- FAIL: TestADoubtIsTheOnlyCopy/a_tree_of_a_guarded_clone (0.28s)
        git_test.go:142: git ran 4 times
Verdict: RED, as expected

Broken: Files next to a repo are no doubt (`part.isLoose` taken out of `git.go`)
Command: go test -count=1 -run 'TestADoubt.*/next_to' ./internal/storage
Exit: 1
Output:
    --- FAIL: TestADoubtIsTheOnlyCopy/files_next_to_the_repo (0.16s)
    --- FAIL: TestADoubtIsTheOnlyCopy/env_next_to_the_repo (0.16s)
Verdict: RED, as expected
```

Any key in the git settings of a folder is harmless (`harmless.MatchString` never says no): `core.worktree` and `config.worktree` of `TestADoubtIsTheOnlyCopy` are RED.

The whole program ran on Linux with git 2.43 under `strace`, with only the paths of the disk, git and `lsof` changed. The home had a good copy, one with a filter of the person, one with a file next to the repo, and a work tree of a clone in Documents. Before, the filter ran, git opened 52 files below Documents, and all four could be made again. Now no filter runs, nothing below Documents is touched, and only the good copy can be made again. Each file was restored, and the tests are green again.

## Not proven

- The steps of 2, 4 and 8 minutes ran in tests with a very short limit, not on a real slow folder.
- With Full Disk Access only the tests ran, not a real Mac. The rules after the review ran on Linux only.
- Git starts right after its files were read. A program that changes them in that moment is not seen.
- The change since yesterday and since 7 days is proven with made-up days only.
