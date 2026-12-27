"""How a device looks: `sign()` is the one source, for every board and, through `wide-boards --shapes`, for DeviceShape of the app.

The owner said yes to these drawings on 25 December. Each is the device from the front, near its true proportions: flat grays that get a
little darker to the bottom, a thin dark edge at 16%, no shadow and no light. Its state is a dot with a word, next to its name.
The rules: BRAND.md, "The drawing of a device".
"""
# How wide and high each drawing is. any: nobody knows yet what it is
RAW = {"mini": (92, 40), "book": (128, 78), "router": (53, 49), "vps": (128, 22), "lab": (128, 70), "nas": (68, 62), "pc": (40, 76), "board": (70, 30), "ups": (38, 64), "tv": (96, 62), "hub": (42, 42), "any": (40, 30)}
HOME = ("phone", "tablet", "speaker", "light", "plug", "fan", "camera", "printer", "game", "robot", "ac")   # what else is on the Wi-Fi of a home, each in a square of the same size
RAW |= dict.fromkeys(HOME, (34, 34))
SAME = {"mesh": "router", "ai": "pc"}   # kinds that share a drawing
SMALL = {"mesh": .72, "lab": .8}   # a Wi-Fi point is the router, smaller. Three servers in a full size would be the largest thing of the home
SIZE = {name: tuple(n * SMALL.get(name, 1) for n in RAW[SAME.get(name, name)]) for name in (*RAW, *SAME)}


def dark(ink):
    """The same ink in the dark theme: a light one loses 38% of its light, a dark one stays"""
    parts = [int(ink[i:i + 2], 16) for i in (1, 3, 5)]
    return "#" + "".join(f"{p * 62 // 100 if sum(parts) > 432 else p:02X}" for p in parts)


def sign(name):
    """The parts of a drawing, from the back to the front. ink: one colour, or two from its top to its bottom. line: 0 is a filled shape"""
    out = []

    def add(form, n, ink, alpha=1, line=0, dash=()):
        out.append(dict(form=form, n=n, ink=ink.split(), alpha=alpha, line=line, dash=list(dash)))

    def box(x, y, w, h, r, ink, *how):
        add("rect", [x, y, w, h, r], ink, *how)

    def dot(x, y, r, ink, *how):
        add("circle", [x, y, r], ink, *how)

    def way(ink, *steps, alpha=1):
        """Closed. The first step is its start, two numbers are a line, six are a curve"""
        add("path", [list(s) for s in steps], ink, alpha)

    def edge():
        """Of the part before it"""
        add(out[-1]["form"], out[-1]["n"], "#000000", .16, .75)

    match SAME.get(name, name):
        case "mini":
            box(15, 35, 62, 3.6, 1.6, "#A9ABAF")
            box(.5, .5, 91, 35, 6.5, "#F4F4F5 #D6D7DA"), edge()
            box(7, 1.4, 78, 1, .5, "#FFFFFF", .9)
            box(17, 19.2, 9, 3.2, 1.6, "#3B3C3F")
            box(31, 19.2, 9, 3.2, 1.6, "#3B3C3F")
            dot(75, 20.8, 2, "#3B3C3F")
            dot(65.5, 20.8, 1, "#FFFFFF"), dot(65.5, 20.8, 1, "#8D8F93", 1, .5)
        case "book":
            box(12, .5, 104, 70, 5.5, "#4A4C51")
            box(14.2, 2.7, 99.6, 65, 3.6, "#CFE2FB #8DB7EE")
            way("#FFFFFF", (14.6, 50), (38, 37, 62, 58, 84, 47), (106, 36, 108, 40, 113.4, 42), (113.4, 64), (113.4, 65.767, 111.967, 67.2, 110.2, 67.2), (17.8, 67.2), (16.033, 67.2, 14.6, 65.767, 14.6, 64), alpha=.28)
            way("#4A4C51", (57, 3), (71, 3), (71, 5.6), (71, 6.594, 70.194, 7.4, 69.2, 7.4), (58.8, 7.4), (57.806, 7.4, 57, 6.594, 57, 5.6))
            way("#ECEDEE #C3C5C9", (.6, 70.6), (127.4, 70.6), (127.4, 72.6), (127.4, 75.4, 124.5, 76.6, 121, 76.6), (7, 76.6), (3.5, 76.6, .6, 75.4, .6, 72.6)), edge()
            way("#A4A6AB", (53, 70.6), (75, 70.6), (74.896, 71.847, 73.851, 72.804, 72.6, 72.8), (55.4, 72.8), (54.149, 72.804, 53.104, 71.847, 53, 70.6))
        case "router":
            box(9, 45.5, 35, 2.6, 1.3, "#B9BBBF")
            box(.5, .5, 52, 45.5, 9, "#FFFFFF #E3E4E6"), edge()
            for i in range(11):
                box(9 + i * 3.4, 6.5, 1.1, 11.5, .55, "#C3C5C9")
            box(22, 37.6, 9, 1.8, .9, "#FFFFFF"), box(22, 37.6, 9, 1.8, .9, "#A9ABAF", 1, .5)
        case "vps" | "lab":   # a cluster is three of them, one on the other
            for y in (0,) if name == "vps" else (0, 24, 48):
                box(.5, y + .5, 127, 21, 2.6, "#E6E7E9 #C6C8CC"), edge()
                box(3.5, y + 1, 121, .9, .4, "#FFFFFF", .8)
                dot(6.4, y + 11, 1.5, "#9A9DA2"), dot(121.6, y + 11, 1.5, "#9A9DA2")
                for i in range(4):
                    box(13 + i * 17, y + 4.4, 15, 13, 1.4, "#A9ACB1"), box(15.5 + i * 17, y + 13.6, 10, 1.3, .6, "#E9EAEC")
                for i in range(18):
                    dot(87 + i // 3 * 4.3, y + 6.6 + i % 3 * 4.3, 1.05, "#8E9196")
        case "nas":
            box(8, 58, 52, 3, 1.4, "#B2B4B8")
            box(.5, .5, 67, 58, 5, "#F1F2F3 #D2D4D7"), edge()
            for i in range(4):
                box(7 + i * 14, 8, 12, 38, 1.6, "#B4B7BC"), box(9 + i * 14, 40, 8, 1.6, .8, "#EDEEEF")
            box(7, 50.6, 10, 2, 1, "#A3A6AB")
        case "pc":
            box(5, 72.4, 7, 3, 1, "#A9ABAF"), box(28, 72.4, 7, 3, 1, "#A9ABAF")
            box(.5, .5, 39, 72, 4.5, "#ECEDEE #CDCFD3"), edge()
            box(7, 7, 26, 4, 1.4, "#BABDC2")
            dot(20, 18, 2.6, "#9A9DA2", 1, 1.1)
            for i in range(9):
                box(7, 26 + i * 4.4, 26, 1.5, .7, "#AEB1B6")
        case "board":
            box(.5, 20, 69, 5, 1.6, "#8FC2A0"), edge()
            box(4, 8, 15, 12, 1.2, "#D3D5D8"), edge()
            box(22, 8, 15, 12, 1.2, "#D3D5D8"), edge()
            box(41, 7, 17, 13, 1.2, "#C5C8CC"), edge()
            box(6, 11, 11, 3, 0, "#8D9095"), box(24, 11, 11, 3, 0, "#8D9095"), box(45, 11, 9, 6, .8, "#8D9095")
            box(8, 25, 4, 4, 0, "#B2B4B8"), box(58, 25, 4, 4, 0, "#B2B4B8")
        case "ups":
            box(.5, .5, 37, 62, 4, "#D9DBDE #B9BCC1"), edge()
            box(7, 8, 24, 13, 2, "#8D9095")
            dot(19, 31, 3.4, "#85888D", 1, 1.2)
            box(7, 44, 24, 1.4, 0, "#A3A6AB"), box(7, 49, 24, 1.4, 0, "#A3A6AB")
        case "tv":
            box(.5, .5, 95, 55, 2.6, "#4A4C51")
            box(2.4, 2.4, 91.2, 51, 1.2, "#7B7E85 #5F6268")
            way("#8D8F93", (22, 55.5), (17, 61.1), (19.4, 61.1), (24.8, 55.5)), way("#8D8F93", (74, 55.5), (79, 61.1), (76.6, 61.1), (71.2, 55.5))
        case "hub":
            dot(21, 21, 20.4, "#FFFFFF #E4E5E7"), edge()
            dot(21, 21, 14.6, "#D2D4D7", 1, 1.6), dot(21, 21, 2, "#C3C5C9")
        case "phone":
            box(10, 3, 14, 28, 3.4, "#5B5E64")
            box(11.4, 4.4, 11.2, 25.2, 2.2, "#B9D3F6")
            box(15, 5.6, 4, 1.3, .6, "#5B5E64")
        case "tablet":
            box(6, 4, 22, 27, 2.8, "#5B5E64")
            box(7.8, 5.8, 18.4, 23.4, 1.4, "#B9D3F6")
        case "speaker":
            box(9.5, 5, 15, 24, 6, "#F4F4F5 #D6D7DA"), edge()
            dot(17, 20, 4.4, "#C9CBCF")
            dot(17, 11, 1.8, "#C9CBCF")
        case "light":
            way("#FBE7B4", (17, 4.5), (20.52, 4.46, 23.65, 6.74, 24.71, 10.1), (25.77, 13.45, 24.51, 17.11, 21.6, 19.1), (20.7, 19.8, 20.4, 20.6, 20.4, 21.7), (13.6, 21.7), (13.6, 20.6, 13.3, 19.8, 12.4, 19.1), (9.49, 17.11, 8.23, 13.45, 9.29, 10.1), (10.35, 6.74, 13.48, 4.46, 17, 4.5)), edge()
            box(13.6, 22.6, 6.8, 5.4, 1.6, "#B4B7BC")
        case "plug":
            box(6.5, 6.5, 21, 21, 6, "#F4F4F5 #D6D7DA"), edge()
            dot(17, 17, 6.6, "#DADCDF")
            dot(14.4, 17, 1.2, "#8D9095")
            dot(19.6, 17, 1.2, "#8D9095")
        case "fan":
            box(15.8, 23, 2.4, 6, 0, "#B4B7BC")
            box(10.5, 28.4, 13, 2.4, 1.2, "#B4B7BC")
            dot(17, 13.5, 10.5, "#F4F4F5 #D6D7DA"), edge()
            way("#B4B7BC", (17, 12.4), (14.2, 10.6, 13.4, 6.4, 16.2, 5.2), (19.4, 4.6, 20.2, 8.8, 17, 12.4))
            way("#B4B7BC", (17.95, 14.05), (20.91, 12.53, 24.95, 13.93, 24.59, 16.96), (23.51, 20.03, 19.47, 18.62, 17.95, 14.05))
            way("#B4B7BC", (16.05, 14.05), (15.89, 17.37, 12.65, 20.17, 10.21, 18.34), (8.09, 15.87, 11.33, 13.08, 16.05, 14.05))
            dot(17, 13.5, 1.8, "#8D9095")
        case "camera":
            way("#CFD1D5", (12, 28), (22, 28), (20, 23.4), (14, 23.4)), edge()
            dot(17, 14, 9.4, "#F4F4F5 #D6D7DA"), edge()
            dot(17, 14, 5.2, "#5B5E64")
            dot(17, 14, 2.2, "#9FC0EF")
        case "printer":
            box(9, 5, 16, 8, 1, "#FFFFFF"), edge()
            box(4.5, 12, 25, 12, 2.6, "#F4F4F5 #D6D7DA"), edge()
            box(9, 19, 16, 9.4, 1, "#FFFFFF"), edge()
        case "game":
            way("#F4F4F5 #D6D7DA", (9, 10), (25, 10), (27.24, 10.01, 29.34, 11.1, 30.64, 12.92), (31.95, 14.74, 32.3, 17.07, 31.6, 19.2), (30.4, 23.4), (30.07, 24.46, 29.19, 25.25, 28.1, 25.46), (27.01, 25.67, 25.9, 25.26, 25.2, 24.4), (23, 21.6), (11, 21.6), (8.8, 24.4), (8.1, 25.26, 6.99, 25.67, 5.9, 25.46), (4.81, 25.25, 3.93, 24.46, 3.6, 23.4), (2.4, 19.2), (1.7, 17.07, 2.05, 14.74, 3.36, 12.92), (4.66, 11.1, 6.76, 10.01, 9, 10)), edge()
            box(8.4, 15.1, 4.4, 1.4, 0, "#8D9095")
            box(9.9, 13.6, 1.4, 4.4, 0, "#8D9095")
            dot(22, 14.6, 1.2, "#8D9095")
            dot(24.6, 17, 1.2, "#8D9095")
        case "robot":
            dot(17, 17, 12, "#F4F4F5 #D6D7DA"), edge()
            dot(17, 13.4, 3.6, "#C9CBCF")
            way("#8D9095", (7, 20.9), (9.63, 23.59, 13.24, 25.1, 17, 25.1), (20.76, 25.1, 24.37, 23.59, 27, 20.9), (27, 22.1), (24.37, 24.79, 20.76, 26.3, 17, 26.3), (13.24, 26.3, 9.63, 24.79, 7, 22.1))
        case "ac":
            box(3, 9, 28, 12, 3, "#F4F4F5 #D6D7DA"), edge()
            box(7, 16.9, 20, 1.4, 0, "#B4B7BC")
            box(9.3, 23.3, 1.4, 3.8, .7, "#A9C6F0")
            box(16.3, 23.3, 1.4, 4.8, .7, "#A9C6F0")
            box(23.3, 23.3, 1.4, 3.8, .7, "#A9C6F0")
        case "any":
            box(.8, .8, 38.4, 28.4, 6, "#B4B6BA", 1, 1.3, (3.2, 3))
            add("mark", [20, 20.2, 14], "#8D8F93")   # the question mark: its middle, the line that it stands on, its size
    return out


def svg(name):
    """The parts as SVG. light-dark() takes the ink of the theme: the root of a dark board says that it is dark"""
    ink = lambda c: c if dark(c) == c else f"light-dark({c},{dark(c)})"
    grads, body = {}, ""
    for p in sign(name):
        paint = ink(p["ink"][0])
        if len(p["ink"]) == 2:
            grad = "g" + "".join(c[1:] for c in p["ink"])
            grads[grad] = "".join(f'<stop offset="{i}" stop-color="{ink(c)}"/>' for i, c in enumerate(p["ink"]))
            paint = f"url(#{grad})"
        look = (f'fill="none" stroke="{paint}" stroke-width="{p["line"]:g}"' if p["line"] else f'fill="{paint}"') + (f' opacity="{p["alpha"]:g}"' if p["alpha"] != 1 else "") + (f' stroke-dasharray="{" ".join(f"{d:g}" for d in p["dash"])}"' if p["dash"] else "")
        keys = {"rect": ("x", "y", "width", "height", "rx"), "circle": ("cx", "cy", "r")}.get(p["form"])
        if keys:
            body += f'<{p["form"]} {" ".join(f"""{k}="{n:g}" """.strip() for k, n in zip(keys, p["n"]))} {look}/>'
        elif p["form"] == "path":
            body += f'<path d="M{"".join(("C" if len(s) == 6 else "L" if i else "") + " ".join(f"{n:g}" for n in s) for i, s in enumerate(p["n"]))}Z" {look}/>'
        else:
            x, y, size = p["n"]
            body += f'<text x="{x:g}" y="{y:g}" text-anchor="middle" font-size="{size:g}" font-weight="600" font-family="-apple-system,BlinkMacSystemFont,sans-serif" {look}>?</text>'
    return "".join(f'<linearGradient id="{i}" x1="0" y1="0" x2="0" y2="1">{s}</linearGradient>' for i, s in grads.items()) + body


def device(name, width=60, style="", fade=1):
    """fade: how old, less is paler"""
    (w, h), (a, b) = SIZE[name], RAW[SAME.get(name, name)]
    look = f"opacity:{fade:g};" if fade < 1 else ""
    return f'<svg class="dv" viewBox="0 0 {a} {b}" width="{width:.1f}" height="{width * h / w:.1f}" style="{look}{style}" aria-hidden="true">{svg(name)}</svg>'


def fit(name, w, h):
    """The scale that fits a drawing into a holder. A Wi-Fi point stays smaller than a router there too"""
    a, b = RAW[SAME.get(name, name)]
    return min(w / a, h / b)


def held(name, w=34, h=26, **more):
    return device(name, SIZE[name][0] * fit(name, w, h), **more)


def both():
    """All machines: a MacBook with a Mac mini in front of it. The light bow keeps them apart"""
    return (f'<span class="dv" style="position:relative;width:38px;height:28px">{device("book", 32, "position:absolute;left:0;top:0")}'
            f'<i style="position:absolute;right:0;bottom:0;width:25px;height:11.5px;border-radius:3px;background:var(--sub)"></i>{device("mini", 22.1, "position:absolute;right:1.4px;bottom:.7px")}</span>')
