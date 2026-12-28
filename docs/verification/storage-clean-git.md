# Verification: the clean-up asks git

`minihost storage clean` lets a folder with git in it go, when all work in it is saved elsewhere too. Before, each such folder stayed. Everything else of the command has its proof in `storage-clean.md`.

```
Command: go vet ./... && go test -race -count=1 ./...
Exit: 0
Output:
ok for all 32 packages with tests
Verdict: PASS
```

It ran on macOS 27.3. `internal/storage` also passes in a Linux container, as a normal user. The signed app has 16,665,724 bytes.

`TestWorkInGitStays` has 47 made-up copies, one for each way to have work that is saved nowhere else. On macOS the run after the list also shows that the look at git is no use of the folder. `TestWhatOnlyLooksSavedStays` has 9 repos with something that looks like a remote, each with HOME written in three ways: as git wrote it, as a link, and with the accent in the other way.

## Negative control

41 guards of the whole command were broken one by one in a copy of the repo, and each time a test went red. For git: the refs that count, the reflog, a private list of ignored files, a filter, another address, a program of its own, a mirror (all of it, not of a folder, with an address), a remote that is on the list, two ways to write it, borrowed objects, no lazy fetch. One of them:

```
Command: go test -count=1 -run WhatOnlyLooksSaved ./internal/storage
Exit: 1
Output:
--- FAIL: TestWhatOnlyLooksSavedStays
git_test.go:262: HOME link, copies that name each other: x is ready
git_test.go:262: HOME Noé, copies that name each other: x is ready
Verdict: RED, as expected
```

Broke: a remote folder that is on the list itself does not count (`c.isOffered(folder)`).

## What it cannot know

A repo elsewhere that borrows objects from a copy (`git clone --shared`) loses them when the copy goes. Nothing in the copy names it.
