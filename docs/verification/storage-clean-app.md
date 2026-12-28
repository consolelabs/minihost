# Verification: Clean Up in the card Storage

The button on the card, the sheet (check, list, run, result) and the setting. The command behind it has its own proof in `storage-clean.md`.

```
Command: TZ=UTC swift test --package-path app
Exit: 0
Output:
RESULT
Verdict: PASS

Command: bash app/scripts/build.sh --out DIR --team TEAM --new-starter
Exit: 0
Output:
build.sh: size: 16869308 bytes of 16871000, window program 6747360, helper 9850576
Verdict: PASS

Command: the design checks of app/scripts/test-mini-host-app.sh (sync, layout, model, screen, flow, other, wide, storage and map boards, walk-check, trace, flow map)
Exit: 0
Output:
0 out of step
Verdict: PASS
```

## What the tests hold

- Every word of the six drawn states of the sheet stands on its board: title, text, rows, sums, hints and buttons. The states add up from the made-up folders.
- Nothing is removed without a press on the button of a list, one press is one run, and only the things with a check go. Without a check nothing can start.
- A list keeps its way when the setting changes. A setting that nobody knows means the Trash.
- Cancel ends the check, and a late list opens nothing. During a run the sheet stays, and Stop asks the command to end after its folder.
- The result comes from the record on the disk. Without a run in the record the sheet says that nothing was changed.

## Negative control

NEGATIVE

## Not proved

No picture was drawn on this Mac. The look in light and dark, a real press on each button, Open Trash and Put Back in Finder need the walk on a virtual machine. The parts of `test-mini-host-app.sh` that start a hidden browser did not run.
