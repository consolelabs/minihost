# Team workflow

How a public repo takes changes from maintainers and from outside contributors, each with a coding agent, and stays safe. This page gives the reasons. The rules themselves live in [`AGENTS.md`](../../AGENTS.md), one home for agents and people alike. Each rule there has a short name in brackets, such as `name-an-owner`, and `repokit explain <name>` says more; this page uses the same names and never restates a rule.

## Why

- Anyone can open a PR. Most contributors are strangers, so the repo trusts a check and a maintainer's review, not the author.
- Everyone builds with an agent. Work starts at the keyboard, not in a meeting.
- A fork PR is untrusted code. It never runs where a secret or owned hardware can be reached.
- The fix: a machine checks the shape of every change, and a maintainer decides what lands.

## The loop

```
 idea --> comment on an issue --> build with an agent --> PR = the proposal --> maintainer review --> merge
            (a maintainer assigns)    (fork or branch)      (demo + proof)          (approve)          (pr-merge.sh)
                     |                                           |                       |
                     v                                           v                       v
             the issue shows                            pr-shape checks the      only a maintainer
             who builds what                            shape in CI, with no     merges, and a door
                                                        PR code on the runner    needs a second yes
```

## Why each rule exists

| Rule | Why |
|---|---|
| Work queue (use-a-task-form, link-the-task) | A claim in a comment shows who builds what, and a maintainer assigns it. A PR that links its issue keeps the issue list true. |
| Never commit on main (protect-the-main-branch) | A commit on main skips review. The hook prints the fix at the moment the agent would break the rule. |
| One home for rules (keep-rules-in-one-file) | Two copies drift. `AGENTS.md` holds the rules; every other page only names a rule. |
| Git hooks (check-before-push) | The Claude Code hook sees only Claude Code. A git hook sees every agent and every person. It is opt-in per clone, so `doctor.sh` sets it and reports when it is off. |
| One rule set for every agent (give-cursor-the-rules) | Cursor does not read `AGENTS.md` the way Claude Code does. The rules are rendered into `.cursor/rules/`, so no agent reads different rules. |
| Lessons at session start (show-lessons-at-start) | An agent that starts cold repeats paid-for mistakes. One short index prevents that. |
| Skills (install-agent-skills) | A checklist an agent can follow beats a rule it has to interpret. |
| A contributing guide (welcome-contributors) | A stranger cannot ask the team in the hallway. The guide says how to build, test and get a PR reviewed. |
| A license (state-the-license) | Without one the code is all rights reserved, and an outside PR has no terms to land under. |
| Local check (run-checks-locally) | CI should confirm what the author already knows, not discover it. |
| Proof with a negative control (prove-each-change, show-the-test-can-fail) | A maintainer can re-run the proof. A test that never went red proves nothing. |
| PR template (use-a-pull-request-form) | Four sections, so a reviewer finds the demo and the proof in the same place every time. |
| Conventional title (write-clear-titles) | The title becomes the commit subject on main. |
| Merge guard (merge-only-when-green) | A script refuses a draft, a red or pending check and a conflict, whoever runs it. A head behind the base merges only when no file changed on both sides, so CI on the base is the safety net: turn off "Require branches to be up to date before merging". |
| Branch protection (protect-the-public-branch) | Only a maintainer merges, and the required checks hold even for a maintainer in a hurry. |
| The harness guards itself (approve-rule-changes) | A PR that edits the guard could edit the guard's own refusal. A change to `scripts/`, `.github/`, `.githooks/`, `.claude/`, `.agents/`, `.codex/`, `.gemini/`, `.repokit/` (except its `doc-state.json`), `.cursor/rules/`, `_meta/next-id`, a `.gitattributes`, `kit.toml`, `repokit.toml` or the `preset` file needs a maintainer to read it and name its head sha at merge. |
| PR checks with no PR code (check-every-pull-request) | `pull_request_target` takes the workflow and the check scripts from the base branch, so a fork PR cannot change what checks it. |
| No owned runner for a fork PR (keep-strangers-off-runners) | A fork PR could run its own code on a self-hosted runner. GitHub-hosted runners are free on a public repo and thrown away after each job. |
| Owners (name-an-owner) | A script or workflow nobody owns is a script nobody fixes. |
| No secrets (keep-secrets-out) | A leaked key in a public repo is found by scrapers in minutes. A grep scanner needs nothing installed, so every PR runs it. |
| Proof marker and evidence (show-screen-changes, explain-missing-proof, test-on-the-real-thing) | A `no-proof:` line with no real reason is a skipped check in disguise. Evidence on a side branch is lost when the branch is deleted, so it stays in the PR. Proof pictures are linked by commit and removed before the merge, because each checkout pays for them. External-target work records a real-target smoke check (or explains why unavailable under `Not proven`). |
| One-way doors (ask-for-a-second-yes) | A change that is hard to undo needs a second person. The guard reads the door paths from the base branch, so the PR cannot edit its own door, and it counts only a maintainer's approval of the head commit (with no `maintainers` list: an owner, member or collaborator). A repo with one maintainer has no second person: that maintainer's own merge is the yes. |
| Tests for every stack (test-every-language) | A stack with no test job is a stack nobody tests. The tests run under `pull_request`, where a fork PR gets no secret. |
| Changelog and release notes (note-each-change, build-release-notes, name-the-release-channel) | A tagged line per product change makes release notes a script, not a chore. The release channel is written down, so a release does not depend on one person's memory. |
| Design (describe-the-system, write-a-design-guideline) | An agent builds what the files say. The system design and the design guideline are files, so the agent reads them before it builds. |

## One-way doors

Reversible work from a maintainer merges when the checks pass. Work from an outside contributor merges after a maintainer approves it. A change that is hard to undo needs a second person's recorded yes in the PR before it merges. A repo that lists one login in `maintainers` (`kit.toml` `[repo]`, or legacy `repokit.toml`) has a sole maintainer, and that person's own merge is the yes for a door; a harness change still needs the head sha. The door table is in `AGENTS.md`.
