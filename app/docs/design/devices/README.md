# Drawn devices

`devices.mjs` and `kinds.mjs` are the drawings of Runnerpool too, so both apps show the same devices: a drawn device whose light is the state.

- `picture(name, { state, w })` gives the drawing as SVG. From 40 px on. `sign(name, { w })` gives the one-colour mark for smaller places.
- The word of the state and the word of the device always stand beside it.
- `kinds.mjs` says which value of a machine gives which device. Without a value it is "Not known", never a guess.

`draw.mjs` turns the devices that the boards of Mini Host use into `drawn.json`, and `../other-boards` reads that file. `./draw.mjs --check` fails when it is stale. A new machine or a new size: add it to `MACHINES` or `USED` there. A picture that no board shows is refused.
