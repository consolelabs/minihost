# Mini Host, the move to Apple's model

The owner's choice, 30 December 2026: the native look. The window has the sidebar, the toolbar and the Settings window of macOS, see "The page" in [BRAND.md](../BRAND.md#the-page). The choice of 22 December, to keep the older look, is over. The coloured tiles went with the page All groups. This folder stays as the reference of what Apple asks. The SwiftUI prototype was removed, because it did not fit the core of the app any more.

| File | What it is |
|---|---|
| [AUDIT.md](AUDIT.md) | What Apple asks, what the app does, the fix, the four choices with what the owner picked, and what is still worth doing |
| [tokens-native.json](tokens-native.json) | Role to Apple colour or text style; fixed values only for Mini Host's own meaning |
| [contrast/](contrast/) | `contrast.py --check` tests every text and background pair, `--resolve` measures the system colours again |
| [make-boards](make-boards) | Writes the board `AppleAudit` of the canvas. The boards of the tokens and of two choices left it on 28 December |
