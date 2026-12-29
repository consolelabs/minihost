# Verification: names of peers, and the way out of a Mac that is offline

Three faults of `minihost topology --json`. A Tailscale device without a DNS name was told by the name that it gave itself, also when that was an e-mail address. A Mac that is offline in a network with public addresses said that its way to the internet is its own. A route of IPv6 ended the reader with a panic; that cannot happen today, because the command asks for IPv4 only.

A name like `ip-203-0-113-77` stays in `tailscale_peers`: the address of the peer stands beside it anyway.

## The tests

```
Command: go test -count=1 ./internal/topology
Exit: 0
Output:
ok  	github.com/consolelabs/minihost/internal/topology	1.000s
Verdict: PASS
```

`go vet ./...` is clean. `go test -race` passed for every package, on Linux as a normal user. It ran in parts, and the slow packages `agent` and `fleet` were split by test, because they need more than 3 minutes each.

## Negative control

Each fix was taken out alone, and the test went red each time.

```
Command: go test -count=1 ./internal/topology -run 'PrivateNetworks|PeerNamed' 2>&1 | grep -E '^(---|ok|FAIL|panic)|: got |told wrong' | cut -c1-170
Broke: sed -i 's/Node: peerName(c.peer)/Node: tsShortName(c.peer)/' internal/topology/network.go
Exit: 1
Output:
--- FAIL: TestAPeerNamedByAnAddressIsToldWithoutIt (0.01s)
    private_test.go:208: the peers are told wrong: (the JSON is cut)
FAIL	github.com/consolelabs/minihost/internal/topology	0.182s
Verdict: RED, as expected
```

```
Command: the same
Broke: sed -i 's/ && has\[top\[false\]\] > public\*3\/4//' internal/topology/private.go
Exit: 1
Output:
--- FAIL: TestPrivateNetworks (0.19s)
    private_test.go:137: public LAN, offline: got "own", want "not_known"
FAIL	github.com/consolelabs/minihost/internal/topology	0.216s
Verdict: RED, as expected
```

```
Command: the same
Broke: sed -i 's/ && to.Addr().Is4()//' internal/topology/private.go
Exit: 1
Output:
--- FAIL: TestPrivateNetworks (0.16s)
panic: As4 called on IPv6 address [recovered, repanicked]
FAIL	github.com/consolelabs/minihost/internal/topology	0.170s
Verdict: RED, as expected
```

Restored with git checkout after each one. The package is green again and the tree is clean.

## Not proven

- A real Mac that is offline in a network with public addresses, and a real tailnet with a device without a DNS name. The answers in the tests are made up.
- The app was not built or started here. No Swift file changes, and it shows the name that the command tells.
