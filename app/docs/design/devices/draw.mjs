#!/usr/bin/env node
/* Turn the devices that the boards use into drawn.json, for the generators that are not JavaScript.

  devices/draw.mjs           write drawn.json
  devices/draw.mjs --check   change nothing, exit 1 when drawn.json is out of step with devices.mjs, kinds.mjs or this file

MACHINES says what each made up machine reports. The drawing and its word come from deviceOf() in kinds.mjs, so a board cannot
draw a device that no value names. USED is every picture on a board: other-boards refuses one that is not here, and one that no board uses. */
import { existsSync, readFileSync, writeFileSync } from 'node:fs';
import { DEVCSS, picture, sign } from './devices.mjs';
import { deviceOf } from './kinds.mjs';

const MACHINES = {
  studio: { model: 'Mac16,11' }, moved: { model: 'Mac16,10' }, air: { model: 'Mac16,12' }, garage: { os: 'linux', chassis: 35 }, attic: { chassis: 22 }, backup: { chassis: 22 }, shop: { host_kind: 'vps' },
  work: { model: 'Mac16,1' }, unknown: {},
};
// size -> width, height and the states it is drawn in. plain: no light, for a place where no word says the state
const SIZES = { first: [196, 132], band: [100, 70], head: [84, 62], row: [44, 34] };
const USED = {
  first: { mini: 'plain' }, band: { mini: 'trouble', macbook: 'offline' }, head: { mini: 'sleeps ready trouble', macbook: 'ready', minipc: 'ready', nas: 'ready' },
  row: { mini: 'plain trouble', macbook: 'offline', minipc: 'plain trouble', nas: 'plain trouble', vps: 'plain ready' },
};
// Only the still parts of the style: no glow and no turn. The dark names of Runnerpool become the ones of Mini Host.
const css = DEVCSS.replace(/@keyframes[^{]*\{(?:[^{}]*\{[^{}]*\})*[^{}]*\}|@media[^{]*\{(?:[^{}]*\{[^{}]*\})*[^{}]*\}/g, '').replaceAll('.ui.dark', '.mh.dark').match(/[^{}]+\{[^{}]*\}/g).map((r) => r.trim())
  .filter((r) => /^(\.mh\.dark )?\.dl[ .{]/.test(r) && !/works|slow/.test(r)).join('\n');
const svg = Object.fromEntries(Object.entries(USED).flatMap(([size, of]) => Object.entries(of).flatMap(([dev, states]) => states.split(' ').map((state) => {
  const [w, h] = SIZES[size];
  return [`${dev} ${state} ${size}`, picture(dev, { state, w, h, tight: true, id: `d-${dev}-${state}-${size}-` })];
}))));
const machines = Object.fromEntries(Object.entries(MACHINES).map(([name, r]) => [name, deviceOf(r)]));
const text = JSON.stringify({ note: 'Written by draw.mjs. Never edit it by hand.', css, machines, unknown: sign('unknown', { w: 30 }), svg }, null, 1) + '\n';

const file = new URL('./drawn.json', import.meta.url), same = existsSync(file) && readFileSync(file, 'utf8') === text, args = process.argv.slice(2);
if (args.length > 1 || (args[0] && args[0] !== '--check')) { console.error('draw.mjs: want nothing or --check'); process.exit(2); }
if (!args[0] && !same) writeFileSync(file, text);
console.log(`draw.mjs: ${Object.keys(svg).length} pictures, ` + (same ? 'in step' : args[0] ? 'drawn.json is out of step' : 'written'));
process.exit(args[0] && !same ? 1 : 0);
