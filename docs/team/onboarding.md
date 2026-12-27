# Onboarding

For a new contributor. This page gets you from a fresh clone to green local checks and your first PR.

## First-time setup

Run `bash scripts/doctor.sh --fix` once per clone: it turns the git hooks on. In a repo that keeps agent files local (`agent_files = "local"`), the skills and the command guard are not in git; get them with `brew install consolelabs/tap/repokit && repokit sync`. Without repokit, the rules in `AGENTS.md` and `bash scripts/check.sh` still apply.

## Prerequisites

| Tool | Why | Check |
|---|---|---|
| `git`, `bash`, `gh` | Branching, local harness checks and PR workflow | `bash scripts/doctor.sh` |
| Go 1.26 or later | The CLI and the starter | `go version` |
| Swift 5.10 or later | The app. On Linux only its core builds | `swift --version` |
| Python 3 | The boards and the checks of the texts | `python3 --version` |
| macOS 14 or later | To build and see the window | `sw_vers -productVersion` |

## First hour

Run the local check from the repo root on a fresh clone:

```sh
bash scripts/doctor.sh --fix
bash scripts/check.sh
```

Then build and test (the same commands as in `AGENTS.md`):

```sh
go vet ./... && go test ./...
swift test --package-path app
app/scripts/build.sh --identity - --new-starter --out /tmp/mini-host   # on a Mac
bash app/scripts/test-mini-host-app.sh                                 # on a Mac: the app, its scripts and boards
```

## Architecture map

Point new readers at `docs/SYSTEM-DESIGN.md` for the system overview and `docs/decisions/README.md` for past decisions.

| Component | Directory | What it does |
|---|---|---|
| CLI | `cmd/minihost`, `internal/` | Reads this Mac, plans a change, does it after a yes |
| Core of the app | `app/Sources/MiniHostCore` | What can be decided without a window, tested on Linux |
| Window | `app/Sources/MiniHostApp` | What a person sees |
| Starter | `app/starter` | Starts the jobs of the user, so macOS asks once for Mini Host |
| Build and release | `app/scripts` | `build.sh`, `install.sh`, `release.sh` |
| Design | `app/docs/design` | The boards that the window follows |

## Before your first PR

1. Read `AGENTS.md` (the rules) and `docs/team/TEAM-WORKFLOW.md` (the reasons behind each rule).
2. Run `bash scripts/check.sh` before every push.
3. For any behavior change, add a proof file under `docs/verification/<slug>.md` (see `docs/verification/README.md`).
