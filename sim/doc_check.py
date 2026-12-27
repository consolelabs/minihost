"""Verify STATE-MACHINES.md and SYSTEM-DESIGN.md match sim/machines.py (stdlib only)."""

from __future__ import annotations

import json
import re
from pathlib import Path

from machines import HANDOFF_ENTRY_FIELDS, MachineDef

DEFAULT_STATE_MACHINES_DOC = Path(__file__).resolve().parent.parent / "docs" / "design/STATE-MACHINES.md"
DEFAULT_SYSTEM_DESIGN_DOC = Path(__file__).resolve().parent.parent / "docs" / "SYSTEM-DESIGN.md"

_SECTION_RE = re.compile(r"^##\s+\d+\.\s+.+\(`(sm-[a-z-]+)`\)\s*$")
_TICK_RE = re.compile(r"`([^`]+)`")
_UML_BLOCK_RE = re.compile(r"```uml\n(.*?)```", re.S)
_STATE_ITEM_RE = re.compile(r"^\s*-\s*\{[^}]*\bname:\s*([a-z_]+)", re.M)
_TRANS_ITEM_RE = re.compile(
    r"^\s*-\s*\{[^}]*\bfrom:\s*([a-z_]+)[^}]*\bto:\s*([a-z_]+)[^}]*\bevent:\s*([a-z_]+(?: / [a-z_]+)*)",
    re.M,
)


def _first_tick(cell: str) -> str:
    m = _TICK_RE.search(cell)
    return m.group(1).strip() if m else cell.strip()


def _parse_state_machines_md(text: str) -> dict[str, dict]:
    parsed: dict[str, dict] = {}
    cur_machine: str | None = None
    cur_sub: str | None = None

    for raw in text.splitlines():
        m = _SECTION_RE.match(raw)
        if m:
            cur_machine = m.group(1)
            cur_sub = None
            parsed[cur_machine] = {
                "states": [],
                "events": [],
                "transitions": [],
                "impossible": set(),
            }
            continue
        if cur_machine is None:
            continue
        if raw.startswith("### "):
            cur_sub = raw[4:].strip().lower()
            continue
        if not raw.startswith("|") or raw.startswith("|---"):
            continue
        cells = [c.strip() for c in raw.strip("|").split("|")]
        if cells[0] in ("State", "Event", "ID"):
            continue

        entry = parsed[cur_machine]
        if cur_sub == "states" and len(cells) >= 2:
            entry["states"].append(_first_tick(cells[0]))
        elif cur_sub == "events" and len(cells) >= 2:
            entry["events"].append(_first_tick(cells[0]))
        elif cur_sub == "transitions" and len(cells) >= 6:
            tid = _first_tick(cells[0])
            src = _first_tick(cells[1])
            ev = _first_tick(cells[2])
            action = _first_tick(cells[4])
            dst = _first_tick(cells[5])
            entry["transitions"].append((tid, src, ev, action, dst))
        elif cur_sub == "impossible pairs" and len(cells) >= 3:
            st = _first_tick(cells[0])
            for ev in _TICK_RE.findall(cells[1]):
                entry["impossible"].add((st, ev))
    return parsed


def _parse_system_design_uml(text: str) -> dict[str, dict]:
    """One machine may span sheets (sm-host, sm-host-restore) and one edge may carry "a / b"."""
    found: dict[str, dict] = {}
    for block in _UML_BLOCK_RE.findall(text):
        id_m = re.search(r"^id:\s*(\S+)", block, re.M)
        type_m = re.search(r"^type:\s*(\S+)", block, re.M)
        if not id_m or not type_m or type_m.group(1) != "state":
            continue
        entry = found.setdefault("-".join(id_m.group(1).split("-")[:2]), {"states": set(), "edges": set()})
        entry["states"].update(_STATE_ITEM_RE.findall(block))
        for src, dst, events in _TRANS_ITEM_RE.findall(block):
            entry["edges"].update((src, dst, ev) for ev in events.split(" / "))
    return found


def check_doc_drift(
    machines: dict[str, MachineDef],
    state_machines_doc: Path = DEFAULT_STATE_MACHINES_DOC,
    system_design_doc: Path = DEFAULT_SYSTEM_DESIGN_DOC,
) -> list[str]:
    """Compare live Python tables against STATE-MACHINES.md and SYSTEM-DESIGN.md."""
    errors: list[str] = []

    if not state_machines_doc.is_file():
        return [f"missing doc: {state_machines_doc}"]
    sm_text = state_machines_doc.read_text(encoding="utf-8")
    sm_parsed = _parse_state_machines_md(sm_text)

    example = re.search(r"```json\n(\{\s*\"schema_version\": 1,\s*\"entries\".*?)```", sm_text, re.S)
    fields = tuple(json.loads(example[1])["entries"][0]) if example else ()
    if set(fields) != set(HANDOFF_ENTRY_FIELDS):
        errors.append(f"STATE-MACHINES.md issues.json differs: {sorted(set(fields) ^ set(HANDOFF_ENTRY_FIELDS))}")

    for name, m in machines.items():
        doc = sm_parsed.get(name)
        if doc is None:
            errors.append(f"STATE-MACHINES.md missing section for {name}")
            continue
        if tuple(doc["states"]) != m.states:
            errors.append(f"STATE-MACHINES.md {name} states drift: doc={doc['states']} sim={list(m.states)}")
        if tuple(doc["events"]) != m.events:
            errors.append(f"STATE-MACHINES.md {name} events drift: doc={doc['events']} sim={list(m.events)}")

        sim_rows = []
        for tr in m.transitions:
            if tr.id.endswith("_fault"):
                continue
            action = tr.action if isinstance(tr.action, str) else "begin_upgrade"
            dst = tr.dst if isinstance(tr.dst, str) else "upgrading"
            sim_rows.append((tr.id, tr.src, tr.event, action, dst))

        if doc["transitions"] != sim_rows:
            doc_set = set(doc["transitions"])
            sim_set = set(sim_rows)
            only_doc = sorted(doc_set - sim_set)
            only_sim = sorted(sim_set - doc_set)
            errors.append(
                f"STATE-MACHINES.md {name} transitions drift: doc_only={only_doc} sim_only={only_sim}"
            )

        sim_imp = set(m.impossible.keys())
        if doc["impossible"] != sim_imp:
            errors.append(
                f"STATE-MACHINES.md {name} impossible drift: "
                f"doc_only={sorted(doc['impossible'] - sim_imp)} "
                f"sim_only={sorted(sim_imp - doc['impossible'])}"
            )

    if not system_design_doc.is_file():
        errors.append(f"missing doc: {system_design_doc}")
        return errors
    sd_parsed = _parse_system_design_uml(system_design_doc.read_text(encoding="utf-8"))
    for name, m in machines.items():
        uml = sd_parsed.get(name)
        if uml is None:
            errors.append(f"SYSTEM-DESIGN.md missing state block for {name}")
            continue
        if uml["states"] != set(m.states):
            errors.append(
                f"SYSTEM-DESIGN.md {name} states drift: "
                f"uml_only={sorted(uml['states'] - set(m.states))} "
                f"sim_only={sorted(set(m.states) - uml['states'])}"
            )
        sim_edges = {
            (tr.src, tr.dst, tr.event)
            for tr in m.transitions
            if not tr.id.endswith("_fault") and isinstance(tr.dst, str) and tr.src != tr.dst
        }
        if uml["edges"] != sim_edges:
            errors.append(
                f"SYSTEM-DESIGN.md {name} edges drift: "
                f"uml_only={sorted(uml['edges'] - sim_edges)} "
                f"sim_only={sorted(sim_edges - uml['edges'])}"
            )

    return errors
