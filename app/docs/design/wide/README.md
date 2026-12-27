# Mini Host, wider: samples and plan

Source for the boards of the wider app.

| File | What it is | The owner |
|---|---|---|
| `kinds.html` | How each attribute is shown, eight kinds, their stories, the journey | not answered yet |
| `app.html` | The clickable sample: seven legs, each story opens its screen | "must be incorporated into the design" |
| [`PLACES.md`](PLACES.md) | Where each kind stands in the app, the stories, the journey. `../wide-boards` reads it | |
| [`BUILD-PLAN.md`](BUILD-PLAN.md) | How the app is built from these boards: facts, states, data, slices, risks | said yes on 24 December to build it, with Home in the place of the old map page. Built |
| [`KINDS.md`](KINDS.md) | For each kind what is shown, where it is read, its right and its age. The ways through a trouble | |

[`../wide-compare`](../wide-compare) puts each picture of the app beside its board on one light page, and lists what has no partner. A state of `Fixtures/states` with the key `things` names its board and a scene of `Fixtures/noa`. A view slice adds its section to `thingsSections` in `StateFixture`, and then its states are drawn.

The boards come from [`../wide-boards`](../wide-boards) and stand on the canvas pages `10 Wider`. After the samples the owner said: the pictures look a little fake, and the kinds belong into the pages of the app. So a level is drawn in the thing itself, and each kind stands in its page of the app. The boards follow `app.html`, not `kinds.html`. Then the owner saw rendered devices: too real, they do not fit the design rules of the app, and only approximate. So the devices are flat signs in the hand of the logo now, see "Device signs" in [PLACES.md](PLACES.md).

The idea in one line: the thing itself says how it is. Each attribute has one way to be shown, on the map, in a list and in a report.
