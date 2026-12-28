# Verification: Repokit 0.24.0 with short files

The scripts and git hooks of Repokit in `scripts/` and `.githooks/` are short files now. They run the released Repokit 0.24.0 through `.repokit/run`, which holds one exact version and its checksums. `repokit.yml` and `repokit-docs.yml` call the shared actions in [consolelabs/releases](https://github.com/consolelabs/releases/tree/main/repokit), pinned to one commit. No file of the app or the command changed. One test did: `app/scripts/test-release.sh` builds a small copy of this repo, and that copy needs `.repokit/run` now.

## Green run

```
Command: bash scripts/check.sh --static
Exit: 0
Output:
owners: 25 paths, all have a row
pr-shape: 0 failed
check: all clear
Command: python3 scripts/tests/test_private_facts.py
Exit: 0
Output:
Ran 21 tests
OK
Command: bash app/scripts/test-release.sh, with the Repokit of this machine and with an empty cache
Exit: 0
Output:
PASS=67 FAIL=0
Command: .repokit/run --or-stop version, a machine with an empty cache
Exit: 0
Output:
repokit v0.24.0
Verdict: PASS
```

The commit before and this one gave the same exit codes in two fresh clones:

| Case | On `main`, before and after | On a branch, before and after |
|---|---|---|
| Guard: push to `main` | 2, 2 | 2, 2 |
| Guard: force push to `main` | 2, 2 | 2, 2 |
| Guard: merge with the GitHub command | 2, 2 | 2, 2 |
| Guard: commit | 2, 2 | 0, 0 |
| Guard: push of the own branch | 2, 2 | 0, 0 |
| Guard: `git status` | 0, 0 | 0, 0 |

The owners table, the secret scan, the private data scan and the proof index ended with 0 before and after. A wrong title ended with 2 before and after. The release notes of 1.0.0 are the same, byte for byte.

## Private facts and a pull request from a fork

`scripts/private-facts`, its list and its test did not change. The step in `repokit.yml` runs the same command on the same two folders: script and list from `base/`, the pull request in `head/` as data. It stood before the other checks and now stands after them. It runs also when one of them failed, so none can hide it.

| | Before | After |
|---|---|---|
| `runs-on` of `repokit.yml` and `repokit-docs.yml` | `ubuntu-latest`, a machine of GitHub | the same |
| Rights of the job `pr-checks` | `contents: read`, `statuses: write` | `contents: read` |
| `release-receipt` | not for a fork, `pull-requests: write` | the same |
| Secrets named in a workflow | none | none |
| Files of the pull request | read as data, never run | the same |

## Negative control

Broke, one at a time, in a local copy of `base/` and `head/`: a private address in a new file of the pull request, a pull request that deletes the script, one that makes the list longer, and a base without the script.

```
Command: python3 -I base/scripts/private-facts --shapes-only --tree head
Exit: 1
Output:
leak.txt:1: address
private-facts: 1736 files, 0 on the list, FAIL
Exit: 1
Output:
scripts/private-facts is gone, the check must stay
Exit: 1
Output:
x.txt: the list is longer than the one of the base
Exit: 2
Output:
python3: can't open file 'base/scripts/private-facts': [Errno 2] No such file or directory
Verdict: RED, as expected
```

With the files back it ended with 0. Then a machine with no Repokit and no network, and the row of `repokit-docs.yml` taken out of `docs/team/OWNERS.md`:

```
Command: bash scripts/pr-shape.sh, no Repokit and no network
Exit: 2
Output:
repokit: stopped: nothing was checked. Fix: go online and run .repokit/run --or-stop version
Command: bash scripts/check-owners.sh
Exit: 1
Output:
  no owner row: .github/workflows/repokit-docs.yml
Verdict: RED, as expected
```

The release test without `.repokit/run` in its copy of the repo, as the first commit of this pull request had it:

```
Command: bash app/scripts/test-release.sh
Exit: 1
Output:
PASS=36 FAIL=31
Verdict: RED, as expected
```

## Not proven

`app/scripts/release.sh` was not run for real. It reads its notes from `scripts/release-notes.sh`, so a release needs the network or a Repokit that is already on the Mac. Without both it stops.


The short `repokit.yml` judges the first pull request after this one, because `pr-checks` always runs the file of the default branch. The app was not built or started for this change; CI builds and tests it.
