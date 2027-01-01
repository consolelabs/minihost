# Verification: an unread answer bars, and never proves that something is done

Repairs left by the review of pull request 14. All tests use stand-ins for `tailscale`, `ssh` and `tailscale-admin`. No real `set` and no real `device remove` was run.

## The tests are red on the code of main

```
Command: go test -count=1 ./internal/devices ./internal/topology ./internal/device ./internal/executor   (the new tests, the old code)
Exit: 1
Output:
unread_test.go:138: got not_read (the Tailscale service was not read), want violated (brew tailscaled peers with work-gateway)
notasked_test.go:66: port 22 was asked: true, ssh: false, want false and false
notasked_test.go:66: port 22 was asked: false, ssh: true, want false and false
gone_test.go:52: exit 0, ... InitialState:draining FinalState:removed ... Message:device removed and archived
routes_test.go:46: exit 0, committed, "", want rolled_back and "still on"
(one line for each kind of failure, the others are cut)
Verdict: RED, as expected
```

## With the change

```
Command: go test -count=1 ./internal/devices ./internal/topology ./internal/device ./internal/executor
Exit: 0
Output:
ok  	github.com/consolelabs/minihost/internal/devices	0.452s
ok  	github.com/consolelabs/minihost/internal/topology	3.243s
ok  	github.com/consolelabs/minihost/internal/device	0.978s
ok  	github.com/consolelabs/minihost/internal/executor	2.970s
Verdict: PASS
```

```
Command: go vet ./... && go test -race -count=1 ./...
Exit: 1
Output:
ok for 30 of the 32 packages with tests
FAIL internal/restore: TestKilledRestoreLeavesBrewAndSaysSo, TestChildThatOutlivesBrewStopsASecondInstall: waited 10 seconds for brew
FAIL internal/tx: TestOnChildStartRunsBeforeTheProgram: ps: context deadline exceeded
Verdict: three tests ran out of time, the Mac had a load of 90 on 14 cores
```

This change touches neither package. Both again when the load was lower, with this change and with the code of main:

```
Command: go test -race -count=1 ./internal/restore ./internal/tx
Exit: 0
Output:
ok  	github.com/consolelabs/minihost/internal/restore	22.015s
ok  	github.com/consolelabs/minihost/internal/tx	3.232s
Verdict: PASS, and the same on main
```

## Negative control

Each guard was broken alone in a copy of the repo, and a test went red.

| Broken guard | Test that went red |
|---|---|
| the list drops the peers of half an answer | `TestARuleThatWasNotCheckedIsNotKept` |
| the list takes half an answer as read | `TestAMachineThatWasNotReadIsNotOffline` |
| the rule of the map drops the peers | `TestTheMapSaysThatTailscaleWasNotRead` |
| the map takes a stopped service as read (`BackendState`) | `TestTheMapSaysThatTailscaleWasNotRead`, the service is stopped |
| the map bars only by whole answers | `TestTheMapAsksNobodyThatOnlyTailscaleCouldBar`, barred, with exit code 1 |
| the map asks port 22 anyway, or ssh with `--peers` | `TestTheMapAsksNobodyThatOnlyTailscaleCouldBar` |
| `device remove` ends although nobody saw it | `TestRemoveEndsOnlyWhenSomebodySawThatTheNodeIsGone` |
| `device remove` trusts a stopped client, or one of another tailnet | the same |
| `apply` does not look at the value, or takes a missing one | `TestAcceptRoutesIsReadBack` |

The one for the check of `BackendState`, which no test held before:

```
Command: go test -count=1 ./internal/topology   (brewSaid.knowsPeers() is brewSaid.isRead)
Exit: 1
Output:
--- FAIL: TestTheMapSaysThatTailscaleWasNotRead/the_service_is_stopped
unread_test.go:54: the rule is ok (), want not_read
Verdict: RED, as expected
```

## On a real Mac

One command that only reads, with the environment that Mini Host gives it. Only the one field was printed, because the answer holds keys too.

```
Command: env -i HOME=... PATH=/usr/bin:/bin TAILSCALE_BE_CLI=1 /Applications/Tailscale.app/Contents/MacOS/Tailscale debug prefs | jq '{has:has("RouteAll"),RouteAll}'
Exit: 0
Output:
{ "has": true, "RouteAll": false }
Verdict: PASS, the app says the setting that apply reads back
```

## What it cannot know

- That the real app obeys `set --accept-routes=false` was not tried. If it does not, `apply` now says so.
- A service of the host map on another machine is still asked on its own port when Tailscale was not read.
