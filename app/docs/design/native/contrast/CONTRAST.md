# Contrast of every text and background pair

Written by [contrast.py](contrast.py). Do not edit by hand. `low` means under the minimum: 4.5, or 7 for a fixed native colour with Increase Contrast.

## Today's tokens

`tokens.json` has no value for Increase Contrast, so with that setting on the numbers stay the same.

### Light

| Text | surfaceBG | windowBG | canvasBG | surface2BG | sidebarBG | subtleBG | hoverBG | selectedBG | accentSoft | okSoft | warnSoft | attnBG | errSoft |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| ink1 | 14.1 | 15.1 | 15.1 | 14.6 | 14.5 | 12.5 | 13.2 | 12.0 | 12.5 | 12.2 | 12.5 | 13.4 | 11.9 |
| ink2 | 10.3 | 11.0 | 11.0 | 10.6 | 10.5 | 9.1 | 9.6 | 8.7 | 9.1 | 8.9 | 9.1 | 9.7 | 8.6 |
| ink3 | 5.3 | 5.6 | 5.6 | 5.4 | 5.4 | 4.7 | 4.9 | **4.47** low | 4.7 | 4.5 | 4.6 | 5.0 | **4.41** low |
| ink4 | **3.21** low | **3.44** low | **3.44** low | **3.32** low | **3.29** low | **2.84** low | **3.01** low | **2.73** low | **2.85** low | **2.77** low | **2.84** low | **3.04** low | **2.70** low |
| accentInk | 6.0 | 6.4 | 6.4 | 6.2 | 6.2 | 5.3 | 5.6 | 5.1 | 5.3 | 5.2 | 5.3 | 5.7 | 5.0 |
| okInk | 6.2 | 6.6 | 6.6 | 6.4 | 6.3 | 5.5 | 5.8 | 5.2 | 5.5 | 5.3 | 5.4 | 5.8 | 5.2 |
| warnInk | 6.6 | 7.1 | 7.1 | 6.9 | 6.8 | 5.9 | 6.2 | 5.6 | 5.9 | 5.7 | 5.9 | 6.3 | 5.6 |
| errInk | 6.8 | 7.3 | 7.3 | 7.1 | 7.0 | 6.1 | 6.4 | 5.8 | 6.1 | 5.9 | 6.1 | 6.5 | 5.8 |
| tealInk | 6.7 | 7.2 | 7.2 | 6.9 | 6.9 | 5.9 | 6.3 | 5.7 | 5.9 | 5.8 | 5.9 | 6.3 | 5.6 |

### Dark

| Text | surfaceBG | windowBG | canvasBG | surface2BG | sidebarBG | subtleBG | hoverBG | selectedBG | accentSoft | okSoft | warnSoft | attnBG | errSoft |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| ink1 | 13.5 | 15.4 | 15.4 | 14.5 | 14.0 | 10.6 | 11.6 | 10.1 | 10.6 | 9.9 | 10.2 | 11.7 | 10.9 |
| ink2 | 9.8 | 11.2 | 11.2 | 10.6 | 10.2 | 7.7 | 8.5 | 7.3 | 7.7 | 7.2 | 7.4 | 8.5 | 7.9 |
| ink3 | 5.9 | 6.7 | 6.7 | 6.3 | 6.1 | 4.6 | 5.1 | **4.38** low | 4.6 | **4.30** low | **4.43** low | 5.1 | 4.8 |
| ink4 | **4.23** low | 4.8 | 4.8 | 4.6 | **4.39** low | **3.31** low | **3.64** low | **3.15** low | **3.31** low | **3.10** low | **3.19** low | **3.67** low | **3.42** low |
| accentInk | 7.3 | 8.3 | 8.3 | 7.8 | 7.5 | 5.7 | 6.3 | 5.4 | 5.7 | 5.3 | 5.5 | 6.3 | 5.9 |
| okInk | 10.7 | 12.2 | 12.2 | 11.5 | 11.1 | 8.4 | 9.2 | 8.0 | 8.3 | 7.8 | 8.1 | 9.3 | 8.6 |
| warnInk | 9.0 | 10.3 | 10.3 | 9.7 | 9.4 | 7.1 | 7.8 | 6.7 | 7.1 | 6.6 | 6.8 | 7.8 | 7.3 |
| errInk | 6.8 | 7.8 | 7.8 | 7.4 | 7.1 | 5.4 | 5.9 | 5.1 | 5.3 | 5.0 | 5.2 | 5.9 | 5.5 |
| tealInk | 10.2 | 11.6 | 11.6 | 11.0 | 10.6 | 8.0 | 8.8 | 7.6 | 8.0 | 7.5 | 7.7 | 8.9 | 8.3 |

### Log box, same in both themes

| Text | termBG |
|---|---|
| termInk | 15.5 |
| termDim | 7.3 |
| termOK | 12.9 |
| termWarn | 10.9 |
| termErr | 7.6 |

### White label on the main button

| Theme | accent |
|---|---|
| light | 4.8 |
| dark | **3.51** low |

## Native proposal

System colours measured on macOS 27.3.

### On content

| Text | light | dark | lightContrast | darkContrast |
|---|---|---|---|---|
| text.label | 14.9 | 12.2 | 21.0 | 16.3 |
| text.detail | 6.6 | 7.4 | 10.4 | 9.7 |
| text.quiet | **3.95** low | 5.9 | 10.7 | 8.5 |
| text.link | 5.3 | 5.9 | 5.3 | 5.8 |
| state.ok | 6.6 | 11.8 | 10.4 | 13.3 |
| state.warn | 7.1 | 10.0 | 10.5 | 12.2 |
| state.err | 7.3 | 7.9 | 10.7 | 10.7 |
| state.run | 7.6 | 9.1 | 11.0 | 11.6 |

### On window

| Text | light | dark | lightContrast | darkContrast |
|---|---|---|---|---|
| text.label | 14.9 | 12.2 | 21.0 | 16.3 |
| text.detail | 6.6 | 7.4 | 10.4 | 9.7 |
| text.quiet | **3.95** low | 5.9 | 10.7 | 8.5 |
| text.link | 5.3 | 5.9 | 5.3 | 5.8 |
| state.ok | 6.6 | 11.8 | 10.4 | 13.3 |
| state.warn | 7.1 | 10.0 | 10.5 | 12.2 |
| state.err | 7.3 | 7.9 | 10.7 | 10.7 |
| state.run | 7.6 | 9.1 | 11.0 | 11.6 |

### On fill

| Text | light | dark | lightContrast | darkContrast |
|---|---|---|---|---|
| text.label | 14.3 | 11.5 | 18.9 | 14.3 |
| text.detail | 6.5 | 7.1 | 9.8 | 8.7 |
| text.quiet | **3.90** low | 5.7 | 10.1 | 7.7 |
| text.link | 5.0 | 5.5 | 4.7 | 5.0 |
| state.ok | 6.2 | 11.0 | 9.4 | 11.7 |
| state.warn | 6.7 | 9.3 | 9.4 | 10.7 |
| state.err | 6.9 | 7.3 | 9.6 | 9.3 |
| state.run | 7.2 | 8.5 | 9.9 | 10.2 |

### Pill: the ink on its own soft fill

| State | light | dark | lightContrast | darkContrast |
|---|---|---|---|---|
| state.ok | 5.5 | 7.9 | 8.4 | 8.5 |
| state.warn | 5.9 | 7.0 | 8.5 | 8.0 |
| state.err | 6.0 | 5.8 | 8.5 | 7.2 |
| state.run | 6.3 | 6.5 | 8.8 | 7.7 |

### Log box

| Text | light | dark | lightContrast | darkContrast |
|---|---|---|---|---|
| log.plain | 6.1 | 6.1 | 9.2 | 9.2 |
| log.ok | 9.0 | 9.0 | 9.9 | 9.9 |
| log.warn | 8.2 | 8.2 | 9.1 | 9.1 |
| log.err | 5.3 | 5.3 | 6.2 | 6.2 |

### Selected row, for each accent colour

Both colours are Apple's and change with the user's choice. Shown for information, not checked. Graphite is not measured: the launch argument falls back to blue.

| Accent | light | dark | lightContrast | darkContrast |
|---|---|---|---|---|
| red | 5.7 | 4.9 | 5.7 | **4.50** low |
| orange | **3.47** low | **4.07** low | 4.7 | 4.5 |
| yellow | **2.08** low | **2.44** low | 4.6 | 4.6 |
| green | **3.29** low | **3.86** low | 4.6 | 4.6 |
| blue | 5.4 | 6.3 | 7.6 | 4.6 |
| purple | 8.4 | 7.7 | 6.2 | 4.7 |
| pink | **4.27** low | 5.0 | 4.8 | 4.6 |
