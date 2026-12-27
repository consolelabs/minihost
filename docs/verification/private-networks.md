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
Executed 717 tests, with 1 test skipped and 0 failures (0 unexpected)
Executed 207 tests, with 0 failures (0 unexpected)
Verdict: PASS
```

The 17 checks of `app/scripts/test-mini-host-app.sh` that need no window (`sync`, `model-boards`, `screen-boards`, `flow-boards`, `draw.mjs`, `other-boards`, `wide-boards`, `wide-compare`, `walk-check`, `map-board`, `trace.py`, `flow_map.py`, with their self-tests) are all ok.

Each state has a test in `HomeNetworksTests` or `TestPrivateNetworks`, and its name says the state. `testNoStateWordIsCut` goes through all 17 drawn states and measures each word in the font of the app. `testPlacesAndNetworksCrossNothingAndFit` checks that no line touches a word and that 12 machines fit into 1060 x 720.

## Negative control: the CLI

Broken: no address in a name, two tunnels, a silent client with a tunnel, the share of the addresses, and one ID for each device.

```
Command: go test ./internal/topology -run 'Private|Tailnet|Address|Member' 2>&1 | grep -E '^(---|ok|FAIL)|: got ' | cut -c1-170; exit ${PIPESTATUS[0]}
Exit: 1
Output:
--- FAIL: TestPrivateNetworks (0.09s)
    private_test.go:134: a VPN named by an address: got "vpn Home 203.0.113.77 on | own", want "vpn VPN on | own"
    private_test.go:134: two tunnels: no guess: got "wireguard Parents home on out | vpn Example VPN on | private", want "wireguard Parents home on | vpn Example VPN on |
    private_test.go:134: half of the parts: got "wireguard Parents home on out | private", want "wireguard Parents home on | not_known"
    private_test.go:134: silent, and a tunnel: got "tailscale Tailscale unread | vpn VPN on out | private", want "tailscale Tailscale unread | not_known"
    private_test.go:134: silent, a VPN, a tunnel: got "tailscale Tailscale unread | vpn Example VPN on out | private", want "tailscale Tailscale unread | vpn Example VPN 
--- FAIL: TestAnAddressOfAPersonIsToldNowhere (0.00s)
--- FAIL: TestAMemberHasAnIDAndAPlainName (0.02s)
FAIL
FAIL	github.com/consolelabs/minihost/internal/topology	0.474s
FAIL
Verdict: RED, as expected

Broke: sed -i.bak -e 's/addressRe.MatchString(name)/false/' -e 's/case len(on) == 1 \&\& len(others) == 1:/case len(on) >= 1:/' -e 's/return n.State == "unread"/return false/' -e 's/public\*3\/4/public*1\/4/' -e 's/DefStr(p.ID, p.DNSName)/DefStr("", tsShortName(p))/' internal/topology/private.go (changed: internal/topology/private.go). Restored with git checkout; the tree is clean and the test is green again (exit 0).
```

## Negative control: the app

Broken, one rule in each place: the short form, the left edge, the place that panel and map share, when a member is a machine, two members with one name, when "In no network" may be said, the way out of a silent client, "Away" for a machine at home, the line at the edge of the rows, no line in another place, the form of `told.json`, the fourth button, and the router of Home for a machine in another place.

```
Command: swift test --package-path app -j 3 --filter 'HomeNetworksTests|HomeTests' 2>&1 | grep -oE 'error: -\[MiniHostCoreTests\.[A-Za-z]+ [A-Za-z]+\]' | sort | uniq -c; exit ${PIPESTATUS[0]}
Exit: 1
Output:
   1 error: -[MiniHostCoreTests.HomeNetworksTests testAClientWithoutAnAnswerKeepsItsLastPicture]
   2 error: -[MiniHostCoreTests.HomeNetworksTests testAMapOfTwoNetworks]
   2 error: -[MiniHostCoreTests.HomeNetworksTests testAMemberIsAMachineOnlyWhenItIsSure]
   1 error: -[MiniHostCoreTests.HomeNetworksTests testAnOlderAppDoesNotDropThePlaces]
   4 error: -[MiniHostCoreTests.HomeNetworksTests testAPlaceIsOnlyAWordOfThePerson]
   3 error: -[MiniHostCoreTests.HomeNetworksTests testMembersThatNobodyCanReadAreNotGuessed]
   8 error: -[MiniHostCoreTests.HomeNetworksTests testNoStateWordIsCut]
   4 error: -[MiniHostCoreTests.HomeNetworksTests testTheFourthQuestionNeedsANetwork]
   5 error: -[MiniHostCoreTests.HomeNetworksTests testTheOnesThatAreAway]
   1 error: -[MiniHostCoreTests.HomeNetworksTests testTheOtherQuestionsWorkWithPlaces]
   3 error: -[MiniHostCoreTests.HomeNetworksTests testThePanelAndTheMapSayTheSamePlace]
   1 error: -[MiniHostCoreTests.HomeNetworksTests testTwoDevicesWithOneNameAreTwo]
   1 error: -[MiniHostCoreTests.HomeNetworksTests testTwoPlaces]
 190 error: -[MiniHostCoreTests.HomeTests testPlacesAndNetworksCrossNothingAndFit]
Verdict: RED, as expected

Broke: sed -i.bak -e 's/isTwin \&\& !one.isThisMac ? nil : //' -e 's/one.online \&\& one.onLAN != false || near\[0\].isOld/true/' -e 's/canSayNone ? "In no network"/true ? "In no network"/' -e 's/("unread", new.isWayOut)/("unread", kept.isWayOut)/' -e 's/says.contains(false) \&\& (/(/' app/Sources/MiniHostCore/HomeNetworks.swift; sed -i.bak -e 's/isFramed ? 20.0 : 6/isFramed ? 12.0 : 6/' -e 's/edge = isFramed ? start + 3 : start/edge = start + 14/' -e 's/if i > 0 { continue }/if i > 9 { continue }/' -e 's/ || name == HomePanel.Place.away \&\& own != name//' app/Sources/MiniHostCore/HomePlaces.swift; sed -i.bak -e 's/placed != nil ? 3 : //' app/Sources/MiniHostCore/ThingsKept.swift; sed -i.bak -e 's/(networks.all.isEmpty ? \[\] : \[.networks\])/[.networks]/' -e 's/layout.light(networks.lit/layout.isShort = false; layout.light(networks.lit/' app/Sources/MiniHostCore/HomeWords.swift; sed -i.bak -e 's/$0.place.isEmpty \&\& //' app/Sources/MiniHostCore/Stops.swift (changed: app/Sources/MiniHostCore/HomeNetworks.swift, app/Sources/MiniHostCore/HomePlaces.swift, app/Sources/MiniHostCore/HomeWords.swift, app/Sources/MiniHostCore/Stops.swift, app/Sources/MiniHostCore/ThingsKept.swift). Restored with git checkout; the tree is clean and the test is green again (exit 0).
```

## Not proven

- How it looks after the last fixes. No window was opened here, the pictures come from a virtual machine.
- A Mac with a WireGuard app. The form of `scutil --nc list`, of the routes and the keys of `tailscale status --json` were compared with a real Mac, with all names masked. That found that the list has modems too, and they are left out now.
- A real tailnet with an exit node in use, and "Exclude private IPs" of a real WireGuard app: its routes are from a review.
- A run on Linux. The widths of Linux were switched on here for one run: with 7 for each letter `testNoStateWordIsCut` fails 5 times, as a review saw on Linux, and with 6 all is green.
