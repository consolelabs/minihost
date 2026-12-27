# Changelog

All notable changes to this project are documented in this file. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/). Versions follow [Semantic Versioning](https://semver.org/). Release steps: `docs/team/release.md`.

## Entry tags

Every entry starts with a lowercase tag followed by a colon (`- tag: summary`). A feature or fix PR never edits this file: it adds a fragment `<issue-or-slug>.md` in the configured `changelog_dir` (default `.changes/`, or `changelog.d/` for existing repos) of tagged lines, and CI (`pr-shape`, REL-01, REL-02) checks every fragment line. Only a release PR edits this file, folding the fragments under a new version heading.

| Tag | Meaning |
|---|---|
| `feat:` | User-facing feature or new capability |
| `fix:` | Bug fix |
| `docs:` | Documentation change |
| `chore:` | Maintenance, dependencies or release housekeeping |
| `dev:` | Internal tooling, CI or harness changes (omitted from public release notes by `scripts/release-notes.sh`) |

Replace or extend the table above with your own lowercase component tags (for example `app:`, `api:`, `cli:`) as needed.

## [Unreleased]

## [1.0.0] - 2026-12-27

- app: the first release of Mini Host. It shows the machines, services, jobs, disks and backups at your home in one app, and what stops when one of them stops.
- app: it works without a settings file. Then it shows this Mac and its network, and changes nothing.
- app: a job that failed says what the failure means, who is on it, and how to fix it. The cause is a guess from the end of its log.
- app: Reports shows what each program used of the processor and the network, by day, week and month.
- app: Network shows each open port and the program that opened it.
- app: to change a Mac you see each step first, and it runs only after you confirm.
- app: you can let an AI agent read this home. You choose what it sees, and it cannot run a change.
- cli: the command `minihost` answers the same in your Terminal. Start with `minihost status`.
- cli: with `minihost follow` an agent or a script says that it works on a failed job, and the app shows it.
- security: signed, and checked by Apple. No account, no statistics, and nothing goes to Console Labs.
- app: for a Mac with Apple silicon and macOS 14 or later.
