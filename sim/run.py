#!/usr/bin/env python3
"""Run minihost state machine completeness checks, doc-drift checks, cases, and negative controls."""

from __future__ import annotations

import argparse
import json
import sys
import tempfile
from pathlib import Path

SIM_DIR = Path(__file__).resolve().parent
if str(SIM_DIR) not in sys.path:
    sys.path.insert(0, str(SIM_DIR))

from cases import MACHINE_CASES, VERB_CASES, run_machine_case
from doc_check import DEFAULT_STATE_MACHINES_DOC, DEFAULT_SYSTEM_DESIGN_DOC, check_doc_drift
from machines import BREAKABLE_GUARDS, MACHINES, verify_completeness


def execute_suite(
    faults: set[str],
    state_machines_doc: Path = DEFAULT_STATE_MACHINES_DOC,
    system_design_doc: Path = DEFAULT_SYSTEM_DESIGN_DOC,
) -> dict:
    completeness_errors: list[str] = []
    for machine in MACHINES.values():
        completeness_errors.extend(verify_completeness(machine))

    doc_drift_errors = check_doc_drift(
        MACHINES,
        state_machines_doc=state_machines_doc,
        system_design_doc=system_design_doc,
    )

    rows: list[dict] = []
    for case in MACHINE_CASES:
        passed, detail, violations = run_machine_case(case, faults)
        rows.append(
            {
                "id": case.case_id,
                "scope": case.machine,
                "status": "PASS" if passed else "FAIL",
                "detail": detail,
                "violations": list(violations),
            }
        )

    for fn in VERB_CASES:
        res = fn(faults)
        rows.append(
            {
                "id": res.case_id,
                "scope": f"verb:{res.verb}",
                "status": "PASS" if res.passed else "FAIL",
                "detail": f"{res.detail} (exit={res.exit_code})",
                "violations": list(res.violations),
            }
        )

    passed_count = sum(1 for r in rows if r["status"] == "PASS")
    failed_rows = [r for r in rows if r["status"] == "FAIL"]
    all_violations = sorted({v for r in rows for v in r["violations"]})
    return {
        "faults": sorted(faults),
        "machines_total": len(MACHINES),
        "completeness_errors": completeness_errors,
        "doc_drift_errors": doc_drift_errors,
        "cases_total": len(rows),
        "cases_passed": passed_count,
        "cases_failed": len(failed_rows),
        "violations": all_violations,
        "rows": rows,
        "ok": not completeness_errors and not doc_drift_errors and not failed_rows and not all_violations,
    }


def render_table(result: dict) -> str:
    lines: list[str] = []
    if result["faults"]:
        lines.append(f"FAULT INJECTED: {', '.join(result['faults'])}")
    headers = ("ID", "SCOPE", "STATUS", "VIOLATIONS", "DETAIL")
    widths = [len(h) for h in headers]
    data = []
    for r in result["rows"]:
        v = ",".join(r["violations"]) if r["violations"] else "-"
        tup = (r["id"], r["scope"], r["status"], v, r["detail"])
        data.append(tup)
        for i in range(4):
            widths[i] = max(widths[i], len(tup[i]))
    fmt = f"{{:<{widths[0]}}}  {{:<{widths[1]}}}  {{:<{widths[2]}}}  {{:<{widths[3]}}}  {{}}"
    lines.append(fmt.format(*headers))
    lines.append(fmt.format(*("-" * w for w in widths[:-1]), "-" * 24))
    for tup in data:
        lines.append(fmt.format(*tup))
    if result["completeness_errors"]:
        lines.append("")
        lines.append("COMPLETENESS ERRORS:")
        for err in result["completeness_errors"]:
            lines.append(f"  - {err}")
    if result["doc_drift_errors"]:
        lines.append("")
        lines.append("DOC DRIFT ERRORS:")
        for err in result["doc_drift_errors"]:
            lines.append(f"  - {err}")
    verdict = "PASS" if result["ok"] else "FAIL"
    comp_ok = result["machines_total"] if not result["completeness_errors"] else 0
    viol_txt = ",".join(result["violations"]) if result["violations"] else "0"
    lines.append("")
    lines.append(
        f"{verdict}: {result['cases_passed']}/{result['cases_total']} cases, "
        f"{comp_ok}/{result['machines_total']} machines complete, "
        f"doc_drift={len(result['doc_drift_errors'])}, "
        f"invariant violations={viol_txt}"
    )
    return "\n".join(lines)


def _check_doc_drift_control(state_doc: Path, system_doc: Path) -> dict:
    with tempfile.TemporaryDirectory(prefix="minihost-doc-drift-") as td:
        mutated = Path(td) / "STATE-MACHINES.md"
        txt = state_doc.read_text(encoding="utf-8")
        needle = "| `A6` | `preflight_ok` | `step_fail` | `half_apply_rollback_guard` | `begin_rollback_first_step` | `rolling_back` |"
        replacement = "| `A6` | `preflight_ok` | `step_fail` | `half_apply_rollback_guard` | `abort_before_mutation` | `planned` |"
        if needle not in txt:
            return {"guard": "doc_drift", "caught": False, "failed_cases": [], "violations": ["needle_missing"]}
        mutated.write_text(txt.replace(needle, replacement, 1), encoding="utf-8")
        errs = check_doc_drift(MACHINES, state_machines_doc=mutated, system_design_doc=system_doc)
        return {
            "guard": "doc_drift",
            "caught": bool(errs),
            "failed_cases": ["STATE-MACHINES.md:A6"] if errs else [],
            "violations": ["DRIFT"] if errs else [],
        }


def main() -> int:
    ap = argparse.ArgumentParser(description="Simulate minihost state machines and verbs.")
    ap.add_argument(
        "--break-guard",
        choices=(*BREAKABLE_GUARDS, "all"),
        help="Inject a deliberately broken guard (negative control).",
    )
    ap.add_argument(
        "--self-test",
        action="store_true",
        help="Verify baseline passes and every breakable guard plus doc drift fails.",
    )
    ap.add_argument("--state-machines-doc", type=Path, default=DEFAULT_STATE_MACHINES_DOC)
    ap.add_argument("--system-design-doc", type=Path, default=DEFAULT_SYSTEM_DESIGN_DOC)
    ap.add_argument("--json", action="store_true", help="Emit JSON output.")
    args = ap.parse_args()

    if args.self_test:
        base = execute_suite(set(), args.state_machines_doc, args.system_design_doc)
        controls = []
        all_caught = True
        for guard in BREAKABLE_GUARDS:
            res = execute_suite({guard}, args.state_machines_doc, args.system_design_doc)
            failed_ids = [r["id"] for r in res["rows"] if r["status"] == "FAIL"]
            caught = (not res["ok"]) and bool(failed_ids) and bool(res["violations"])
            if not caught:
                all_caught = False
            controls.append(
                {
                    "guard": guard,
                    "caught": caught,
                    "failed_cases": failed_ids,
                    "violations": res["violations"],
                }
            )
        drift_ctl = _check_doc_drift_control(args.state_machines_doc, args.system_design_doc)
        if not drift_ctl["caught"]:
            all_caught = False
        controls.append(drift_ctl)

        overall_ok = base["ok"] and all_caught
        if args.json:
            print(json.dumps({"ok": overall_ok, "baseline": base, "controls": controls}, indent=2))
        else:
            print(
                f"BASELINE: {'PASS' if base['ok'] else 'FAIL'} "
                f"({base['cases_passed']}/{base['cases_total']} cases, doc_drift={len(base['doc_drift_errors'])})"
            )
            for c in controls:
                tag = "CAUGHT" if c["caught"] else "MISSED"
                print(
                    f"CONTROL {c['guard']}: {tag} "
                    f"(failed={','.join(c['failed_cases']) or 'none'}, "
                    f"violations={','.join(c['violations']) or 'none'})"
                )
            print(f"SELF-TEST: {'PASS' if overall_ok else 'FAIL'}")
        return 0 if overall_ok else 1

    faults = set(BREAKABLE_GUARDS) if args.break_guard == "all" else ({args.break_guard} if args.break_guard else set())
    result = execute_suite(faults, args.state_machines_doc, args.system_design_doc)
    if args.json:
        print(json.dumps(result, indent=2))
    else:
        print(render_table(result))
    return 0 if result["ok"] else 1


if __name__ == "__main__":
    raise SystemExit(main())
