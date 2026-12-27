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
