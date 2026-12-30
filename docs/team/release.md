# Releasing

Channel: GitHub releases of `consolelabs/minihost` (zip and dmg), and from there the Homebrew cask `mini-host` in `consolelabs/homebrew-tap`.

## Versioning

SemVer (`MAJOR.MINOR.PATCH`): patch for fixes only, minor for backward-compatible additions, major for breaking changes.

| Field | Where | Rule |
|---|---|---|
| Version | the file `VERSION`, and only there. Info.plist, the CLI and the page About read it | SemVer string, e.g. `1.0.0` |
| Build number | made by `app/scripts/build.sh` from the time in UTC | grows with each build, nobody writes it |
| Tag | git | `v<MAJOR.MINOR.PATCH>` on the release commit |

## Compatibility matrix

List each deliverable shipped from this repo, where its version lives and what works with what. Mark unknown gaps explicitly under Open instead of guessing.

| Part | Where the version lives | How it ships | Compatibility |
|---|---|---|---|
| Mini Host.app | `VERSION` | GitHub release, cask | Apple silicon, macOS 14 or later |
| `minihost` CLI | `VERSION`, inside the app | with the app, the cask links it | the app and its CLI are always one version |
| The starter `Contents/MacOS/minihost` | the file `minihost` in `app/starter`, folder `released` | with the app | the same bytes in every release |

Open: no build for a Mac with Intel.

## Before you release

- All work is merged to the default branch on a clean tree.
- Every fragment in the configured `changelog_dir` (default `.changes/`, or `changelog.d/` when kept) and every entry under `## [Unreleased]` in `CHANGELOG.md` starts with a lowercase tag (`- tag: summary`, note-each-change).
- `bash scripts/check.sh` passes on the release commit.
- `gh` is signed in with tag and release permissions.
- Each logo in `app/docs/design/signs` stands in `THIRD_PARTY_NOTICES.md` with its license, and private vulnerability reporting is on in the settings of the repo.
- The settings of `app/scripts/release.sh` are in the environment or in `~/.config/minihost-release/local.sh`, which only you can write: `TEAM_ID` and one of `NOTARY_PROFILE`, or `NOTARY_KEY` with `NOTARY_KEY_ID` and `NOTARY_ISSUER`, or `OP_VAULT` with `ASC_OP_ITEM`. `MINIHOST_PRIVATE_WORDS` names a file with the words that must not go out, and `--publish` refuses without it. The script looks for them in the source of the release and in the finished app. Never a value in this repo.

## The starter

A permission for the starter, such as Full Disk Access, holds for each program that it starts. [INSTALL.md](../product/INSTALL.md#full-disk-access) tells people so.

macOS ties the permissions of a job (a disk, the calendar) to the bytes of the program that starts it. So every release carries the same starter, byte for byte, and `release.sh` stops when it does not.

1. The first dry run finds none in git. It makes one, signs it with a secure timestamp, and puts it in the folder as `starter-to-commit`.
2. A maintainer commits that file once, as `minihost` in a new folder `released` beside `app/starter/main.c`. The script prints the command. `--publish` refuses without it.
3. Never change it again. A new one asks every user for the permissions of every job again.

Two dry runs before step 2 make two different starters: commit one and forget the other. A Mac with an everyday build has another starter, because Apple takes none without a secure timestamp. Installing a release there costs its jobs their permissions once. `app/scripts/install.sh` refuses that, a drag in Finder and Homebrew do not.

## Steps

1. Pick the version (`X.Y.Z`) and write it in `VERSION`. Fold the `*.md` fragments (not `README.md`) from your fragment directory (`.changes/` by default, or `[repo].changelog_dir`) and any tagged lines under `## [Unreleased]` into a new `## [X.Y.Z] - YYYY-MM-DD` section of `CHANGELOG.md`, and delete the folded fragments. `bash scripts/release-notes.sh Unreleased` previews them first. Only this release PR edits `CHANGELOG.md`.
2. Print the user-facing release notes: `bash scripts/release-notes.sh X.Y.Z` (build-release-notes; omits `dev:` lines).
3. Open and merge the release PR, then tag the merge commit (`git tag -a vX.Y.Z -m "Release vX.Y.Z"` and `git push origin vX.Y.Z`).
4. On a Mac, on that commit: `app/scripts/release.sh`. It publishes nothing. Open the app from the dmg on another Mac or user, and look at the sums, the notes and the cask in the folder it names. Before the merge, `--not-main` tries a branch. The window of the dmg comes from `app/scripts/dmg`: `draw.swift` draws the picture and says how, `layout.py` places the icons. Look at it once in light and once in dark.
5. `app/scripts/release.sh --publish` builds again and makes the GitHub release.
6. Put the `mini-host.rb` of that second folder into the tap by a pull request there.

## If a release stops partway

- Before merge: fix the cause on the release branch and re-run checks.
- After merge, before tag: pull the default branch, create the annotated tag on the merge commit and push it.
- Bad release already published: ship a new patch release. Never move or delete a pushed release tag.
