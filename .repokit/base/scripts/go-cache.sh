#!/usr/bin/env bash
# Manage the main-seeded Go build and test cache for self-hosted CI runners.
#
#   bash scripts/go-cache.sh locate   write gocache, scope, and seed to GITHUB_OUTPUT
#   bash scripts/go-cache.sh prepare  quarantine partial restores, set GOCACHE, stamp mtimes
#   bash scripts/go-cache.sh trim     drop restored cache entries unused by this run
#
# Why: uncached push builds on the default branch cannot save reusable Go test
# results. A green push job on main saves its GOCACHE (the built packages, with no
# test result) under the main scope in GitHub's Actions cache (no GitHub-hosted runner spend; backed by the repo's
# Actions cache store up to the 10 GiB quota and normal LRU eviction). Fresh PRs
# restore their own PR key first, then fall back to the compatible main seed
# keyed on runner OS/arch, go env toolchain tuple, and go.mod/go.sum digest.
# Restored GOCACHE files live under $RUNNER_TEMP/go-build and locate clears
# any stale directory before restore so nothing outlives a job across runs.
set -euo pipefail

sha256_hex() {
    if command -v sha256sum >/dev/null 2>&1; then
        sha256sum | awk '{print $1}'
    else
        shasum -a 256 | awk '{print $1}'
    fi
}

default_gocache_dir() {
    if [[ -n "${RUNNER_TEMP:-}" ]]; then
        printf '%s/go-build\n' "${RUNNER_TEMP%/}"
    else
        printf '%s/ci-go-%s\n' "${TMPDIR:-/tmp}" "$$"
    fi
}

case "${1:-}" in
locate)
    os_name="${RUNNER_OS:-$(go env GOOS)}"
    arch_name="${RUNNER_ARCH:-$(go env GOARCH)}"
    deps="${DEPS:-none}"
    toolchain="$(go env GOVERSION GOOS GOARCH GOAMD64 GOARM64 CGO_ENABLED GOEXPERIMENT GOFLAGS | sha256_hex)"
    prefix="go-test-${os_name}-${arch_name}-${toolchain}-${deps}"

    default_branch="${DEFAULT_BRANCH:-main}"
    event="${GITHUB_EVENT_NAME:-}"
    ref="${GITHUB_REF:-}"
    if [[ "$event" == "push" && "$ref" == "refs/heads/${default_branch}" ]]; then
        scope="main"
    elif [[ -n "${PR:-}" ]]; then
        scope="pr-${PR}"
    else
        scope="dispatch"
    fi

    gocache_dir="${GOCACHE_DIR:-$(default_gocache_dir)}"
    if [[ -n "$gocache_dir" && "$gocache_dir" != "/" && "$gocache_dir" != "." && "$gocache_dir" != "${HOME:-}" ]]; then
        rm -rf "$gocache_dir" "${gocache_dir}.partial"
    fi
    out="${GITHUB_OUTPUT:?GITHUB_OUTPUT must be set}"
    {
        echo "gocache=${gocache_dir}"
        echo "scope=${prefix}-${scope}-"
        echo "seed=${prefix}-main-"
    } >> "$out"
    ;;

prepare)
    gocache_dir="${GOCACHE_DIR:-$(default_gocache_dir)}"
    # actions/cache can report outcome=success and cache-hit='' or 'false' when
    # unavailable without creating the directory. Keep a real prefix hit
    # (outcome=success, non-empty hit, directory present) and start cold cleanly
    # on a missing directory or interrupted partial extraction.
    if [[ "${OUTCOME:-}" != "success" || -z "${HIT:-}" || ! -d "$gocache_dir" ]]; then
        if [[ -d "$gocache_dir" ]]; then
            rm -rf "${gocache_dir}.partial"
            mv "$gocache_dir" "${gocache_dir}.partial"
        fi
        mkdir -p "$gocache_dir"
        echo "Cold Go cache"
    fi

    echo "GOCACHE=${gocache_dir}" >> "${GITHUB_ENV:?GITHUB_ENV must be set}"
    restored_mb="$(du -sm "$gocache_dir" 2>/dev/null | cut -f1 || echo 0)"
    echo "Restored GOCACHE: ${restored_mb} MiB at ${gocache_dir}"

    # Mark every restored cache entry old so Go refreshes mtimes only for entries
    # used in this run, letting trim delete stale objects before saving.
    find "$gocache_dir" -type f -name '*-[ad]' -exec touch -t 200001010000 {} +

    # Go keys cached test results on source file mtime and size. Fresh checkouts
    # assign current wall-clock mtimes, which would miss the main seed on every
    # PR. Derive deterministic mtimes from each tracked file's git blob object id.
    if git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
        python3 - <<'PY'
import os
import subprocess

base = 946684800  # 2000-01-01T00:00:00Z
base_ns = base * 1_000_000_000
out = subprocess.run(["git", "ls-files", "-s", "-z"], check=True, capture_output=True).stdout
dirs = {"."}
for rec in out.split(b"\0"):
    if not rec:
        continue
    meta, path = rec.split(b"\t", 1)
    fields = meta.split()
    if not fields or fields[0] == b"160000":
        continue
    blob = fields[1]
    sec_off = int(blob[:8], 16) & 0x1FFFFFFF
    nsec = int(blob[8:16], 16) % 1_000_000_000
    stamp_ns = (base + sec_off) * 1_000_000_000 + nsec
    p = os.fsdecode(path)
    if not os.path.lexists(p):
        continue
    os.utime(p, ns=(stamp_ns, stamp_ns), follow_symlinks=False)
    d = os.path.dirname(p)
    while d:
        dirs.add(d)
        d = os.path.dirname(d)
for d in dirs:
    if os.path.isdir(d):
        os.utime(d, ns=(base_ns, base_ns))
PY
    fi
    ;;

trim)
    gocache_dir="${GOCACHE_DIR:-${GOCACHE:-$(default_gocache_dir)}}"
    if [[ -d "$gocache_dir" ]]; then
        find "$gocache_dir" -type f -name '*-[ad]' -mtime +3650 -delete
        saved_mb="$(du -sm "$gocache_dir" 2>/dev/null | cut -f1 || echo 0)"
        echo "Saved GOCACHE: ${saved_mb} MiB at ${gocache_dir}"
    fi
    ;;

*)
    echo "usage: bash scripts/go-cache.sh locate|prepare|trim" >&2
    exit 2
    ;;
esac
