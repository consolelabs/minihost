// From what a machine reports to our word and our drawing. A device stands here only when a value names it.
// Read on 23 December 2026: support.apple.com 102852, 102231, 102887, 108054, 102869, 108052 (Model Identifier). DMTF DSP0134 3.7.0, table 17 (chassis types) and the byte "Height".
// Linux v6.12: drivers/firmware/dmi-id.c (chassis_type, product_name, product_family), arch/arm64/boot/dts (model). Devicetree specification, chapter 3 (chassis-type). internal/hostkind (host_kind).
import { WORD } from './devices.mjs';

const ID = {
  mini: 'Mac16,10 Mac16,11 Mac17,16 Mac18,5', miniwide: 'Mac14,3 Mac14,12', studio: 'Mac13,1 Mac13,2 Mac14,13 Mac14,14 Mac15,14 Mac16,9 Mac17,14 Mac17,15', macpro: 'Mac14,8', imac: 'Mac15,4 Mac15,5 Mac16,2 Mac16,3 Mac18,3 Mac18,4',
  air: 'Mac14,2 Mac14,15 Mac15,12 Mac15,13 Mac16,12 Mac16,13 Mac17,3 Mac17,4', pro: 'Mac14,5 Mac14,6 Mac14,7 Mac14,9 Mac14,10 Mac15,3 Mac15,6 Mac15,7 Mac15,8 Mac15,9 Mac15,10 Mac15,11 Mac16,1 Mac16,5 Mac16,6 Mac16,7 Mac16,8 Mac17,2 Mac17,6 Mac17,7 Mac17,8 Mac17,9 Mac17,10 Mac17,11 Mac17,12 Mac17,13 Mac18,1',
};
const MAC = Object.fromEntries(Object.entries(ID).flatMap(([d, l]) => l.split(' ').map((x) => [x, d])));
const NAMED = [[/^VirtualMac/, 'vm'], [/^Macmini/, 'miniwide'], [/^MacBookAir/, 'air'], [/^MacBookPro/, 'pro'], [/^MacBook/, 'macbook'], [/^iMac/, 'imac'], [/^MacPro/, 'macpro']];
const is = (dev, word = WORD[dev]) => ({ dev, word });
const mac = (d) => d === 'air' ? is('macbook', 'MacBook Air') : d === 'pro' ? is('macbook', 'MacBook Pro') : d ? is(d) : is('unknown', 'Mac');
const server = (u) => u >= 4 ? is('rack4', u === 4 ? undefined : `${u}U server`) : u >= 2 ? is('rack2', `${u}U server`) : u === 1 ? is('rack1') : is('rack');
const laptop = (os) => is(os === 'windows' ? 'winlap' : 'linlap');
const CASE = { 3: ['tower', 'Desktop PC'], 4: ['sff'], 5: ['sff'], 6: ['tower'], 7: ['tower'], 11: ['tabletpc', 'Handheld PC'], 13: ['aio'], 15: ['sff'], 16: ['sff'], 24: ['sff'], 26: ['blade', 'Server module'], 27: ['blade', 'Server module'], 28: ['blade'], 29: ['blade', 'Blade enclosure'], 30: ['tabletpc'], 32: ['tabletpc'], 33: ['minipc', 'Embedded PC'], 34: ['minipc', 'Embedded PC'], 35: ['minipc'], 36: ['minipc', 'Stick PC'] };
const TREE = { desktop: () => is('tower', 'Desktop PC'), laptop, convertible: laptop, server: () => is('rack', 'Server'), 'all-in-one': () => is('aio'), tablet: () => is('tabletpc'), handheld: () => is('tabletpc', 'Handheld PC'), embedded: () => is('armboard') };
/** r: { os: 'macos' | 'linux' | 'windows', host_kind, model (hw.model), chassis (SMBIOS), height (SMBIOS, in U), product, family, tree (device tree model), tree_case (device tree chassis-type) } */
export function deviceOf(r) {
  if (r.host_kind === 'vps') return is('vps');
  if (r.host_kind === 'vm') return is('vm');
  if (r.model) return mac(MAC[r.model] || (NAMED.find(([x]) => x.test(r.model)) || [])[1]);
  const apple = /^Apple (Mac mini|Mac Studio|MacBook Air|MacBook Pro|iMac|Mac Pro)/.exec(r.tree || ''); // Linux on a Mac
  if (apple) return mac({ 'Mac mini': 'miniwide', 'Mac Studio': 'studio', 'MacBook Air': 'air', 'MacBook Pro': 'pro', iMac: 'imac', 'Mac Pro': 'macpro' }[apple[1]]);
  const c = r.chassis & 127, carried = [8, 9, 10, 14, 31].includes(c), name = `${r.product || ''} ${r.family || ''}`;
  if (/DGX.Spark/i.test(name) || /^NVIDIA Jetson AGX/.test(r.tree || '')) return is('aibox');
  if (carried) return laptop(r.os);
  if (/\bWorkstation\b|\bPrecision\b|\bThinkStation\b/i.test(name) && ![13, 23, 30, 32].includes(c)) return is('workst'); // "Precision" is also the name of laptops: the case was asked first
  if (c === 17) return r.height ? server(r.height) : is('rack', 'Server');
  if (c === 23 || c === 25) return server(r.height);
  if (c === 22) return r.height ? server(r.height) : is('nas');
  if (CASE[c]) return is(...CASE[c]);
  if (TREE[r.tree_case]) return TREE[r.tree_case](r.os);
  return r.tree ? is('armboard') : is('unknown');
}
// The table of NodeDevices. t is what stands in the first column, r an example of it: the drawing and the word come from deviceOf(), so the table cannot say something else than the rule.
export const TABLE = [
  ['Mac', 'hw.model', [
    ['Mac16,10, Mac16,11, Mac17,16, Mac18,5', { model: 'Mac16,11' }, 'The small one, since 2024'],
    ['Macmini to 9,1, Mac14,3, Mac14,12', { model: 'Mac14,3' }, 'The wide one, to 2023'],
    ['Mac13,1 and 7 more', { model: 'Mac13,1' }, ''], ['MacBookAir, Mac14,2 and 7 more', { model: 'Mac14,2' }, 'One drawing for all MacBooks'], ['MacBookPro, Mac14,7 and 26 more', { model: 'Mac14,7' }, ''],
    ['iMac, Mac15,4 and 5 more', { model: 'Mac15,4' }, ''], ['MacPro, Mac14,8', { model: 'Mac14,8' }, 'The one for a rack reports the same'], ['VirtualMac', { model: 'VirtualMac2,1' }, ''], ['An identifier that is not in the table', { model: 'Mac99,1' }, 'A new Mac, until we add it'],
  ]],
  ['Kind of host', 'host_kind', [['vps', { host_kind: 'vps' }, 'The name of a provider that we know'], ['vm', { host_kind: 'vm' }, 'Yours or rented: the machine cannot say']]],
  ['Boards', 'device tree: model, chassis-type', [
    ['Any model, such as "Raspberry Pi 5"', { tree: 'Raspberry Pi 5' }, ''], ['NVIDIA Jetson AGX', { tree: 'NVIDIA Jetson AGX Orin Developer Kit' }, 'It is a box, not a bare board'], ['Apple Mac mini, and the other Macs', { tree: 'Apple Mac mini (M1, 2020)' }, 'Linux on a Mac'], ['laptop', { os: 'linux', tree: 'Pine64 Pinebook Pro', tree_case: 'laptop' }, 'chassis-type wins over the model'],
  ]],
  ['Name of the PC', 'product_name, product_family', [['NVIDIA_DGX_Spark', { product: 'NVIDIA_DGX_Spark' }, 'A desk computer for AI work'], ['Workstation, Precision, ThinkStation', { product: 'HP xw4600 Workstation', chassis: 6 }, 'Only when the case is no laptop']]],
  ['PC, Linux and Windows', 'chassis type, SMBIOS', [
    ['6, 7 tower', { chassis: 7 }, ''], ['3 desktop', { chassis: 3 }, 'Makers write 3 for many cases'], ['4, 5, 15, 16, 24 low, flat, small', { chassis: 4 }, ''], ['13 all in one', { chassis: 13 }, ''], ['8, 9, 10, 14, 31 on Windows', { os: 'windows', chassis: 10 }, 'Notebook, convertible'], ['8, 9, 10, 14, 31 on Linux', { os: 'linux', chassis: 10 }, ''],
    ['30, 32 tablet, detachable', { chassis: 30 }, ''], ['11 hand held', { chassis: 11 }, 'Nearest drawing'], ['35 mini PC', { chassis: 35 }, ''], ['36 stick PC', { chassis: 36 }, 'Nearest drawing'], ['33, 34 gateway, embedded', { chassis: 34 }, 'Nearest drawing'],
  ]],
  ['Server, Linux and Windows', 'chassis type and height, SMBIOS', [
    ['23, 25 rack, height 1', { chassis: 23, height: 1 }, ''], ['23, 25 rack, height 2 or 3', { chassis: 23, height: 2 }, 'The word has the number'], ['23, 25 rack, height 4 and more', { chassis: 23, height: 4 }, 'The word has the number'], ['23, 25 rack, height 0', { chassis: 23, height: 0 }, '0 means not given'], ['17 main server chassis', { chassis: 17 }, 'With a height: as 23'],
    ['28 blade', { chassis: 28 }, ''], ['29 blade enclosure', { chassis: 29 }, 'Nearest drawing'], ['26, 27 Compact PCI, ATCA', { chassis: 26 }, 'Nearest drawing'], ['22 storage chassis', { chassis: 22 }, 'A NAS. With a height: as 23'],
  ]],
  ['Everything else', '', [['1, 2, 12, 18 to 21, or no value', { chassis: 2 }, 'Never a guess']]],
];
