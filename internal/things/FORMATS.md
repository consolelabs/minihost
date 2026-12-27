# What the commands print on macOS 27.3, as a normal user

Tried on a Mac mini on 24 December 2026. Names, addresses and ids are changed. Build test data from these shapes.

`/usr/sbin/lsof -nP -iTCP -sTCP:LISTEN -FpcLnT` (own user only):

```
p1719
crapportd
Lnoa
f11
n*:49338
TST=LISTEN
TQR=0
TQS=0
p1802
ccaddy
Lnoa
f9
n127.0.0.1:2019
TST=LISTEN
```

`/usr/sbin/lsof -nP -iTCP -sTCP:ESTABLISHED -FpcLnT` has both ends in the `n` line, its own first. A busy Mac prints more than 100 connections:

```
p1753
crapportd
Lname
f19
n192.0.2.10:49338->192.0.2.20:57677
TST=ESTABLISHED
TQR=0
TQS=0
f23
n[2001:db8::1]:49338->[2001:db8::2]:53637
TST=ESTABLISHED
```

`/sbin/mount` has one line for each disk. These shapes are from its manual and not from a real disk of another machine:

```
//noa@attic-nas._smb._tcp.local/photos on /Volumes/photos (smbfs, nodev, nosuid, mounted by noa)
192.0.2.12:/volume1/films on /Volumes/films (nfs, nodev, nosuid)
```

Addresses seen so far: `*`, `127.0.0.1`, `[::1]` and one address of this Mac. A space in a program name is printed as `\x20`.

`nettop -n -P -L 1 -x -J bytes_in,bytes_out` (all users; without `-n` it looks up names and takes 5 seconds; the counters start again with each process):

```
,bytes_in,bytes_out,
launchd.1,0,0,
apsd.650,8998513,4546065,
```

`ioreg -r -d 1 -c IOAccelerator`: one line with `"PerformanceStatistics" = {..."Device Utilization %"=6,"In use system memory"=1226522624,"Alloc system memory"=6213156864...}`.

`ioreg -c AGXDeviceUserClient -r -d 1 -l` (the keys are not documented by Apple):

```
      "AppUsage" = ({"API"="Metal","lastSubmittedTime"=60402551083125,"accumulatedGPUTime"=2851578593541})
      "IOUserClientCreator" = "pid 680, WindowServer"
```

The two lines come in either order inside one block. Times look like nanoseconds; that is not confirmed.

`pmset -g batt` on a Mac with no battery and no UPS prints only `Now drawing from 'AC Power'`. `pmset -g ups` prints nothing then.

`upsc -c <ups>` of Network UPS Tools prints one address on each line, no login needed. Tried with version 2.8.1 on Linux and its dummy UPS: `127.0.0.1` for one listener, nothing and exit 0 for none, and a line about SSL on stderr. More than one line is from its page. It says who listens to the UPS, never who hangs on it.

`dns-sd -B _services._dns-sd._udp local.` never ends by itself:

```
Browsing for _services._dns-sd._udp.local.
DATE: ---Thu 24 Dec 2026---
 0:07:05.229  ...STARTING...
Timestamp     A/R    Flags  if Domain               Service Type         Instance Name
 0:07:05.230  Add        3  17 .                    _tcp.local.          _smb
```

`tmutil latestbackup` works without an administrator from a terminal that has Full Disk Access: `/Volumes/.timemachine/<uuid>/2026-12-23-102221.backup/2026-12-23-102221.backup`. `tmutil destinationinfo` prints blocks of `Name          : tm`, `Kind          : Local`, `Mount Point   : /Volumes/tm`, `ID            : <uuid>`.

`brew outdated --json=v2`: `{"formulae":[{"name":"age","installed_versions":["1.3.2"],"current_version":"1.4.0","pinned":false,"pinned_version":null}],"casks":[...]}`.

`softwareupdate -l --no-scan` prints `No new software available.` when there is none (seen on both streams together, so read both).

`netstat -anv` prints no row without an administrator. `pfctl` is refused. `/usr/libexec/ApplicationFirewall/socketfilterfw --getglobalstate` prints `Firewall is disabled. (State = 0)`.

## The store of `use`

`state/minihost/use/` has one file a day. Today and yesterday hold each sample, the 7 days before one line an hour, and all older days one sum a day for each program, with the level of each disk. A file writes each name once. The whole folder stays under 15 MB, which is about a year on a busy Mac: then the oldest day goes. `things --only=use` gives the last hour, day, week and 30 days.

A line is `{"i":1,"n":["ollama","/"],"from":..,"at":..,"u":{"cpu_time":{"s":[[from,to]],"v":[1,4200]}},"d":[[2,0,size,used,free,1]]}`: `n` are the names that are new in this file, numbered from `i` on. `s` is the measured time, and `v` has a name and its value in turn. `d` is a name, the seconds before `at`, then KB, and 1 for a disk that can only be read. Lines of the version before have the names in `use` and `disk`, and both are read.

The answer has the month in few facts: on `use:month` a list of days for each counter (`cpu_time_days`: day, used, measured in percent of 24 hours) and the number of programs (`cpu_time_programs`), on each of the 40 programs that used the most `cpu_time_month`, and on each disk `disk_days` (day, used, free).

To call a month usual, `use:month` also has: `<counter>_measured`, `network_in_top` and `network_out_top` (for each day the program that used the most), and `network_programs`: in and out of a program together, in this month and `before`, the 30 days before it. `network_before_measured` says how much of these was measured. When nobody measured then, there is no `before`.
