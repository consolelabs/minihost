# Clean Up in the Storage card: the rules

The command line is built, the screens are not in the app yet. The screens are on the canvas page "4 Mac: storage and clean-up", [storage-boards](../storage-boards) writes them.

```text
 card --Clean Up...--> [reading] --list--> [review] --the button-------> [working] --all gone--> [done]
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
4. A copy with a git folder has no change that is not committed or not pushed. Nobody asks the network: a commit counts as pushed when a branch of a remote had it at the last push or fetch. A remote that is a folder on this Mac counts only when it is there, has the commit, and is not on the list itself. A stash, a commit that only the reflog knows, a work tree that hangs on the copy, untracked files, and a `.env` or `.env.*` that git ignores all keep it. Files that only `.git/info/exclude` names keep it too, because they are private notes. A mirror in the cache of a program counts as its remote only when it fetches all of it and the remote is not on this Mac. A folder with Mercurial, Jujutsu or Subversion in it stays.

Safe goes before useful: a checkout whose remote is a mirror in the same folder always stays. So `~/.cargo/git` stays as soon as it has a checkout, and so do build files of Xcode with Swift packages. Clean Up finds less there than it could.

Never, whatever the settings call it: each place that Mini Host itself knows as costly or the only copy, and each folder in it. So no session logs, AI models, virtual machines, work folders of agents or data of apps. The same for what macOS guards (photos, messages, mail, documents), also when Mini Host has Full Disk Access.

**Right before each removal** it checks 1 to 4 again, and that path, disk and file number are those of the list. After the move it reads the folder once more, for a file or a disk that came in that moment. The record says when that second look was passed. A folder that a kill left before it is checked in full in the next list, with git, and stays when anything in it is young. The list can only get shorter: a new folder is never added. Then the folder moves in one step: to `~/.local/state/minihost/cleaning/`, where it is removed, or to the Trash. Before a folder in `cleaning/` is removed, `lsof` is asked once more: if it was opened in between, it goes back to its place. In the Trash it stays, because Finder can put it back. So no program ever sees half a folder.

## The setting: remove at once, or the Trash

The owner decided on 28 December: a person can choose, and "Remove at once" is the default.

| | Remove at once | Move to the Trash |
|---|---|---|
| Free space | Now | None until the person empties the Trash |
| If it was wrong | The program makes it again. The record names the folder and the time | Finder puts it back |

- **Stored** in the preferences of the app for this user, next to "Read this Mac" (`AppPreferences`, key `cleanUpWay`). No value means "Remove at once". A value that is not known means the Trash, because that can be undone.
- **The list always shows the way that is set**, and its button says it: "Remove 71 GB" or "Move 71 GB to Trash". "Change..." closes the list and opens Settings.
- **The setting changes while a list is open:** the list keeps its way, because the way is part of its id. So the button always does what it says. The next list has the new way.
- **The Trash cannot be used:** the folder stays where it is, and the screen is "partly". It is never removed at once instead. The way there is `/usr/bin/trash` of macOS, which is new in macOS 15. On macOS 14 the choice is gray and says why.
- Mini Host never empties the Trash, and never says that this space is free. To check while building: that Finder offers Put Back for a folder that `trash` moved.

## The command line

- `minihost storage clean [--to-trash] [--json]`: the list, with an id. It changes nothing. Its first line says the way.
- `minihost storage clean --apply --plan-id <id> [--only <thing>]...`: does what that list said, one JSON line for each folder. The id works once, for 15 minutes. Exit `0` done, `3` refused and nothing changed, `4` partly done.
- It needs the flag and does not read the setting of the app: the app passes `--to-trash` when it is set, with `--apply` too. An id of the other way is refused. So a line in Terminal does the same on each Mac.
- It holds the lock of the measurement, so only one of them runs. Stop, Ctrl-C and closing the app end it after the folder it is at.
- **Recorded** in `~/.local/state/minihost/clean.json`, only for this user, the last 20 runs: when, each folder with its size and result (removed, in the Trash, in use, changed, refused, stopped), and the free space before and after from the disk. It writes the line before it moves a folder.

| Odd case | What happens |
|---|---|
| Power loss | The record names what was under way. The rest in `cleaning/` stands in the next list as "Left from last time" |
| Disk full | If the record cannot be written, nothing is removed. It keeps 1 MB aside, so a full disk can still be cleaned |
| No permission | The folder stays, or goes back when the move worked. The run goes on. Screen "partly" |
| Folder of another user | Never offered. No password is asked |

## Size of the code

An estimate: 470 lines of Go, 420 of Swift, 540 of tests. Measured against the storage reader and its card, that is about 180 KB in the app. MAX_SIZE in `app/scripts/build.sh` has 1,252 bytes left, so the build would stop. The change must raise it to about 16,740,000 with the measured number and the reason, or first take 180 KB out elsewhere.
