# Mini Host, the move to Apple's model

The owner's choice, 22 December: keep today's look and the coloured tiles, and put the check time under the window title. The native look is not built; this folder stays as a reference. The SwiftUI prototype was removed, because it did not fit the core of the app any more.

| File | What it is |
|---|---|
| [AUDIT.md](AUDIT.md) | What Apple asks, what the app does, the fix, the four choices with what the owner picked, and what is still worth doing |
| [tokens-native.json](tokens-native.json) | Role to Apple colour or text style; fixed values only for Mini Host's own meaning |
| [contrast/](contrast/) | `contrast.py --check` tests every text and background pair, `--resolve` measures the system colours again |
| [make-boards](make-boards) | Writes the board `AppleAudit` of the canvas. The boards of the tokens and of two choices left it on 28 December |
