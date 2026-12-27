# Figures

Rendered from the `uml` blocks in [SYSTEM-DESIGN.md](../SYSTEM-DESIGN.md). Never edit an SVG here. Change the block, then run from the repo root. The renderer `doc-figures` is not in this repo, so a person without it changes the block and says so in the pull request:

```bash
doc-figures render --format svg docs/SYSTEM-DESIGN.md docs/figures
python3 sim/trace.py
python3 sim/flow_map.py
app/docs/design/model-boards
app/docs/design/layout
```

The first command renders one SVG per block. The second writes [TEST-MATRIX.md](../specs/TEST-MATRIX.md) from the state machines and the test files. The third writes [FLOW-MAP.md](../design/FLOW-MAP.md): board, test and way in for every state. The fourth writes the `Tech*` boards of the Mini Host design canvas: figures, marked tables, state tables and the matrix. The last one places them. A new block or marked table also needs a line in the `BOARDS` list of `model-boards`, and its board needs a place in `canvas/plan.json`. Both refuse a missing one.

Check that nothing is out of step (no browser):

```bash
DOC_FIGURES_ROOT=$PWD doc-figures check docs/SYSTEM-DESIGN.md docs/figures
python3 sim/trace.py --check
python3 sim/flow_map.py --check
app/docs/design/model-boards --check
```
