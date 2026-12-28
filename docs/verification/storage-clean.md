# Verification: `minihost storage clean`

A list of what programs make again and nobody uses, with an id. `--apply --plan-id` does what that list said. All removals ran in made-up homes in temp folders, never in a real home.

```
Command: go vet ./... && go test -race -count=1 ./...
Exit: 0
Output:
ok for all 31 packages with tests, among them:
ok  	github.com/consolelabs/minihost/internal/storage	17.142s
Verdict: PASS
```

The signed app has 16,649,372 bytes, 100,624 more than before. The program itself, with the real `lsof`, ran in a made-up home of 72,000 files: to the end, with two `SIGTERM`, with `SIGKILL`, and with a parent that was killed. It ended after the folder it was at, and after `SIGKILL` the next list had "Left from last time". The list also ran once on a real home with macOS 27.3, without `--apply`. It took 4 seconds, changed nothing, and `lsof` showed the lock that the list looks for.

`TestWorkInGitStays` has 40 made-up copies, one for each way to have work that is saved nowhere else. `TestADiskInTheFolder` mounts a real disk image. Linux skips it, and also what git does to the time of the last read.

## Negative control

41 guards were broken one by one in a copy of the repo. Each time a test went red. One of them:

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
