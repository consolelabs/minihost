# The eight kinds: attributes, rights, sources, ways through a trouble

Where each kind stands in the app, the stories and the journey are in [PLACES.md](PLACES.md), and only there. This file says for each kind what is read, from where, with which right, and how old it may be. There is no board for a kind: each one stands in the page where the person meets it.

The facts come from reading and from tries on a Mac. The app has it in part. What it leaves out stands in [PENDING.md](../canvas/PENDING.md).

## How sure a fact is

| Mark | Meaning |
|---|---|
| [measured] | Tried on a Mac with macOS 27.3 |
| [D], [doc] | Read in an official page or a man page |
| [src] | Read in source code |
| [S], [3p] | Seen only in a search result or on a page of somebody else. Not confirmed |
| [M], [bg] | Known from before, not looked up. Not confirmed |
| [open] | Nobody looked at it. Somebody has to look it up or try it first |

What was measured:

- `netstat` returns nothing without root. So it cannot show the ports of all users.
- `lsof` shows the ports of the own user only. A port of another user or of the system has no name without a yes for the administrator.
- `ioreg` gives the GPU time of each program. The keys are not documented by Apple and can change [S].

A NAS, an NVIDIA card and a UPS were not tried. Everything about them was only read.

## Rules for every kind

- **Shown by** is the one way to show the attribute: on the map, in a row, in the side panel and in a report.
- **Oldest** says how old a value may be before the drawing gets paler and loses its level, and the row says "Seen ... ago". The times are our choice, they are not measured.
- **Right** is what the person has to give. "None" means that the app can read it as a normal user.
- A value that nobody read is not drawn. A value that is a guess has a broken line and the word "about" or "a guess". A thing that is not known yet is a pale plain box, the same for every kind.
- A kind that is not found is not there at all: no empty card, no gray icon.
- Asleep or off means a gray dot and the word. The drawing stays as it is. Paler means old, never off.
- Three steps for each kind. **See**: it is found. **Watch**: it says when something is wrong. **Change**: only one thing at a time, and only after a yes.

## 1. Router and Wi-Fi points

Question: Is the slow network my fault?

### How it is shown

| Attribute | Shown by | Read from | Right | Oldest |
|---|---|---|---|---|
| What it is | A round router, a smaller round Wi-Fi point | The router says it itself on the network, UPnP [S] | Local Network, macOS asks | 1 day |
| How strong the signal is | Signal bars in the row of the point, its dot gets amber | The account of the router. UniFi has an official way [3p], another brand can have none [bg] | Account of the router | 5 minutes |
| How many devices use it | A number under the point and in its row | The list of devices in the router [3p] | Account of the router | 5 minutes |
| How fast the line is | The number in its row, in Mbps | The router. Speed per point is not confirmed [open] | Account of the router | 5 minutes |

A scan without the account finds devices, but it does not know which point they use. Then the machines hang on the router with a broken line, and the points are not there.

### What the app may do

| See | Watch | Change, after a yes |
|---|---|---|
| Router, points, and how many devices | A point gets weak, the internet is gone | Restart one Wi-Fi point [open] |

## 2. The way in from outside

Question: Where can a stranger come in?

### How it is shown

| Attribute | Shown by | Read from | Right | Oldest |
|---|---|---|---|---|
| Which site is open | A row on Network, under Ways in from the internet | The settings of the proxy, `config.yml` of the tunnel [S] | Read that file | 1 hour |
| How long the certificate lasts | A ring that empties | The certificate of the site itself [M] | None | 1 day |
| Which way it takes | The lit cable from the internet to the icon | Port rules by UPnP [S]. Rules made by hand need the router | None, or the account of the router | 1 hour |
| Does it really open | Solid when tried from outside, broken when a guess | A try from outside. Nothing inside can prove it | You turn it on | 1 day |

A tunnel that is managed on the pages of Cloudflare keeps its sites there. The app needs a token to read them [M].

### What the app may do

| See | Watch | Change, after a yes |
|---|---|---|
| Every site and port that the internet may reach | A certificate runs out, a new port opens | Close one way in [open] |

## 3. Backups

Question: What is left when this machine is gone?

### How it is shown

| Attribute | Shown by | Read from | Right | Oldest |
|---|---|---|---|---|
| How many copies, and where | Three columns: on itself, at home, far away | `restic snapshots`, Time Machine, the jobs of the NAS [S] | Key of the backup, or administrator | 1 day |
| How old a copy is | Its age in words with a dot, amber when it is too old | The time of the last good copy | The same | 1 day |
| Did somebody open it again | The word "tested" | The last test that you ran with the app [open] | You press Test | 90 days |
| Which copy is missing | The word "None" with an empty dot | Counted: three copies are wanted | None | 1 day |

The time of the last Time Machine backup needs root and Full Disk Access [D]. A general sign "the backup worked" does not exist: each tool says it in its own way.

### What the app may do

| See | Watch | Change, after a yes |
|---|---|---|
| Copies of every machine, with their age | A copy is too old or missing | Run a backup job now |

## 4. Virtual machines

Question: Which machines live inside this one?

### How it is shown

| Attribute | Shown by | Read from | Right | Oldest |
|---|---|---|---|---|
| Which is inside which | The side panel of the real machine lists them | Proxmox [D]. OrbStack with `orb list` [bg]. UTM [open] | View-only token, or the own user | 5 minutes |
| How much memory it takes | Its part of one memory bar | The manager of the virtual machines [S] | The same | 5 minutes |
| Is there room left | The free part of that bar | Memory of the real machine, minus all of them | None | 5 minutes |
| Does it run | A word in its line: runs, asleep | The manager of the virtual machines [S] | The same | 1 minute |

Proxmox leaves out what the token may not see, and does not say so [S]. The board then says "at least".

### What the app may do

| See | Watch | Change, after a yes |
|---|---|---|
| Virtual machines, their memory, and the room left | Memory is full, one stopped | Start, stop or save one [open] |

## 5. Updates

Question: What should I update today?

### How it is shown

| Attribute | Shown by | Read from | Right | Oldest |
|---|---|---|---|---|
| Which one has a new version | Its icon in one of three groups on Setup | Homebrew, Docker, macOS [open] | None, or the Docker socket | 1 day |
| How risky it is | The group: safe now, read first, needs a restart | The version number. A guess until you read the notes [open] | None | 1 day |
| How long it waits | Days in its row | The date of the new version [open] | None | 1 day |
| Does it close a hole | "Closes a security hole" in its row | Public lists of security holes [open] | None | 1 day |

Nobody looked at updates yet. All of it is open. The group is always a guess from the version number, and the board says so.

### What the app may do

| See | Watch | Change, after a yes |
|---|---|---|
| New versions in three groups | One closes a security hole | Update one, with a way back [open] |

## 6. Smart home

Question: In which room does something not answer?

### How it is shown

| Attribute | Shown by | Read from | Right | Oldest |
|---|---|---|---|---|
| In which room it is | The side panel of the hub, a line for each room | Home Assistant [open] | Token of the hub | 1 day |
| Does it answer | The dot of its room and a number | The hub [open] | Token of the hub | 5 minutes |
| Is its battery low | "1 battery low" in the line of its room | The hub [open] | Token of the hub | 1 day |
| Does the hub live | The dot and the word of the hub | It answers on its port | Local Network, macOS asks | 1 minute |

Nobody looked at the hub yet. A token of Home Assistant may be able to change things too [M]: the app must say this before it asks for one.

### What the app may do

| See | Watch | Change, after a yes |
|---|---|---|
| Things by room, and the hub | Something is silent, a battery is low | Nothing. Lights stay with Home Assistant |

## 7. Power and battery

Question: How long do we last without power?

### How it is shown

| Attribute | Shown by | Read from | Right | Oldest |
|---|---|---|---|---|
| How full it is | The bar on the screen of the UPS | `pmset -g batt` on the Mac [D], NUT `upsc` [M] | None | 1 minute |
| How long it lasts | Minutes on the screen of the UPS, and in its row | The battery says it itself. It is a guess of the battery | None | 1 minute |
| Which machine takes much | Watts in its row, or "Not measured" | A smart plug, or the battery for the sum. A Mac cannot read it [bg] | Token of the plug | 5 minutes |
| Which one goes off first | The order in the side panel. In a power cut also under each machine | You set the order | None | No limit |

### What the app may do

| See | Watch | Change, after a yes |
|---|---|---|
| Level, minutes, and who hangs on it | The power is out | Turn machines off in your order, you switch it on before |

## 8. Rented servers

Question: Does it live, and what does it cost?

### How it is shown

| Attribute | Shown by | Read from | Right | Oldest |
|---|---|---|---|---|
| How far away it is | It stands far left on the map. The time in its row | The time of an answer from your home | None | 5 minutes |
| Does it live | A dot with a word under its name | It answers, asked from your home | None | 1 minute |
| What it costs | The price in its row | You write it. An account of the provider is [open] | None | No limit |
| Is its disk full | The number in its side panel | One script that only reads, over SSH [M] | One key for one command | 1 hour |

A server that does not answer can be off, or the way to it can be broken. From one place nobody can tell. The app says "No answer", never "Off".

### What the app may do

| See | Watch | Change, after a yes |
|---|---|---|
| Server, distance, cost, disk | No answer for 10 minutes, disk nearly full | Restart it at the provider [open] |

## The way through a trouble

| Kind | Where it is said | What you see | What you press | Done when |
|---|---|---|---|---|
| Router and Wi-Fi points | Needs You, and Network | One bar left at Upstairs, its dot is amber | Show a Better Place | The bars are back |
| The way in from outside | Needs You, 14 days before | The ring of the certificate gets empty and amber | Show How to Fix | The ring is full |
| Backups | Machines, Backups | A card above the table, an amber age | Set Up a Backup, or Get Files Back | A new copy with a new time |
| Virtual machines | Machines, side panel | The memory bar has no free part, the one that takes too much is amber | Show How to Make Room. Let one sleep is [open] | There is room again |
| Updates | Setup, group Read first | "Closes a security hole" in the row | Read, then update | The row stands under Updated lately |
| Smart home | Needs You, and the panel of the hub | The room with silent things has an amber dot | See what both hang on | Every room answers again |
| Power and battery | A message at once, and Home | The minutes on the screen of the UPS, the machines in their order | Turn off the next one now, or wait for the order | The power is back, machines start |
| Rented servers | A message after 10 minutes | Its dot is gray, "No answer" | Try again from another place | It answers, the dot is green |

## What no board may promise

- A number of blocked connections on a Mac: it needs root or Little Snitch [bg].
- "Safe" for a port: the app knows who can reach it by its address, not if the router lets it in.
- GPU memory of one program on a Mac. Only the time can be read [S].
- "Nothing else stops": the app says "Nothing else that Mini Host knows".
- The traffic of the internet alone, without a router that counts it. The network card counts home and internet together [bg].
