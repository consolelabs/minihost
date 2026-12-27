# Where everything stands in the app, the stories, and the journey

The stories and the journey stand here and only here. What is read for each kind, from where and with which right: [KINDS.md](KINDS.md). [`../wide-boards`](../wide-boards) reads three tables of this file: the kinds, the journey and the stories. Each story names its board, and the script stops when a story has no board. The clickable sample is [app.html](app.html): press a leg of the journey, then a story, and the app opens the screen that answers it.

## One app, no page for "kinds"

The sidebar: Overview, Home, Machines, Network, Jobs, Reports, Setup, Needs You, then Settings and About as the last two rows. Home has the map, and the list of all addresses opens from Network. The router and the Wi-Fi points of the map open "Devices at home". Jobs stays as approved.

| Kind | On Home | Its page | When something is wrong |
|---|---|---|---|
| Router and Wi-Fi points | Two devices | Network, "Router and Wi-Fi": signal bars, devices | The dot and the row turn amber |
| Way in from outside | Mode "From the internet": the lit cable | Network, "Ways in from the internet": a ring that empties for the certificate, and "tried from outside" or not | Needs You, 14 days before |
| Backups | The app Backups on the storage box | Machines, tab Backups: a row for this Mac, three places, and for the others why it was not read | A card above the table with one button |
| Virtual machines | Not on the map, they stand in the machine | Machines, side panel: one memory bar with the free part | The bar shows who takes too much |
| Updates | Not on the map | Setup, three groups by risk, and "Updated lately" with Go Back | A security hole is said in the row |
| Smart home | The hub | Machines, side panel: a row for each room | Says if it is one thing or the hub |
| Power and UPS | The UPS, cables to what it holds | Machines, side panel: minutes, order of going off, what is not on the battery | The map says "The power is out" |
| Rented server | Far left, a thin dotted line to the internet | Machines, group Rented | "No answer", tried from a second place first |

## Device signs

The rules and the reason are in [BRAND.md](../BRAND.md#the-drawing-of-a-device): from the front, flat grays with a thin edge, no light. This part has only what the pages 10 add.

The owner turned down two ways before: soft shaded boxes ("a little fake") and 3D pictures ("too realistic, no longer fits the design guideline; the devices are only approximate"). The flat signs with lights of 23 December are gone too, since 25 December.

- A row fits a drawing in 44 x 34, the side panel shows one large.
- Colour only for the state: a dot, always with a word next to it. Busy, full, wearing out and on battery are words too ("GPU 78%").
- Not known yet: a dashed box with a question mark. It is the same for every kind. A thing gets the drawing of its kind when it, or the person, says what it is.
- Asleep or off: a gray dot and the word. Not read any more: the same drawing, paler, and words say how old it is.
- The map draws only the internet, the router, the Wi-Fi points as one group, rented servers, and what the person knows as a computer or a server. All else stands in the card "Also at home". The rules are in [BRAND.md](../BRAND.md#the-map-of-the-home).
- Before an account is given nobody counted the rest, so the card has no number and no kind for it.
- The shelf of apps and the note at the bottom are cards in `#F7F7F7` with no border and no shadow. The side panel is white with a thin line and a soft shadow, and its lists are such cards. The rules are in [BRAND.md](../BRAND.md#the-map-of-the-home).
- A copy of a backup is a light and a word ("2 hours, tested"). No empty square: it looks like a check box that nobody ticked.
- The internet is not a thing. Its cable comes in from above and starts under the head of the page, never at a button.
- One function draws all of them on the boards: `sign()` in [`../device_signs.py`](../device_signs.py). Change a drawing there, the boards come from it, and the test of `DeviceShape` in the app turns red until it is the same. Lines keep the tokens `device...` and `level...` in [`../tokens.json`](../tokens.json).

## The journey

"Mood" is our guess from 0 to 100, nobody was asked.

| Leg | When | What the person sees | Easy to lose them because | Mood |
|---|---|---|---|---|
| 1 Open | minute 0 | One Mac, one sentence, one button | They expect a form | 46 |
| 2 Scan | minute 1 | Shapes come up, then get clear one by one | An empty window | 72 |
| 3 See my home | minute 2 | This Mac, its services, and what says its own name on the network. The rest is pale | A wrong name | 94 |
| 4 Connect more | first day | Each right turns pale shapes into clear ones | Fear to give a password | 56 |
| 5 Every day | 5 seconds | The menu bar with one sentence | Too many messages | 78 |
| 6 Trouble | 21:40 | The one thing, the reason, one button, what else stops | An error without a way out | 36 |
| 7 One more thing | next month | It appears at the edge: is it yours? | Strange things mixed with own things | 88 |

What was wrong before: leg 3 showed the full home after two minutes. Without the account of the router, and without a login on the other machines, Mini Host cannot know that. Now leg 3 is honest, and leg 4 has a reason: a right for a clearer picture.

## The 20 stories

| Leg | I want to | so that | Done when | Screen | Board |
|---|---|---|---|---|---|
| 1 | open the app and fill in nothing | I know if it is worth keeping | One button, no account; only macOS asks once about the local network | First window | WideFirst |
| 2 | see each thing come up as it is found | I do not look at an empty window | The first thing shows within seconds, a thing not known is pale | Home, scan | WideScanHome |
| 3 | see my things in one picture | I trust that it understands my home | Known is clear, not known is pale and says so | Home | WideSeen |
| 3 | tell the app what the pale one is | the map is right | One press, the picture changes, it remembers | Home, pale thing | WidePale |
| 3 | see the way from the internet into my home | I close what I did not know is open | The lit way, and "tried from outside" or "a guess" | Home, From the internet | WideWayIn |
| 4 | know what a right gives me | I dare to give the router account | It says first what I will see, and what it cannot do | Home, router | WideRight |
| 4 | know which machine never had a backup | I start with it | Three places, and a reason for each machine that was not read | Machines, Backups | WideBackups |
| 4 | see which virtual machine is in which machine | I know if one more fits | The free part of the memory is on the bar | Machines, side panel | WideVm |
| 4 | know what the UPS holds and what goes off first | I plug in the one I forgot | Minutes, order, and what is not on it | Machines, UPS | WideUps |
| 5 | look at the menu bar and know that all is well | I do not open the app | One sentence, no spare numbers | Menu bar | WideMenu |
| 5 | know which updates are safe and which I must read | it takes two minutes | Three groups; one that went wrong can go back | Setup | WideUpdates |
| 5 | hear before a certificate ends | the site of my family does not die | 14 days before, with the reason why it did not renew | Network, Needs You | WideCertificate |
| 5 | know what costs a lot and is hardly used | I let it sleep or cancel it | Numbers, and what is not measured | Reports | WideUse |
| 6 | see the broken thing and one thing to do | I fix it and go to sleep | From the message to the reason in 30 seconds | Home | WideBroken |
| 6 | know what stops when I turn a machine off | I tell my family | The cable is out, all that stops has its name | Home, If this stops | WideStops |
| 6 | know if my provider or my Wi-Fi is slow | I call the right one | Internet and each point have their own state | Network | WideWifi |
| 6 | know where the newest good copy is | I get my data back | Time, place, and whether it was opened as a test | Machines, Backups | WideGoodCopy |
| 6 | have machines go off in the right order | no data breaks | The minutes, and what is already off | Home, UPS | WidePowerCut |
| 6 | know if one thing or the whole hub is silent | I do not replace the wrong one | The hub and each room have their own state | Machines, hub | WideHub |
| 7 | see a new machine appear by itself | I do not have to type it in | One question: is it yours? | Home | WideNewThing |

Changed against the first list of 24 stories: they were three for each kind, by force. Four said the same ("see it in one picture") and are one now. Two needed a right that the person had not given yet and moved to leg 4. Two had no screen: go back after an update, and the order in a power cut; both have one now. New: fill in nothing, watch the scan, correct a wrong guess, what a right gives, all is well at a glance, a new machine.
