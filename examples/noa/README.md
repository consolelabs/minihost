# The made-up home of Noa

Settings for Mini Host that you can copy. Every part stands in them once, so you see what there is. Nothing in them is real.

| File | What it says | Needed |
|---|---|---|
| `minihost.toml` | how your Mac should be | yes |
| `host-tools.toml` | which scripts of your own Mini Host may use, and what it must never connect to | no |
| `host-map.json` | your other machines, ports and tunnels, for `minihost topology`. It is off in `host-tools.toml` | no |
| `job-names.tsv` | second names of jobs that changed their label | no |

## Start with your Mac

1. Ask `minihost version`. If the command is not there, build it in the folder of Mini Host, which needs Go: `scripts/build-test-cli /tmp/minihost`. Then move it into a folder of your PATH.
2. Copy the folder: `cp -r examples/noa ~/minihost-settings`.
3. See what Mini Host finds on your Mac: `minihost import --config ~/minihost-settings > ~/found.toml`. It only reads. The top of `found.toml` names the parts that need a script of your own: they are left out. What a program did not answer is empty. Some lines are still Noa's, such as the machines, the checks and the tunnels. A job that came with an app stands in `[jobs.unmanaged_allowlist]`, all others are a `[[jobs]]`: move those that Mini Host shall leave alone.
4. Go through `minihost.toml` from the top. Take the lines of `found.toml` where they fit, and delete the parts that you do not have. The comment above each part says what it is.
5. In `host-tools.toml` write `never_connect = "none"`, or what must stay apart. Delete the words of the app that you do not need.
6. Delete the lines of `job-names.tsv`, or the file.
7. Ask: `minihost doctor --config ~/minihost-settings`, then `minihost plan --config ~/minihost-settings`. Both only look. What they miss is something in the settings that your Mac does not have.
8. Tell Mini Host where the folder is. Write this line into `~/.config/minihost/config.toml`: `manifest_path = "~/minihost-settings"`.

Before you change your settings, all that `doctor` and `plan` miss belongs to Noa: the disks, the jobs, the accounts. Do not run `minihost apply` then.

## Lines that are off

A line that starts with `# name =` names a file that does not come with Mini Host. Without the file, that part says "not set up on this host". Put your file into this folder and remove the `# ` to turn it on.

## No secret in these files

A secret has only its place in 1Password here: `op://example/item/field`. Mini Host refuses a file with a password or a key in it.
