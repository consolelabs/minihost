# Mini Host against Apple's design guideline

The owner's choice, 30 December 2026: the native look. The window has the sidebar, the toolbar and the Settings window of macOS, see "The page" in [BRAND.md](../BRAND.md#the-page). The choice of 22 December, to keep the older look, is over. The coloured tiles went with the page All groups. What stands below is the app of 22 December.

What Apple asks, what the app does today, and what to do. Guideline text fetched on 2026-12-22; the page name is in the second column. App lines are in `Sources/MiniHostApp/` as it was on that day. The proof was a prototype, which was removed (see [README.md](README.md)), the new values are in [tokens-native.json](tokens-native.json), and every contrast number is in [CONTRAST.md](contrast/CONTRAST.md).

Verdicts: `ok` follows Apple, `change` has one clear fix, `choose` needs the owner because it touches something they locked or a limit only they can set, `settled` is a choice that is made.

PR 7004 merged after that commit and is not in this audit. The pictures of the app today do show it. It adds run history, Hand to Agent and a confirm step on every Run. The prototype asks before every Run too, with a `.confirmationDialog`; it does not have the other two.

## The short version

- The look is close to Apple's. The build is not: every control is a drawing, so macOS cannot help with the keyboard, VoiceOver, accent colour, contrast or Liquid Glass.
- Most fixes come free from five system parts: `NavigationSplitView`, `Table`, `.toolbar`, `.inspector`, `.searchable`.
- 83 fixed colour values become 20. The four state colours stay fixed, because Apple's own green, orange and red are too light for small text on white.
- Two things Apple's defaults would make worse, both fixed in the new tokens: help text in `secondary` is 3.95 on white, under Apple's own 4.5; and a Running pill in the accent colour looks failed when the user picks red.

## Still worth doing in today's look, with no visible change

- Return and Escape work in every sheet.
- In the Rollback sheet, Cancel is the default, so Return never starts a rollback.
- Rows, map nodes and buttons can be reached with Tab and the arrow keys. The system focus ring shows only then.
- VoiceOver labels with the job name, such as "Run Office" and "Log, Office".
- VoiceOver: titles are headings, a pill reads as one item, the notice reads first, and the map has one sentence and one label per node.
- Refresh is Command-R in the window too. Today the menu bar item has it.
- Command-F goes to the filter, next to Command-K. Command-1 to 6 open the sections.
- The window title is the section name. The drawn title bar does not show it; Mission Control and VoiceOver do.

## What the first look said, checked

| Claim | Result |
|---|---|
| Sizes 12.5, 11.5, 10.5, 14.5, 16, some under 10 | True. Also 14. Under 10 are 7 places: one sort arrow and six on the Topology map |
| About 40 fixed colours | 37 names, 68 values, plus 12 tile gradient stops and 3 logo colours: 83 |
| No split view, list, table, toolbar, inspector | True. No search field, menu commands or context menu either |
| One accessibility label | True: the menu bar icon, `MiniHostApp.swift:166` |
| Status text at the bottom of the sidebar | True: `MainWindowView.swift:113` |

New here: the main button fails contrast in dark, the selected row is not keyboard reachable, Escape and Return do nothing in the sheets, the window has no menu bar, and the app icon shows an Apple product.

## Type

| Topic | Apple asks (page) | App today | Verdict | Fix |
|---|---|---|---|---|
| Sizes | Built-in styles: 26, 22, 17, 15, 13, 12, 11, 10 (typography) | 12.5, 11.5, 10.5, 14.5, 16, 14 across every view, for example `OverviewView.swift:32`, `NeedsYouView.swift:23` | change | Text styles by name, see `type` in the tokens |
| Smallest text | 10 pt on macOS (typography) | 8, 8.3, 8.8, 9, 9.2 on the map: `TopologyView.swift:99,156,160,162,191,192`; 8 pt arrow at `JobsView.swift:148` | change | `caption` (10) and wider map boxes; the Table draws its own arrow |
| Font and weight | System font, no light weights (typography) | SF Pro and SF Mono, regular to bold | ok | Keep |
| Changing numbers | Steady alignment (layout) | `monospacedDigit` on counts and times | ok | Keep |

## Colour

| Topic | Apple asks (page) | App today | Verdict | Fix |
|---|---|---|---|---|
| System colours | Avoid hard-coded values (color, dark-mode) | All in `Theme.swift:29-83` | change | Semantic colour by role; fixed only for state words, log box and logo |
| Accent colour | Follow the user's choice (color) | Fixed blue, `Theme.swift:45` | change | `Color.accentColor` and `.borderedProminent` |
| One meaning per colour | Same colour, same meaning (color) | Blue is the button, the selection, Running and the tailnet line: `Theme.swift:99`, `TopologyView.swift:117` | change | Running gets its own fixed blue, the tailnet line uses system blue, the accent is only for controls |
| Not colour alone | Add a word or shape (color) | Pills always have a word | ok | Keep |
| Map marks | Add a word or shape (color) | A healthy and an active node differ only by the colour of the dot, `TopologyView.swift:158`; healthy, tailnet and plain lines differ only by colour, `:117-128` | change | State word in the node, line kind in the legend and in the VoiceOver label |

## Spacing and corners

| Topic | Apple asks (page) | App today | Verdict | Fix |
|---|---|---|---|---|
| Corners | Match the container (toolbars) | Eight radii between 2 and 10, set by hand | change | System controls bring their own; 10 stays for the attention card and log box |
| Spacing | Standard margins and guides (layout) | More than 20 different steps, for example 2.5, 6.5, 7.5 | change | `Form`, `Table` and `List` bring theirs; 20 stays for the page edge |
| Grouping | Group related items (layout) | Titled groups on every page | ok | Keep, as `Form` sections |

## Sidebar

| Topic | Apple asks (page) | App today | Verdict | Fix |
|---|---|---|---|---|
| Structure | Split view with a system sidebar (sidebars, split-views) | `HStack` with a fixed 220 pt column, `MainWindowView.swift:10-13` | change | `NavigationSplitView` and `List(selection:)`; it can be resized and hidden |
| Material | Navigation floats on Liquid Glass (materials) | Flat colour at 90% over a solid window, `MainWindowView.swift:13,23` | change | The system draws it |
| Icon colour | Icons show the accent colour; fixed colour only with a meaning, sparingly (sidebars) | Six gradient tiles, one per section, `MainWindowView.swift:87` | settled | Choice 1: the tiles stay |
| Bottom of the sidebar | No critical information there (sidebars) | Check count and time, `MainWindowView.swift:113-123` | settled | Choice 2: under the title |
| Section names and count | Short labels, familiar symbols (sidebars) | Six short names with SF Symbols and a count | ok | Keep, count with `.badge` |

## Toolbar

| Topic | Apple asks (page) | App today | Verdict | Fix |
|---|---|---|---|---|
| Toolbar | Use the system toolbar (toolbars) | Drawn 50 pt row under an empty title bar, `MainWindowView.swift:140-183` | change | `.toolbar`, `.navigationTitle`, `.navigationSubtitle` |
| Window title | Not the app name (toolbars) | `Window("Mini Host")`, `MiniHostApp.swift:170` | change | The section name |
| Refresh | Symbol, and also a menu command (toolbars) | Text button, no window menu, `MainWindowView.swift:172` | change | Symbol with a tooltip and Command-R |
| Search | Trailing edge (toolbars) | Drawn field in the page, `JobsView.swift:75-96` | change | `.searchable` |

## Table

| Topic | Apple asks (page) | App today | Verdict | Fix |
|---|---|---|---|---|
| Groups | Outline view for levels (lists-and-tables) | Drawn rows and group headers, `JobsView.swift:42-52,156` | change | `Table` with `DisclosureTableRow`: group and job rows share the columns, as approved |
| Column width | Let people resize (lists-and-tables) | Fixed 78, 66, 112 pt, `JobsView.swift:129-131` | change | `Table` columns |
| Sorting | Click a heading, click again to turn it round (lists-and-tables) | Works, `JobsView.swift:140` | ok | Keep, through `sortOrder` |
| Heading words | Title-style capitals (lists-and-tables) | `JOB`, `STATUS`, `TYPE`, `JobsView.swift:128` | change | Job, Status, Type |
| Density | Comfortable density, few levels (designing-for-macos) | One 34 pt line per job | ok | Keep one line per job |

## Inspector

| Topic | Apple asks (page) | App today | Verdict | Fix |
|---|---|---|---|---|
| Detail pane | Follows the selection, can be hidden (panels, split-views) | Fixed 312 pt on Jobs, `JobsView.swift:62`; a 248 pt card on Topology, `TopologyView.swift:85` | change | `.inspector` on both, 270 to 420 pt, with a toolbar button |
| Content | Details of the selected item (panels) | State, facts, log, identifier | ok | Same content in a `Form` |

## Buttons

| Topic | Apple asks (page) | App today | Verdict | Fix |
|---|---|---|---|---|
| Button style | System styles, so states come free (buttons) | Drawn on `.plain`, no pressed or focus look, `Theme.swift:281-297`, `JobsView.swift:260` | change | `.bordered`, one `.borderedProminent` per view |
| Size | At least 20 by 20 pt (accessibility) | Row buttons are about 17 pt high, `JobsView.swift:262-265` | change | `.controlSize(.small)`, 20 pt in the pictures |
| Words | Verb first (buttons) | Open Log, Run Again, Review | ok | Keep; title-style capitals, so Run Parent |

## Sheets

| Topic | Apple asks (page) | App today | Verdict | Fix |
|---|---|---|---|---|
| Kind | One sheet at a time, always with Cancel (sheets) | `.sheet` with Cancel, `MainWindowView.swift:24-53` | ok | Keep for the plan steps |
| Default and cancel | Return and Escape work (keyboards, buttons) | Neither is set, `SetupView.swift:284-291,393-400` | change | `.defaultAction` and `.cancelAction` |
| Rollback | No primary look on a destructive button (buttons) | Rollback is the blue one, `SetupView.swift:394` | change | Destructive role, Cancel is the default |
| Short question | Consider an alert (sheets) | A 480 pt sheet to run a parent job, `JobsView.swift:386` | change | `.confirmationDialog` |

## Menu bar extra and menus

| Topic | Apple asks (page) | App today | Verdict | Fix |
|---|---|---|---|---|
| Menu, not a popover | A menu on click (the-menu-bar) | `.menuBarExtraStyle(.menu)`, `MiniHostApp.swift:168` | ok | Keep |
| Icon | Black and clear, tinted by macOS (the-menu-bar) | Template image with a dot for a failure, `Theme.swift:301` | ok | Keep |
| Commands in the menu bar | Every command is there (designing-for-macos, toolbars) | The app is always an accessory, so its window has no menu bar, `MiniHostApp.swift:153` | change | Regular app while the window is open, accessory when it closes; View menu with the sections, Refresh, Show Details |

## App icon

| Topic | Apple asks (page) | App today | Verdict | Fix |
|---|---|---|---|---|
| Format | Layered Icon Composer file (app-icons) | One flat `AppIcon.icns`, `scripts/build.sh`. macOS cuts it into two layers by itself | change | `MiniHost.icon` with three layers: tile, body, light. Build with `actool`; keep the `.icns` for older systems |
| Variants | Default, dark, clear, tinted (app-icons) | One drawing | change | Come from the layers; check that the light stays readable when tinted |
| Subject | No replicas of Apple hardware (app-icons) | The logo is a Mac mini from the front, [logo-icon.svg](../logo-icon.svg) | settled | Choice 3 |

## Dark mode and contrast

| Topic | Apple asks (page) | App today | Verdict | Fix |
|---|---|---|---|---|
| Follow the system | No setting in the app (dark-mode) | Follows the system | ok | Keep |
| Text contrast | 4.5, better 7 for small text (dark-mode, accessibility) | All text pairs used in the window pass, lowest 4.6. `ink4` has 15 low pairs but is only used for lines and dots | ok | Keep; no low pair in the new state colours |
| Main button | 4.5 (dark-mode) | White on `#3B93FF` is 3.09 in dark, `Theme.swift:288` | change | `.borderedProminent` |
| Increase Contrast | A stronger set when it is on (accessibility) | Nothing changes, no code reads the setting | change | System colours change by themselves; state colours get two more values, all 7 or more |
| Help text | 4.5 (dark-mode) | `ink3` is 6.7 on white | change | `primary` at 75%: 6.6 light, 7.4 dark. Not `secondary`, which is 3.95 |

## Keyboard

| Topic | Apple asks (page) | App today | Verdict | Fix |
|---|---|---|---|---|
| Move without a mouse | Full Keyboard Access (keyboards) | Rows and map nodes use `onTapGesture`, so arrows and Tab cannot reach them: `JobsView.swift:223`, `TopologyView.swift:186` | change | `Table` and `List` bring arrows and type to select; map nodes become buttons |
| Standard shortcuts | Standard keys keep their job (keyboards) | Find is Command-K, `JobsView.swift:100`; no Command-F | change | Command-F for the filter, Command-1 to 6 for the sections, Command-Option-I for the details. Command-K can stay as a second key |

## VoiceOver

| Topic | Apple asks (page) | App today | Verdict | Fix |
|---|---|---|---|---|
| Labels | Every key element has one (voiceover) | One label in the whole app, `MiniHostApp.swift:166`. Each row says only "Log, Run" | change | Labels with the job name: "Run Office" |
| Headings and groups | Titles are headings, related parts read as one (voiceover) | None | change | Heading trait on titles, pills read as one item, the notice reads first |
| The map | Describe the picture (voiceover) | Lines are a silent `Canvas`, `TopologyView.swift:104` | change | One sentence for the map, one label per node. Routes has the same facts as a table |

## Window

| Topic | Apple asks (page) | App today | Verdict | Fix |
|---|---|---|---|---|
| Size | Sensible minimum, resizable, full screen (windows) | 1060 by 720, at least 920 by 620, `MiniHostApp.swift:172-175` | ok | Keep |
| Small windows | Side panes give way (sidebars, layout) | All three columns are fixed | change | Sidebar and inspector can hide |
| System version | Liquid Glass needs macOS 26 (materials) | Runs from macOS 14, `Package.swift:6`, `scripts/build.sh` | settled | Choice 4 |

## What the pictures showed

The prototype ran in a macOS 27.2.1 VM. Fixed in it after looking:

| Seen | Fixed |
|---|---|
| The sidebar did not mark the open section | The list now knows its selection |
| Old numbers: the amber line pushed the whole window up by 88 pt | Two lines at most. A text with free height makes a window grow past its size |
| Long system names cut off | Wider Job column, a 290 pt inspector |
| The keyboard started on the filter, so the selected row was grey | The table has the keyboard first |
| Pills hard to read on a selected row | They sit on the table's own background |
| Values in the inspector too light | Main text colour, not Apple's default secondary |
| Stripes on empty rows, a double box round the verdict, raw job name on Overview, grey counts | Lines, one dashed edge, the plain name, amber counts |

Still weak, for the real build:

- Log and Run Parent on the selected row: contrast 4.4 in light, 4.0 in dark. Give them white labels.
- White text on the selected row with an orange accent: 3.5. Both colours are Apple's.
- The count next to Network is not in the prototype.
- Topology has only the Routes tab here. The native look of the map is open.

## Choices for the owner

All settled on 22 December. The move itself: no, today's look stays.

| # | Question | Way A | Way B | The owner picked |
|---|---|---|---|---|
| 1 | Sidebar icons | Coloured tile per section, as locked. macOS never recolours them, and the colours carry no meaning | Plain symbols in the user's accent colour | A |
| 2 | Check count and time | Bottom of the sidebar, as locked. Gone when the sidebar is hidden or the window hangs off the screen | Under the window title: "62 jobs across 19 systems, checked 07:50" | B, on today's look |
| 3 | App icon subject | Keep the Mac mini drawing | A new drawing that is not the machine | A, while the app is private. B comes back before any public release |
| 4 | Oldest macOS | 26 and up, one look | Keep 14 with a second look for older systems | A, for a native build. None is planned, so the app stays on macOS 14 and up |

Not a choice, both ways are kept: the dashed amber outline, the status words, pills with colour and a word, one line per job, group rows on the job columns, the Routes tab, and the plain copy. Apple's guideline has nothing against them.

One thing changes with system selection: a selected row is filled with the accent colour, or grey when the window is not in front. A see-through pill is hard to read there, so on a selected row the pill sits on the table's own background and keeps its state colour.

## Fixed colours that remain

| Where | Names | Values |
|---|---|---|
| Today: `tokens.json` colours, tile gradients, logo | 46 | 83 |
| Native: Healthy, Waiting, Failed, Running, four looks each | 4 | 16 |
| Native: log box background | 1 | 1 |
| Native: logo | 3 | 3 |
| Native, total | 8 | 20 |

Keeping the coloured tiles (choice 1, way A) adds 12 values.

## What sync must change

Only for a native build.

1. Read `tokens-native.json`. Only `state`, `log.background` and `logo` have values to copy; the other roles are names.
2. Write a small Swift file with the four state colours in four looks (light, dark, and both with Increase Contrast), in place of the 36 lines it rewrites in `Theme.swift` now.
3. Drop `sections` and the check that Swift and JSON name the same sections.
4. Boards are HTML and cannot follow the system. For a role with a `system` name, take the value from `contrast/system-colors.json` and print "changes with macOS" next to it.
5. Print text styles by name. Sizes stay on the boards only.
6. Run `contrast/contrast.py --check` from `sync --check`, so a new state colour that is too light stops there.

## Order of the move

Only for a native build.

1. Tokens and text styles, no layout change.
2. Window frame: split view, toolbar, menus.
3. Jobs table and inspector.
4. Topology: Routes tab, inspector, then the map text sizes and labels.
5. Overview, Network, Setup, Needs You as `Form`; sheets.
6. Layered icon.
