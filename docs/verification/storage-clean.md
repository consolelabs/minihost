# Verification: `minihost storage clean`

A list of what programs make again and nobody uses, with an id. `--apply --plan-id` does what that list said. All removals ran in made-up homes in temp folders, never in a real home.

```
Command: go vet ./... && go test -race -count=1 ./...
Exit: 0
Output:
ok for all 32 packages with tests, among them:
ok  	github.com/consolelabs/minihost/internal/storage	23.437s
Verdict: PASS
```

The signed app has 16,649,308 bytes, 100,560 more than before. The program itself, with the real `lsof`, ran in a made-up home of 72,000 files: to the end, with two `SIGTERM`, with `SIGKILL`, and with a parent that was killed. It ended after the folder it was at, and after `SIGKILL` the next list had "Left from last time". The list also ran once on a real home with macOS 27.3, without `--apply`. It took 4 seconds, changed nothing, and `lsof` showed the lock that the list looks for.

The real `lsof -b` was killed right after the line with the lock, once with the check of its exit and once without it. With the check nothing went. Without it an open folder was removed.

`TestAFolderWithGitStays` has 16 made-up copies: each one with git, or with something that looks like it, stays. `TestADiskInTheFolder` mounts a real disk image, and only macOS can do that. `internal/storage` also passes in a Linux container, as a normal user.

Three packages that this change does not touch failed once in a run beside other jobs, with a load over 300: `fleetkey`, `things/inside` and `tx`. Each has a time limit in the failing test. Alone they pass.

## Negative control

41 guards of the command with its look at git were broken one by one in a copy of the repo. Each time a test went red. One of them:

```
Command: go test -count=1 -run 'AProgramOpensItLater|WithoutLsof' ./internal/storage
Exit: 1
Output:
--- FAIL: TestAProgramOpensItLater (0.14s)
--- FAIL: TestWithoutLsofNothingGoes (0.14s)
Verdict: RED, as expected
```

Broke: the question to `lsof` between the move and the removal.

## Not proved

A real run with `/usr/bin/trash`, and that Finder offers Put Back after it. A real power loss. macOS 14.
