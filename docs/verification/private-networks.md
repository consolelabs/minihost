# Verification: private networks and places on the Home map

`minihost topology --json` tells the private networks of this Mac and its way out. Home shows them as a fourth question, and it can show more than one place. Everything here ran on the made-up home of Noa: no answer of a real Tailscale is in a file, a test or this page.

## The whole suites

```
Command: go vet ./... && go test -race ./...
Exit: 0
Output:
ok  	github.com/consolelabs/minihost/internal/topology	5.428s
(all packages are ok, the others are cut)
Verdict: PASS
```

```
Command: swift build --package-path app -j 3 && swift test --package-path app -j 3
Exit: 0
Output:
Executed 716 tests, with 1 test skipped and 0 failures (0 unexpected)
Executed 207 tests, with 0 failures (0 unexpected)
Verdict: PASS
```

The 17 checks of `app/scripts/test-mini-host-app.sh` that need no window (`sync`, `model-boards`, `screen-boards`, `flow-boards`, `draw.mjs`, `other-boards`, `wide-boards`, `wide-compare`, `walk-check`, `map-board`, `trace.py`, `flow_map.py`, with their self-tests) are all ok.

Each state has a test in `HomeNetworksTests` or `TestPrivateNetworks`, and its name says the state. `testNoStateWordIsCut` goes through all 17 drawn states and measures each word in the font of the app. `testPlacesAndNetworksCrossNothingAndFit` checks that no line touches a word and that 12 machines fit into 1060 x 720.

## Negative control: the CLI

Broken: the rule for an e-mail address, the rule for two tunnels, and the rule for an address that is not of this LAN.

```
Command: go test ./internal/topology -run 'Private|Tailnet|AnAddress|Members'
Exit: 1
Output:
--- FAIL: TestPrivateNetworks (0.07s)
    private_test.go:122: two tunnels: no guess: got "wireguard Parents home on out | vpn Example VPN on | private", want "wireguard Parents home on | vpn Example VPN on | not_known"
--- FAIL: TestAnAddressOfAPersonIsToldNowhere (0.00s)
    private_test.go:149: tailscale noa@example.com on 1 | tailscale nina@example.org on 1 | vpn noa@example.com 2 on | own
    private_test.go:153: the answer has "noa@"
    private_test.go:153: the answer has "nina@"
--- FAIL: TestMembersOfANetwork (0.01s)
    private_test.go:181: got  studio-mini  | asleep  seen | behind direct lan=false ms | far direct lan=false ms +farther | farther direct lan=false ms +far | guest  | near direct lan=true ms | other-lan direct lan=false ms | relayed direct ms
        want studio-mini | asleep  seen | behind direct ms | far direct lan=false ms +farther | farther direct lan=false ms +far | near direct lan=true ms | other-lan direct ms | relayed direct ms
FAIL
FAIL	github.com/consolelabs/minihost/internal/topology	0.435s
FAIL
Verdict: RED, as expected

Broke: sed -i.bak -e 's/strings.Contains(name, "@")/false/' -e 's/case len(on) == 1 \&\& len(others) == 1:/case len(on) >= 1:/' -e 's/p.ShareeNode || //' -e 's/isNear || !from.IsPrivate()/true || !from.IsPrivate()/' internal/topology/private.go (changed: internal/topology/private.go). Restored with git checkout; the tree is clean and the test is green again (exit 0).
```

## Negative control: the app

Broken, one rule in each place: the short form, the left edge, the place that panel and map share, when a member is a machine, when "In no network" may be said, the last picture, the line at the edge of the rows, no line in another place, the form of `told.json`, the fourth button, and the router of Home for a machine in another place.

```
Command: swift test --package-path app -j 3 --filter 'HomeNetworksTests|HomeTests' 2>&1 | grep -oE 'error: -\[MiniHostCoreTests\.[A-Za-z]+ [A-Za-z]+\]' | sort | uniq -c; exit ${PIPESTATUS[0]}
Exit: 1
Output:
   1 error: -[MiniHostCoreTests.HomeNetworksTests testAClientWithoutAnAnswerKeepsItsLastPicture]
   2 error: -[MiniHostCoreTests.HomeNetworksTests testAMapOfTwoNetworks]
   1 error: -[MiniHostCoreTests.HomeNetworksTests testAMemberIsAMachineOnlyWhenItIsSure]
   1 error: -[MiniHostCoreTests.HomeNetworksTests testAnOlderAppDoesNotDropThePlaces]
   3 error: -[MiniHostCoreTests.HomeNetworksTests testMembersThatNobodyCanReadAreNotGuessed]
   8 error: -[MiniHostCoreTests.HomeNetworksTests testNoStateWordIsCut]
   4 error: -[MiniHostCoreTests.HomeNetworksTests testTheFourthQuestionNeedsANetwork]
   5 error: -[MiniHostCoreTests.HomeNetworksTests testTheOnesThatAreAway]
   1 error: -[MiniHostCoreTests.HomeNetworksTests testTheOtherQuestionsWorkWithPlaces]
   3 error: -[MiniHostCoreTests.HomeNetworksTests testThePanelAndTheMapSayTheSamePlace]
   1 error: -[MiniHostCoreTests.HomeNetworksTests testTwoPlaces]
 190 error: -[MiniHostCoreTests.HomeTests testPlacesAndNetworksCrossNothingAndFit]
Verdict: RED, as expected

Broke: sed -i.bak -e 's/one.onLAN != false || near\[0\].isOld/true/' -e 's/canSayNone ? "In no network"/true ? "In no network"/' -e 's/kept.state = "unread"/return new/' -e 's/says.contains(false) \&\& (/(/' app/Sources/MiniHostCore/HomeNetworks.swift; sed -i.bak -e 's/isFramed ? 20.0 : 6/isFramed ? 12.0 : 6/' -e 's/edge = isFramed ? start + 3 : start/edge = start + 14/' -e 's/if i > 0 { continue }/if i > 9 { continue }/' app/Sources/MiniHostCore/HomePlaces.swift; sed -i.bak -e 's/placed != nil ? 3 : //' app/Sources/MiniHostCore/ThingsKept.swift; sed -i.bak -e 's/(networks.all.isEmpty ? \[\] : \[.networks\])/[.networks]/' -e 's/layout.light(networks.lit/layout.isShort = false; layout.light(networks.lit/' app/Sources/MiniHostCore/HomeWords.swift; sed -i.bak -e 's/$0.place.isEmpty \&\& //' app/Sources/MiniHostCore/Stops.swift (changed: app/Sources/MiniHostCore/HomeNetworks.swift, app/Sources/MiniHostCore/HomePlaces.swift, app/Sources/MiniHostCore/HomeWords.swift, app/Sources/MiniHostCore/Stops.swift, app/Sources/MiniHostCore/ThingsKept.swift). Restored with git checkout; the tree is clean and the test is green again (exit 0).
```

## Not proven

- How it looks after the last fixes. No window was opened here, the pictures come from a virtual machine.
- A Mac with a WireGuard app. The form of `scutil --nc list`, of the routes and the keys of `tailscale status --json` were compared with a real Mac, with all names masked. That found that the list has modems too, and they are left out now.
- A real tailnet with an exit node in use.
