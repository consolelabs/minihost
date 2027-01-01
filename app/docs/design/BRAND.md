# Mini Host brand rules

For agents that cannot open the [design canvas](canvas/README.md). The Brand page there shows the same rules as pictures.

## Where the values live

| What | Source | How it spreads |
|---|---|---|
| Colours, light and dark | [tokens.json](tokens.json) `colors`, `sections` | `./sync` writes every board and `Theme.swift`. A colour with `app`, and `appSections`, are the values of the app until it gets the new look |
| Type sizes, radii, spacing | [tokens.json](tokens.json) `type`, `radius`, `space` | `./sync` writes the board variables. The Swift views still hold their own numbers |
| Logo | [logo.svg](logo.svg) | `./sync` writes every board and `MiniHostAppIconView` in `Theme.swift`. The app icon has its own file, see the end |

Never type a colour value into a board or a view. Use the token name. One exception: the grays inside [the drawing of a device](#the-drawing-of-a-device).

## Logo

- A Mac mini seen from the front, in a dark rounded tile. The green light says it is awake.
- Three colours, the same in both themes: tile `#0D1117`, body `#E6EDF3`, light `#45F1A6`.
- On a dark page, give the tile a 1 pt light edge at 16% white.
- One-colour version: no tile, body in one ink, ring and ports cut out. For print and stamps.
- Clear space: a quarter of the tile on every side.
- Smallest size: 16 pt with the tile.
- Menu bar: the one-colour drawing from `menuBarIconImage`, 18 pt high, tinted by macOS. A failed check adds a dot, never a colour.

Do not stretch, turn or recolour it, add a shadow or a glow, use the colour version without its tile, put words in the clear space, or show status with the light. The light is always green.

## Colour

A white page, very light gray cards with no border and no shadow, grays with no blue in them, and a neutral dark theme. `Theme.swift` has these values.

Colour never works alone. It always comes with a word or a shape.

| Job | Tokens | Rule |
|---|---|---|
| Healthy | `okDot`, `okInk`, `okSoft` | Stays quiet: a dot and a gray word |
| Needs a look | `warnDot`, `warnInk`, `warnSoft` | Only for things that need the owner: a dot and its word, or a soft amber line. Never a frame |
| Failed | `errDot`, `errInk`, `errSoft` | The only red text. One failed job never turns its group red |
| Action | `accentFill`, `accent`, `accentInk`, `accentSoft` | One main button per view (`accentFill`, white text), links, what is running. Never the ground of a row |
| Text | `ink1` to `ink3` | From main text to help. `ink4` is for arrows and icons, never for text |
| Surfaces | `windowBG`, `surfaceBG`, `sidebarBG`, `subtleBG`, `hoverBG`, `softBG` | Page, card, sidebar panel, chosen row and plain button, row under the pointer, search and tabs |
| Edges | `rowLine`, `cardBorder` | Lines between rows. Only the sidebar, a menu and a sheet have an edge |

Text has a contrast of 4.5 to 1 or more on the page, on a card and on a chosen row, in both themes.

Never use the logo green as text on a light window. Use `okInk`.

## Type and icons

- SF Pro for words, SF Mono for logs, addresses, ids and commands. No other font.
- Sizes: page title 20, pane and sheet title 16, verdict 14.5, row 13, state and group name 12, second line 11.5, count 11, log 10.5.
- Numbers that change use even-width digits.
- SF Symbols in one weight. An icon has a word next to it. In the page head and on a row it stands alone, and the pointer shows its word.
- Coloured 22 pt tiles in the sidebar and in front of a folded group of Jobs, and the tiles of All groups below, nowhere else. The signs in front of a job have their own rule below. A white filled shape, about two thirds of the tile, a second layer in white at 55%, no thin lines. The gradient gets only a little darker to the bottom. Settings and About are gray. A group is never amber or red: that would look like an alert. No colour in the menu bar menu, except the icon of an app or the logo of a service in front of a job.

### The nine groups of Home

The owner approved the drawing of the page All groups on 25 December. Each group has a flat tile of 28 pt in a colour of its own, with a white line sign. No two groups share a colour, and no other page uses these colours. The sidebar keeps its own, so Machines is violet there and slate here.

| Group | Token | Light | Dark | White sign on it, light and dark | Tile on a card, light and dark |
|---|---|---|---|---|---|
| Jobs | `groupJobs` | #1184FE | the same | 3.7 | 3.4, 4.1 |
| Disks and backups | `groupDisks` | #0C9A66 | the same | 3.6 | 3.4, 4.2 |
| Network | `groupNetwork` | #6A75EA | the same | 3.9 | 3.7, 3.8 |
| Machines | `groupMachines` | #5F6672 | #737B89 | 5.8, 4.3 | 5.4, 3.5 |
| Apps and services | `groupApps` | #2E9E77 | the same | 3.4 | 3.1, 4.5 |
| Web addresses | `groupWeb` | #4FA9C9 | #3F98B8 | 2.7, 3.3 | 2.5, 4.6 |
| AI | `groupAi` | #8A63D2 | the same | 4.4 | 4.1, 3.5 |
| Passwords | `groupPasswords` | #777C86 | the same | 4.2 | 3.9, 3.6 |
| Tools and updates | `groupTools` | #E88A24 | #D57A17 | 2.6, 3.2 | 2.4, 4.8 |

- A tile holds no text. The name stands beside it in `ink1`, so the rule of 4.5 to 1 for text holds. For a sign 3 to 1 is the aim: dark keeps it everywhere, and light misses it for Web addresses and Tools and updates, whose colours are as drawn.
- Orange is the colour of Tools and updates here and says nothing about a state. The dot and its word say that.
- The signs stand in [signs/signs.json](signs/signs.json) under `groups`. The boards and the app draw the same lines.

### The sign in front of a job

The owner picked colour logos on 23 December. Every job has one sign in front of its name: in the lists of Jobs, in the head of the pane, on a failed job on Overview and in the menu bar menu. The first rule that fits wins. The owner approved these five on 25 December.

1. The logo that the person chose.
2. The app that the job belongs to: its icon, as macOS gives it.
3. The program that really runs, or its container image. A runtime such as Python or Docker is never the answer.
4. A product name in the name of the job, in whole words.
5. Nothing found: a gray line sign of 15 pt on a light gray square of 22 pt, for the kind of work: check, sync, pull, report, disk, link, or settings when nothing else fits. The last word of the name that says a kind decides.

- A logo stands on a white tile of 22 pt, white in dark mode too. The head of the panel of a job has it at 52 pt, a gray sign too, with the state under the name, and the group is the first fact. The panel says which rule gave it, and "Change Logo…" opens the list.
- Every sign stands in a box of 22 pt (16 pt in the menu), so all text starts at one edge, and the lines between rows start at the text.
- A folded group has the logo in its own title, or the one of its jobs when all that have one agree. Else it keeps its colour tile. The title of an open group has no sign. The name of a machine in a row is plain gray text.
- Never invent a logo. A service with no known logo takes rule 5.
- Rights: before the app goes to other people, we check the rules of each maker for its logo; the icon of an installed app is read from that Mac. All pictures of signs/ are part of our app since 24 December, so each of them needs this check. Where each one comes from and its license: [signs/README.md](signs/README.md).

The list of names, logos and kinds, and where each picture comes from: [signs/](signs/README.md).

### The drawing of a device

The owner asked for calmer, better drawn devices on 25 December. The drawings before had thick flat shapes, and each part could have a light of its own, so 36 things on the map looked odd and busy.

- One drawing for each kind: Mac mini, MacBook, PC, rented server (a flat 1U server), cluster (three of them, one on the other), storage box, router, small board, UPS, TV, smart home hub, and a dashed box with a question mark for what nobody knows yet. For the page Devices at home eleven more, each in a square of 34: phone, tablet, speaker, light, plug, fan, camera, printer, game console, robot vacuum, air conditioner. An AI computer has the PC tower. A Wi-Fi point is the router at 72%, a cluster is drawn at 80%.
- Seen from the front, near the true proportions. Flat grays, light at the top and a little darker at the bottom, and a thin edge in black at 16%. The Mac mini and the servers have a white line at the top that ends where the corners begin. No shadow, no perspective, no logo of a maker. A colour stays only where it says what the thing is: the blue screens, the green of the small board, the yellow of a light, the blue lens and the blue air.
- **No light on any device,** and no bar: the screen of the UPS is plain gray. The state is a dot with a word under the name. A reader who cannot see the colour reads the word, and the same Mac looks the same on every page. Also no level: how full a disk is stands in words.
- Old or not reached: the same drawing, paler.
- Dark theme: the same shapes. A light gray loses 38% of its light, a dark one stays, so the screen and the ports stay the darkest parts.
- The machine button in the sidebar: a MacBook with a Mac mini in front of it for all machines, else the drawing of the picked one.
- The one source is `sign()` in [device_signs.py](device_signs.py). `DeviceShape.swift` holds the same numbers, and its test turns red when they differ. The grays of the drawings stand there and not in tokens.json, because nothing else may use them.

### Devices at home

The page of everything on the Wi-Fi. A press on the router or on the Wi-Fi points of the map opens it, when the router can be asked. "Back to Home" is the arrow before the title.

- **Filters** in one line, each with its count of what is on now: all, the main router, all Wi-Fi points, each point, by cable, no name. The picked one is gray. A search looks at the name, the kind, the maker and the place.
- **A row:** the drawing of its kind, the name, kind and maker, four gray bars with the band. A weak signal is no fault, so it has no colour. Without a name: "No name yet", who made it, and "Name It". "It hides who made it" when the device made its address up, "Nobody knows who made it" when the address is a normal one.
- **A name that is only a maker is no name.** The router puts "Beijing Xiaomi Mobile Software" where it has no name. The row says "Xiaomi device" and "No name yet". A maker has its short name everywhere.
- **The id of a model is no title.** "vendor-light-abc1_mibt1234" is "Light", with the maker below it. Two or more of one kind in the home get a number in the order of their hardware address. The id stands in the panel as "Name from the router", and the search finds it.
- **The order in a place:** names, then known kinds, then those without a name. Of those 5 stand there, and "6 more without a name" opens the rest in place.
- **The kind is a guess** from the name and the maker. Without a clear sign it is the dashed box.
- **"Seen before"** stands last: what the router still knows and what lost the address that the person named. Pale, with its last time when this app saw it.
- **A name is never moved by itself.** When one device lost its name and one new device has the same name from the router, the same maker and the same point, the row asks "Is this Nina's tablet?".
- **Names stay on this Mac.** The answer of the router lives in memory only. No file, log, report or other machine gets it, and an error never names a device. Only a name that the person typed is saved, with the hardware address and the words that find it again.

### The map of the home

The map showed 36 things and 30 of them were "Something new", so it scrolled for pages and the few that count got lost. Now it shows only what a person would draw on paper.

- **On the map:** the internet, the main router, the Wi-Fi points as one group, rented servers, and the machines that the person knows as computers or servers. A thing without a name never comes on the map. When the person says what it is, it does.
- **Below it, the card "Also at home", at most three rows:** other devices with a name, devices without a name (button "Look"), and virtual machines. Those run inside a Mac, so they are no machine of the map.
- **Size:** up to 4 machines in one row at full size, 5 or 6 in one row at 72%, 7 to 12 in two rows at 72%. So 12 machines and the card fit in a window of 1060 x 720 without scrolling.
- **More than 12:** all machines of one kind are one tile ("12 small PCs", "1 needs a look"). This Mac stays alone. A press opens the list with only that kind. Servers have the drawing of the cluster. Three or more rented servers are one tile too, because there is room for two.
- **A cluster:** the machines of one cluster are one sign ("1 of 20 is away"). Picked, the map shows only them: rows of five, each on its own line from one trunk, with the router above.
- **Order:** the person can drag a machine to another place in the row. The app keeps it, and the line at the bottom takes it back until the next press. It is only the drawing: no machine and no link changes.
- **Lines:** 1.5 pt with round corners. Solid for a cable, dashed for Wi-Fi, dotted to a rented server. Paler when it is from before. No line touches a word, and a test checks that for 1 to 12 machines. That a machine hangs on the router is mostly a guess: the list says so, the map does not.
- "If this stops" ends the line a little above the machine. "From the internet" lights the lines of the way in.
- **"Private networks"** is the fourth question. It stands there only when this Mac has a Tailscale network, a WireGuard tunnel or a VPN. Its panel lists them, and the first one that is on is picked.
  - Blue dotted lines go to the machines that are in the picked network and on now. The others are pale: "Only in Work", or "In no network". When the members of one network cannot be read, nobody knows that, so it says "Not in Family".
  - A third line says "Also in Work". Services do not stand on this map, because the lines need their room.
  - **A state is never cut.** The app measures the words. When one does not fit, all machines of that map use the short form: "4 ms", "Relay", "Not in it", "19 of 20", and no third line. A name has two lines before it is cut.
  - Who is not at home stands beside the internet: "Away, direct" or "Away, through a relay". More than two are one tile, "5 away". With rented servers there too, two stand in a row.
  - Who is in a WireGuard tunnel or a VPN cannot be read. Only the line of this Mac is dotted then, and the panel says why. Nothing is guessed.
  - "Way out" says only what the routes of this Mac say. No city, and nothing about another machine.
  - The button at the corner of the list leads back to Connections.
- **Places:** with one place the map is as above. A second one is there only when the person says so, in the panel of a machine under "Place". Then the title is "All places" and each place is a light gray block (corners of 14) with its name.
  - Home has its router and its lines. Another place has neither, because nobody read them: only a dotted line from the internet, and "Seen through Work".
  - Home and two more have room, in the order of their names. "3 more places" is a tile below them and opens the list.
  - Services stand only in the panel, and the Wi-Fi points only in the list. In "Private networks" the card "Also at home" makes room too.
  - A place is never guessed. The panel and the map name the same place: "Away" is what stands beside the internet, and what a network saw on another LAN. A machine of the settings that nobody heard is at Home. And "Seems to be in the same place as Print server" is only a hint.
  - The panel of a cluster lists its machines, each with its state.
- **The side panel** stands beside the map, never over a machine: 280 wide, at most as high as the page, 12 from the edge of the window, white with a thin line and a soft shadow. Its lists are the light gray cards.
  - A machine: its drawing, name and state, "Runs here" with one row for each service (sign, whole name, one short line that says what it is for), then "About".
  - A service, one level deeper, with a way back to its machine. A web server shows its addresses in groups by domain. A press opens one in place, with "Open in Browser". A rule for a whole domain (`*.name`) is no address, so it has no row.
  - A part without content does not show. No word says that something is missing.
- **The picked machine** has a light gray field under its drawing, its words and its shelf. Never blue.
- **A service without a logo** has the drawn line sign of its kind on a coloured tile, never a letter. When nobody knows the kind: a gray globe for an address, a gray gear for a service.

The numbers are in `spots` of [wide-boards](wide-boards) and in `HomeLayout.swift`. Those of places and private networks are only in `HomePlaces.swift`, and they have no board.

## Words

What happened. What still works. One next step.

- Plain: `Photo check`, not `com.noa.backup/photo-check`. Raw labels live in the detail pane.
- Short: one line in a row, two in a notice.
- Exact: a number, a name, a time.
- Calm: no blame, no "oops", no exclamation mark. Say it when nothing changed.
- Buttons are verbs. Three dots mean the app asks once more before it acts.

| Not this | This |
|---|---|
| `Apply finished: committed` | Applied 1 step at 07:53. Nothing is left to do. |
| `launchctl kickstart timed out` | Could not start Office. macOS did not answer in 15 seconds. Nothing changed. Try again. |
| `failed to decode minihost JSON: ...` | Mini Host could not read the latest map. This one is from 07:46. |

## Design language

1. Native macOS: the real menu, system font, system shortcuts. Not a web page in a window.
2. Dense but calm: one line per job, healthy groups fold into one card. Not a card per job.
3. State first: one sentence with the answer, then the numbers.
4. Colour means attention: if it is amber, it needs the owner.
5. Plain words: what a person would say out loud.

## The page

The window follows the Mac since 30 December 2026: a sidebar, a toolbar and a Settings window of macOS itself. This replaces the floating panel that the owner picked on 22 December, after CleanShot X. The board `DesignLanguage` still shows the older one.

1. Sidebar: the one of macOS, with its own material and its own button to hide it. Six pages stand on top: Overview, Apps, Jobs, Network, Activity, Maintenance. Under them My machines, one row each with a dot for up or down, and Add Machine. Nearby devices stands at the foot.
2. A machine is a page of its own, not a filter of all pages. Jobs has a menu for the machine when there is more than one. Only what the person called theirs, or added, stands in My machines. A new computer waits on Nearby devices until it gets an answer.
3. Settings is a window of its own, with Command comma, in six parts: General, Appearance, Machines, Menu Bar, Reading & Privacy, AI Agents. About is a small window of its own.
4. Page head: the title and one line with the numbers and the check time stand in the toolbar, then the tabs of the page, search and refresh. No line under it.
5. Spacing: 20 on the left, on the right, and between the list and the pane. One gap, never a gap plus a padding. Both columns start at the same height.
6. Lists: one card for each group, the group name above it. Lines start at the text. Healthy groups fold into one card. Only Apps is a table: its columns can be sorted, and a row opens to show its programs, ports and folder.
   - The chosen row, in every list: gray (`subtleBG`), 4 from the edges of its card and from its neighbours, corners of 7. No blue tint, not edge to edge. The line above and below it goes away. Its text does not move.
   - The row under the pointer: the same shape in a lighter gray (`hoverBG`).
   - The keyboard: the focus ring (`accentFill` line, `selectedBG` glow) stands around the chosen row and stays visible on the gray.
7. States: a dot and a gray word. Only a failure is red text. Alerts stay light: a dot, a word or a soft ground, never a frame around a card. A card that needs the owner keeps the gray ground of the others. Only the first card on Overview has a small amber tile. No filled pills in a row. Log and Run show on the chosen row and the one under the pointer, always in the pane, and by keyboard.
8. Pane: it opens at the right when a row is picked, and Escape closes it. The log is white in light mode. The type of a job stands here, not in the list.
9. A failed job: one card in the pane that changes in place: failed, before it is sent, with the agent, then fixed, failed again or no news. No sheet. It says only what the app knows: the exit code, the last error line, the run times, and when it sent the job.
10. Today strip on Jobs: it stays on top of the page, green ran, red failed with its name, gray to come, a line for now. Each job has its own small day in its row too. A job without run times has no mark. `minihost` keeps 5 runs of a job today and has to keep one day first.
11. Counts: a job with the agent is not open. Failed again, Not sent and Not sure are. Needs You counts each password script, each manual step, and each disk over its limit: 80 percent, or the one of the settings. A disk of Time Machine fills on purpose, so its limit is 97. The menu has one row for each counted thing, and names its machine only when that is not this Mac and the sentence does not say it. A click opens the page with that row chosen. The number, these rows, the numbers of the sidebar and the first list of Overview are one list.
12. Appearance: Auto, Light or Dark, and the style Classic or Glass. Glass lets the desktop through the ground of the window. Text and cards keep their colours, and Reduce Transparency of macOS turns it off.

`./screen-boards --check` refuses a board that breaks the frame.

## Family

Mini Host stands next to other tools of Console Labs. Each is one simple shape in a rounded tile, told apart by the shape alone, also in greyscale. Mini Host and Repokit share the same three colours, so the shape has to do the work.

## App icon file

The approved drawing is [logo-icon.svg](logo-icon.svg): the tile is 824 px on a 1024 px canvas, corner 185. [logo.svg](logo.svg) is the same geometry on a 32 pt tile, in plain shapes. [AppIcon.icns](AppIcon.icns) is made from `logo-icon.svg`, and `scripts/build.sh` puts it in the app (`--icon` picks another file).

A new logo means changing both SVGs, running `./sync`, and making the icon again from this folder:

```bash
mkdir -p /tmp/AppIcon.iconset
for z in 16 32 128 256 512; do
  rsvg-convert -w $z -h $z -o /tmp/AppIcon.iconset/icon_${z}x${z}.png logo-icon.svg
  rsvg-convert -w $((2*z)) -h $((2*z)) -o /tmp/AppIcon.iconset/icon_${z}x${z}@2x.png logo-icon.svg
done
iconutil -c icns -o AppIcon.icns /tmp/AppIcon.iconset
```

The file in git is half as large: each PNG in it went through `oxipng -o max --strip safe`, which keeps every pixel.
