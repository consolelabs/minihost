# Owners

## Rule

- Every script and workflow has one owner (name-an-owner).
- An owner is a GitHub login (`@login`) or a named agent. An agent owner also names a sponsor: the human who answers for that agent.
- The owner keeps it working, reviews changes to it, and retires it.
- A PR that adds a script or a workflow adds its row in the same PR.
- `bash scripts/check-owners.sh` fails CI when a tracked file under `scripts/`, `.githooks/` or `.github/workflows/` has no row, or a row has no owner. Set every `@TODO` below to a real owner.

## Scripts

| Path | What it does | Owner | Sponsor |
|---|---|---|---|
| `scripts/agent-guard.sh` | Claude Code hook: block a bare gh pr merge, a push to main and a commit on main, and name the fix | @tieubao | |
| `scripts/agent-lessons.sh` | Print the lesson index `.claude/memory/MEMORY.md` at session start | @tieubao | |
| `scripts/doc-gate.sh` | Doc freshness gate of a PR: runs `repokit doc-check --changed` over the diff when a trusted repokit is on PATH, else skips | @tieubao | |
| `scripts/doctor.sh` | Check this machine for git, bash, gh, the git hooks and their exec bit; `--fix` turns the hooks on | @tieubao | |
| `scripts/check-no-private-data.sh` | Fail when a tracked file holds a personal home path, personal email or optional denylist match | @tieubao | |
| `scripts/check-no-tenant-leak.sh` | Older name of check-no-private-data.sh: prints a warning, then runs it | @tieubao | |
| `scripts/check-owners.sh` | Fail when a script or workflow has no owner row | @tieubao | |
| `scripts/check.sh` | The one local check before a push: owners, PR shape, then your own commands | @tieubao | |
| `scripts/negative-control.sh` | Negative control: run a test, apply a break, require red, restore, require green; prints the proof block | @tieubao | |
| `scripts/negctl.sh` | Older name of negative-control.sh: prints a warning, then runs it | @tieubao | |
| `scripts/pr-merge.sh` | Merge guard: squash-merge a PR only when it is green, not a draft and conflict-free; a PR that changes the harness needs a named head sha | @tieubao | |
| `scripts`/`build-test-cli` | Build the CLI for a test run and sign it with one identity | @tieubao | |
| `scripts/private-facts` | Find private facts of the owner in the files of the repo | @tieubao | |
| `scripts/private-facts.todo` | The files that private-facts still allows, it only gets shorter | @tieubao | |
| `app/scripts/release.sh` | Build, sign and notarize the download for other people; publishes only with `--publish` | @tieubao | |
| `app/scripts/dmg/make.sh` | Make the disk image with its window; `release.sh` calls it | @tieubao | |
| `internal/addmachine/install.sh` | Runs once on a machine that `minihost add` adds: it puts the reading script and one line in `authorized_keys` there | @tieubao | |
| `internal/addmachine/look-mac.sh` | What Mini Host reads on another Mac. It changes nothing | @tieubao | |
| `internal/addmachine/look-linux.sh` | What Mini Host reads on a Linux machine. It changes nothing | @tieubao | |
| `app/scripts/test-dmg.sh` | Self-test of the disk image: it mounts it and reads the window back | @tieubao | |
| `app/scripts/test-release.sh` | Self-test of release.sh with stand-ins for the tools of Apple, on Linux and on a Mac | @tieubao | |
| `scripts/tests/test_private_facts.py` | Self-test of private-facts | @tieubao | |
| `scripts/pr-shape.sh` | PR shape check: title, proof file and marker, board link, dashes, shellcheck, evidence links, changelog, proof index, rule mirror; runs in CI and by hand | @tieubao | |
| `scripts/proof-index.sh` | Generate the verification proof index from `docs/verification/*.md` (`--out`, `--check`) so feature PRs never edit shared index lines | @tieubao | |
| `scripts/secret-scan.sh` | Fail when a tracked file holds a secret value (a grep scanner) | @tieubao | |
| `scripts/release-notes.sh` | Print the release notes of one CHANGELOG.md section, from the tagged lines | @tieubao | |
| `scripts/team-digest.sh` | Print the daily digest: merged PRs, open PRs and issues, executing board rows | @tieubao | |

## Git hooks

| Path | What it does | Owner | Sponsor |
|---|---|---|---|
| `.githooks/pre-commit` | Refuse a commit on the default branch | @tieubao | |
| `.githooks/pre-push` | Run `scripts/check.sh --static` before a push | @tieubao | |

## Workflows

| Path | What it does | Owner | Sponsor |
|---|---|---|---|
| `.github/workflows/repokit.yml` | Checks every PR in one job on a runner of GitHub: the checks of Repokit, then private-facts. Writes the release receipt on a release PR | @tieubao | |
| `.github/workflows/repokit-docs.yml` | Reconciles roadmap rows with issue state and, when the doc precheck wakes, runs the doc-sync skill and opens the one chore/doc-sync PR, on a runner of GitHub | @tieubao | |
| `.github/workflows/test.yml` | Build and test the Go and Swift parts that a ready PR can change, and on the default branch every part that did not pass there for the same files. The job `go` tests the website too | @tieubao | |
| `.github/workflows/site-deploy.yml` | Uploads the website to Cloudflare Pages and checks it, started by hand from `main` | @tieubao | |
