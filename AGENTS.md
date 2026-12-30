# AGENTS.md

Single home of rules. The reasons live in `docs/team/TEAM-WORKFLOW.md`; how to start is in `CONTRIBUTING.md`; terms are in `LICENSE`. `repokit init` renders `.cursor/rules/repokit.mdc` from this file: edit only `AGENTS.md`, then re-run it (keep-rules-in-one-file, give-cursor-the-rules, welcome-contributors, state-the-license).

First-time setup: run `bash scripts/doctor.sh --fix` once per clone (git hooks, check-before-push). Skills and the command guard may not be in git: `brew install consolelabs/tap/repokit && repokit sync`. Without repokit, these rules and `bash scripts/check.sh` still apply.

## Commands

Run `bash scripts/check.sh` before every push (run-checks-locally). Fill this table and mirror each command in `scripts/check.sh`.

| Area | Run | When |
|---|---|---|
| Build | `go build ./cmd/minihost`, `swift build --package-path app` | before a push that changes that part |
| Test | `go test -race ./...`, `swift test --package-path app` | before a push that changes that part |
| Lint | `go vet ./...` | before every push |
| Website | `node site/build.js`, `node site/test/build-test.js` ([site/README.md](site/README.md)) | a change to `site/`, or to a document its pages name |

## Branch, commit, and PR shape

- Never commit on or push to the default branch (protect-the-main-branch); use a branch `<type>/<short-slug>` in your fork or this repo (`agent-guard.sh` and `.githooks/` enforce this).
- PR title: conventional commit `type(scope): subject`, <=72 chars (write-clear-titles). Use `.github/pull_request_template.md` sections: What, Demo, Proof, Bookkeeping (use-a-pull-request-form).
- No em/en dashes (U+2014/U+2013) in added lines.
- No AI `Co-Authored-By` trailers in commits.
- Work comes from GitHub issues made with the Task form `.github/ISSUE_TEMPLATE/task.yml` (use-a-task-form). Link work (link-the-task): `Closes #<n>` or `no-board-row: <reason, 10+ chars>`.
- Non-doc changes require one proof file `docs/verification/<slug>.md` (prove-each-change, show-the-test-can-fail, test-on-the-real-thing) with `Exit:`, `Output:` followed by a non-empty output line, `Verdict: RED`, and `"negative control"` (generate via `bash scripts/negctl.sh "<test cmd>" "<break cmd>"`), or body line `no-proof: <reason, 10+ chars>` for no-behavior changes (explain-missing-proof). Keep evidence in the PR, never on an evidence branch (show-screen-changes).
- Feature and fix PRs never edit `CHANGELOG.md`; a user-facing change adds a fragment `.changes/<issue-or-slug>.md` of tagged bullets (`- tag: summary`). Only a release PR edits `CHANGELOG.md` (note-each-change, build-release-notes).
- `bash scripts/secret-scan.sh` and `bash scripts/check-no-tenant-leak.sh` run on every PR (keep-secrets-out); mark false positives inline with `secret-scan: allow <reason>`.

## Merge and protected paths

- Only a maintainer merges (`maintainers` in `kit.toml`), with `bash scripts/pr-merge.sh [--wait] <n>` (merge-only-when-green); harness paths add `--allow-harness-change=<head sha>` (approve-rule-changes). The default branch is protected with `pr-checks` required (protect-the-public-branch); an outside PR merges only after maintainer approval.
- A protected path is a one-way door: a change that is hard to undo. A change to one needs body line `Protected path: <name>. Second approver: #<login>` and head approval by that maintainer (ask-for-a-second-yes); a sole-maintainer repo (one login in `maintainers`) needs no second-approver line. List the paths here and in `kit.toml` `protected_paths`.

| Door | Paths | Second yes |
|---|---|---|
| | | |

## CI

- Every PR runs `pr-checks` in `.github/workflows/repokit.yml` on `pull_request_target` (check-every-pull-request): a fork PR is checked by the base branch's scripts; its code never runs.
- Each stack (`go.mod`, `package.json` with tests, `Cargo.toml`, `pyproject.toml`, `*.xcodeproj`) has a CI job that runs its tests (test-every-language), on GitHub-hosted runners only: a fork PR never reaches owned hardware (keep-strangers-off-runners).
- Every script/workflow needs an owner row in `docs/team/OWNERS.md` (`bash scripts/check-owners.sh`, name-an-owner).

## Skills, docs, and lessons

- Project skills in `.claude/skills/`: `ship-pr`, `write-proof`, `ui-change`, `repokit-adopt`, `repokit-check` (install-agent-skills).
- Lessons index: `.claude/memory/MEMORY.md` printed at session start by `scripts/agent-lessons.sh` (show-lessons-at-start).
- Repo docs: `docs/SYSTEM-DESIGN.md` (describe-the-system), with UI code the design `guideline.md` (write-a-design-guideline), `docs/team/release.md` (name-the-release-channel).

## Never

- Never commit secrets, keys, or tokens. Stop and ask a maintainer before anything touching access.
- Never add a step to `.github/workflows/repokit.yml` that runs a file from a PR head.
- Never restart or reconfigure a shared machine or service; stop at the first authentication failure and report.
- Run long background work as one script with an explicit shell, start and end lines per step, and a time limit; if a build tool sits at 0% CPU for several minutes, stop and report instead of retrying.
