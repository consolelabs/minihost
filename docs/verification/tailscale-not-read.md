# Verification: a machine that was not read is not offline

The binary of the Tailscale app is the app and its command line in one. Started without a terminal it answered with a line for people and exit code 0. Mini Host took that for an empty list, so a machine that only the app knows was "offline". The environment variable `TAILSCALE_BE_CLI=1` makes it a command line.

```
Command: go vet ./... && go test -race -count=1 ./...
Exit: 0
Output:
ok for all 32 packages with tests
Verdict: PASS
```

```
Command: swift test --package-path app
Exit: 0
Output:
Executed 737 tests, with 1 test skipped and 0 failures (0 unexpected)
Executed 221 tests, with 0 failures (0 unexpected)
Verdict: PASS
```

## On a real Mac

Two Tailscale clients, macOS 27.3. Both commands only read, with `HOME`, `USER` and `PATH` and nothing else in the environment. Names are changed.

```
Command: env -i HOME=... USER=... PATH=/usr/bin:/bin:/usr/sbin:/sbin minihost device list --live --json
Exit: 0
Output:
1.0.0 (exit 1): home-mini online=true, laptop online=true, build-mini online=false, errors []
this change:    home-mini online=true, laptop online=true, build-mini online=true, errors []
Verdict: PASS, two runs, the same answer
```

`doctor --section tailnet` of 1.0.0 had no line `isolation-app` there. With this change it has the line of the known exception again.

## Was a rule to keep two machines apart affected?

Yes. Before the change these tests went red: with no answer of the Tailscale service, no routing table or a broken `fleet.json`, `device list` and `topology` said `ok`, as if nothing connected the two machines. `doctor` was right about the service, and said nothing when the app was silent.

```
Command: go test -count=1 -run 'NotKept|NotOffline' ./internal/devices
Exit: 1
Output:
unread_test.go:131: got ok (), want not_read (the Tailscale service was not read)
unread_test.go:131: got ok (), want not_read (the routing table was not read)
unread_test.go:86: build-mini is offline, want not read
Verdict: RED, as expected, on the code of main
```

## Negative control

Each guard was broken alone in a copy of the repo, and a test went red: the variable (4 packages, one for each way to start a program), "not read" in place of offline, the entry with an ended key, and the rule. One of them:

```
Command: go test -count=1 ./internal/devices ./internal/topology
Exit: 1
Output:
--- FAIL: TestARuleThatWasNotCheckedIsNotKept
unread_test.go:132: got ok (), want not_read (fleet.json was not read)
Verdict: RED, as expected
```

Broke: `} else if len(unread) > 0 {` is `} else if false {`.

A machine that is truly offline is still `offline`: the first and the last three rows of `TestAMachineThatWasNotReadIsNotOffline` and `TestALiveEntryWinsOverAnExpiredOne`.

## What it cannot know

The script of the host that checks Tailscale (`tailnet` in `host-tools.toml`) starts the app by itself. Mini Host does not set the variable for it.
