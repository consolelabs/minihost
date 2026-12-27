#!/usr/bin/env python3
"""Contrast of every text and background token pair, today's tokens and the native proposal.

  contrast.py             write CONTRAST.md next to this file
  contrast.py --check     write nothing, exit 1 when a native pair is under its minimum or CONTRAST.md is out of date
  contrast.py --resolve   measure the system colours on this Mac again (writes system-colors.json), then as above

Minimum for the native set: 4.5, and 7 with Increase Contrast (accessibility and dark-mode pages).
A translucent colour is laid over both surfaces it can sit on and the lower ratio counts.
"""
import json
import platform
import subprocess
import sys
import tempfile
from pathlib import Path

HERE = Path(__file__).resolve().parent
OLD = {n: c | dict(zip(("light", "dark"), c.get("app", (c["light"], c["dark"])))) for n, c in json.loads((HERE.parents[1] / "tokens.json").read_text())["colors"].items()}   # the app as it was
NEW = json.loads((HERE.parent / "tokens-native.json").read_text())
SYSTEM_FILE = HERE / "system-colors.json"
LOOKS = ("light", "dark", "lightContrast", "darkContrast")
ACCENTS = {"0": "red", "1": "orange", "2": "yellow", "3": "green", "4": "blue", "5": "purple", "6": "pink"}


def rgba(text, opacity=1.0):
    code, _, alpha = text.partition(" ")
    return (*(int(code[i:i + 2], 16) for i in (1, 3, 5)), float(alpha or 1) * opacity)


def over(top, base):
    a = top[3]
    return (*(top[i] * a + base[i] * (1 - a) for i in range(3)), 1.0)


def luminance(c):
    lin = [v / 12.92 if v <= 0.04045 else ((v + 0.055) / 1.055) ** 2.4 for v in (x / 255 for x in c[:3])]
    return 0.2126 * lin[0] + 0.7152 * lin[1] + 0.0722 * lin[2]


def ratio(text, layers):
    """layers: background colours, top one first, the last one opaque."""
    base = layers[-1]
    for layer in reversed(layers[:-1]):
        base = over(layer, base)
    a, b = sorted((luminance(over(text, base)), luminance(base)), reverse=True)
    return (a + 0.05) / (b + 0.05)


def resolve():
    with tempfile.TemporaryDirectory() as tmp:
        tool = f"{tmp}/resolve"
        subprocess.run(["swiftc", "-o", tool, str(HERE / "resolve-system-colors.swift")], check=True)
        run = lambda *args: json.loads(subprocess.run([tool, *args], check=True, capture_output=True, text=True).stdout)
        plain, more = run(), run("-increaseContrast", "1")
        accents = {}
        for code, name in ACCENTS.items():
            pick = ("-AppleAccentColor", code)
            a, b = run(*pick), run(*pick, "-increaseContrast", "1")
            accents[name] = {k: {**a[k], **b[k]} for k in ("controlAccentColor", "selectedContentBackgroundColor", "alternateSelectedControlTextColor")}
    SYSTEM_FILE.write_text(json.dumps({
        "note": "Measured by contrast.py --resolve. A snapshot for this check only. Never copy a value into the app.",
        "macOS": platform.mac_ver()[0],
        "colors": {k: {**plain[k], **more[k]} for k in plain},
        "accents": accents,
    }, indent=1) + "\n")


def table(head, rows):
    return ["| " + " | ".join(head) + " |", "|" + "---|" * len(head)] + ["| " + " | ".join(r) + " |" for r in rows] + [""]


def show(value, minimum=4.5):
    return f"{value:.1f}" if value >= minimum else f"**{value:.2f}** low"


def old_section():
    out = ["## Today's tokens", "",
           "`tokens.json` has no value for Increase Contrast, so with that setting on the numbers stay the same.", ""]
    texts = ["ink1", "ink2", "ink3", "ink4", "accentInk", "okInk", "warnInk", "errInk", "tealInk"]
    solid = ["surfaceBG", "windowBG", "canvasBG", "surface2BG"]
    clear = ["sidebarBG", "subtleBG", "hoverBG", "selectedBG", "accentSoft", "okSoft", "warnSoft", "attnBG", "errSoft"]
    low = 0
    for look in ("light", "dark"):
        c = {k: rgba(v[look]) for k, v in OLD.items()}
        rows = []
        for t in texts:
            cells = [ratio(c[t], [c[b]]) for b in solid]
            cells += [min(ratio(c[t], [c[b], c[s]]) for s in ("surfaceBG", "windowBG")) for b in clear]
            low += sum(v < 4.5 for v in cells)
            rows.append([t] + [show(v) for v in cells])
        out += [f"### {look.capitalize()}", ""] + table(["Text"] + solid + clear, rows)
    rows = [[t] + [show(ratio(rgba(OLD[t]["light"]), [rgba(OLD["termBG"]["light"])]))] for t in ("termInk", "termDim", "termOK", "termWarn", "termErr")]
    out += ["### Log box, same in both themes", ""] + table(["Text", "termBG"], rows)
    white = rgba("#FFFFFF")
    rows = [[look, show(ratio(white, [rgba(OLD["accent"][look])]))] for look in ("light", "dark")]
    low += sum(ratio(white, [rgba(OLD["accent"][look])]) < 4.5 for look in ("light", "dark"))
    out += ["### White label on the main button", ""] + table(["Theme", "accent"], rows)
    return out, low


def native_section(system):
    colors, failures, known = system["colors"], [], 0

    def value(token, look):
        if "fixed" in token:
            return rgba(token["fixed"][look])
        if token.get("look") == "dark":
            look = "darkContrast" if look.endswith("Contrast") else "dark"
        return rgba(colors[token["system"]][look], token.get("opacity", 1))

    def cell(name, token, ratio_, look):
        nonlocal known
        minimum = 7 if look.endswith("Contrast") and "fixed" in token else 4.5
        if ratio_ < minimum:
            if token.get("belowMinimum"):
                known += 1
            else:
                failures.append(f"{name}, {look}: {ratio_:.2f} is under {minimum}")
        return show(ratio_, minimum)

    states = [k for k in NEW["state"] if k not in ("note", "softOpacity")]
    grounds = {"content": ["content"], "window": ["window"], "fill": ["fill", "content"]}
    out = ["## Native proposal", "", f"System colours measured on macOS {system['macOS']}.", ""]
    names = [f"text.{k}" for k in NEW["text"]] + [f"state.{k}" for k in states]
    for ground, layers in grounds.items():
        rows = []
        for name in names:
            group, key = name.split(".")
            token = NEW[group][key]
            rows.append([name] + [cell(f"{name} on {ground}", token, ratio(value(token, look), [value(NEW["surface"][s], look) for s in layers]), look) for look in LOOKS])
        out += [f"### On {ground}", ""] + table(["Text", *LOOKS], rows)
    rows = []
    for key in states:
        token, cells = NEW["state"][key], []
        for look in LOOKS:
            ink = value(token, look)
            soft = (*ink[:3], NEW["state"]["softOpacity"][look])
            worst = min(ratio(ink, [soft, value(NEW["surface"][s], look)]) for s in ("content", "window"))
            cells.append(cell(f"state.{key} pill", token, worst, look))
        rows.append([f"state.{key}"] + cells)
    out += ["### Pill: the ink on its own soft fill", ""] + table(["State", *LOOKS], rows)
    box = NEW["log"]["background"]
    rows = [[f"log.{k}"] + [cell(f"log.{k}", t, ratio(value(t, look), [value(box, look)]), look) for look in LOOKS]
            for k, t in NEW["log"].items() if k != "background"]
    out += ["### Log box", ""] + table(["Text", *LOOKS], rows)
    rows = []
    for accent, c in system["accents"].items():
        text, back = c["alternateSelectedControlTextColor"], c["selectedContentBackgroundColor"]
        rows.append([accent] + [show(ratio(rgba(text[look]), [rgba(back[look])])) for look in LOOKS])
    out += ["### Selected row, for each accent colour", "",
            "Both colours are Apple's and change with the user's choice. Shown for information, not checked. Graphite is not measured: the launch argument falls back to blue.", ""] + table(["Accent", *LOOKS], rows)
    return out, failures, known


def main():
    args = set(sys.argv[1:])
    if args - {"--check", "--resolve"}:
        sys.exit(__doc__)
    if "--resolve" in args:
        resolve()
    old, old_low = old_section()
    new, failures, known = native_section(json.loads(SYSTEM_FILE.read_text()))
    text = "\n".join(["# Contrast of every text and background pair", "",
                      "Written by [contrast.py](contrast.py). Do not edit by hand. `low` means under the minimum: 4.5, or 7 for a fixed native colour with Increase Contrast.", ""] + old + new).rstrip() + "\n"
    target = HERE / "CONTRAST.md"
    if "--check" not in args:
        target.write_text(text)
    elif not target.exists() or target.read_text() != text:
        failures.append("CONTRAST.md is out of date, run contrast.py")
    for f in failures:
        print("FAIL", f)
    print(f"contrast: today {old_low} low pairs; native {len(failures)} failures, {known} known low cells in text.quiet")
    sys.exit(1 if failures else 0)


if __name__ == "__main__":
    main()
