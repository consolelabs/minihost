# Clean Up in the Storage card: the rules

Drawn, not built. The screens stand in this folder, `./clean-boards` writes them.

```text
 card --Clean Up...--> [reading] --list--> [review] --Clean Up 71 GB--> [working] --all gone--> [done]
  ^                       |                   |                          |     |                  ^
  |                 nothing offered         Cancel                     Stop   one refused         |
  |                       v                   |                          |     +--> [partly] --+  |
  +---- [nothing] <-------+    card <---------+                          +-- after this folder ---+
  +-------------------------------- Done: the card reads again -----------------------------------+
```

After Stop, `done` says what is still there. When the command gives no answer, the screen reads the record.

## What is offered

A folder is offered only when all of this is true. Each "no" or "could not check" means it stays, with the reason.

1. Its kind is `again`, and the place has a sentence for "what happens next time". No sentence, no offer. First list: build files and phone system files of Xcode, Go build files, downloads of Homebrew, npm, Yarn and Bun, Cargo, Swift packages, and places that the settings call `again`. Not on it: Maven (can hold own builds), pnpm and uv (other folders share their files), "Caches of programs" (other places lie in it).
2. No program has it open (`lsof`, also as its work folder), and nothing in it was written or read for 24 hours (work folders of a bot: 7 days, still open). An idle session that is open counts as open.
3. All of it was read, all of it belongs to this user, it is no link, it lies on the inside disk, and no other place lies in it.
4. A copy with a git folder has no change that is not committed or not pushed.

**Right before each removal** it checks 1 to 4 again, and that path, disk and file number are those of the list. The list can only get shorter: a new folder is never added. Then it moves the folder to `~/.local/state/minihost/cleaning/` in one step, asks `lsof` once more, and removes it there. If it was opened in between, it goes back to its place. So no program ever sees half a folder.

## Remove at once, or into the Trash

| | Remove at once (A) | Trash (B) |
|---|---|---|
| Free space | Now | None until the person empties the Trash |
| If it was wrong | The program makes it again | Put Back in Finder |

**Take A.** B leaves a full disk full. If it was wrong: run the program again. The record names the folder and the time, and a Time Machine backup may still have it. There is no undo, and the list says so above the button.

## The command line

- `minihost storage clean [--json]`: the list, with an id. It changes nothing.
- `minihost storage clean --apply --plan-id <id> [--only <thing>]...`: one JSON line for each folder. The id works once, for 15 minutes. Exit `0` done, `3` refused and nothing changed, `4` partly done.
- It holds the lock of the measurement, so only one of them runs. Stop, Ctrl-C and closing the app end it after the folder it is at.
- **Recorded** in `~/.local/state/minihost/clean.json`, only for this user, the last 20 runs: when, each folder with its size and result (removed, in use, changed, refused, stopped), and the free space before and after from the disk. It writes the line before it moves a folder.

| Odd case | What happens |
|---|---|
| Power loss | The record names what was under way. The rest in `cleaning/` stands in the next list as "Left from last time" |
| Disk full | If the record cannot be written, nothing is removed. It keeps 1 MB aside, so a full disk can still be cleaned |
| No permission | The folder stays, or goes back when the move worked. The run goes on. Screen "partly" |
| Folder of another user | Never offered. No password is asked |

## Size of the code

An estimate: 450 lines of Go, 390 of Swift, 500 of tests. Measured against the storage reader and its card, that is about 170 KB in the app. MAX_SIZE in `app/scripts/build.sh` has 1,252 bytes left, so the build would stop. The change must raise it to about 16,730,000 with the measured number and the reason, or first take 170 KB out elsewhere.
