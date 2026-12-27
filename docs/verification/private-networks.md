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
Executed 715 tests, with 1 test skipped and 0 failures (0 unexpected)
Executed 207 tests, with 0 failures (0 unexpected)
Verdict: PASS
```

The 17 checks of `app/scripts/test-mini-host-app.sh` that need no window (`sync`, `model-boards`, `screen-boards`, `flow-boards`, `draw.mjs`, `other-boards`, `wide-boards`, `wide-compare`, `walk-check`, `map-board`, `trace.py`, `flow_map.py`, with their self-tests) are all ok.

## Which test proves which state

| State | Test |
|---|---|
| No network, an older CLI without the key | `testTheFourthQuestionNeedsANetwork` |
| Signed out, WireGuard without readable members, a VPN as way out | `testMembersThatNobodyCanReadAreNotGuessed`, `TestPrivateNetworks` |
| A client without an answer: the last picture with its time | `testAClientWithoutAnAnswerKeepsItsLastPicture`, `testAClientOfTailscaleThatIsSilentKeepsItsLastPicture` |
| One network, two networks with one machine in both | `testAMapOfTwoNetworks` |
| 0, 1, 2 and 5 members away | `testTheOnesThatAreAway` |
| A member that is not surely a machine of the home | `testAMemberIsAMachineOnlyWhenItIsSure` |
| One place: the map of before. A place with one machine, five other places | `testOnePlaceIsTheMapOfToday`, `testTwoPlaces`, `testMorePlacesThanTheMapHasRoomFor` |
| Say a place, take it back, take the last machine out | `testAPlaceIsOnlyAWordOfThePerson` |
| A cluster in a place, and the other questions with places | `testAClusterInAPlace`, `testTheOtherQuestionsWorkWithPlaces` |
| No line touches a word, and 12 machines fit into 1060 x 720 | `testPlacesAndNetworksCrossNothingAndFit` |
| No e-mail address and no address of a member in the answer | `TestAnAddressOfAPersonIsToldNowhere`, `TestMembersOfANetwork` |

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

Broken, one rule in each place: when a member is a machine, when "In no network" may be said, a network without readable members, the last picture, who is away, the line at the edge of the rows, no line in another place, the form of `told.json`, the fourth button without a network, and the router of Home for a machine in another place. After this run `testAMachineThatNobodyHeardHereIsAway` was added.

```
Command: swift test --package-path app -j 3 --filter 'HomeNetworksTests|HomeTests' 2>&1 | tee /tmp/mh-swift.log | grep -oE 'error: -\[MiniHostCoreTests\.[A-Za-z]+ [A-Za-z]+\]|Executed [0-9]+ tests, with [0-9]+ failures' | sort | uniq -c; exit ${PIPESTATUS[0]}
Exit: 1
Output:
   1 error: -[MiniHostCoreTests.HomeNetworksTests testAClientWithoutAnAnswerKeepsItsLastPicture]
   1 error: -[MiniHostCoreTests.HomeNetworksTests testAMapOfTwoNetworks]
   1 error: -[MiniHostCoreTests.HomeNetworksTests testAMemberIsAMachineOnlyWhenItIsSure]
   1 error: -[MiniHostCoreTests.HomeNetworksTests testAnOlderAppDoesNotDropThePlaces]
   3 error: -[MiniHostCoreTests.HomeNetworksTests testMembersThatNobodyCanReadAreNotGuessed]
   4 error: -[MiniHostCoreTests.HomeNetworksTests testTheFourthQuestionNeedsANetwork]
   3 error: -[MiniHostCoreTests.HomeNetworksTests testTheOnesThatAreAway]
   1 error: -[MiniHostCoreTests.HomeNetworksTests testTheOtherQuestionsWorkWithPlaces]
   1 error: -[MiniHostCoreTests.HomeNetworksTests testTwoPlaces]
 202 error: -[MiniHostCoreTests.HomeTests testPlacesAndNetworksCrossNothingAndFit]
   2 Executed 0 tests, with 0 failures
   1 Executed 11 tests, with 0 failures
   1 Executed 14 tests, with 16 failures
   1 Executed 35 tests, with 202 failures
   2 Executed 60 tests, with 218 failures
Verdict: RED, as expected

Broke: sed -i.bak -e 's/one.onLAN != false || near\[0\].isOld/true/' -e 's/canSayNone ? "In no network"/true ? "In no network"/' -e 's/guard net.hasMembers else { return items }//' -e 's/kept.state = "unread"/return new/' -e 's/, one.onLAN != true else/ else/' app/Sources/MiniHostCore/HomeNetworks.swift; sed -i.bak -e 's/edge = isFramed ? start + 3 : start/edge = start + 14/' -e 's/return !isHeard || /return /' -e 's/if i > 0 { continue }/if i > 9 { continue }/' app/Sources/MiniHostCore/HomePlaces.swift; sed -i.bak -e 's/placed != nil ? 3 : //' app/Sources/MiniHostCore/ThingsKept.swift; sed -i.bak -e 's/(networks.all.isEmpty ? \[\] : \[.networks\])/[.networks]/' app/Sources/MiniHostCore/HomeWords.swift; sed -i.bak -e 's/$0.place.isEmpty \&\& //' app/Sources/MiniHostCore/Stops.swift (changed: app/Sources/MiniHostCore/HomeNetworks.swift, app/Sources/MiniHostCore/HomePlaces.swift, app/Sources/MiniHostCore/HomeWords.swift, app/Sources/MiniHostCore/Stops.swift, app/Sources/MiniHostCore/ThingsKept.swift). Restored with git checkout; the tree is clean and the test is green again (exit 0).
```

## Not proven

- How it looks. No window was opened here, the pictures come from a virtual machine.
- A Mac with a WireGuard app. The form of `scutil --nc list`, of the routes and the keys of `tailscale status --json` were compared with a real Mac, with all names masked. That found that the list has modems too, and they are left out now.
- A real tailnet with an exit node in use.
