# Mini Host design canvas

The Claude Design canvas "Mini Host" is the source of truth for the app's design. This folder is its copy in git.

Boards named in [PENDING.md](PENDING.md) are not published yet.

## The rule: canvas first, then code

1. Draw a UI change on a board here first. Then change the code.
2. A code PR that changes what a screen shows names the boards it follows, in a commit line: `Canvas: Jobs, HandDone`. A board's name works with or without its theme.
3. A view file changed with nothing new to see says so: `Canvas: no visual change`.

`../../../scripts/test-mini-host-app.sh` checks this. A branch that changes a view file under `Sources/MiniHostApp` fails when it has neither a change in this folder nor such a line.

## The pages

The first page, `0 Review here`, holds only the open choices, and the canvas opens on it. When nothing is open, it says so and names what comes next. Since 28 Dec one thing is open, Clean Up. Beside it stand the five screens that came last, each with its drawing and what the app does. The owner said yes on 24 Dec to the wider app, and to Home in the place of the old map page. To see the app, look at the pages `10 Wider: first minutes`, `connect more`, `every day`, `trouble` and `one more thing` in this order. Then the map. After it the pages follow the way a person uses the app, not the order of our work: first look, a job fails and gets fixed, look after the Mac, needs you, more than one Mac, settings. The foundations, the brand and the technical pages come after them. A page has at most 20 boards, and `../layout` refuses more.

| Page | Rows |
|---|---|
| 1 Map | `MapFlows`: every flow with its boards, and one word for each: drawn, in the app, in the video. `MapFlowsOther`: the same for the pages 8, from `walks.json`. |
| 2 First look | Overview and the menu bar, the first start, no helper, much is wrong, old numbers. |
| 3 Jobs: the list | The list, empty, few and many, what a job can say, old numbers. |
| 3 Jobs: logos | The logo in front of each job, why it was chosen, and Change Logo. |
| 3 Jobs: one fails and gets fixed | The journey, every card, and the window for each step. |
| 3 Jobs: run again, and the other places | Run it again, then what Overview and the menu bar say about a failed job. |
| 4 Mac: Network, All addresses | Both pages, and what they show in trouble. All addresses opens from Network. |
| 4 Mac: Setup, apply, undo | The plan, the sheets, a change that failed, stopped halfway or is stuck. |
| 4 Mac: storage and clean-up | The card Storage, as it is in the app. Then Clean Up, drawn and open: the button, the list, working, done, the setting for the Trash, and a board with the states and the rules. The text: [RULES.md](../storage/RULES.md). |
| 5 Needs you | Passwords, full disks, a stuck change, a restore that waits. |
| 6 More than one Mac | The node menu, one node, a node that does not answer, a device that comes or goes. The text: [FLEET-DESIGN.md](../../../../docs/design/FLEET-DESIGN.md). In the app in part. A device that joins or leaves (`NetworkDevices`) is not. |
| 7 Settings, About | Both open in the page area. |
| 8 For someone else | Mini Host on the Mac of a person who is not the owner: the first start (one button, then Overview with real data), names and groups later, every day, a job that fails and the first changes, a job of the whole Mac, other machines (Docker, Linux, a NAS, another Mac), a new Mac and leaving, then the edge cases. Noa and every job there are made up. The texts: [OTHER-PERSON.md](../../../../docs/design/OTHER-PERSON.md) and [OTHER-MACHINES.md](../OTHER-MACHINES.md). In the app in part: the first day on a Mac without settings (`FirstOverview`, `FirstNone`, `FirstFailed`). The first window of the app is `WideFirst` on the pages 10. |
| Foundations | Cover, design language, tokens and components. |
| Brand | Cover; logo; colour, type, words; family; graphics; demo video. |
| Tech: ... | State machines of the app, of the first start, of the sheet for another machine and of the Mac, data, types, flows, build and release, tests. State machines and data come first: they matter most to the owner. |
| Dark: screens, Dark: states, Dark: issue flow | The dark copies, on their own pages. |
| 9 Old options | What the owner did not pick, small. The title of a board says what was picked instead. |
| 10 Wider | The whole home, not only jobs: one board for each story, in the order of the journey, then how it works, then ports and reports. The title of a board says if the app has it in part. Where board and app differ: [PENDING.md](PENDING.md). In the app these are Home, Machines with Backups, Network, Reports, Setup and the first window. |
| On the live canvas only: Set up another Mac, For AI agents | A page each, from the folders [copy](../copy) and [agent](../agent). `../copy-boards` and `../agent-boards` write them, `plan.json` does not name them. Both pages are in the app. |

- Each part opens with a cover (what is on which page, what is missing, what is already decided and when). Its open choices are on `0 Review here`: the options drawn side by side, the agent's pick, one short reason. The board `Decide` always stands there: it names what is open and where its options are, or says that nothing is open.
- The canvas takes 512 files, and `canvas.json` is one of them. 18 of them are the boards of [copy](../copy) and [agent](../agent), so `../layout` refuses more than 493 boards here. When it does, retire a page of an old look: take its boards out of this folder and out of `plan.json`, and name the commit here.
- Retired on 25 Dec: the page `9 Old look: first start, second Mac`, 20 boards (`Start*`, `Second*`, `MoveBring`, `MoveFound` and seven `Edge*`). They are not in this repo.
- Retired on 28 Dec, to make room for the page of storage: seven boards that show no screen of the app of today. All of them are in the commit `dd3f7df`, and [retired.json](retired.json) names them.
  - `AppleTokens`, `AppleChoiceIcon`, `AppleChoiceSystem`: parts of the Apple look that the owner did not pick. `AppleAudit` stays, as the one board of that page.
  - `StatesMatrix`: what the code did in each state on 22 December, before the page body of today. Nobody read it again, and its line numbers are gone.
  - `DecideNodes`: five choices of 22 December. Each one is drawn on the boards of the page `6 More than one Mac`.
  - `WideJourney`, `WideWhere`: two tables of [PLACES.md](../wide/PLACES.md) as pictures. The text stays there.
- After the owner chooses, the choice moves to the cover with its date. There is no Decisions page.
- Light and dark never stand side by side, not on a page and not on a board. The pages show the light theme. A dark copy stands on a Dark page only, `../sync` writes it from the light board and refuses it anywhere else.
- A drawing has its own board. A long table stands on a second board next to it. No board is taller than 1480 px, and `../layout` refuses one that is.
- A motion is a storyboard of 3 to 6 frames with durations and a moving version beside it. It has a tag: "In code", "In code, in part", "Not in the app yet" (decided, not built) or "Proposal". A journey has the same tag, and a label on each step that the app does not have yet.
- One current board for a screen, a state and a theme. An option that the owner dropped goes to the page `9 Old options` in the same change. Nothing old stays on a page with current boards.
- The title of a board that shows the app ends with "in the app", "in the app in part" or "drawn, not in the app yet". When the app gets a board, change the ending in `../screen-boards`, or in `IN_PART` of `../other-boards` and `../wide-boards`; `../flow-boards` takes the labels of the journeys from there and stops when a title has no ending.

The rules of the look, and of the brand, in short text: [BRAND.md](../BRAND.md). Where the text and a board differ, the board wins.

Decided on 22 Dec, and in the app now: the page body with the floating sidebar, the light colours, the Today strip, Settings and About, the card of a failed job that changes in place, more than one node, in part (the row of page 6 says what is missing), Never run, Not loaded and Unknown for a job with no result, one amber line above the content when something is wrong or old, and a pane that opens with a job and can close. The Mini may still reach the work gateway, a known exception. Names, times and counts on the boards are sample data.

## Where to edit what

| Change | Edit | Then run |
|---|---|---|
| A new board, a row, the order | [plan.json](plan.json) | `../layout`, it writes `canvas.json` |
| A diagram or a table on a `Tech*` board | The `uml` block or the marked table in [SYSTEM-DESIGN.md](../../../../docs/SYSTEM-DESIGN.md) | The commands in [figures/README.md](../../../../docs/figures/README.md) |
| A state machine | [STATE-MACHINES.md](../../../../docs/design/STATE-MACHINES.md), then its drawing in SYSTEM-DESIGN.md | The same commands |
| The test matrix | A test: put a `// covers: L1 L2` line above it, with the moves it asserts. A `TC-` id in its name proves nothing | The same commands |
| A colour, a type size, a corner, a space | [tokens.json](../tokens.json) | `../sync` |
| The logo | [logo.svg](../logo.svg) | `../sync` |
| The frame: sidebar, head, spacing, cards, pane | [window.css](../window.css) for the look, `window()` in [screen-boards](../screen-boards) for the parts | `../screen-boards`, `../flow-boards` |
| A page, a state, the card of a failed job, a board that shows parts | Its entry in `boards()` in [screen-boards](../screen-boards) | The same |
| The sign in front of a job: an app, a logo, a kind of work | [signs.json](../signs/signs.json) and the pictures next to it. The rule: [BRAND.md](../BRAND.md) | `../screen-boards`, `../other-boards`, `../flow-boards` |
| An `Apple*` board | [make-boards](../native/make-boards) or [tokens-native.json](../native/tokens-native.json) | `../native/make-boards` |
| The map | Nothing by hand: `flow_boards.py` in `sim`, `walks.json`, and the titles of the boards | `../map-board` |
| A board of the pages 8 | Its entry in `boards()` in [other-boards](../other-boards), then its step in [walks.json](walks.json) | `../other-boards`, `../walk-check` |
| `Decide` on `0 Review here` | `decide()` in [wide-boards](../wide-boards) | `../wide-boards` |
| A board of the page 4 Mac: storage and clean-up | Its function in [storage-boards](../storage-boards). The card itself: [storage-options](../storage/storage-options) | `../storage-boards`, then `../wide-boards`, because `Decide` shows two of them |
| A board of the pages 10 | Its function in [wide-boards](../wide-boards). The stories, the journey and the map of places: [PLACES.md](../wide/PLACES.md) | `../wide-boards` |
| A device: on the map, in a list, in the machine button and its menu | `sign()` in [device_signs.py](../device_signs.py). No other line knows how a device looks. The rules: "The drawing of a device" in [BRAND.md](../BRAND.md) | `../wide-boards`, `../screen-boards`, `../flow-boards`, then the same numbers in `DeviceShape.swift` |
| A journey, a motion, the graphics, the demo video | The lists in [flow-boards](../flow-boards) | `../flow-boards` |

`../screen-boards` writes every board that shows the window, light and dark, and the boards that show its parts. They all come from one frame, so a change there changes all of them. Never edit one by hand. `--check` fails when a board differs, and when any board shows the old frame, a sidebar that does not float, a list of nodes in it, a frame in amber or red, two gaps between the list and the pane, a chosen row that is blue or goes edge to edge, or is a second current board for one screen and theme. It also fails when a job has no sign, a sign has no picture, or a row of such a list starts at another edge.

`../sync` writes every board, and the colours and the logo in `Theme.swift`. On a board it owns three things: the `.mh{--...}` lines, the inside of each `<svg data-logo>`, and the text of each `data-val` element. Use `var(--name)` for a value, never the number. A colour with `app` in tokens.json, or `appSections`, would keep another value in the app. None has it now, because the app has the new look. `../sync --check` fails when a copy differs, and `../../../scripts/test-mini-host-app.sh` runs it.

What sync does not reach: type sizes, corners and spacing in the Swift views, the menu bar drawing, and the app icon file ([BRAND.md](../BRAND.md) says how to make it again).

`../flow-boards` writes the journeys, the motions, `BrandGraphics` and `BrandDemoVideo`. They hold the real screens, small, so a changed screen shows there too. Graphics and video use plain words for small tools, set in its `NEUTRAL` list, and the script stops when such a name is left on one of them. The frames of a motion are its moving version, stopped at a time.

`../wide-boards` writes the pages 10, the whole home. Their windows have the class `wide window`: they have other pages than the boards of `screen-boards`, so `screen-boards` does not count them, and `wide-boards` runs the same rules with its own list of pages. It also refuses a window that says the same number three times, and a story without a board. `--self-test` breaks each rule on purpose.

The first window has no sidebar yet: its root is `desk`, and `first()` in `../other-boards` draws it.

`../walk-check` plays the walks of the pages 8: each step names a board, words that must stand there and the thing that is clicked. One step is one click, with at most one move. It fails when a button or a board is gone, when a move stands on a click that does not cause it, when the next board is not what the click opens (`CAUSES` and `LEADS` in the script), when a step does not fit the state machines `sm-setup` and `sm-add`, and when no walk reaches a board. What stopped a walk, and its fix, stands in `found`. `../screen-boards --check` refuses a word of the owner on these pages, except on the two boards that compare.

Never edit a `Tech*` board by hand: `../model-boards` writes them, and `../model-boards --check` fails when one differs from the model. Its `BOARDS` list holds the boards and the question each one answers. A table that is too tall goes on in a board named `<name>2`.

## Files

- `plan.json`: the pages, the rows and the order of the boards. Edit this one.
- `canvas.json`: the index, written by `../layout`. Never edit it by hand. `../layout --check` fails when it differs from the plan.
- `walks.json`: the walks of the pages 8. A later UI test can take the steps as they are.
- `<Board>Light.dc.html` and `<Board>Dark.dc.html`: a board in the row Screens. Only app screens come in two themes.
- `<Board>.dc.html`: every other board, States included. One light file, no theme in the name. The colour boards print both values, so nothing is lost.

`../sync --check` fails on a second theme outside Screens, on a Screens board without its pair, and on a board that is missing from `plan.json`.

Check and render. `canvas-render` is a tool of the maintainers and not in this repo. Run it from the folder that holds it, with `MH` as the path of this repo. Rendering is off-screen:

```bash
tools/canvas-render/canvas-check $MH/app/docs/design/canvas
tools/canvas-render/canvas-render $MH/app/docs/design/canvas --out /tmp/mini-host-canvas --only JobsLight,JobsDark
```

`../measure-boards` opens every board off screen and fails on text with a contrast under 4.5 to 1, text out of its card or under a hint, and a window with other spacing than the rules. Run it after a change of the frame or the colours.

## Agent without the Artifact tool (for example Antigravity)

1. Edit this folder on a branch.
2. Add a dated line to [PENDING.md](PENDING.md): what changed and which boards.
3. Never edit the canvas.

## Next Claude session that touches the design

1. Read [PENDING.md](PENDING.md) first.
2. Read the live canvas.
3. Publish the boards named in PENDING.md.
4. Remove those lines in the same PR.

If a board changed in both places, keep both versions side by side on the canvas and ask the owner which one stays.
