#!/bin/bash
# Finds what the app uses of MiniHostCore and what is not public there. For Linux, where only the core builds; on a Mac `swift build` says it.
# The core is a module of its own, and the app is type-checked against it. SwiftUI and AppKit are nearly empty stand-ins,
# so the compiler finds many faults that are none: only those about access count. Not found: a slip deep in a view,
# and at file level an operator, `private(set) var`, `let (a, b)`, the second name of one `let`, a name in backticks, what is
# indented inside `#if`, what has an attribute with brackets in its text, and what is `private` or `fileprivate`.
set -euo pipefail
export LC_ALL=C # sort and join have to agree on the order
cd "$(dirname "$0")/.."
t=$(mktemp -d "${TMPDIR:-/tmp}/app-access.XXXXXX"); trap 'rm -rf "$t"' EXIT
module() { swiftc -emit-module -parse-as-library -swift-version 5 -I "$t" -module-name "$1" -emit-module-path "$t/$1.swiftmodule" "${@:2}"; }

cat > "$t/Combine.swift" <<'SWIFT'
@_exported import Foundation
public protocol ObservableObject: AnyObject {}
@propertyWrapper public struct Published<Value> {
    public var wrappedValue: Value
    public init(wrappedValue: Value) { self.wrappedValue = wrappedValue }
}
SWIFT
echo '@_exported import Combine' > "$t/Apple.swift"
# shellcheck disable=SC2046 # no path in Sources has a space
module MiniHostCore $(find Sources/MiniHostCore -name '*.swift') &
core=$!
module Combine "$t/Combine.swift"
for name in AppKit SwiftUI ServiceManagement UniformTypeIdentifiers; do module "$name" "$t/Apple.swift"; done
wait "$core"

# shellcheck disable=SC2046 # no path in Sources has a space
swiftc -typecheck -wmo -diagnostic-style llvm -parse-as-library -swift-version 5 -I "$t" $(find Sources/MiniHostApp -name '*.swift') > "$t/out" 2>&1 || true
# It has to get to the last step: the stand-ins always give some faults.
grep -q "error: cannot find type 'View'" "$t/out" || { echo "FAIL the app was not checked"; head -5 "$t/out"; exit 1; }
{
  grep -E "error: .*is inaccessible due to" "$t/out" || true
  # What stands at file level and is not public is just not found.
  grep -rhoE '^(@\w+(\([^)]*\))? +|(final|indirect|internal|package|distributed|nonisolated(\(unsafe\))?|weak|lazy) +)*(struct|enum|class|protocol|typealias|actor|func|let|var) +\w+' Sources/MiniHostCore | awk '{print $NF}' | sort -u > "$t/names"
  sed -nE "s/^(.*error: cannot find (type )?'(\w+)' in scope)$/\3 \1/p" "$t/out" | sort | join - "$t/names" | cut -d' ' -f2-
} | sort -u > "$t/bad"
[ ! -s "$t/bad" ] || { cat "$t/bad"; echo "FAIL not public in MiniHostCore"; exit 1; }
echo "ok   found no use of a hidden part of MiniHostCore (it does not see all, the head of this file says what)"
