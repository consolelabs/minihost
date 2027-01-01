# Mini Host for more than one machine

Status: built. `minihost fleet status` reads this Mac, a Mac over SSH (`node status`, `fleetkey` and `fleet push`), a build Mac from the Runnerpool Hub, and asks Watchkeeper whether a host that is kept apart is up or down. Every page of the app and the menu bar know the nodes. The machines here belong to Noa, who is made up, see [SYSTEM-DESIGN.md](../SYSTEM-DESIGN.md): the Mini is the Mac with Mini Host, the Air a laptop, `build-mini` a Mac that only runs CI, and the work gateway a host that an isolation rule keeps apart. What was decided:

| Question | Decision |
|---|---|
| Where does a job row say its node? | In a column of its own |
| What is the app called? | Mini Host, as today |
| Which colour has a node that is asleep? | Gray |

One flat list of services, grouped by system as today. Each job row says which node it runs on. The card at the top of the sidebar picks All nodes or one node.

```text
                    minihost fleet status --json   (on the Mini, read-only)
                                  |
      +---------------+-----------+-----------+------------------+
      | local         | ssh, one  | https,    | https, one       |
      | probes        | command   | view only | host             |
      v               v           v           v                  v
    Mini             Air      Runnerpool   Watchkeeper     last good answers
    all rights    jobs, disk,    Hub           |           one file per node
                  load            |            |
                              build-mini  work gateway
                              one CI row    up or down
```

No new daemon, no new listener, and no new access to build-mini or the work gateway.

## What the design is built on

- A sleeping laptop is normal, many times a day. So no answer is not a fault by itself, and only a second witness, the Hub, may say "asleep".
- A node contacts the Hub every 10 s and counts as not connected after three misses. For up to 30 s a sleeping laptop still looks connected.
- The Hub has a role `viewer`. So the Hub refuses a change, not only our code.
- `ssh -i` with a wrong key falls back to the other keys of the user. The options [below](#the-exact-ssh-call) stop that, so they are part of the design and not a detail.
- Silence in Watchkeeper does not mean asleep. It is asked only about a host that is kept apart.

## Data

| Thing | Where it comes from | Key |
|---|---|---|
| Node | A joined `[[devices]]` entry in `minihost.toml`, or the `to` side of an `[[devices.isolation]]` rule | `id`, for example `air` |
| Access | `primary_host = true` gives `full`. An isolation rule gives `liveness`. For the others the new key `fleet_access` says `jobs` or `runnerpool`. No key means `none`: the node is named and not read | One word per node |
| Rights | A fixed table in the code, access against action. The file can pick a row, never add a right | [What the app may never do](#what-the-app-may-never-do) |
| Job | The answer of the node | `node/domain:label`, for example `air/user:com.noa.example.sync` |
| System | `systems.json` on the Mini, for the jobs of every node | `id`, for example `ci` |
| Node file | What the last run knew: state, reason, `read_at`, `as_of`, and the last good answer | `~/.local/state/minihost/fleet/<id>.json` |

- The same label on two nodes is two rows, because the node is part of the key. This is common: the `com.noa.` jobs run on both Macs.
- The Air sends its labels. The Mini puts them into systems with its own `systems.json`, so an old checkout on the Air changes nothing. A label the file does not know is counted, not listed.
- The Hub also lists the Mini and the Air. Those entries make no rows, so nothing shows twice.
- build-mini gives one row, Runner node, in the system CI runners (`id: "ci"`, keeping the Mini's `"Platform clusters / CI runners"` title when present, else `"CI runners"`). `GET /api/v1/nodes` returns a bare JSON array (the reader also accepts `{"nodes": [...]}`). Each node has top-level `id`, `name`, `state`, `paused`, `draining`, `connected` (always present), `last_seen` (RFC 3339; `0001-01-01T00:00:00Z` means never heard), `active_leases` (array of text), and optional `capacity` with optional `disk_pressure_state` (`normal`, `warning`, `auto_skip`, or `reclaiming`).
- From the Hub answer the CLI keeps: `state` (`ready`, `busy`, `pending`, `draining`, `paused`, `snoozed`, `degraded`, `offline`, `unhealthy`, `revoked`, or `removed`, else `unknown`), `connected`, `paused`, `draining`, `last_seen` (as `last_contact`, empty for the zero time), `capacity.disk_pressure_state` (known words only, else `unknown`, including when `capacity` is absent), and the count of top-level `active_leases` (as `running_jobs`, `0` for `[]`, omitted when `active_leases` is absent or null). Each element in the list is decoded on its own, so a wrong JSON type or bad `last_seen` on an unrelated node does not refuse the answer. Absent `connected` or `last_seen`, a wrong type on the matched node, or two Hub entries with one short name gives `refused` (`schema_differs`). It drops all else: `id`, `profile`, `capabilities`, `image_digests`, `cert_serial`, `tags`, `share_allowlist`, `owner_login`, `telemetry`, `network_badge`, `cli_version`, `boot_session_id`, `reason`, repositories, leases, and VM names.
- No path of a log leaves the Air or enters a node file. A path names folders and people, and nobody can open it from another Mac.

### The node file

The CLI is a new process on every read. Without a saved state each run would start from nothing, and a refusal would look like sleep as soon as the Air sleeps. So:

1. Check the isolation rules. An isolated node loads only its last word and its time.
2. `resume`: load state, reason and rows. No file, a broken file or an unknown schema means `unread`.
3. Read the node. Then save the new state, the reason and the times, also when the read failed. A failed read never changes the rows or `as_of`.

- Writing: make a temp file with a random name in the same folder (`os.CreateTemp`), mode 0600, write, sync, then rename it over the old one. Two runs at the same time cannot mix, and a crash leaves the old file.
- The file goes when the node leaves `minihost.toml`.
- `fleet status --last` prints the files and reads no node. The app shows that in the first second after its start.

### Checks on the config

`config.Validate` refuses the whole file, before any node is read. Each line has a file that passes and one that is refused, in `internal/config/testdata/fleet`. What the file alone can tell is checked by every command. What only this Mac can tell, its own name in Tailscale and the host SSH resolves, is checked by `fleet status`: it asks the local Tailscale clients and `ssh -G`, which connects to nothing. A Tailscale client counts only when it exits with 0, is in the state `Running` and gives a DNS name for this Mac. The host name proves nothing, because a Mac picks it itself. If no client counts, the file is refused. If one of the two does not count, `errors` says so, because its machines were not compared. Addresses are compared as addresses, not as text, and a text that is neither a name nor an address is refused.

| Check | Refused |
|---|---|
| At most one `primary_host`, and it is the machine the CLI runs on: its `tailscale_name` or `secondary_ts` is this Mac's own name in Tailscale | Two of them. Or one that names another Mac: it would get every right |
| A device id is `^[a-z0-9]([a-z0-9-]{0,30}[a-z0-9])?$` | `../air`, `Air`, `air.json`. The id becomes a file name. `device add` has a pattern like this, the config does not |
| No device is an isolated host under another name. Compared are `id`, `tailscale_name`, `secondary_ts`, `ssh_alias`, the host name SSH resolves it to, and the addresses. Refused is an equal name, a name in the new list `also_named` of the rule, and a name that is a part of the isolated name between hyphens | `gateway` against `work-gateway` |
| `fleet_access = "jobs"` is not for a device with `share_mode = "one-way-share"` | build-mini with `jobs`: another team shares it |
| `fleet_access` is `jobs`, `runnerpool` or missing, and never on a primary or an isolated host | `full`, `all` |
| `runnerpool_hub` does not stand for an isolated host. No HTTP reader connects to an address of one, also when a name resolves to it | `https://work-gateway:9443` |
| `[fleet] watchkeeper_url` is missing or a plain `https` address that does not stand for an isolated host | `http://`, a user or a query in it, `https://work-gateway` |

### The answer of `minihost fleet status --json`

Sample data. `--node <id>` reads one node.

```json
{
  "schema_version": 1,
  "checked_at": "2026-12-22T07:02:00Z",
  "nodes": [
    {"id": "mini", "name": "Mini", "access": "full", "state": "up", "reason": null, "source": "local",
     "read_at": "2026-12-22T07:01:30Z", "as_of": "2026-12-22T07:01:30Z", "cli_version": "1.4.0",
     "load": {"load1": 6.1, "cores": 14}, "disks": [{"mount": "/", "used_pct": 61}]},
    {"id": "air", "name": "Air", "access": "jobs", "state": "away", "reason": "hub_not_connected", "source": "ssh",
     "read_at": "2026-12-22T07:02:00Z", "as_of": "2026-12-22T06:20:00Z", "cli_version": "1.4.0",
     "load": {"load1": 1.9, "cores": 10}, "disks": [{"mount": "/", "used_pct": 74}]},
    {"id": "build-mini", "name": "build-mini", "access": "runnerpool", "state": "up", "reason": null, "source": "runnerpool_hub",
     "read_at": "2026-12-22T07:02:00Z", "as_of": "2026-12-22T07:02:00Z",
     "runner": {"state": "ready", "connected": true, "last_contact": "2026-12-22T07:01:52Z", "disk": "normal", "running_jobs": 1}},
    {"id": "work-gateway", "name": "Work gateway", "access": "liveness", "state": "isolated", "reason": null, "source": "watchkeeper",
     "read_at": "2026-12-22T07:02:00Z", "as_of": "2026-12-22T07:01:46Z", "alive": true}
  ],
  "groups": [
    {"id": "ci", "title": "CI runners", "rows": [
      {"key": "build-mini/hub:runner-node", "node": "build-mini", "job": {"id": "hub:runner-node", "name": "Runner node", "state": "running"}}]},
    {"id": "upkeep", "title": "Kit and workspace upkeep", "rows": [
      {"key": "mini/user:com.noa.example.sync", "node": "mini", "job": {"id": "user:com.noa.example.sync", "name": "Example sync", "state": "ok"}},
      {"key": "air/user:com.noa.example.sync", "node": "air", "job": {"id": "user:com.noa.example.sync", "name": "Example sync", "state": "ok"}}]}
  ],
  "errors": []
}
```

| Field | Meaning |
|---|---|
| `id` | The one name of a node, in the config, in the node file and at Watchkeeper. `name` is only its label on the screen |
| `read_at` | When the CLI last tried |
| `as_of` | The time the rows are from. The line above the rows shows this one |
| `clock_off_s` | Only when the clock of an SSH node is more than two minutes off: how many seconds it is ahead of this Mac. No time above is from that clock |
| `last_backup`, `memory_free_percent`, `virtual_machines` | Only for an SSH node. Each has a `value`, or a `why` when it could not be read. A list can have both: then it can miss some. No field means that the helper there is older |
| `use` | Only for an SSH node: [Measured use of the Air](#measured-use-of-the-air) |
| `source` | Who answered: `local`, `ssh`, `runnerpool_hub` or `watchkeeper` |
| `reason` | One word from a fixed list, never raw error text: `hub_not_connected`, `no_new_contact`, `awake_no_answer`, `hub_silent`, `no_answer`, `key_refused`, `host_key_changed`, `hub_refused`, `watch_key_refused`, `schema_differs`, `answer_too_large`, `cli_missing`, `connect_unreachable` |
| `job` | The `JobRow` of today, without `log_path` for every node but the Mini |
| `runner` | Only with access `runnerpool` |

- Exit code 0: every node is `up`, `away`, or `isolated` and alive. Exit 1: a node is `old`, `refused` or not alive, Watchkeeper refused our key, or a job failed. Exit 2: the command itself failed.
- The Mini is not read twice. The app already has an answer of `minihost status`, read every minute, and hands it over on standard input: `fleet status --mini-status -`. The CLI takes it when the schema and the host fit and it is less than 5 minutes old and not from the future. Else, and in Terminal, it reads the Mini itself. `minihost status` still writes nothing.
- The app calls `fleet status` at start, on Refresh and every 5 minutes.

## Node states

Drawing and full table: [STATE-MACHINES.md, section 11](STATE-MACHINES.md#11-node-sm-node). The simulator runs it with a case for every move, and plays two runs in a row.

| State | When | What Noa sees | Alert or red |
|---|---|---|---|
| `unread` | No run has saved a state yet | Gray bars | No |
| `up` | The last read worked | Fresh rows | Only a failed job, as today |
| `away` | No answer, and the Hub says that the node is not there | Asleep, in gray. Last rows, and one gray line with their time | Never |
| `old` | No answer, and no proof that the node sleeps | No answer, in amber. Last rows, and one amber line with their time | Amber, never red |
| `refused` | The node or the Hub said no, or the answer cannot be used | Refused, in amber, with the reason, and a line on Needs You | Amber, only Noa can fix it |
| `isolated` | The node stands in an isolation rule | Up or Down, from Watchkeeper, with the time. No rows | Down is red. Watchkeeper sends the alert, not the app |

### Asleep or in trouble

The Air is on the Hub as a CI node. When SSH gets no answer, the CLI asks the Hub again, up to 12 s after the read began. A node contacts the Hub every 10 s, so an Air that is awake has been heard by then.

| The Hub says | Air was `up` or never read | Air was `away` | Air was `old` | Air was `refused` |
|---|---|---|---|---|
| Not connected | `away` | `away` | `away` | `refused` |
| Connected, but no contact since the read began: it fell asleep a moment ago | `away` | `away` | `away` | `refused` |
| Connected, and a contact since the read began: it is awake | `old` | `old` | `old` | `refused` |
| Nothing: the Hub is silent or refuses us | `old` | `away`, as before | `old` | `refused` |

- The connected flag alone is not enough: it stays on for up to 30 s after the Air fell asleep. The last contact alone is not enough either, so both count.
- A missing Hub answer proves nothing. Nobody says asleep because of it.
- During the 12 s recheck (measured from when the read of the Air began), each poll uses a context ending with that 12 s window. An earlier `no_new_contact` inside the 10 s heartbeat interval is not proof; only a live Hub `no_new_contact` answer on the final poll near the end of the window yields `no_new_contact`. Any failed or timed-out follow-up poll returns `hub_silent`.
- Only a good read ends `refused`. A sleeping Air does not hide a refused key, not even in the next run.

### The work gateway and the key for Watchkeeper

| Watchkeeper | The work gateway shows | Needs You |
|---|---|---|
| Answers | Up or Down, with the time it was last heard | No |
| Does not answer | The last word, with its time | No |
| Refuses our key, `watch_denied` | The last word, with its time | Yes: Watchkeeper refused our key |

- One `GET <watchkeeper_url>/v1/agent/hosts/<id>/liveness`. `<id>` is the isolated name of the rule. HTTPS with the certificates of the system, no redirect, no proxy.
- The key is `~/.config/minihost/fleet-watch-key`, mode 0600. A missing or too open file is `watch_key_refused` too, and `errors` says which.
- No good answer is `no_answer`. That is a time out, a redirect, any status but 200, 401 and 403, or an answer that is too large, cut, about another host, or with `last_heard` more than 120 s after `answered_at`.
- Without `watchkeeper_url` the work gateway is not asked, and `errors` says so.
- `as_of` is `last_heard` as it came, from the clock of the host.

### What counts as failed

- Rows of a node that is `away`, `old` or `refused` do not count as failed: not in the group pill, the sidebar number or the menu bar. The Mini keeps its rule of today.
- Mini Host sends no alert for any node. Watchkeeper already does that, and it knows that the Air may sleep.

## How the Air is read

1. The CLI on the Mini opens one SSH connection with a key that can do one thing.
2. The Air runs `minihost node status --json`: user jobs, load, the size of the start disk, its CLI version, the time of its last backup, its free memory and the names of its virtual machines. When the owner turned it on, also [what its programs use](#measured-use-of-the-air). No more. It needs no config file and runs no host script. It writes only the samples of that part, into its own state folder.
3. The Mini checks the schema, groups the jobs, and saves the answer.

### The key: forced command, picked

| | Normal key | Key with a forced command (picked) |
|---|---|---|
| What it opens | A full shell as Noa | One command, `minihost node status --json --timeout 6s`. What the caller asks for is ignored |
| If it leaks | The whole Air | The names and states of the jobs, load and disk size, and the use of the programs when that is on |
| Who enforces view only | Our code | The SSH server on the Air |
| Set up | Nothing | One line in `authorized_keys` on the Air: `restrict,command="..."` |
| When running a job there comes later | Already possible, that is the problem | A second key and a second command, on purpose |

The key limits what Mini Host can do. It does not take away a normal key that the user has on this Mac. That is why SSH must not be able to fall back to it.

### The exact SSH call

`/usr/bin/ssh` with the address and the user from `minihost.toml`, no alias, no remote command, `--` before the address, and these options. They are one list in the code, and a test compares the whole list.

| Option | Why |
|---|---|
| `-F none` | No config file of the user or the system, so no alias, no other key, no jump host |
| `-T`, `BatchMode=yes` | No terminal and no question, ever |
| `IdentitiesOnly=yes`, `IdentityFile=<fleet public key>` | Only the fleet key. Without an `IdentityFile`, SSH tries the default keys in the home folder |
| `IdentityAgent=<private socket>` | Only the agent of this read. `SSH_AUTH_SOCK` is removed from its environment, so neither the login agent nor the 1Password agent is asked |
| `PreferredAuthentications=publickey` | No password way |
| `StrictHostKeyChecking=yes`, `HostKeyAlias=air`, `UserKnownHostsFile=~/.config/minihost/fleet_known_hosts`, `GlobalKnownHostsFile=/dev/null`, `UpdateHostKeys=no` | One pinned host key, in our own file, which SSH never changes |
| `ForwardAgent=no`, `ForwardX11=no`, `ClearAllForwardings=yes`, `PermitLocalCommand=no`, `ProxyCommand=none` | Nothing travels along |
| `ControlMaster=no`, `ControlPath=none` | It never rides on an open connection of the owner, which would skip the key |
| `ConnectTimeout=3`, `ConnectionAttempts=1`, `ServerAliveInterval=2`, `ServerAliveCountMax=1` | The time limits below |

How to prove it on your own machines:

| Test | Must give |
|---|---|
| Take the fleet key out of its place, with your other keys still there | `refused`, `key_refused` |
| Take its line out of `authorized_keys` on the other Mac | `refused`, `key_refused` |
| Ask for another command, `id` | The status JSON, not the answer of `id` |
| Put a wrong host key into the pinned file | `refused`, `host_key_changed` |

The forced command holds with the SSH server of macOS. On a node with Tailscale SSH it does not: that server does not read `authorized_keys`.

### Who reads the key

- One small package, `internal/fleet/fleetkey`, and nothing else. It has one function: ask the local 1Password Connect for the one item that `fleet_key_ref = "op://<vault>/<item>/private key"` names, and hand the bytes to `ssh-add -t 30 -` on standard input, for an `ssh-agent -D -t 30` that lives only for this read. The key is never in a file, an argument, the environment or a log. The CLI cancels the read on `SIGINT` and `SIGTERM`, and closes the agent immediately after SSH ends, before any Hub recheck. A short outage or timeout of Connect returns `old` with reason `connect_unreachable` (not sticky); only an explicit refusal from Connect or SSH returns `refused` (`key_refused`).
- It has a Connect token of its own, in `~/.config/minihost/fleet-connect-token`, mode 0600. A Connect token is limited to vaults, not to items. So the key gets a vault of its own with this one item in it, and the token may read that vault only. A token that reads more than this one vault is the wrong one.
- The rule of the probes stays as it is: `internal/probe` and `internal/upgrade` refuse `op` and `.connect-token`, and their tests stay. The new file name joins their list of protected files. `fleetkey` does not go through the probe runner, and a test fails when any package other than the SSH reader imports it.
- The Hub token and the Watchkeeper key can only read, each at its own service. Each is one 0600 file in `~/.config/minihost`, also on the protected list, and only its own reader opens it.

### The same version on both Macs

| Question | Answer |
|---|---|
| How does the CLI get there? | `minihost fleet push air --apply`, typed by the owner after an install. It copies the signed file from the app on the Mini, checks its hash and its signature on the Air, then switches one link. The one before stays for a way back |
| Can the app or a timer do that? | No. A read never changes the CLI there. `fleet push` uses the owner's normal key, in Terminal |
| How is a difference seen? | Each answer carries the CLI version and the schema version. |
| Same schema, other version | The rows show as usual. Setup says: the CLI on the Air is older, and shows the command |
| Other schema | `refused`, reason `schema_differs`. The last rows stay. The Mini never guesses the meaning of a field |
| No CLI there | `refused`, reason `cli_missing` |

### Measured use of the Air

Mini Host can measure on the Air what each program uses, view only, for processor and network. It is off until the owner turns it on.

| Question | Answer |
|---|---|
| How is it turned on? | `minihost fleet push air --measure on --apply`, typed by the owner. It makes the empty file `~/.local/state/minihost/measure-use` on the Air. It copies no CLI |
| How is the right taken back? | The same with `off`. The file goes, nothing is measured any more, and the jobs are read as before. The next good read also takes the numbers out of the node file on the Mini. The numbers on the Air stay until somebody types there `rm -r ~/.local/state/minihost/use`. `off` says so |
| What runs there? | Nothing new. With the file there, `node status` takes one sample after all other facts: `ps` and `nettop`, with the sampler of `internal/things/use`. It never asks for GPU, load or disks |
| How often? | At most every 4 minutes on power and every 14 minutes on battery. The goal is 5 and 15. The minute of room is there because the Mini asks about every 5 minutes, and a step over 20 minutes does not count. When macOS does not say what the power is, it counts as battery |
| How long? | At most 1.5 s for the sample and the summary, 1 s of it for the commands. After that the answer goes out without it. `nettop -n` took 0.04 to 0.07 s on the Mini, without `-n` 5.2 s: then the network of this sample is missing, the processor is there |
| What leaves the Air? | For the last hour, the last 24 hours, 7 days and 30 days: the sums of the Mac, the share of the time that was measured, and at most 40 programs. For the 30 days also the sums of each day. At most 64 KB. A whole answer that would be over 256 KB goes without it |
| Which names? | The name of the program. No path, no argument, no address, and the account name of the person becomes "user". A program whose path has a folder with a space has no name: ps does not say where the folder ends. The Mini cleans the names again |
| What stays on the Air? | The samples, in `~/.local/state/minihost/use`, with the limits of the sampler |
| What is not measured? | Memory of a program: the sampler does not store it, also not on the Mini. And all the time in which the Air sleeps or the Mini does not ask |

- `use` of a node has a `value` with its own time `as_of`, or `off`, or a `why`. A failed sample keeps the last good value and adds the `why`. An older CLI on the Air gives no `use`, and the Mini says "Not measured there yet". An older Mini ignores the part.
- `fleet status` brings it to the app, and not `things --only=use`: the numbers are in the node file already, and `things` speaks about this Mac only. The numbers of two Macs are never added up.
- An answer or a node file that has a `use` without the right `see_use` loses it, and `errors` says so.

### Time and size limits

<!-- table: fleet-limits | source: docs/design/FLEET-DESIGN.md -->
| Read | Connect | Whole read | Largest answer | When it is over |
|---|---|---|---|---|
| Mini, local probes | none | 25 s, as today | none | The Mini is `old`, as a failed read today |
| Air, over SSH | 3 s | 8 s here (key included), 6 s on the Air | 256 KB | Too slow: the process group is killed, then the Hub decides. Too large: `refused` |
| Runnerpool Hub | 2 s | 5 s | 256 KB | build-mini is `old`. For the Air it proves nothing |
| Hub, asked again about the Air | 2 s | Until 12 s after the read of the Air began | 256 KB | The Air is `away` or `old` |
| Watchkeeper | 2 s | 5 s | 16 KB | Work gateway keeps its last word and its time |
| `fleet status` in all | | 27 s | | Every node has its own result by then |

- The command on the Air stops itself after 6 s. So it never runs on there after the Mini gave up at 8 s.
- A reader takes one byte more than its limit. If that byte comes, the answer is too large and is dropped as a whole. A cut JSON is never read. The Hub and Watchkeeper readers are new, because the one of today cuts at 4,096 bytes in silence.
- The Hub is asked over HTTPS with its own certificate pinned, not through the `runnerpool` command. That command works with a wider login on the Mini, and could fall back to it.
- All reads run side by side, each with its own clock. A slow node costs its own rows, never those of the others.
- The app does not wait for them either: the Mini's rows come from `minihost status`, which knows nothing of the other nodes.
- One read per node at a time, across processes: a non-blocking `flock` on `~/.local/state/minihost/fleet/<id>.lock` is taken before the key is fetched. When it is held, no read starts and the saved state is returned.
- Not measured: whether a read every five minutes keeps the Air awake on battery. `pmset -g log` shows it. If it does, the app reads the Air only while its window is open.

## What the app may never do

<!-- table: fleet-rights | source: docs/design/FLEET-DESIGN.md -->
| Action | Mini | Air | build-mini | Work gateway | Where the CLI checks | Where the app checks | Who else says no |
|---|---|---|---|---|---|---|---|
| See jobs, load, disks | yes | yes | One CI row | Up or down | `fleet.Allow`, before a reader starts | `NodeRights.allows`, which rows it draws | The key, the Hub token, the Watchkeeper key |
| See what each program uses | From `things`, not from here | Processor and network, when the owner turned it on | never | never | `fleet.Allow`, before a number is kept or shown | `NodeRights.allows`, which rows Reports draws | Without the file `measure-use` the Air measures nothing |
| Read a log | yes | never, for now | never | never | `fleet.Allow` | The Log button is off | The key on the Air knows one command |
| Run a job | yes | never, for now | never | never | No verb takes a node | The button is off, and `HostStore.confirm` asks again | The key on the Air, the Hub role `viewer` |
| Apply, roll back, upgrade, restore | yes | never | never | never | No verb takes a node | The sheet opens for the Mini only | The same |
| Pause, drain or remove a CI node | never | never | never | never | The Hub reader has one call, a read | There is no button | The Hub role `viewer` |
| Hand a job to an agent | yes | never, for now | never | never | not in the CLI | The button is off, and the packet writer refuses another node | none |
| Open SSH or a tunnel | not needed | One fixed read | never | never | The SSH reader takes `access = jobs` only | The app starts only its own CLI | An isolation rule beats every other key |
| Copy the CLI | not needed | Only the owner, in Terminal | never | never | `fleet push` takes `access = jobs` only, and needs `--apply` | The app shows the command, never runs it | The owner's normal key |

- `see_use`: processor and network of each program, for access `jobs` only, view only, off until the owner turns it on. `fleet.Allow` checks it before a number is kept or shown. The Mini, build-mini and the work gateway do not have it: `things` measures the Mini. See [Measured use of the Air](#measured-use-of-the-air).
- One table in Go, `internal/fleet/rights.go`, one in Swift, `NodeRights.swift`. One test file with every pair of access and action is read by both test suites, so they cannot drift apart.
- An unknown node, access or action means no.
- A button that is off says why, next to it: View only: another team shares this Mac.

## What each page does when All nodes is picked

| Page | All nodes | One node |
|---|---|---|
| Overview | One row per node, then the failed jobs of all nodes, each with its node. The first card is green only when every node on the page has an answer from now | The page of today, with only what that node gives |
| Jobs | One list. Each job row names its node | The same list, only its rows. The node name goes away, the title has it |
| Network | The Mini's network, and it says so. The nodes are in its table | Air, build-mini and Work gateway: one line, Network is read on the Mini only |
| Home | Every machine, with its state | The same map |
| Reports | Network has one row per measured Mac, whatever is picked. Use of each part: this Mac, then the Air. All else is this Mac only | Use of each part: only the programs of the picked Mac |
| Setup | The Mini's setup, and one line per other node: CLI version, how it is read | The Mini as today. The others: only that line |
| Needs You | Everything, each item with its node. Also a node that refused, and a Watchkeeper that refused our key | Only its items |

## What the person sets up

Nothing of this comes by itself. Without a step, the node says what is missing, and nothing else changes.

| For | Step | Without it |
|---|---|---|
| A build Mac | A Hub token with the role `viewer` in its file, and the certificate of the Hub confirmed once | `refused` |
| Another Mac | `fleet_access = "jobs"` and `fleet_key_ref` in `minihost.toml` | It is named and not read |
| Another Mac | A vault with the one key, and a Connect token for that vault only | `refused`, `key_refused` |
| Another Mac | The line in its `authorized_keys`, and its host key read on that Mac and pinned here | `refused`, `key_refused` or `host_key_changed` |
| Another Mac | `minihost fleet push <node> --apply`, again after each new version | `cli_missing`, later a note in Setup |
| A host kept apart | A Watchkeeper key for the one host and the one right | `watch_key_refused` on Needs You |
| A firewall that asks | Let the CLI and its `ssh` out to these places | `old`: a block looks like no answer |

Later, not designed here: run a job on the Air. It needs a second key, a second command and its own confirm.

## A host that is kept apart

An `[[devices.isolation]]` rule names a host or a network that must never meet a device. Mini Host never connects to such a host and never acts on it. Up or down comes from Watchkeeper only, and it is never a `[[devices]]` entry.

- `minihost doctor` and `topology` ask the Tailscale service client of this Mac. When it lists the host, the check fails with `device_isolation_violation`. A client that gives no answer is a warning: nothing was proved. In `topology` and `device list` the rule is `not_read` then, and the app shows "Not read".
- A Mac can also have the Tailscale app, signed in as a person who may use that host. When only the app lists it, `doctor` reports it in the `tailnet` section as `isolation-app` with the code `known_exception`, never red.
