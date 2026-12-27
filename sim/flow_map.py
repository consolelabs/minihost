#!/usr/bin/env python3
"""Map every state and move of every machine to its board, its test and the way a person gets there (stdlib only).

  flow_map.py              write docs/design/FLOW-MAP.md
  flow_map.py --check      change nothing, exit 1 on a hole or when FLOW-MAP.md is out of step
  flow_map.py --self-test  take a board, a state, a test, a move and a gap away in memory, and see each one fail

The machines and moves come from the tables in docs/design/STATE-MACHINES.md, the tests from trace.py, the boards from the canvas
of the app. What only a person can know stands in flow_boards.py.
"""

from __future__ import annotations

import argparse
import copy
import json
import re
import sys
from pathlib import Path

SIM = Path(__file__).resolve().parent
sys.path.insert(0, str(SIM))

import flow_boards  # noqa: E402
import trace as tests  # noqa: E402  the one next to this file, not the one of Python
from flow_boards import Hidden, Missing, On  # noqa: E402

CANVAS = tests.APP / "docs" / "design" / "canvas"
FLOW_MAP = tests.DOCS / "design/FLOW-MAP.md"
ENDINGS = ("in the app in part", "not in the app yet", "in the app")


def machines_of(text: str) -> dict[str, dict]:
    """machine id -> title, states in order, moves (id, from, event, guard, action, to)"""
    out = tests.doc_machines(text)
    for part in re.split(r"(?m)^## ", text)[1:]:
        head = re.match(r"\d+\. .+? \(`(sm-[a-z-]+)`\)", part)
        if head:
            table = part.split("### States", 1)[1].split("\n### ", 1)[0]
            out[head[1]]["states"] = re.findall(r"(?m)^\| `(\w+)`", table)
    return out


def canvas_boards() -> dict[str, str]:
    """board -> in the app, in part, not yet, or nothing when its title does not say. A board needs its file and its place."""
    index = json.loads((CANVAS / "canvas.json").read_text(encoding="utf-8"))["boards"]
    out = {}
    for name, board in index.items():
        if (CANVAS / name).is_file():
            out[name.removesuffix(".dc.html")] = next((e for e in ENDINGS if board["title"].endswith(e)), "")
    return out


def matrix_rows(text: str) -> dict[str, tuple[str, str]]:
    """move id -> (verdict, the first test that covers it), from the text of the test matrix"""
    out = {}
    for line in text.splitlines():
        cells = [c.strip() for c in line.strip("| ").split(" | ")]
        if line.startswith("| `") and len(cells) == 8:
            tid, _src, _event, _dst, sim, go, swift, verdict = cells
            first = go if go != "none" else swift if swift != "none" else sim
            more = sum(len(c.split(", ")) for c in (sim, go, swift) if c not in ("none", "no case", "not simulated")) - 1
            out[tid.strip("`")] = (verdict, "none" if verdict == "gap" else first.split(", ")[0] + (f" and {more} more" if more else ""))
    return out


def holes(docs: dict, boards: dict, proofs: dict, data) -> list[str]:
    errors = []
    gaps = data.GAPS
    known = {m[0]: (mid, m[1], m[2], m[5]) for mid, d in docs.items() for m in d["rows"]}

    for mid in sorted(set(data.STATES) | set(docs)):
        want, have = docs.get(mid, {}).get("states", []), data.STATES.get(mid, {})
        errors += [f"{mid}.{s}: no board, and no reason why not" for s in want if s not in have]
        errors += [f"{mid}.{s}: flow_boards.py has it, the machine does not" for s in have if s not in want]
        for state, show in have.items():
            if isinstance(show, On):
                errors += [f"{mid}.{state}: no board {b} on the canvas" for b in show.boards.split() if b not in boards]
                if not show.boards.split():
                    errors.append(f"{mid}.{state}: no board, and no reason why not")
            elif isinstance(show, Missing) and show.gap not in gaps:
                errors.append(f"{mid}.{state}: no gap {show.gap}")
            elif isinstance(show, Hidden) and not show.reason:
                errors.append(f"{mid}.{state}: hidden without a reason")
            if not show.how:
                errors.append(f"{mid}.{state}: does not say how a person gets there")

    for mid, d in docs.items():
        events = {m[2] for m in d["rows"]}
        errors += [f"{mid}: does not say what sets off {e}" for e in sorted(events - set(data.EVENTS.get(mid, {})))]
        errors += [f"{mid}: flow_boards.py has the event {e}, no move does" for e in sorted(set(data.EVENTS.get(mid, {})) - events)]
        listed = set(data.UNTESTED.get(mid, "").split())
        bare = {m[0] for m in d["rows"] if proofs[m[0]][0] == "gap"}
        errors += [f"{mid} {t}: no test" for t in sorted(bare - listed)]
        errors += [f"{mid} {t}: has a test now, take it out of UNTESTED" for t in sorted(listed - bare)]
        for state in d["states"]:
            if not any(state in (m[1], m[5]) for m in d["rows"]):
                errors.append(f"{mid}.{state}: no move goes in or out")
            elif not any(m[1] == state != m[5] for m in d["rows"]) and state not in data.ENDS.get(mid, "").split():
                errors.append(f"{mid}.{state}: no way out")

    for tid, gap in data.MOVES.items():
        errors += [] if tid in known else [f"MOVES: no move {tid}"]
        errors += [] if gap in gaps else [f"{tid}: no gap {gap}"]

    for j in data.JOURNEYS:
        at: dict[str, str] = {}
        for tid in " ".join(ids for ids, _ in j.steps).split():
            if tid not in known:
                errors.append(f"journey {j.title}: no move {tid}")
                continue
            mid, src, event, dst = known[tid]
            here = at.get(mid)
            if here not in (None, src) and event != "resume":   # a new process starts from the beginning
                errors.append(f"journey {j.title}: {tid} starts in {src}, but {mid} is in {here}")
            at[mid] = dst
        errors += [f"journey {j.title}: no gap {g}" for g in j.gaps.split() if g not in gaps]
    return errors


def render(docs: dict, boards: dict, proofs: dict, data) -> str:
    number = {key: n for n, key in enumerate(data.GAPS, 1)}

    def board_cell(show) -> str:
        if isinstance(show, On):
            return ", ".join(b + (f" ({boards[b]})" if boards.get(b) else "") for b in show.boards.split())
        return f"Not in the app: {show.reason}" if isinstance(show, Hidden) else f"**Missing**, gap {number.get(show.gap, '?')}"

    out = [
        "# Mini Host Flow Map", "",
        "Written by `sim/flow_map.py`. Never edit it by hand: change `flow_boards.py`, a machine or a test, then run the script.", "",
        "Every state and every move of every machine, with the board that shows it, the test that covers it and the way a person gets there. A new state without a board, or a new move without a test, fails `flow_map.py --check`.", "",
        "## Result", "", "| Machine | States | On a board | Not in the app, with a reason | Board missing | Moves | With a test | No test |", "|---|---|---|---|---|---|---|---|",
    ]
    sums = [0] * 7
    for mid, d in docs.items():
        shows = [data.STATES[mid][s] for s in d["states"] if s in data.STATES.get(mid, {})]
        bare = sum(proofs[m[0]][0] == "gap" for m in d["rows"])
        row = [len(d["states"]), *(sum(isinstance(s, k) for s in shows) for k in (On, Hidden, Missing)), len(d["rows"]), len(d["rows"]) - bare, bare]
        sums = [a + b for a, b in zip(sums, row)]
        out.append(f"| `{mid}` | " + " | ".join(map(str, row)) + " |")
    out.append("| All | " + " | ".join(map(str, sums)) + " |")

    out += ["", "## Gaps, in order of harm", "", "| # | Kind | Gap | What to do |", "|---|---|---|---|"]
    out += [f"| {number[k]} | {g.kind} | **{g.title}.** {g.what} | {g.fix} |" for k, g in data.GAPS.items()]
    bare = [(mid, data.UNTESTED[mid].split()) for mid in docs if data.UNTESTED.get(mid)]
    out += ["", f"Moves without any test, {sum(len(b) for _, b in bare)} in all. A test of the simulator, of Go or of Swift counts:", "", "| Machine | Moves |", "|---|---|"]
    out += [f"| `{mid}` | {', '.join(f'`{t}`' for t in ids)} |" for mid, ids in bare]

    out += ["", "## Journeys", "", "Each one is walked over the machines: a move has to start where the last move of its machine ended. How a person sees it is the design, not always the app of today."]
    for n, j in enumerate(data.JOURNEYS, 1):
        out += ["", f"### {n}. {j.title}", "", "| Moves | What a person sees |", "|---|---|"]
        out += [f"| {' '.join(f'`{t}`' for t in ids.split())} | {text} |" for ids, text in j.steps]
        named = [str(number[g]) for g in sorted(j.gaps.split(), key=number.get)]
        out += ["", j.end + (f" Gap {', '.join(named)}." if named else "")]

    out += ["", "## States and moves"]
    for mid, d in docs.items():
        out += ["", f"### {d['title']} (`{mid}`)", "", "| State | Board | How a person gets there |", "|---|---|---|"]
        out += [f"| `{s}` | {board_cell(data.STATES[mid][s])} | {data.STATES[mid][s].how} |" for s in d["states"] if s in data.STATES.get(mid, {})]
        out += ["", "| Move | From | To | Sets it off | Board after it | Test |", "|---|---|---|---|---|---|"]
        for tid, src, event, _guard, _action, dst in d["rows"]:
            show = data.STATES[mid].get(dst)
            after = f"**Missing**, gap {number.get(data.MOVES[tid], '?')}" if tid in data.MOVES else "Not in the app" if isinstance(show, Hidden) else board_cell(show) if show else "**none**"
            verdict, test = proofs[tid]
            out.append(f"| `{tid}` | `{src}` | `{dst}` | `{event}`: {data.EVENTS.get(mid, {}).get(event, '**none**')} | {re.sub(r' [(][^)]*[)]', '', after)} | {'**none**' if verdict == 'gap' else test} |")
    return "\n".join(out) + "\n"


def self_test(docs: dict, boards: dict, proofs: dict) -> int:
    """Each thing taken away has to give its own error, and the untouched map none."""
    plain = {k: copy.deepcopy(getattr(flow_boards, k)) for k in ("STATES", "EVENTS", "MOVES", "ENDS", "UNTESTED", "GAPS", "JOURNEYS")}

    class Data:
        def __init__(self, **changed):
            self.__dict__.update({**copy.deepcopy(plain), **changed})

    no_board = copy.deepcopy(plain["STATES"])
    no_board["sm-handoff"]["with_agent"] = On("", "Jobs")
    no_gap = copy.deepcopy(plain["STATES"])
    no_gap["sm-device"]["joining"] = Missing("closed-gap", "Network")
    new_state = copy.deepcopy(docs)
    new_state["sm-handoff"]["states"].append("lost")
    drawn = copy.deepcopy(plain["STATES"])
    drawn["sm-handoff"]["lost"] = On("HandDone", "Jobs")
    trapped = copy.deepcopy(new_state)
    trapped["sm-handoff"]["rows"].append(("W38", "with_agent", "run_ok", "always", "none", "lost"))
    new_move = copy.deepcopy(docs)
    new_move["sm-handoff"]["rows"].append(("W99", "fixed", "request", "always", "none", "asking"))
    broken = (plain["JOURNEYS"][0].__class__("broken", (("W1 W38", "a jump"),), ""),)
    checks = [
        ("nothing changed", holes(docs, boards, proofs, Data()), None),
        ("the board name of a state is gone", holes(docs, boards, proofs, Data(STATES=no_board)), "sm-handoff.with_agent: no board, and no reason why not"),
        ("a board left the canvas", holes(docs, {b: t for b, t in boards.items() if b != "HandDoneLight"}, proofs, Data()), "sm-handoff.with_agent: no board HandDoneLight on the canvas"),
        ("a new state", holes(new_state, boards, proofs, Data()), "sm-handoff.lost: no board, and no reason why not"),
        ("a state with a board and no move", holes(new_state, boards, proofs, Data(STATES=drawn)), "sm-handoff.lost: no move goes in or out"),
        ("a state that nothing leaves", holes(trapped, boards, proofs, Data(STATES=drawn)), "sm-handoff.lost: no way out"),
        ("a new move without a test", holes(new_move, boards, {**proofs, "W99": ("gap", "none")}, Data()), "sm-handoff W99: no test"),
        ("a move lost its test", holes(docs, boards, {**proofs, "W38": ("gap", "none")}, Data()), "sm-handoff W38: no test"),
        ("a move has a test now", holes(docs, boards, {**proofs, "A18": ("proved", "TestX")}, Data()), "sm-apply A18: has a test now, take it out of UNTESTED"),
        ("a gap is gone, but a state still names it", holes(docs, boards, proofs, Data(STATES=no_gap)), "sm-device.joining: no gap closed-gap"),
        ("a journey jumps", holes(docs, boards, proofs, Data(JOURNEYS=broken)), "journey broken: W38 starts in with_agent, but sm-handoff is in asking"),
    ]
    failed = 0
    for label, errors, want in checks:
        good = not errors if want is None else want in errors
        failed += not good
        print(f"{'ok' if good else 'FAIL'}: {label}: {want or 'no hole'}" + ("" if good else f", got {errors}"))
    return 1 if failed else 0


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--check", action="store_true")
    ap.add_argument("--self-test", action="store_true")
    args = ap.parse_args()

    docs = machines_of((tests.DOCS / "design/STATE-MACHINES.md").read_text(encoding="utf-8"))
    boards = canvas_boards()
    proofs = matrix_rows(tests.build(set())[0])
    if args.self_test:
        return self_test(docs, boards, proofs)

    errors = holes(docs, boards, proofs, flow_boards)
    text = render(docs, boards, proofs, flow_boards)
    if not args.check:
        FLOW_MAP.write_text(text, encoding="utf-8")
    elif not FLOW_MAP.is_file() or FLOW_MAP.read_text(encoding="utf-8") != text:
        errors.append("FLOW-MAP.md is out of step, run flow_map.py")
    for e in errors:
        print(e)
    states = sum(len(d["states"]) for d in docs.values())
    print(f"flow map: {len(docs)} machines, {states} states, {sum(len(d['rows']) for d in docs.values())} moves, "
          f"{len(flow_boards.JOURNEYS)} journeys, {len(flow_boards.GAPS)} known gaps, {len(errors)} hole{'' if len(errors) == 1 else 's'}")
    return 1 if errors else 0


if __name__ == "__main__":
    raise SystemExit(main())
