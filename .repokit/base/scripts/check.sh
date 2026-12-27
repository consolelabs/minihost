#!/usr/bin/env bash
# check.sh - the one local command before a push (run-checks-locally). It runs the checks
# CI runs, so a push does not wait for CI to find them. Needs bash, git and gh.
#
#   bash scripts/check.sh            everything: guards, PR shape, static steps, build and tests
#   bash scripts/check.sh --static   no build and no tests: what .githooks/pre-push runs
#   bash scripts/check.sh --tests    only the build and test lines: what CI's test job runs
#
# --static keeps the guards, PR shape and the static steps (format and vet on
# the changed Go code when the repo has a go.mod, plus your own static lines),
# so a push takes seconds, not the length of the test suite. CI runs the build
# and tests. A repo with ci = "local" in kit.toml has no CI, so --static runs
# everything there. --tests skips the guards, PR shape and static steps, which
# the repokit workflow runs from the base sha, and needs no base ref.
#
# PR shape reads commits, so commit first. The base is the merge base with the
# default branch: origin/HEAD, else origin/main, else origin/master
# (CHECK_BASE_REF changes the ref). The title and body come from
# the open PR when gh finds one (by branch via gh pr view, or by HEAD sha via
# gh pr list on a detached HEAD). Else the title is the subject of the newest
# commit (git log -1, or HEAD^2 when HEAD is GitHub's synthetic merge commit
# "Merge <sha> into <sha>"). CHECK_PR_TITLE and CHECK_PR_BODY override each on
# its own, for a PR you have not opened yet (CHECK_PR_BODY='Closes #12') or in
# GitHub Actions pull_request jobs where passing github.event.pull_request.title
# and .body avoids the synthetic merge commit. With no CHECK_PR_BODY and no open
# PR, the body is the branch description, which needs no env prefix on a push:
#   git config branch.<branch>.description 'Closes #12'
# Branch config lives in the shared repo config, so every linked worktree sees it.
# Add your build and test commands at the end of this file, the same ones CI runs.
# While there is none and the repo has code, --tests fails and names the line to
# add: a green test job that tested nothing is worse than a red one. The other
# modes print a note. A repo without code stays green.
# Set CHECK_STEP_TIMEOUT=<seconds> to kill any hung step's process group and exit 124.
# Exit 0 all clear, 1 a check failed, 2 no base ref or a bad argument, 124 step timed out.
set -uo pipefail
cd "$(dirname "$0")/.." || exit 2

mode=full
case "${1-}" in
--static) mode=static ;;
--tests)
    mode=tests
    if [ "${2-}" = "--all" ]; then
        export REPOKIT_ALL_SUITES=1
        shift
    fi
    ;;
--all)
    export REPOKIT_ALL_SUITES=1
    ;;
"") ;;
*)
    echo "usage: bash scripts/check.sh [--static | --tests]" >&2
    exit 2
    ;;
esac
if [ "$#" -gt 1 ]; then
    echo "usage: bash scripts/check.sh [--static | --tests]" >&2
    exit 2
fi

# ci_local: kit.toml (or legacy repokit.toml) says ci = "local", or mode =
# "local" in [repo.ci] ([ci] of repokit.toml). Such a repo has no CI wall.
ci_local() {
    local f legacy
    for f in kit.toml repokit.toml; do
        [ -f "$f" ] || continue
        legacy=0
        [ "$f" = kit.toml ] || legacy=1
        awk -v legacy="$legacy" '
            { line = $0; sub(/#.*/, "", line) }
            line ~ /^[ \t]*\[/ { sec = line; gsub(/[ \t]/, "", sec); next }
            (sec == "[repo]" || (legacy && sec == "")) && line ~ /^[ \t]*ci[ \t]*=[ \t]*"local"[ \t]*$/ { found = 1 }
            (sec == "[repo.ci]" || (legacy && sec == "[ci]")) && line ~ /^[ \t]*mode[ \t]*=[ \t]*"local"[ \t]*$/ { found = 1 }
            END { exit !found }' "$f" && return 0
    done
    return 1
}
# A push may still hold the proof pictures that a later commit removes, so the
# pre-push run only warns about them (show-screen-changes). CI judges the ready pull request.
if [ "$mode" = static ]; then export PR_DRAFT=true; fi
if [ "$mode" = static ] && ci_local; then
    echo "note  ci = \"local\": no CI runs the build and tests, so --static runs everything"
    mode=full
fi

base_ref="${CHECK_BASE_REF-}"
if [ -z "$base_ref" ]; then
    base_ref="$(git symbolic-ref -q --short refs/remotes/origin/HEAD 2>/dev/null || true)"
fi
if [ -z "$base_ref" ]; then
    for b in origin/main origin/master; do
        if git rev-parse --verify -q "$b" >/dev/null 2>&1; then
            base_ref="$b"
            break
        fi
    done
fi
base_ref="${base_ref:-origin/main}"
if ! BASE_SHA="$(git merge-base "$base_ref" HEAD 2>/dev/null)"; then
    if [ "$mode" != tests ]; then
        echo "check: no merge base with $base_ref. Run: git fetch origin && git remote set-head origin --auto" >&2
        exit 2
    fi
    BASE_SHA="$(git rev-parse HEAD)" # --tests reads no diff
fi
HEAD_SHA="$(git rev-parse HEAD)"
export BASE_SHA HEAD_SHA

check_repo_root="$PWD"
check_started_at="$(date -u '+%Y-%m-%dT%H:%M:%SZ')"
check_pr_num=""
case "${REPOKIT_CHECK_PR-}" in
'' | *[!0-9]* | 0*) ;;
*) check_pr_num="$REPOKIT_CHECK_PR" ;;
esac

write_local_check_timing() {
    local rc=$?
    trap - EXIT
    if [ "$rc" -eq 2 ] || [ -z "${check_started_at-}" ]; then
        exit "$rc"
    fi
    local common_dir log_dir log_file finished_at pr_json sha_lower line
    common_dir="$(git -C "$check_repo_root" rev-parse --git-common-dir 2>/dev/null || true)"
    if [ -z "$common_dir" ]; then
        exit "$rc"
    fi
    case "$common_dir" in
    /*) ;;
    *) common_dir="$check_repo_root/$common_dir" ;;
    esac
    log_dir="$common_dir/repokit"
    log_file="$log_dir/local-checks.jsonl"
    if [ -L "$log_dir" ] || [ -L "$log_file" ]; then
        echo "check: warning: refusing to write local check timing through symlink: $log_file" >&2
        exit "$rc"
    fi
    if [ ! -d "$log_dir" ]; then
        if ! mkdir -p "$log_dir" 2>/dev/null; then
            echo "check: warning: cannot create local check timing dir: $log_dir" >&2
            exit "$rc"
        fi
    fi
    if [ -L "$log_dir" ] || [ -L "$log_file" ]; then
        echo "check: warning: refusing to write local check timing through symlink: $log_file" >&2
        exit "$rc"
    fi
    finished_at="$(date -u '+%Y-%m-%dT%H:%M:%SZ')"
    pr_json="null"
    if [ -n "${check_pr_num-}" ]; then
        pr_json="$check_pr_num"
    fi
    sha_lower="$(printf '%s' "${HEAD_SHA-}" | tr 'A-F' 'a-f')"
    case "$sha_lower" in
    *[!0-9a-f]*) sha_lower="" ;;
    esac
    line="{\"pr\":${pr_json},\"head_sha\":\"${sha_lower}\",\"mode\":\"${mode}\",\"started_at\":\"${check_started_at}\",\"finished_at\":\"${finished_at}\",\"exit\":${rc}}"
    if ! { printf '%s\n' "$line" >> "$log_file"; } 2>/dev/null; then
        echo "check: warning: cannot append local check timing to $log_file" >&2
    fi
    exit "$rc"
}
trap write_local_check_timing EXIT

if [ -n "$(git status --porcelain 2>/dev/null)" ]; then
    echo "note  uncommitted changes are not checked: PR shape reads commits, so commit first"
fi

PR_TITLE="${CHECK_PR_TITLE-}"
PR_BODY="${CHECK_PR_BODY-}"
pr_open=0
if [ "$mode" != tests ] && { [ -z "$PR_TITLE" ] || [ -z "$PR_BODY" ]; } && command -v gh >/dev/null 2>&1; then
    pr_view="$(gh pr view --json number,title,body --jq '((.number // "") | tostring) + "\n" + (.title // "") + "\n" + (.body // "")' 2>/dev/null || true)"
    if [ -z "$pr_view" ]; then
        # Detached HEAD (e.g. GitHub Actions pull_request checkout): look up by HEAD sha.
        pr_view="$(gh pr list --search "$HEAD_SHA" --state open --limit 1 --json number,title,body --jq '.[0] | select(. != null) | ((.number // "") | tostring) + "\n" + (.title // "") + "\n" + (.body // "")' 2>/dev/null || true)"
    fi
    if [ -n "$pr_view" ]; then
        pr_open=1
        case "$pr_view" in
        *$'\n'*)
            pr_first="${pr_view%%$'\n'*}"
            pr_rest="${pr_view#*$'\n'}"
            ;;
        *)
            pr_first="$pr_view"
            pr_rest=""
            ;;
        esac
        case "$pr_first" in
        '' | *[!0-9]* | 0*) ;;
        *) [ -n "$check_pr_num" ] || check_pr_num="$pr_first" ;;
        esac
        if [ -z "$PR_TITLE" ]; then PR_TITLE="${pr_rest%%$'\n'*}"; fi
        # CHECK_PR_TITLE alone must not lose the body: the PR's real body still wins
        # over an unset CHECK_PR_BODY.
        if [ -z "$PR_BODY" ]; then
            case "$pr_rest" in
            *$'\n'*) PR_BODY="${pr_rest#*$'\n'}" ;;
            esac
        fi
    fi
fi
if [ -z "$PR_TITLE" ]; then
    PR_TITLE="$(git log -1 --format=%s 2>/dev/null || true)"
    # Under GitHub Actions pull_request, HEAD is a synthetic merge commit
    # ("Merge <sha> into <sha>"). Read the PR head commit (HEAD^2) instead.
    if grep -Eq '^Merge [0-9a-f]{7,40} into [0-9a-f]{7,40}$' <<<"$PR_TITLE" &&
        git rev-parse --verify -q HEAD^2 >/dev/null 2>&1; then
        PR_TITLE="$(git log -1 --format=%s HEAD^2 2>/dev/null || true)"
    fi
fi
body_given=0
[ -z "$PR_BODY" ] || body_given=1
cur_branch="$(git branch --show-current 2>/dev/null || true)"
if [ "$mode" != tests ] && [ -z "$PR_BODY" ] && [ "$pr_open" -eq 0 ] && [ -n "$cur_branch" ]; then
    PR_BODY="$(git config --get "branch.$cur_branch.description" 2>/dev/null || true)"
    if [ -n "$PR_BODY" ]; then
        body_given=1
        echo "note  PR body read from the branch description (git config branch.$cur_branch.description)"
    fi
fi
export PR_TITLE PR_BODY

step_timeout="${CHECK_STEP_TIMEOUT:-0}"
case "$step_timeout" in
'' | *[!0-9]*)
    echo "check: CHECK_STEP_TIMEOUT must be a non-negative integer in seconds (got \"$step_timeout\")" >&2
    exit 2
    ;;
esac

fails=0
timed_out=0
skip="" # the flag that skips the steps from here on, or empty
called=0
step() { # step <label> <command...>
    local label="$1" started=$SECONDS rc=0 step_pid="" step_wd="" timed_flag=""
    shift
    called=$((called + 1))
    if [ -n "$skip" ]; then
        echo "== $label: skipped by $skip"
        return 0
    fi
    echo "== $label"
    if [ "$step_timeout" -gt 0 ]; then
        timed_flag="$(mktemp "${TMPDIR:-/tmp}/check-step.XXXXXX")" || exit 2
        rm -f "$timed_flag"
        set -m
        (
            trap - INT TERM HUP
            exec "$@"
        ) &
        step_pid=$!
        set +m
        (
            sp=""
            trap '[ -n "$sp" ] && kill "$sp" 2>/dev/null || true; exit 0' TERM INT
            sleep "$step_timeout" &
            sp=$!
            wait "$sp" 2>/dev/null || exit 0
            : >"$timed_flag"
            kill -TERM -- "-$step_pid" 2>/dev/null || kill -TERM "$step_pid" 2>/dev/null || true
            sleep 1 &
            sp=$!
            wait "$sp" 2>/dev/null || true
            kill -KILL -- "-$step_pid" 2>/dev/null || kill -KILL "$step_pid" 2>/dev/null || true
        ) >/dev/null 2>&1 &
        step_wd=$!
        wait "$step_pid" || rc=$?
        kill "$step_wd" 2>/dev/null || true
        wait "$step_wd" 2>/dev/null || true
        if [ -f "$timed_flag" ]; then
            rm -f "$timed_flag"
            timed_out=1
            fails=$((fails + 1))
            echo "== $label: TIMED OUT after ${step_timeout}s (killed process group, exit 124)"
            echo "   ($((SECONDS - started))s)"
            return 0
        fi
        rm -f "$timed_flag"
    elif "$@"; then
        rc=0
    else
        rc=$?
    fi
    if [ "$rc" -ne 0 ]; then
        fails=$((fails + 1))
        echo "== $label: FAILED"
    fi
    echo "   ($((SECONDS - started))s)"
}
# --tests starts with the steps skipped, up to the build and test lines.
if [ "$mode" = tests ]; then skip="--tests"; fi

if [ -f scripts/check-owners.sh ]; then step "owners" bash scripts/check-owners.sh; fi
if [ -f scripts/secret-scan.sh ]; then step "secret scan" bash scripts/secret-scan.sh; fi
if [ -f scripts/check-no-private-data.sh ]; then
    step "private data leak" bash scripts/check-no-private-data.sh
elif [ -f scripts/check-no-tenant-leak.sh ]; then
    step "private data leak" bash scripts/check-no-tenant-leak.sh
fi
if [ -f scripts/check-features-sync.sh ] && [ -f docs/FEATURES.md ]; then step "features sync" bash scripts/check-features-sync.sh; fi
shape_fails=0
shape_out=""
if [ -f scripts/pr-shape.sh ] && [ -n "$skip" ]; then
    echo "== PR shape: skipped by $skip"
elif [ -f scripts/pr-shape.sh ]; then
    shape_before=$fails
    echo "== PR shape"
    shape_rc=0
    shape_out="$(bash scripts/pr-shape.sh 2>&1)" || shape_rc=$?
    printf '%s\n' "$shape_out"
    if [ "$shape_rc" -ne 0 ]; then
        fails=$((fails + 1))
        echo "== PR shape: FAILED"
    fi
    shape_fails=$((fails - shape_before))
fi

if [ -f scripts/doc-gate.sh ]; then step "doc freshness (doc-check --changed)" bash scripts/doc-gate.sh; fi

# Static steps: format, vet and lint, no build and no tests. --static (the
# pre-push hook) stops after them. Go code is checked when the repo has a
# go.mod: gofmt on the changed .go files, go vet on their packages. A go.mod
# with no go on PATH fails the step: the check never passes unchecked.
changed_go() { # the .go files changed since the merge base that still exist
    git diff --name-only --diff-filter=ACMR "$BASE_SHA" HEAD -- '*.go' 2>/dev/null |
        while IFS= read -r f; do [ -f "$f" ] && printf '%s\n' "$f"; done
}
go_fmt_changed() {
    local -a files=()
    local f bad
    while IFS= read -r f; do
        [ -n "$f" ] && files+=("$f")
    done < <(changed_go)
    [ "${#files[@]}" -gt 0 ] || { echo "no changed .go files"; return 0; }
    bad="$(gofmt -l "${files[@]}")" || { echo "gofmt could not read a changed file (error above)"; return 1; }
    [ -z "$bad" ] || { printf 'not gofmt-formatted (run gofmt -w):\n%s\n' "$bad"; return 1; }
}
go_vet_changed() { # go vet each changed package from its own module root
    local d mod rel rc=0 seen=""
    while IFS= read -r d; do
        [ -n "$d" ] || continue
        mod="$d"
        while [ "$mod" != "." ] && [ ! -f "$mod/go.mod" ]; do mod="$(dirname "$mod")"; done
        [ -f "$mod/go.mod" ] || continue
        case " $seen " in *" $d "*) continue ;; esac
        seen="$seen $d"
        rel="${d#"$mod"}"
        rel="${rel#/}"
        (cd "$mod" && go vet "./$rel") || rc=1
    done < <(changed_go | while IFS= read -r f; do dirname "$f"; done | LC_ALL=C sort -u)
    [ -n "$seen" ] || echo "no changed Go packages"
    return "$rc"
}
go_missing() {
    echo "go.mod is here but go is not on PATH, so gofmt and go vet cannot run. Fix: install Go or put it on the PATH that git hooks see, then run again"
    return 1
}
if [ -f go.mod ]; then
    if command -v go >/dev/null 2>&1; then
        step "gofmt (changed .go files)" go_fmt_changed
        step "go vet (changed packages)" go_vet_changed
    else
        step "go toolchain" go_missing
    fi
fi

# Your own static commands go here, one line each, for an early answer before a
# push. CI does not run this part: also put each one (a linter, a type check)
# first in the build and test part below.
# step "lint" make lint

# has_test_lines: a build or test line stands in this file, also one that is
# off on this system. It reads what comes after the suites part below, without the
# summary of the script itself. A file that lost these marks counts as filled.
self="scripts/${0##*/}"
summary="if [ \"\$fails\" -ne 0 ]; then" # the line under the place for your commands
has_test_lines() {
    [ "$called" -eq 0 ] || return 0
    awk -v summary="$summary" '
        /^    skip="suites"$/ { part = 1; next }
        part == 1 && /^fi$/ { part = 2; next }
        part == 2 && $0 == summary { part = 3 }
        part == 3 && /^echo "check: all clear"$/ { part = 4; next }
        (part == 2 || part == 4) && /^[ \t]*[^# \t\r]/ { own = 1 }
        END { exit !(own || part < 3) }' "$self"
}
# has_test_script: this package.json has a "test" that is not empty.
json_string='"([^"\\]|\\.)*"'
has_test_script() {
    grep -Eq "\"scripts\"[[:space:]]*:[[:space:]]*\{([[:space:]]*${json_string}[[:space:]]*:[[:space:]]*${json_string}[[:space:]]*,)*[[:space:]]*\"test\"[[:space:]]*:[[:space:]]*\"[^\"]*[^\"[:space:]]" <<<"$(tr '\r\n' '  ' <"$1")"
}
# find_code prints the marker file of each stack. test-every-language of repokit check looks for
# the same ones and skips the same folders. Package.swift is one more: test-every-language does
# not know it yet.
find_code() {
    local f
    find . -type d -name '*.xcodeproj' -prune -print -o \
        -type d \( -name '.?*' -o -name node_modules -o -name vendor -o -name target -o -name dist -o -name build \
        -o -name Pods -o -name DerivedData -o -name testdata -o -name venv \) -prune -o \
        -type f \( -name go.mod -o -name package.json -o -name Cargo.toml -o -name pyproject.toml -o -name Package.swift \) -print |
        sort | while IFS= read -r f; do
        case "$f" in */package.json) has_test_script "$f" || continue ;; esac
        echo "${f#./}"
    done
}
# test_lines prints the lines that fit the stack of this repo. repokit check
# reads this file for test commands, so none may stand here in one piece.
test_lines() {
    local pm="" known=0 pkg=""
    if [ -f go.mod ]; then
        known=1
        printf '  step "tests" %s test ./...\n' go
    fi
    if [ -f package.json ] && has_test_script package.json && ! grep -q 'Error: no test specified' package.json; then
        known=1
        pkg="$(tr '\r\n' '  ' <package.json)"
        pm="$(sed -nE 's/.*"packageManager"[[:space:]]*:[[:space:]]*"(npm|pnpm|yarn|bun)@.*/\1/p' <<<"$pkg")"
        if [ -z "$pm" ]; then
            pm=npm
            [ ! -f yarn.lock ] || pm=yarn
            [ ! -f bun.lock ] && [ ! -f bun.lockb ] || pm=bun
            [ ! -f pnpm-lock.yaml ] || pm=pnpm
        fi
        printf '  step "install" %s install\n  step "tests" %s run %s\n' "$pm" "$pm" test
    fi
    [ "$known" -eq 1 ] || echo '  step "tests" <the command that runs your tests>'
}

# --static stops here: the build and test lines below are skipped. --tests
# starts here.
called=0
if [ "$mode" = static ]; then skip="--static"; fi
if [ "$mode" = tests ]; then skip=""; fi

# If [[repo.suites]] is configured in kit.toml, run path-scoped suites via
# scripts/run-suites.sh (fail-closed on unmatched non-doc paths or invalid config;
# --all or REPOKIT_ALL_SUITES=1 runs every suite). When unconfigured, existing
# commands below run unchanged.
suites_rc=1
if [ -z "$skip" ] && [ -f scripts/run-suites.sh ]; then
    suites_rc=0
    bash scripts/run-suites.sh --has-suites >/dev/null 2>&1 || suites_rc=$?
fi
if [ -z "$skip" ] && [ "$suites_rc" -ne 1 ]; then
    step "test suites" bash scripts/run-suites.sh
    skip="suites"
elif ! has_test_lines && { [ ! -f scripts/run-suites.sh ] || ! bash scripts/run-suites.sh --has-suites >/dev/null 2>&1; }; then
    code="$(find_code)"
    if [ -z "$code" ]; then
        echo "note  no code found, nothing to test"
    else
        if [ "$mode" = tests ]; then
            fails=$((fails + 1))
            echo "== tests: FAILED, nothing was tested: $self has no build or test line, and this repo has code (${code%%$'\n'*})"
        else
            echo "note  $self has no build or test line, so its --tests fails and CI tests nothing"
        fi
        place="$(awk -v summary="$summary" '$0 == summary { print NR; exit }' "$self")"
        echo "      Fix: add this at the end of $self, above line $place (\"$summary\"):"
        test_lines
    fi
fi

# Your own commands go here, the same ones CI runs: format, lint and types
# first, then build and tests. One line each, for example:
# step "lint" make lint
# step "tests" make test

if [ "$fails" -ne 0 ]; then
    # No PR yet and only the PR-shape checks failed: they ran on an empty
    # title and body, so the fix is to pass them inline on the first push.
    # That holds only when every "next" is a missing-body check (proof, board or
    # changelog, named on the line below it); a bad title, a dash, a shellcheck
    # or mirror finding, or an incomplete proof is a real problem, not a
    # first-push one.
    body_only=0
    if [ "$shape_fails" -gt 0 ]; then
        body_only=1
        saw_fail=0
        above=""
        while IFS= read -r line; do
            case "$above$line" in
            "next  "*"(prove-each-change)      proof: "* | "next  "*"(link-the-task)      board: "* | "next  "*"(note-each-change)      changelog: "*)
                saw_fail=1 ;;
            "next  "*"      "*)
                body_only=0 ;;
            esac
            case "$line" in "next  "*) above="$line" ;; *) above="" ;; esac
        done <<EOF
$shape_out
EOF
        [ "$saw_fail" -eq 1 ] || body_only=0
    fi
    if [ "$pr_open" -eq 0 ] && [ "$body_given" -eq 0 ] && [ "$shape_fails" -eq "$fails" ] && [ "$body_only" -eq 1 ]; then
        cur="${cur_branch:-<branch>}"
        echo "check: only the PR-shape checks failed and no PR is open on this branch yet,"
        echo "       so the checks that read the PR title or body ran on an empty one."
        echo "       Save the body on the branch, then push again (no env prefix needed):"
        printf '       git config branch.%s.description $'"'"'no-proof: <reason, 10+ characters>\\nno-board-row: <reason, 10+ characters>'"'"'\n' "$cur"
        echo "       Or pass it for one command:"
        printf '       CHECK_PR_BODY=$'"'"'no-proof: <reason, 10+ characters>\\nno-board-row: <reason, 10+ characters>'"'"' %s %s -u origin %s\n' "git" "push" "$cur"
        echo "       Once the PR is open, its body is read instead."
    fi
    echo "check: $fails failed"
    if [ "$timed_out" -eq 1 ]; then
        exit 124
    fi
    exit 1
fi
echo "check: all clear"
