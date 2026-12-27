#!/usr/bin/env python3
"""Trace the design to the tests, and the class diagrams to the code (stdlib only).

  trace.py           write docs/specs/TEST-MATRIX.md
  trace.py --check   change nothing, exit 1 when TEST-MATRIX.md is stale, a drawn machine differs from its table,
                     or a class diagram names a field the code does not have
  trace.py --drop TC-HOST-02 [--check]   leave a simulator case out, to see its transitions turn into gaps
  trace.py --self-test   plant tests in memory: a name alone proves nothing, a covers line does

Where each column of the matrix comes from:
  transitions  the tables in docs/design/STATE-MACHINES.md
  simulator    every case in cases.py is run, and the transitions it goes through are recorded
  Go, Swift    a test counts only for the transitions in its covers comment, for example `// covers: L1 L2`. The case in
               a test name proves nothing: the test can stop earlier than the case, or end in another state
"""

from __future__ import annotations

import argparse
import re
import sys
from collections import defaultdict
from pathlib import Path

SIM = Path(__file__).resolve().parent
sys.path.insert(0, str(SIM))

import machines  # noqa: E402
from cases import MACHINE_CASES, VERB_CASES, run_machine_case  # noqa: E402

TOOL = SIM.parent
DOCS = TOOL / "docs"
APP = TOOL / "app"
MATRIX = DOCS / "specs/TEST-MATRIX.md"
# It goes through every move of its machine, so it would hide a move that has no case of its own.
EVERY_PATH = "TC-VERB-22"
CODE = {".go": [TOOL / "internal"], ".swift": [APP / "Sources" / "MiniHostCore", APP / "Sources" / "MiniHostApp"]}


# --- the tables in STATE-MACHINES.md ---

def doc_machines(text: str) -> dict[str, dict]:
    """machine id -> {title, rows: [(id, from, event, guard, action, to)]}"""
    out: dict[str, dict] = {}
    for part in re.split(r"(?m)^## ", text)[1:]:
        head = re.match(r"\d+\. (.+?) \(`(sm-[a-z-]+)`\)", part)
        if not head:
            continue
        table = part.split("### Transitions", 1)[1].split("\n### ", 1)[0]
        rows = []
        for line in table.splitlines():
            if line.startswith("| `"):
                rows.append(tuple(c.strip().replace("`", "") for c in line.strip("| ").split(" | ")))
        out[head[2]] = {"title": head[1], "rows": rows}
    return out


# --- who proves a transition ---

def simulator_hits(drop: set[str]) -> dict[str, dict[str, None]]:
    """transition id -> the cases that go through it, in case order"""
    hits: dict[str, dict[str, None]] = defaultdict(dict)
    seen: list[str] = []
    real = machines.MachineDef.step

    def step(self, *args, **kwargs):
        res = real(self, *args, **kwargs)
        if not res.impossible:
            seen.append(res.tid)
        return res

    def record(case_id: str):
        if case_id not in drop:
            for tid in seen:
                hits[tid][case_id] = None

    machines.MachineDef.step = step
    try:
        for case in MACHINE_CASES:
            seen.clear()
            run_machine_case(case, set())
            record(case.case_id)
        for fn in VERB_CASES:
            seen.clear()
            case_id = fn(set()).case_id
            if case_id != EVERY_PATH:
                record(case_id)
    finally:
        machines.MachineDef.step = real
    return hits


def tests_in(files: list[Path], pattern: str) -> dict[str, str]:
    """test name -> its text, with the comment lines right above it"""
    out = {}
    for path in files:
        lines = path.read_text(encoding="utf-8").splitlines()
        starts = [i for i, line in enumerate(lines) if re.match(pattern, line)]
        tops = []
        for i in starts:
            while i and lines[i - 1].lstrip().startswith("//"):
                i -= 1
            tops.append(i)
        for n, i in enumerate(starts):
            end = tops[n + 1] if n + 1 < len(tops) else len(lines)
            out[re.match(pattern, lines[i])[1]] = "\n".join(lines[tops[n]:end])
    return out


def covered(text: str) -> set[str]:
    """The transitions in the covers comments of a test."""
    return {tid for line in re.findall(r"(?m)^\s*// covers: (.+)$", text) for tid in line.split()}


def build(drop: set[str], planted: dict[str, str] | None = None) -> tuple[str, dict, list[str]]:
    """The matrix, the count of each verdict, and the covers comments that name no transition."""
    docs = doc_machines((DOCS / "design/STATE-MACHINES.md").read_text(encoding="utf-8"))
    known = {r[0] for m in docs.values() for r in m["rows"]}
    sim = simulator_hits(drop)
    suites = {
        "Go": tests_in(sorted(TOOL.rglob("*_test.go")), r"func (Test\w+)\("),
        "Swift": tests_in(sorted((APP / "Tests").rglob("*.swift")), r"\s*func (test\w+)\("),
    }
    suites["Go"].update(planted or {})
    by_code: dict[str, dict[str, list[str]]] = {s: defaultdict(list) for s in suites}
    errors = []
    for suite, tests in suites.items():
        for name, text in sorted(tests.items()):
            for tid in sorted(covered(text)):
                by_code[suite][tid].append(name)
                if tid not in known:
                    errors.append(f"{name}: covers {tid}, which is no transition")

    summary, body, totals = [], [], defaultdict(int)
    for mid, m in docs.items():
        simulated = mid in machines.MACHINES
        rows, count = [], defaultdict(int)
        for tid, src, event, _guard, _action, dst in m["rows"]:
            cases = list(sim.get(tid, ()))
            go, swift = by_code["Go"][tid], by_code["Swift"][tid]
            verdict = "gap" if not (cases or go or swift) else "model only" if not (go or swift) else "proved"
            count[verdict] += 1
            shown = ", ".join(cases) or ("no case" if simulated else "not simulated")
            code = lambda names: ", ".join(f"`{n}`" for n in names) or "none"
            rows.append(f"| `{tid}` | `{src}` | `{event}` | `{dst}` | {shown} | {code(go)} | {code(swift)} | {verdict} |")
        for k, v in count.items():
            totals[k] += v
        summary.append(f"| `{mid}` | {len(rows)} | {count['proved']} | {count['model only']} | {count['gap']} | {'yes' if simulated else 'no'} |")
        body += [f"## {m['title']} (`{mid}`)", "", f"<!-- table: matrix-{mid} | source: sim/trace.py, STATE-MACHINES.md and the test files -->",
                 "| ID | From | Event | To | Simulator case | Go test | Swift test | Verdict |", "|---|---|---|---|---|---|---|---|", *rows, ""]
    n = sum(totals.values())
    summary.append(f"| All | {n} | {totals['proved']} | {totals['model only']} | {totals['gap']} | |")
    text = "\n".join([
        "# minihost Test Matrix", "",
        "Written by `sim/trace.py`. Never edit it by hand: change the model or a test, then run the script.", "",
        "- proved: a Go or Swift test asserts this move and says so in a `// covers:` line.",
        "- model only: a simulator case goes through it, no code test covers it.",
        "- gap: nothing tests it.", "",
        "A test name proves nothing. A test called after a case can stop earlier than the case, or end in another state, so only its `// covers:` line counts.", "",
        "<!-- table: matrix-summary | source: sim/trace.py, STATE-MACHINES.md and the test files -->",
        "| Machine | Transitions | Proved | Model only | Gap | Simulated |", "|---|---|---|---|---|---|", *summary, "", *body]).rstrip() + "\n"
    return text, dict(totals), errors


# --- the drawings against the tables and the code ---

def drawn_machines(design: str, docs: dict[str, dict]) -> list[str]:
    """Machines the simulator does not know: the drawing and the table hold the same moves."""
    errors = []
    blocks = {b[0]: b[1] for b in re.findall(r"```uml\nid: (sm-\S+)\n(.*?)```", design, re.S)}
    for mid, m in docs.items():
        if mid in machines.MACHINES:
            continue
        drawn = set()
        for bid, block in blocks.items():
            if bid == mid or bid.startswith(mid + "-"):
                for a, b, events in re.findall(r"from: (\w+), to: (\w+), event: ([^,}]+)", block):
                    drawn |= {(a, b, e.strip()) for e in events.split(" / ")}
        table = {(r[1], r[5], r[2]) for r in m["rows"] if r[1] != r[5]}
        errors += [f"{mid}: drawn, not in the table: {e}" for e in sorted(drawn - table)]
        errors += [f"{mid}: in the table, not drawn: {e}" for e in sorted(table - drawn)]
    return errors


def go_fields(text: str) -> dict[str, dict[str, str]]:
    """struct name -> field -> type. A nested struct is Outer.Field."""
    out: dict[str, dict[str, str]] = {}
    stack: list[str] = []
    for line in text.splitlines():
        line = re.sub(r"\s*(?:`[^`]*`\s*)?(?://.*)?$", "", line).strip()
        top = re.match(r"type (\w+) struct ?\{$", line)
        nested = re.match(r"(\w+)\s+(\[\])?struct ?\{$", line)
        if top and not stack:
            stack = [top[1]]
            out[top[1]] = {}
        elif stack and nested:
            out[stack[-1]][nested[1]] = (nested[2] or "") + nested[1]
            stack.append(f"{stack[-1]}.{nested[1]}")
            out[stack[-1]] = {}
        elif stack and line.startswith("}"):
            stack.pop()
        elif stack and (m := re.match(r"((?:\w+, )*\w+)\s+(\S.*)$", line)):
            for name in m[1].split(", "):
                out[stack[-1]][name] = m[2].strip()
    return out


def swift_fields(text: str) -> dict[str, dict[str, str]]:
    out: dict[str, dict[str, str]] = {}
    name = None
    for line in text.splitlines():
        if top := re.match(r"(?:public |final |private )*(?:struct|class|enum|protocol) (\w+)", line):
            name = top[1]
            out[name] = {}
        elif name and (m := re.match(r"    (?:@\w+(?:\([^)]*\))? )*(?:public |private |private\(set\) |lazy )*(?:let|var) ((?:\w+, )*\w+)(?:: ([^={]+))?", line)):
            for field in m[1].split(", "):
                out[name][field] = (m[2] or "").strip()
    return out


def class_errors(design: str) -> list[str]:
    """Every class names its source file, and lists only fields and functions that file has. "read only" marks a box that is no type."""
    errors = []
    for sheet, block in re.findall(r"```uml\nid: (\S+)\ntype: class\n(.*?)```", design, re.S):
        for name, quoted, bare, rest in re.findall(r'(?m)^  - \{name: ([^,]+), stereotype: (?:"([^"]+)"|([^",]+)), (.*)\}$', block):
            where = quoted or bare
            if where == "read only":
                continue
            path = next((d / where for d in CODE.get(Path(where).suffix, []) if (d / where).is_file()), None)
            if not path:
                errors.append(f"{sheet}: {name}: no source file {where}")
                continue
            text = path.read_text(encoding="utf-8")
            go = path.suffix == ".go"
            fields = (go_fields if go else swift_fields)(text).get(name)
            if fields is None and not re.search(rf"(?m)^type {name} interface", text):
                errors.append(f"{sheet}: {where} has no type {name}")
                continue
            attrs, _, ops = rest.partition("ops: [")
            for attr in re.findall(r'"([^"]+)"', attrs.partition("attrs: [")[2]):
                field, _, kind = attr.partition(": ")
                if (fields or {}).get(field) != kind:
                    errors.append(f"{sheet}: {name}.{field}: drawn as {kind or 'no type'}, the code has {(fields or {}).get(field, 'no such field') or 'no type'}")
            # A Go type may have its functions in another file of the package.
            code = "\n".join(f.read_text(encoding="utf-8") for f in sorted(path.parent.glob("*.go")) if not f.name.endswith("_test.go")) if go else text
            for op in re.findall(r'"(\w+)', ops):
                if not re.search(rf"(?m)^\s*(?:[\w@]+ )*func (?:\([^)]*\) )?{op}\b" + (rf"|^\t{op}\(" if go else ""), code):
                    errors.append(f"{sheet}: {name}.{op}(): no such function")
    return errors


def self_test() -> int:
    """A planted test may prove H11 only through its covers line, never through its name or its text."""
    name = "TestPlanted_TC_HOST_02"
    body = f'func {name}(t *testing.T) {{\n\tt.Log("TC-HOST-02 (H11)")\n}}'
    failed = 0
    for label, text, want in [("names the case, no covers line", body, "model only"), ("has the covers line", "// covers: H11\n" + body, "proved")]:
        row = next(line for line in build(set(), {name: text})[0].splitlines() if line.startswith("| `H11` |"))
        got = row.rsplit("| ", 1)[1].strip(" |")
        failed += got != want
        print(f"{'ok' if got == want else 'FAIL'}: a test that {label}: H11 is {got}, want {want}")
    got = go_fields('type T struct {\n\tA string `json:"a"` // why\n\tB string `json:"b"`\n\tC string // why\n\tD string\n}')["T"]
    failed += got != dict.fromkeys("ABCD", "string")
    print(f"{'ok' if got == dict.fromkeys('ABCD', 'string') else 'FAIL'}: a tag and a comment behind a Go field are no part of its type: {got}")
    return 1 if failed else 0


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--check", action="store_true")
    ap.add_argument("--drop", action="append", default=[], metavar="CASE", help="leave this test case out")
    ap.add_argument("--self-test", action="store_true")
    args = ap.parse_args()
    if args.self_test:
        return self_test()
    known = {c.case_id for c in MACHINE_CASES} | {fn(set()).case_id for fn in VERB_CASES}
    if unknown := set(args.drop) - known:
        ap.error(f"no such case: {', '.join(sorted(unknown))}")

    text, totals, errors = build(set(args.drop))
    design = (DOCS / "SYSTEM-DESIGN.md").read_text(encoding="utf-8")
    errors += drawn_machines(design, doc_machines((DOCS / "design/STATE-MACHINES.md").read_text(encoding="utf-8"))) + class_errors(design)
    if args.check or args.drop:
        old = MATRIX.read_text(encoding="utf-8").splitlines() if MATRIX.is_file() else []
        errors += [f"TEST-MATRIX.md: {line}" for line in text.splitlines() if line not in old and line.startswith("|")]
        if not errors and text.splitlines() != old:
            errors.append("TEST-MATRIX.md is out of step, run trace.py")
    else:
        MATRIX.write_text(text, encoding="utf-8")
    for e in errors:
        print(e)
    print(f"trace: {sum(totals.values())} transitions, " + ", ".join(f"{totals.get(k, 0)} {k}" for k in ("proved", "model only", "gap"))
          + f", {len(errors)} problem{'' if len(errors) == 1 else 's'}")
    return 1 if errors else 0


if __name__ == "__main__":
    raise SystemExit(main())
