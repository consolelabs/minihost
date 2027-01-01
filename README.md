<p align="center">
  <img src="app/docs/design/logo.svg" width="88" height="88" alt="Logo of Mini Host: a Mac mini with a green light">
</p>

<h1 align="center">Mini Host</h1>

<p align="center">See and look after the machines and services at home: a macOS app and a command line tool.</p>

<p align="center"><a href="https://github.com/consolelabs/minihost/releases/latest"><b>Download</b></a> for a Mac with Apple silicon and macOS 14 or later</p>

![Network in Mini Host: a map with the internet, the router, a Mac mini, a NAS and a laptop. The service Photos is picked, and a panel shows what it needs and what uses it](docs/images/home-map.png)

<p align="center"><sub>Real pictures of the app. The home is the one of Noa, who is made up.</sub></p>

## Install

With Homebrew it is one line. Or take the dmg from the [release page](https://github.com/consolelabs/minihost/releases/latest).

```sh
brew install --cask consolelabs/tap/mini-host
```

Update, first start and Full Disk Access: [docs/product/INSTALL.md](docs/product/INSTALL.md).

## Why

A Mac mini at home starts with one job. Later it runs your photos, backups, web addresses and AI helpers, and nobody remembers what needs what.

- **One picture.** Machines, services, jobs and backups stand in one app.
- **It says what it does not know.** A guess is called a guess, and what was not read says "Not read".
- **Looking changes nothing.** You read the plan before any of its steps run.

## What it does

### See your home

- **Overview:** what needs you, your machines, and what works the hardest now.
- **Apps:** each app that runs, with its processor, memory, port and folder, and whether other devices can reach it.
- **Map:** your machines and the services on them. Pick one and press "If this stops" to see what stops with it.
- **Menu bar:** one line about your home, such as "27 of 30 jobs are fine, 1 is being fixed", and the number of things that need a look. You can turn the number off.
- **Devices at home:** what is on each Wi-Fi point, and which devices have no name yet. This needs a script of your own that asks your router. None comes with Mini Host.

![Overview in Mini Host: four things need a look, then four machines with their processor, memory and disk, and the apps that work the hardest](docs/images/overview.png)

### Look after jobs

Each job shows how its last run went, with the logo of what it runs. A job that Mini Host does not know gets a gray sign, and you can choose a logo yourself.

When a job fails, the menu bar and its page say three things:

- **What it means:** "The disk is full" in place of "exit 1". It is a guess from the end of the log, and it is called a guess.
- **Who is on it:** an agent or a script can write that with `minihost follow`. A good run takes the note away.
- **How to fix it:** a button to the right place in System Settings, a command to copy, or a ready question for your agent.

![Jobs in Mini Host: the runs of the whole day in one chart, then each job with its own day, one of them failed](docs/images/jobs.png)

### Change this Mac

- **Plan first:** you write in one file how your Mac should be. Mini Host lists the steps to get there, and runs them only after you confirm.
- **Undo:** when a step fails, Mini Host takes back the steps before it. A change that was cut off waits for "Rollback Latest". Some steps have no undo, and the plan marks them. A change that ended well has no undo button.
- **Set up another Mac:** save one file without passwords and open it on the new Mac. It shows each step and compares both Macs. The last step, running it on a real Mac, is not opened yet. Today that works only in a virtual Mac.

### Let an AI agent read this home

Connect Claude Code or another agent that speaks MCP, or copy the facts as text into any chat. Switches say what it may read: machines, jobs, logs, services, backups, devices. Logs and devices are off at the start. If you allow it, an agent can also prepare a change. It cannot run one. [More about agents](docs/dev/README.md#let-an-ai-agent-look)

## How it works

```text
  you --> Mini Host.app --> minihost (command line tool)
                               |
                               +-- reads ----> this Mac, your network, your other machines
                               +-- compares -> your settings file, minihost.toml
                               +-- changes --> this Mac, only after you confirm the plan
```

The app asks the command line tool, so both tell you the same. [Noa's settings](examples/noa/README.md) are a folder to copy as a start.

## What it reads, and what it never does

It reads the jobs, programs, disks, open ports, backups and updates of this Mac, and which devices your home network names. Other machines only when you add them. What it read stays on this Mac.

- It never changes your Mac before you confirm the steps. Without a settings file it only looks and changes nothing.
- It never sends anything to Console Labs. No account, no statistics, no updater.
- It never asks for your password, and never shows the environment of a job, where passwords often stand.

By itself it contacts: `1.1.1.1` of Cloudflare, to see if the internet is there; the devices and the router of your home; Tailscale and Homebrew, if you use them; the services on this Mac; and the machines that your settings name. Only when you ask: Apple, `api.github.com` and the npm registry.

If you connect an AI agent, what it reads goes to the provider of that agent: names of machines, jobs, services and backups. Logs and the devices at home are off until you switch them on. All of it: [PRIVACY.md](PRIVACY.md).

## Remove it

`brew uninstall --cask mini-host` takes the app away and keeps your settings. With `--zap` they go to the Trash too. Do your jobs start through Mini Host? Read [docs/product/INSTALL.md](docs/product/INSTALL.md#remove) first.

## For developers

You need Go 1.26 or later, and Swift 5.10 or later for the app.

```sh
go test ./...
cd app && swift test
```

| To learn about | Read |
|---|---|
| How to help | [CONTRIBUTING.md](CONTRIBUTING.md) |
| Layout, tests, agents, all design documents | [docs/dev/README.md](docs/dev/README.md) |
| Each command and its flags | [docs/design/CLI-DESIGN.md](docs/design/CLI-DESIGN.md) |
| How the parts fit together | [docs/SYSTEM-DESIGN.md](docs/SYSTEM-DESIGN.md) |

No facts of a real home go into this code. Samples use the home of Noa.

## Status and limits

- Steps that need admin rights go through a separate helper, `estate-root`, which is not part of this code.
- Found a security problem? Tell us in private: [SECURITY.md](SECURITY.md).

## License

[AGPL-3.0](LICENSE). The name, the logo and Neko are not part of it: [TRADEMARKS.md](TRADEMARKS.md). Works of others keep their own licenses: [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

Made by Console Labs, [console.so](https://console.so).
