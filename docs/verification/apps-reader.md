# Verification: the reader of what runs on this Mac

`minihost apps` gives one row for each app that runs, with its programs, ports, jobs and web addresses. It only looks.

```
Command: go vet ./... && go test -race -count=1 ./internal/apps ./internal/things/... ./internal/probe ./cmd/minihost .
Exit: 0
Output:
ok  	github.com/consolelabs/minihost/internal/apps
ok  	github.com/consolelabs/minihost/internal/things/ports
ok  	github.com/consolelabs/minihost/internal/things/use
ok  	github.com/consolelabs/minihost/internal/probe
ok  	github.com/consolelabs/minihost/cmd/minihost
Verdict: PASS

Command: minihost apps --json on a real Mac with about 900 processes, five times
Exit: 0
Output:
0.5 seconds the first time after a build, then 0.07 to 0.09 seconds. No home path and no name of the user in the answer.
Verdict: PASS
```

The other packages passed `go test ./...` without `-race`.

## The tests can fail

Each negative control breaks one rule in the code, and each break was taken back.

```
Broken: A parent that is younger than its child still counts (`q.start.After(p.start)` taken out)
Command: go test -count=1 -run TestEachProgram ./internal/apps
Exit: 1
Output:
--- FAIL: TestEachProgramStandsInItsApp
Verdict: RED, as expected

Broken: A new terminal session does not end the search (`p.tty != q.tty` taken out)
Command: go test -count=1 -run TestEachProgram ./internal/apps
Exit: 1
Output:
--- FAIL: TestEachProgramStandsInItsApp
Verdict: RED, as expected

Broken: Nobody asks which program started a program
Command: go test -count=1 -run TestEachProgram ./internal/apps
Exit: 1
Output:
--- FAIL: TestEachProgramStandsInItsApp
Verdict: RED, as expected

Broken: The name of a helper keeps its arguments (`return rest` in `nameOf`)
Command: go test -count=1 -run TestEachProgram ./internal/apps
Exit: 1
Output:
apps_test.go: "SECRET" came out
Verdict: RED, as expected

Broken: The search for a project looks outside the home folder
Command: go test -count=1 -run TestTheProject ./internal/apps
Exit: 1
Output:
apps_test.go: nobody may look at /opt/elsewhere/.git
Verdict: RED, as expected

Broken: A disk that was not read is no gap
Command: go test -count=1 -run TestAFailedSource ./internal/apps
Exit: 1
Output:
--- FAIL: TestAFailedSourceIsAGap
Verdict: RED, as expected
```

## Not proven

- Helpers that macOS itself starts for an app, such as the web pages of Safari, stand under macOS: `ps` does not say for whom they work.
- Ports of root and of other users are not seen, so a Caddy that runs as root has no port and no web address here.
- An app whose `Info.plist` is not text has the name of its folder in its ID.
- The sites were read from made-up files only. The Mac of the real run has none in its settings.
