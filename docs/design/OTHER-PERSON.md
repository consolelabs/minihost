# Mini Host for another person

Status: drawn, not in the app yet. No code follows this text. The owner said yes to the idea on 2026-12-22: look first, manage later.

- Boards: the pages `8 For someone else: ...` of the [canvas](../../app/docs/design/canvas/README.md)
- State machines: `sm-setup` and `sm-add`, sections 12 and 13 of [STATE-MACHINES.md](STATE-MACHINES.md)
- Walks: [walks.json](../../app/docs/design/canvas/walks.json), played by `walk-check`

## The first start, second version

One button, then Overview with real data. The owner saw the first version on 2026-12-22 and found it too long and too empty: a page with the result, a page with groups and a page with names stood before the first look at the Mac.

```text
open the app          press the button                a few seconds later
+--------------+      +-------------------------+     +-------------------------+
|   (device)   |      | Overview                |     | Overview                |
| one sentence | ---> | jobs: 6 of 14 read      | --> | 1 job needs a look      |
| one button   |      | disks: reading          |     | every part is there     |
+--------------+      +-------------------------+     +-------------------------+
  small window          the same window, large          nothing to confirm
```

| Question | Drawn |
|---|---|
| What is on the first window? | The drawn device of this Mac with its name, model and version of macOS, one sentence, "It only looks. Nothing on your Mac is changed.", one button. The app icon is small. Only the name, the model and the version are read before the click. What it reads stands behind one link |
| Can somebody look without own data? | A proposal: "Just looking? Show sample data". The same Overview with made up data, the words Sample data on every page, and Back to the start. Nothing is saved |
| Is there a wizard, as in Runnerpool? | No: Mini Host needs no account and no approval before it shows something, so one button leads to real data |
| What happens while it reads? | Every page is open at once. A part that is read shows its numbers, the others say Reading or Waiting. A failed job comes to the top as soon as it is known |
| Where does the state of the Mac stand? | In the first card of Overview: the drawn device, its light is the state, then the title in words, one line and the button. While it reads the light has no colour. With two machines both stand in a band below that card. With three the list takes over |
| Who says that more machines are possible? | One row at the end of Overview, "Another machine?", with Not now and Add a machine. It is gone after Not now, and after the second machine. Settings keeps the way |
| What if one part is late? | After 30 seconds the read ends. The part says Not read yet and is asked again every 5 minutes. Nobody presses Stop |
| Which name does a job have on the first day? | The end of its label: `com.noa.photos.import` is `photos.import` |
| Where do groups come from? | One gray line in Jobs says that the jobs fit into groups. Show puts them into the list without saving, then Keep or Back. Not now hides the line for good, Settings has Propose groups |
| Where is a name changed? | Rename on the card of a job opens a field in its row. The label stays |
| Where does a profile come in? | A double click on the file opens the same first window with one gray box. Later: Settings, Open profile |

Seen before drawing, public pages only, because Mobbin was not signed in:

- Things: a new person gets a sample project, "Meet Things", inside the normal window ([support page](https://culturedcode.com/things/support/articles/2803553/)). Taken over: the app itself is the first page, not an assistant.
- Raycast: the published flow has 12 screens and starts with Log in or Create Account ([Lazyweb](https://design.lazyweb.com/flow/raycast/onboarding), 5 of the 12 can be read without an account). Not taken over: the steps. We could not see the screens of CleanShot X, so nothing here is claimed about it.

## Three layers

```text
+------------------+   +---------------------------+   +-------------------+
| Core             |   | Parts                     |   | Profile           |
| on any Mac       |   | only when a service is    |   | one file for each |
|                  |   | found on this Mac         |   | person, written   |
| jobs, disks,     |   | Homebrew, Tailscale,      |   | by the app        |
| basic network,   |   | Caddy, Cloudflare, runner |   | names, groups,    |
| logs, problems   |   | hub, 1Password, router    |   | Macs, limits      |
+------------------+   +---------------------------+   +-------------------+
```

- Core: works without a file, an account or root. It is always there.
- Part: it shows when its service is found. When it is not there, nothing on a page says so. No page lists what is missing.
- Profile: what makes the app belong to one person. Nobody edits it by hand.

| Part | It is there when | What it adds |
|---|---|---|
| Homebrew | `brew` is on this Mac | Its services as a group |
| Docker | Docker Desktop, OrbStack or Colima is on this Mac | Its containers, as rows in Jobs |
| Tailscale | The app or the command is on this Mac | Devices, and their addresses |
| Caddy, Cloudflare | Their job runs on this Mac | The ways in from the internet, and All addresses |
| Runner hub | It answers on this Mac | Runners and their Macs |
| 1Password | Its server answers | A check that it can be read |
| Router | The person gives its address | Wi-Fi points and devices |

## The profile

`~/Library/Application Support/Mini Host/profile.json`, mode 0600. "Save profile" writes the same content to a file that ends in `.minihost`.

| In it | Not in it |
|---|---|
| A name and a group for each label | Passwords, keys, tokens |
| Which groups and jobs are hidden | Logs and results |
| Each machine, and its role | The jobs themselves |
| Limits, for example a disk at 80% | What the person allowed: a new Mac starts with only looking |
| Where a problem goes, without a secret in the address | Open at login: each Mac starts with it off |

## Decisions in the drawing

| Question | Drawn |
|---|---|
| Where does a problem go at the start? | Nowhere. The person copies the text |
| Other ways | A command of their own (it gets a file, exit 0 means taken), or a webhook. Each send is a click |
| A profile from somebody else | It can name a command or a webhook. The sheet that opens it shows this line, and it is off until the person turns it on |
| Start at login | Off, on every Mac, until the person turns it on in Settings. Setup says Not allowed until then |
| Hidden jobs | A hidden job comes back when it fails, and "Show" opens the list |
| Run Again before the yes | It is not there. A link leads to the question |
| The yes | Three kinds: start and stop own jobs, change when they run, change jobs of the whole Mac. The third is off |
| Where does it stand? | Setup has one list, "What Mini Host may do on this Mac": each right, how to take it back, given or not |
| Is the yes still true? | Each start, and each way back, looks for the yes in the profile and asks if a company manages the Mac. If not, it only looks, and says so |
| A password | macOS asks each time. The app never sees or keeps it. No root helper |
| To take a change back | It is a new change that puts the old file back. The CLI of today has no undo after a good apply, so this needs code |
| Another machine | One sheet for a Mac, a Linux machine and a NAS: first the address, then the app says what it can read there and what it needs. Over SSH one command puts a small script there, and the key can run that script and nothing else. So it only looks. The button is not there while sample data shows or the first read runs. Cancel deletes the key on this Mac. All of it: [OTHER-MACHINES.md](../../app/docs/design/OTHER-MACHINES.md) |
| A machine that sleeps | One choice for each machine: no answer is a problem, or it is normal. Only the first one makes silence a problem |
| A Mac of a company | It only looks, and the button to allow more is not there. The first Overview says so |
| Another language | The words stay English. Dates, numbers and percent follow the Mac |
| Remove | The jobs stay as they are, a changed time too. What cannot be removed has a name and a path, and after Leave it there the last page still says so. Start again after half a removal opens the first window, and it says what went and what is left |

## What a Mac needs today

Some parts call a script or read a file that the person has. `host-tools.toml` in the settings folder names them, and without a name the part says "not set up" and nothing else changes ([the config folder](CLI-DESIGN.md#the-config-folder)). The root helper is one of them: without it Mini Host changes nothing of root.

## Not decided

- Signing and updates: a stranger needs an app that Apple has checked.
- The license and a public repo.
- What the webhook sends as proof of who sent it.
- Where the text of Copy the request goes. Until there is a public place it is only on the clipboard.
- A Mac without administrator rights: the third kind of change can never work there.
