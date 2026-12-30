# Other machines in Mini Host

Status: the command line tool has the part for another Mac and for Linux: `minihost add` and `minihost added`, in `internal/addmachine`. The sheet Add Machine of the app shows the command and checks it. The NAS and Docker are drawn only. The Mac script was tried on a real SSH server of one Mac. The Linux script was tried only with made-up programs, and nothing here ran on a real Linux machine or NAS. The documents of each maker were read on 2026-12-23.

"It only looks" is true by the key itself: over SSH the key can run one reading script and nothing else. A NAS gets a reader that may only read.

Every kind of machine uses the same words and the same cards. A row in Jobs is a name, a machine and a state. What a maker does not document is shown as Not readable, with the reason.

- Boards: the pages `8 For someone else: other machines` and `8 For someone else: machines, every day` of the [canvas](canvas/README.md)
- The sheet Add a machine: `sm-add`, section 13 of [STATE-MACHINES.md](../../../docs/design/STATE-MACHINES.md)
- After Add a machine follows `sm-node`, section 11 of the same file: up, asleep, old, refused

## What each kind can give

| Kind | Jobs | Disks | It needs | Rights |
|---|---|---|---|---|
| Docker on this Mac | Containers: state, restarts, last exit | With the Mac | Docker Desktop, OrbStack or Colima has to run | The same yes as for own jobs |
| Another Mac | launchd, cron | Space | An SSH key that can run one script | Only look. Later also start and stop own jobs, with a second key |
| Linux, at home or in the cloud | systemd services and timers, cron lines. No containers: the script does not ask Docker | Space. Health only with more rights | An SSH key that can run one script | Only look. Later also start and stop, with a second key |
| Synology | Not readable | Volumes, state and health of each disk, temperature | SNMP version 3 with a reader of its own | Only look |
| TrueNAS | Replication, cloud sync, rsync. Cron lines without a result | Pools: space, health, warnings. Alerts | An API key of a user that may only read | Only look |
| Unraid 7.2 or newer | Its containers | Array: space, state and temperature of each disk | An API key with the role VIEWER | Only look |
| Everything else that answers | Nothing | Nothing | Nothing | Up or down |

Synology is the first NAS to build.

No place yet: Windows, Kubernetes, Proxmox guests. They can be watched for up or down. To ask for more: Add a machine, then Copy the request. The text goes to the clipboard and nowhere else, until there is a public place for it. It holds the kind and its version, no name and no address.

## Which word becomes which state

| Mini Host | launchd | cron | systemd service | systemd timer | Docker container | NAS |
|---|---|---|---|---|---|---|
| Running | A process | Cannot be known | `ActiveState` active, `SubState` running | Its service runs | `running` | A task runs now |
| Healthy | Last exit 0 | Cannot be known | A one time service, inactive, `Result` success | Its service has `Result` success | `exited`, exit code 0, no restart rule | Synology status Normal (1). TrueNAS pool `healthy` |
| Failed | Last exit not 0, or a crash loop | Cannot be known | `ActiveState` failed, or a crash loop | Its service failed | See below | Synology Degrade (11) or Crashed (12), disk Crashed (5). TrueNAS pool not `healthy` |
| Never run | Loaded, counter 0 | Cannot be known | Never started since the boot | `LastTriggerUSec` is 0 | `created` | A task before its first run |
| Stopped | Says Not loaded | The line is gone, so the row goes too | inactive, and made to run all the time | inactive | Stopped by hand, or `paused` | A task that is turned off |
| Unknown | No readable answer | Always | The user may not ask | The user may not ask | No answer from Docker | The maker documents no way |

- Stopped is a new word, gray, and it does not count as a failure.
- Crash loop is the rule that launchd jobs have today: 5 new runs in 30 minutes. Machine 5 of STATE-MACHINES.md has the details. For Docker the number is `RestartCount`, for systemd `NRestarts`.
- cron keeps no result: `crontab -l` prints the lines, and output goes to mail or to the system log. So a cron row on Linux says when it starts next, and Unknown.
- On Linux the services from `/etc/systemd/system` are yours. The ones from `/usr/lib/systemd/system` came with the distribution, and stay hidden until one fails. That is the rule From other apps of the Mac.

### A container that failed, and one that somebody stopped

Docker has no field that says: stopped by hand. The restart rule tells it.

```text
container is exited
  |
  +-- out of memory ------------------------------> Failed
  +-- rule is always or unless-stopped -----------> Stopped   (Docker starts it again, except after a stop by hand)
  +-- rule is on-failure, and its tries are over -> Failed
  +-- exit code 0 --------------------------------> Healthy
  +-- exit code 137 or 143 (a stop signal) -------> Stopped
  +-- any other exit code ------------------------> Failed

container is restarting, or RestartCount grew by 5 in 30 minutes -> Failed, "Restarts all the time"
```

Docker looks at the restart rule only when a container was up for at least 10 seconds. A container that never got that far ends with its own exit code, and has to be tested on its own.

When Docker itself does not run, no container counts as failed. One line says so, and the rows show the last state in gray.

## How the sheet finds out the kind

It asks only what a machine tells everybody. The order and the ports have to be tested.

| Sign | Kind |
|---|---|
| The first line of the SSH answer. Its comment can name the system | Linux or a Mac |
| `SYNO.API.Info` answers | Synology |
| The API of TrueNAS or of Unraid answers | That NAS |
| Something answers, and it is none of these | Up or down |

Until a machine was asked, its row has a name and an address, no picture. The device comes with the next step.

## The key can only read

The person runs one command in Terminal. The sheet shows it, and the script can be opened before it goes there.

```text
minihost add noa@garage-box.local

  1. makes a key on this Mac             ~/.ssh/minihost_garage-box
  2. puts the script on the other one    ~/.minihost/look.sh
  3. adds one line there                 ~/.ssh/authorized_keys

     restrict,command="sh .minihost/look.sh" ssh-ed25519 AAAA... minihost
```

- `command=` makes sshd run the script, whatever the client asks for. `restrict` turns off a terminal, forwarding and `~/.ssh/rc`. sshd starts the command in the home folder, so the path is short.
- Terminal asks once for the password of that user. Mini Host never sees it.
- Mini Host connects with this key and no other one (`IdentitiesOnly`). Else ssh could take a key of the person, and that one is not held. Only the first connection, in Terminal, uses the usual keys, the agent or the password of the person. No connection reads `~/.ssh/config`.
- That first connection does all three steps at once, so ssh asks one time. The host key that the person accepts there is kept in a file of our own, and later reads take no other one.
- Each read, not only a check, asks for a harmless command that is not the script (`echo` with a random word). Only when the answer is still the one of the script, it is used. So a machine that ignores `command=` is found at once: our half of the key is deleted, and the app offers Only up or down. The check does not find a line that has `command=` and has lost `restrict`: such a key can also open a forwarding. Running the command again puts the whole line right.
- The same command repairs everything. It writes the script and the line again and never adds a second line with its key. It knows its line by the key. A line of the same form with another key stays, because it can belong to another Mac that reads this machine. After `add forget` and a new `add` the old line is such a line, so the command says that it is there.
- It does not write through a link: when `authorized_keys` or `~/.minihost` is one, it stops and changes nothing.
- "Also start and stop" comes later, as a second key with a command of its own. The first key never gets more.
- Cancel, Back and Only up or down delete the half of the key on this Mac. The script and its line stay there, and without the key they do nothing. A key that comes after Cancel, because the command ran late, belongs to no machine: the app deletes it at its next start. Set up again on a machine of the list keeps its key.
- The key has no passphrase. Whoever takes it from this Mac can read what the script reads, and nothing more.

### The script

The real ones are [look-mac.sh](../../../internal/addmachine/look-mac.sh) and [look-linux.sh](../../../internal/addmachine/look-linux.sh), and `minihost add script --kind mac` or `linux` prints them. Version 1 reads less than the draft: the system, memory, processors, disks, jobs, programs by name (never the words that they were started with) and open ports. Cron lines, log lines and the model of the device are not in it, because no answer of the tool has a place for them yet. The whole answer goes through `mask`, so a long name can become `***` too.

This is the draft for Linux. The board AddScript shows it.

```sh look.sh
#!/bin/sh
# Mini Host, look.sh, version 1. It only reads.
# The key of Mini Host can run this file and nothing else.
PATH=/usr/bin:/bin:/usr/sbin:/sbin
echo "look.sh 1 $(cksum < "$0")"
# What looks like a password becomes ***, before it leaves this machine.
mask() {
  w='[[:alnum:]_-]*(pass|pwd|secret|token|key|auth|credential)[[:alnum:]_-]*'
  v="(\"[^\"]*\"|'[^']*'|[^[:space:]]+)"
  sed -E -e "s#://[^[:space:]]*@#://***@#g" \
    -e "s/(bearer|basic)[[:space:]]+$v/\1 ***/Ig" \
    -e "s/($w[\"']?[[:space:]]*[=:][[:space:]]*)$v/\1***/Ig" \
    -e "s/(--?$w[[:space:]]+)$v/\1***/Ig" \
    -e "s/([[:space:]](-u|--user)[[:space:]=]*[^[:space:]:]+:)$v/\1***/g" \
    -e "s/([[:space:]]-p)$v/\1***/g" -e "s/[[:alnum:]]{24,}/***/g"
}
echo "== machine"
cd /sys/class/dmi/id 2>/dev/null &&
  grep -s . chassis_type sys_vendor product_name product_family
tr -d '\0' 2>/dev/null </proc/device-tree/model
echo "== services and timers"
systemctl show '*.service' '*.timer' \
  -p Id,Type,ActiveState,SubState,Result,NRestarts,ExecMainStatus \
  -p FragmentPath,TriggeredBy,LastTriggerUSec,NextElapseUSecRealtime
echo "== last lines of what failed"
systemctl list-units --state=failed --plain --no-legend |
while read -r unit _; do
  echo "-- $unit"
  journalctl -u "$unit" -n 20 --no-pager </dev/null | mask
done
echo "== cron lines"; crontab -l | mask
echo "== disks"; df -kP
echo "== load"; cat /proc/loadavg /proc/meminfo /proc/uptime
echo "== end"
```

- It takes no words from outside: it does not look at `SSH_ORIGINAL_COMMAND`.
- The first line has its version and its checksum, the last one says that the answer is whole.
- It brings the last 20 log lines of what failed, so Open Log works for a failed service. For a healthy one the log is not read.
- It sends every line of `crontab -l` and those log lines, and both can hold a password. So `mask` puts `***` in place of what looks like one, on that machine, before the answer leaves it: a value behind a word such as password, token or key, a name and password in an address, what follows `Bearer`, and long rows of letters and digits. When `sed` fails, nothing of these lines is sent.
- Cron lines and log lines are not stored on this Mac: they stay in memory while the app runs, and the next read takes their place. The profile and the file of Save profile have none of them.

### Which device is drawn

The part `machine` of the answer has the case and the name of the model. `devices/kinds.mjs` turns them into a drawing and its word. A machine that was asked and gave no value has the outline "Not known", never a guess.

| Machine | What says it | When | Drawn |
|---|---|---|---|
| This Mac, another Mac | `sysctl -n hw.model` | This Mac at once, another one with the key | Mac mini, MacBook Air |
| Linux at home | `chassis_type` and the names of the model, or the device tree on a small board | With the key | Mini PC |
| A server in the cloud | `sys_vendor` names a provider that we know | With the key | VPS |
| Synology, TrueNAS | Their own API answers | At once, before the reader or the key is made | Storage box |
| Everything else, and a machine without a key | Nothing | | The outline |

- The light of the device is the state, and its word always stands beside it. Asleep and No answer are pale, without a light. While the app reads, the light has no colour.
- One machine stands in the first card of Overview, in place of the small sign. Its light is the state and the title is the word for it. Two machines stand in a band below that card. From the third machine on, the list of machines takes over.
- In Jobs a machine is its name in gray, without a picture.
- The row "Another machine?" stands at the end of Overview while there is one Mac. It goes for good after Not now, and after the second machine.

### When something is wrong with it

| What happened | How the app sees it | What the person sees | What works |
|---|---|---|---|
| The script is gone | The key works, the shell finds no file | The script on Garage box is gone. The last numbers stay, in gray | Set up again |
| The script was changed | Another checksum in the first line, or no first line | Somebody changed the script. Nothing is read with it | Set up again puts the right one back |
| The script is too old | A smaller version in the first line | A gray line: it still works, and what is missing | Set up again |
| The line in `authorized_keys` was removed | The key is refused | Garage box does not know the key any more. The last numbers stay, in gray | Set up again |
| The machine ignores `command=` | A command that is not the script runs | Mini Host threw its half of the key away. The line there has to be deleted, and the sheet names it | Only up or down |

The first, second and fourth put the machine into `refused` of `sm-node`, with one line on Needs You. The checksum finds a change that happened by accident or by hand. It is no proof against somebody who controls that machine: they can send any answer.

To take everything back: delete `~/.minihost` and the line `minihost` on the other machine. Mini Host cannot do that, because its key can only read. Without the key both do nothing.

## What the others need

- Docker on another machine: the group `docker` is as strong as root. The sheet never asks for it. The script does not ask Docker at all, so containers on another Linux machine are not shown.
- Synology: SNMP reads, and the reader is not an account of DSM. So the second factor of the person is not touched. The web API of DSM can sign in with a second factor and a device token, but no guide of Synology that we found describes volumes or tasks in it.
- TrueNAS: an API key does not ask for the second factor. Whoever has it can do what its user can do, so it belongs to a user that may only read. It works only over TLS.
- A secret for a NAS lies in the Keychain. The profile holds none.
- The app remembers the host key of every SSH machine. When it changes, the machine is Refused, and the person is asked.

## Not certain yet

- The script was checked by a shell for its form, and not run on Linux. Which lines a user without more rights gets from `journalctl` depends on the groups of that user.
- `mask` finds what looks like a password. One that looks like an ordinary word, in a place that nobody expects, goes through. It was tried with made up lines and GNU sed. The flag `I` of `sed` has to be tested on each system.
- SSH servers that are not OpenSSH, for example on small routers, may not know `restrict`. The check finds it.
- The manual of `systemctl` describes `--output=` for journal lines only, and says to use `show` for output that a program reads. So the plan is `systemctl show` with named properties, not `list-units --output=json`.
- The systemd page lists `NRestarts` and gives no text for it. When it goes back to 0 has to be tested.
- `smartctl` gives JSON and a clear exit status. Its manual has no line on the rights that it needs. We plan for an administrator.
- TrueNAS: the index of the 25.10 API has no method for SMART. Disk trouble comes from the alerts. REST is removed in version 26, so only the WebSocket API counts.
- The Synology page that says where SNMP is turned on could not be read without a browser. The words on the sheet need a check in DSM.
- The state of a TrueNAS cron line is not in its API.

## Sources

| About | Page |
|---|---|
| Container states, exit code, restarts | [Docker Engine API 1.47](https://docs.docker.com/reference/api/engine/version/v1.47/), [docker container ls](https://docs.docker.com/reference/cli/docker/container/ls/) |
| Restart rules, stop by hand, 10 seconds | [Start containers automatically](https://docs.docker.com/engine/containers/start-containers-automatically/) |
| Stop signals | [docker container stop](https://docs.docker.com/reference/cli/docker/container/stop/) |
| The group docker | [Post-installation steps](https://docs.docker.com/engine/install/linux-postinstall/) |
| Where the socket is | [Docker contexts](https://docs.docker.com/engine/manage-resources/contexts/), [OrbStack](https://docs.orbstack.dev/docker/), [Colima FAQ](https://github.com/abiosoft/colima/blob/main/docs/FAQ.md) |
| Services and timers | [systemctl](https://www.freedesktop.org/software/systemd/man/latest/systemctl.html), [the properties](https://www.freedesktop.org/software/systemd/man/latest/org.freedesktop.systemd1.html), [where unit files lie](https://www.freedesktop.org/software/systemd/man/latest/systemd.unit.html) |
| Who may read the journal | [journalctl](https://www.freedesktop.org/software/systemd/man/latest/journalctl.html) |
| cron | [crontab](https://man7.org/linux/man-pages/man1/crontab.1.html), [cron](https://man7.org/linux/man-pages/man8/cron.8.html) |
| Disk health | [smartctl](https://man.archlinux.org/man/smartctl.8.en) |
| SSH: the first line, a key for one command | [RFC 4253, 4.2](https://www.rfc-editor.org/rfc/rfc4253.txt), [sshd](https://man.openbsd.org/sshd.8) |
| Synology over SNMP | [SNMP MIB Guide](https://global.download.synology.com/download/Document/Software/DeveloperGuide/Firmware/DSM/All/enu/Synology_DiskStation_MIB_Guide.pdf) |
| Synology sign in, second factor, `SYNO.API.Info` | [DSM Login Web API Guide](https://global.download.synology.com/download/Document/Software/DeveloperGuide/Os/DSM/All/enu/DSM_Login_Web_API_Guide_enu.pdf) |
| TrueNAS API | [Index of 25.10](https://api.truenas.com/v25.10/jsonrpc.html), [pool.query](https://api.truenas.com/v25.10/api_methods_pool.query.html), [cronjob.query](https://api.truenas.com/v25.10/api_methods_cronjob.query.html), [replication.query](https://api.truenas.com/v25.10/api_methods_replication.query.html) |
| TrueNAS keys, end of REST | [Managing API Keys](https://www.truenas.com/docs/scale/25.10/scaletutorials/toptoolbar/managingapikeys/), [Deprecations](https://www.truenas.com/docs/scale/26/gettingstarted/deprecations/) |
| Unraid | [Using the API](https://docs.unraid.net/API/how-to-use-the-api/), [API keys and roles](https://docs.unraid.net/API/programmatic-api-key-management/) |

How two apps add a server, seen before drawing. Mobbin was not signed in, so these are their public guides:

- [Beszel](https://www.beszel.dev/guide/getting-started): one dialog, a command to copy, green means connected. Taken over: one command to copy, and the app sees by itself if it worked. Not taken over: a program that runs on the other machine all the time.
- [Portainer](https://docs.portainer.io/admin/environments/add/docker/agent): the person picks the type first, then gets a command, then types name and address. Turned around here: the address comes first, and the app finds the type.
