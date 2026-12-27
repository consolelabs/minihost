"""Walk every path of the hand-to-agent machine, of the first start, of Add a machine and of a thing at home, restarts included, and check what no single move can show (stdlib only).

A case plays one list of events that somebody thought of. This plays all of them. Next to the machine it keeps the truth:
did the job fail, does launchd still say so, may the agent have the packet, did a new run fail. For the first start: is the
profile there, did the person say yes, does a company manage the Mac, what went already. After each event the
machine has to agree with it. The search is breadth first, so the path it prints is the shortest one.
"""

from __future__ import annotations

from collections import deque
from dataclasses import dataclass, replace

from machines import MACHINES, SimContext, handoff_back_to, handoff_failure_noted, handoff_is_open, thing_drawing

RESULTS = ("write_fail", "send_fail", "send_ok", "send_timeout")


@dataclass(frozen=True)
class World:
    """`state` and `back_to` are what the app knows. The rest is true whether the app knows it or not."""

    state: str = "none"
    back_to: str = ""
    noted: bool = False  # the app knows of a failure in the first 15 minutes after Send
    failure: str = "open"  # open, over (a good run, or the job is gone), seen (Noa let it go), lost (never sent, and launchd forgot it)
    looks_failed: bool = True  # launchd still shows the failure
    may_be_sent: bool = False  # the automation may have started for this failure
    new_failure: bool = False  # a run failed after the last send that started
    packet: bool = False  # a packet in handoff/ or taken/ names this job
    taken: bool = False  # bot watch took the packet of the send that runs now


def _step(world: World, event: str, faults: set[str], **ctx) -> tuple[World, tuple[str, ...]]:
    res = MACHINES["sm-handoff"].step(world.state, event, SimContext(handoff_back_to=world.back_to, handoff_looks_failed=world.looks_failed, handoff_taken=world.taken, handoff_failure_noted=world.noted, **ctx), faults)
    if res.impossible:
        raise AssertionError(f"{event} in {world.state}: {res.reason}")
    back = handoff_back_to(world.state, event, world.back_to, res.after, ctx.get("handoff_run_is_new", True), faults)
    # The job leaves the packet that was not sent. An earlier one that was sent stays where it is.
    packet = world.may_be_sent if res.action.startswith("release_file") else world.packet
    return replace(world, state=res.after, back_to=back, noted=handoff_failure_noted(res.action, world.noted, res.after), packet=packet, taken=world.taken and res.after == "sending"), res.violations


def _restart(world: World, faults: set[str], *, mac: bool, damaged: bool) -> tuple[World, tuple[str, ...]]:
    """A new process knows only what issues.json holds. An open card is not saved, the entry under it is."""
    saved = world.back_to if world.state == "asking" else "" if world.state == "none" else world.state
    back = world.back_to if world.state in ("sending", "not_sent", "not_sure") and "handoff_saved_back_guard" not in faults else ""
    noted = world.noted and not damaged and "handoff_saved_failure_guard" not in faults
    failure, looks = world.failure, world.looks_failed and not mac
    if failure == "open" and not saved and not looks:
        failure = "lost"  # nothing was sent, so there was no entry: the gap app-reads-runs in flow_boards.py
    if damaged:
        saved = back = ""
    res = MACHINES["sm-handoff"].step("none", "resume", SimContext(handoff_saved_state=saved, handoff_packet_found=damaged and world.packet, handoff_taken=world.taken and not damaged), faults)
    if damaged and not world.packet and failure == "open" and not looks:
        failure = "lost"  # no packet to make the entry from: the file could not be written, and issues.json is damaged too
    new = replace(world, taken=False, noted=noted, state=res.after, back_to=back if res.after in ("not_sent", "not_sure") else "", failure=failure, looks_failed=looks)
    if damaged:
        new = replace(new, new_failure=False)  # what happened after the send stood only in the damaged file
    return new, res.violations


def _next(world: World, faults: set[str]):
    """Every event that can come now: (name, the world after it, the invariants the single move breaks)."""
    machine = MACHINES["sm-handoff"]
    can = [e for e in machine.events if (world.state, e) not in machine.impossible and e != "resume"]
    for event in can:
        if event == "request":
            if world.state == "none" and not world.looks_failed:
                continue  # no button on a job that does not look failed
            yield event, *_step(world, event, faults)
        elif event == "run_ok":
            new, bad = _step(world, event, faults)
            if world.state == "sending":
                yield event, new, bad  # not looked at before the answer, the next read brings it again
            else:
                yield event, replace(new, failure="over", looks_failed=False, may_be_sent=False, new_failure=False, packet=False), bad
        elif event == "run_failed":
            for is_new, early in ((True, False), (True, True), (False, False)):
                if early and world.state != "with_agent":
                    continue
                if world.state in ("fixed", "failed_again") and not is_new:
                    continue
                new, bad = _step(world, event, faults, handoff_run_is_new=is_new, handoff_run_is_early=early)
                if world.state != "sending":
                    new = replace(new, failure="open", looks_failed=True, new_failure=world.new_failure or (is_new and world.may_be_sent))
                yield "run_failed (in the first 15 minutes)" if early else event if is_new else "run_failed (started before Send)", new, bad
        elif event == "ok_without_run":
            new, bad = _step(replace(world, looks_failed=False), event, faults)
            yield event, new, bad
        elif event == "job_gone":
            new, bad = _step(world, event, faults)
            over = {} if new.state == "sending" else {"failure": "over", "looks_failed": False, "may_be_sent": False, "new_failure": False, "packet": False}
            yield event, replace(new, **over), bad
        elif event == "packet_taken":
            if not world.packet:
                continue
            second = bool(world.back_to)
            if second or world.state in ("with_agent", "no_news", "failed_again", "fixed"):
                yield "packet_taken (the first one)", *_step(world, event, faults, handoff_first_taken=second)
            if world.state in ("sending", "not_sent", "not_sure"):
                new, bad = _step(world, event, faults)
                yield event, replace(new, may_be_sent=True, new_failure=False, taken=world.state == "sending"), bad
        elif event in RESULTS:
            new, bad = _step(world, event, faults)
            started = event in ("send_ok", "send_timeout")
            yield event, replace(new, may_be_sent=world.may_be_sent or started, new_failure=world.new_failure and not started, packet=world.packet or event != "write_fail"), bad
        elif event == "dismiss":
            new, bad = _step(world, event, faults)
            gone = new.state == "none"
            yield event, replace(new, failure="seen", may_be_sent=False, new_failure=False, packet=False) if gone and not world.looks_failed and world.failure == "open" else new, bad
        else:
            yield event, *_step(world, event, faults)

    if world.state == "none" and world.failure != "open":
        new = replace(World(), packet=world.packet)
        yield "the job fails (a new issue)", new, ()
    died = [("", world)]
    if world.state == "sending":  # the file is written first, then the automation starts
        died = [(" before the file is written", world), (" after the automation started", replace(world, may_be_sent=True, new_failure=False, packet=True))]
    for when, at in died:
        for mac in (False, True):
            for damaged in (False, True):
                yield f"the {'Mac' if mac else 'app'} restarts{when}{', issues.json is damaged' if damaged else ''}", *_restart(at, faults, mac=mac, damaged=damaged)


def _history(before: World, event: str, after: World, faults: set[str]) -> list[str]:
    bad = []
    if after.failure == "open" and after.state != "with_agent" and not handoff_is_open(after.state, after.looks_failed, faults):
        bad.append("I25")  # nobody works on it, and nothing on the screen says that it failed
    if event == "confirm" and after.state == "sending" and before.may_be_sent and not before.back_to:
        bad.append("I26")  # the agent may have it already, and the card did not say Send again
    if after.new_failure and (after.state == "no_news" or (after.state == "with_agent" and not after.noted)):
        bad.append("I27")  # it ran and failed since, so this state is older than the last run
    return bad


def _explore(start, following, history, faults: set[str]) -> tuple[int, dict[str, str]]:
    """How many different worlds were reached, and invariant -> the shortest path that breaks it."""
    paths = {start: ()}
    queue, broken = deque([start]), {}
    while queue:
        world = queue.popleft()
        for event, after, bad in following(world, faults):
            path = (*paths[world], event)
            for inv in (*bad, *history(world, event, after, faults)):
                broken.setdefault(inv, " > ".join(path) + f" = {after.state}")
            if after not in paths:
                paths[after] = path
                queue.append(after)
    return len(paths), broken


def explore_handoff(faults: set[str]) -> tuple[int, dict[str, str]]:
    return _explore(World(), _next, _history, faults)


@dataclass(frozen=True)
class Start:
    """The first start. `saved` and `saved_yes` are what the app wrote down, the rest is true whether the app knows it or not."""

    state: str = "welcome"
    saved: str = ""  # the last state that was written. A removal keeps it in a note next to the profile
    profile: bool = False
    saved_yes: bool = False  # the yes in the profile
    yes: bool = False  # the person said yes, and did not take it back
    company: bool = False
    change_open: bool = False
    removed: bool = False  # something went, and Remove is not over


def _setup_step(world: Start, event: str, faults: set[str], **ctx) -> tuple[Start, tuple[str, ...]]:
    res = MACHINES["sm-setup"].step(world.state, event, SimContext(setup_profile_saved=world.profile, setup_may_change=world.saved_yes, setup_company_mac=world.company, setup_change_open=world.change_open, setup_removed_some=world.removed, **ctx), faults)
    if res.impossible:
        raise AssertionError(f"{event} in {world.state}: {res.reason}")
    new = replace(world, state=res.after, saved=world.saved if res.after in ("sample", "scanning", "trying") else "" if res.after == "welcome" else res.after)
    if world.state == "scanning" and res.after == "watching":
        new = replace(new, profile=True)
    if event == "allow_changes" and res.after == "managing":
        new = replace(new, yes=True, saved_yes=True)
    if res.after == "watching":  # watching has no rights: what was allowed goes
        new = replace(new, yes=False, saved_yes=False)
    if world.state == "leaving" and event == "stop":
        new = replace(new, removed=False)
    return new, res.violations


def _setup_next(world: Start, faults: set[str]):
    machine = MACHINES["sm-setup"]
    for event in (e for e in machine.events if (world.state, e) not in machine.impossible and e != "resume"):
        if event == "scan_slow":
            for some in (False, True):
                yield f"scan_slow ({'a part' if some else 'nothing'} was found)", *_setup_step(world, event, faults, setup_found_some=some)
        elif event == "leave_fail":
            new, bad = _setup_step(world, event, faults)
            yield "leave_fail (nothing went)", new, bad
            yield "leave_fail (the profile stays, another thing went)", replace(new, removed=True), bad
            yield "leave_fail (the profile went)", replace(new, removed=True, profile=False, yes=False, saved_yes=False), bad
        elif event == "leave_ok":
            new, bad = _setup_step(world, event, faults)
            yield event, replace(new, saved="", profile=False, yes=False, saved_yes=False, change_open=False, removed=False), bad
        elif event == "leave_there":  # the button comes with the sheet that says what is left. The note goes, what is left stays
            new, bad = _setup_step(world, event, faults)
            yield event, replace(new, saved="", removed=False), bad
        elif event == "bring_profile":
            for good in (True, False):
                yield event, *_setup_step(world, event, faults, setup_profile_ok=good)
        else:
            yield event, *_setup_step(world, event, faults)

    if world.state == "managing":
        yield f"a change is {'finished' if world.change_open else 'cut off'}", replace(world, change_open=not world.change_open), ()
    if world.saved_yes:
        yield "an older profile comes back, without the yes", replace(world, yes=False, saved_yes=False), ()
    yield f"a company {'lets the Mac go' if world.company else 'takes over the Mac'}", replace(world, company=not world.company), ()
    if world.state != "left":
        for good in (True, False):
            at = world if good else replace(world, profile=False, yes=False, saved_yes=False)  # a damaged profile is kept, and not read
            at = replace(at, state="welcome")
            new, bad = _setup_step(at, "resume", faults, setup_saved_state=world.saved, setup_profile_ok=good)
            yield f"the app restarts{'' if good else ', the profile is damaged'}", replace(new, removed=new.removed and new.state == "leaving"), bad


def _setup_history(before: Start, event: str, after: Start, faults: set[str]) -> list[str]:
    bad = []
    enters = after.state == "managing" and (before.state != "managing" or event.startswith(("allow", "the app restarts")))
    if enters and not after.yes:
        bad.append("I29")
    if enters and after.company:
        bad.append("I30")
    if after.state in ("watching", "trying", "managing") and not after.profile:
        bad.append("I36")
    return bad


def explore_setup(faults: set[str]) -> tuple[int, dict[str, str]]:
    return _explore(Start(), _setup_next, _setup_history, faults)


@dataclass(frozen=True)
class Adding:
    """Add a machine, one sheet after the other. `key` is the half of the key on this Mac, or a typed secret, for a machine that is not saved yet."""

    state: str = "closed"
    there: bool = False  # the machine of the open sheet stands in the list
    key: bool = False
    works: bool = False  # it passed the check
    up_only: bool = False  # the person chose Only up or down, or the kind has no place


def _add_next(world: Adding, faults: set[str]):
    machine = MACHINES["sm-add"]
    if world.state == "needs" and not world.there and not world.key:
        yield "the command ran, or a secret was typed", replace(world, key=True, works=False), ()
    for event in (e for e in machine.events if (world.state, e) not in machine.impossible):
        for there in {"ask": (False, True), "repair": (True,)}.get(event, (world.there,)):
            res = machine.step(world.state, event, SimContext(add_there_already=there, add_secret_works=world.works), faults)
            gone = "delete_the_key" in res.action or "forget_the_key" in res.action
            saved = event == "add"  # what is saved belongs to the machine of the list from now on
            key = world.key and not gone and not saved
            new = Adding(res.after, there and res.after not in ("closed", "address"), key, key and (world.works or event == "check_ok"), res.after == "ready" and event != "check_ok")
            yield f"{event}{' (it is in the list)' if event == 'ask' and there else ''}", new, res.violations


def _add_history(before: Adding, event: str, after: Adding, faults: set[str]) -> list[str]:
    bad = []
    if after.key and after.state in ("closed", "address"):
        bad.append("I46")
    if after.key and after.up_only:
        bad.append("I47")
    if after.there and after.state == "ready":
        bad.append("I40")
    return bad


def explore_add(faults: set[str]) -> tuple[int, dict[str, str]]:
    return _explore(Adding(), _add_next, _add_history, faults)


@dataclass(frozen=True)
class Thing:
    """One thing at home. All but `state` is the truth beside the machine: what was read since it last came back."""

    state: str = "not_seen"
    what: bool = False
    alive: bool = False  # it answered again after it was known, or gave a number
    numbers: bool = False
    cable: bool = False
    fresh: bool = False  # it answered in the last scan
    refused: bool = False  # the person said: not mine


def _thing_next(world: Thing, faults: set[str]):
    machine = MACHINES["sm-thing"]
    for event in (e for e in machine.events if (world.state, e) not in machine.impossible):
        res = machine.step(world.state, event, SimContext(thing_numbers=world.numbers), faults)
        new = replace(world, state=res.after)
        if event == "answers" and world.state in ("known", "linked"):
            new = replace(new, alive=True)
        elif event == "answers":   # it comes back: what was read before is read again
            new = replace(new, alive=False, numbers=False, cable=False, fresh=True)
        elif event == "silent":
            new = replace(new, alive=False, fresh=False)
        elif event in ("cable", "cable_gone"):
            new = replace(new, cable=event == "cable")
        elif event in ("says_what", "told"):
            new = replace(new, what=True)
        elif event == "numbers":
            new = replace(new, alive=True, numbers=True)
        elif event in ("not_mine", "mine", "remove"):   # all that was read is forgotten
            new = Thing(res.after, fresh=event == "mine", refused=event == "not_mine")
        yield event, Thing() if res.after == "not_seen" else new, res.violations


def _thing_history(before: Thing, event: str, after: Thing, faults: set[str]) -> list[str]:
    shown = thing_drawing(after.state, after.alive, after.numbers, after.cable, faults)
    allowed = {"guess", "pale", "count"} | ({"shape"} if after.what else set()) | ({"light"} if after.alive else set()) | ({"level"} if after.numbers else set()) | ({"cable"} if after.cable else set())
    bad = [] if shown <= allowed else ["I51"]
    if not after.fresh and "light" in shown or after.state == "old" and ("pale" not in shown or "level" in shown):
        bad.append("I52")
    if after.refused and shown != {"count"}:
        bad.append("I53")
    return bad


def explore_thing(faults: set[str]) -> tuple[int, dict[str, str]]:
    return _explore(Thing(), _thing_next, _thing_history, faults)
