#!/usr/bin/env python3
"""Draws the menu's artwork and cuts it into a font, one glyph for each character cell.

Apple's Terminal can't show pictures, but it does show any installed font's private characters. So the name, the
digits, the swirl and the icons are drawn here as smooth shapes, sliced on the terminal's 7 by 15 point cells (SF Mono
Terminal 12, its standard letter), and saved as "Privatize Art". Everything is drawn in this file but the swirl, which
is the logo's own shape (swirl.png) filled with dots.

  python3 art.py ../../internal/cli      (needs fonttools, shapely and pillow)
"""
import math, os, subprocess, sys
from PIL import Image
from shapely import affinity
from shapely.geometry import LineString, MultiPolygon, Point, Polygon, box
from shapely.ops import unary_union
from fontTools.fontBuilder import FontBuilder
from fontTools.pens.ttGlyphPen import TTGlyphPen

REV = 2  # raise it when a released drawing changes: a Terminal that is still open may hold the last font, and new
         # characters show as empty boxes there until a new window, where reused ones would show the wrong drawing
CW, CH, UNIT, FIRST = 7, 15, 200, 0x10B000 + 0x1000 * (REV % 4 - 2)  # points; font units in a point; the first private character
EDGE = .5  # each slice reaches this far into its neighbours, so no seam shows

def arc(cx, cy, rx, ry, a, b, n=40):
    return [(cx + rx * math.cos(math.radians(a + (b - a) * i / n)), cy + ry * math.sin(math.radians(a + (b - a) * i / n))) for i in range(n + 1)]
def line(p, t, cap="flat", join="mitre"):
    return LineString(p).buffer(t / 2, cap_style=cap, join_style=join, mitre_limit=8, quad_segs=16)
def ring(cx, cy, rx, ry, t):
    return Polygon(arc(cx, cy, rx + t / 2, ry + t / 2, 0, 360)).difference(Polygon(arc(cx, cy, rx - t / 2, ry - t / 2, 0, 360)))
def rounded(x, y, w, h, r):
    return box(x + r, y + r, x + w - r, y + h - r).buffer(r, quad_segs=16)
def frame(x, y, w, h, r, t):
    return rounded(x, y, w, h, r).difference(rounded(x + t, y + t, w - 2 * t, h - 2 * t, max(.1, r - t)))

ART = {}  # name: (shape, columns, rows)

# The name: wide slanted capitals.
def name():
    H, t, s = 21, 4.3, .24
    top, bot, mid = t / 2, H - t / 2, 12.2
    def bowl(w):
        r = (mid - top) / 2
        return line([(0, top), (w - r - t / 2, top)] + arc(w - r - t / 2, top + r, r, r, -90, 90) + [(0, mid)], t)
    def cut(g): return g.intersection(box(-5, 0, 60, H))
    L = {
        "P": (22, unary_union([line([(t / 2, 0), (t / 2, H)], t), bowl(22)])),
        "R": (23, unary_union([line([(t / 2, 0), (t / 2, H)], t), bowl(22), cut(line([(11.4, mid), (20.8, H + 2)], t + .7))])),
        "I": (t, line([(t / 2, 0), (t / 2, H)], t)),
        "V": (25, cut(line([(1, -3), (12.5, H - 1.6), (24, -3)], t + .4))),
        "A": (25, cut(unary_union([line([(1, H + 3), (12.5, 1.6), (24, H + 3)], t + .4), line([(6, H - 5.4), (19, H - 5.4)], t - .5)]))),
        "T": (22, unary_union([line([(0, top), (22, top)], t), line([(11, 0), (11, H)], t)])),
        "Z": (22, unary_union([line([(.6, top), (21.6, top)], t), line([(.2, bot), (22, bot)], t),
                               line([(19.2, top), (2.8, bot)], t + .6).intersection(box(0, 0, 22, H))])),
        "E": (20.5, unary_union([line([(t / 2, 0), (t / 2, H)], t), line([(0, top), (20.5, top)], t), line([(0, bot), (20.5, bot)], t), line([(0, H / 2), (18, H / 2)], t - .3)])),
    }
    x, out, near = 0, [], {3: -4.5, 4: -3.0}
    for i, c in enumerate("PRIVATIZE"):
        w, g = L[c]
        out.append(affinity.translate(g, x, 0))
        x += w + 5.6 + near.get(i, 0)
    g = affinity.affine_transform(unary_union(out), [1, -s, 0, 1, s * H, 0])
    cols = math.ceil((x + s * H - 6) / CW)
    ART["name"] = (affinity.translate(g, .5, 4.5), cols, 2)
name()

# Digits: three cells by three.
def digits():
    t, r = 5.5, 5.75
    m, b = 8.5, 30.3
    oval = lambda: unary_union([Polygon(arc(m, 8.6, r + t / 2, r + t / 2, 180, 360) + arc(m, 24.4, r + t / 2, r + t / 2, 0, 180))
                                .difference(Polygon(arc(m, 8.6, r - t / 2, r - t / 2, 180, 360) + arc(m, 24.4, r - t / 2, r - t / 2, 0, 180)))])
    clip = box(-3, 0, 25, 33)
    six = unary_union([ring(m, 21.9, r, 8.4, t), line([(m - r, 22), (m - r, 9)] + arc(m, 9, r, 6.3, 180, 338), t, join="round")])
    D = {
        "0": oval(),
        "1": line([(2.2, 9.2), (10.4, 2.9), (10.4, 40)], t).intersection(box(1, 0, 25, 33)),
        "2": unary_union([line(arc(m, 8.7, r, 6, 188, 385) + [(3.6, 29.2)], t, join="round").intersection(clip), box(.6, 33 - t, 15.6, 33)]),
        "3": unary_union([line(arc(m - .2, 8.8, 5.5, 6.1, 198, 450) + [(6, 14.9)], t), line([(6, 14.9)] + arc(m, 22.6, r, 7.7, -90, 164), t)]),
        "4": unary_union([line([(12, -4), (12, 40)], t).intersection(clip), line([(10.2, -1), (1.8, 23.6)], t).intersection(box(-3, 0, 25, 26)), box(.1, 21.2, 16.9, 26.2)]),
        "5": unary_union([line([(15, t / 2), (4.2, t / 2), (3.5, 16)], t).intersection(clip), line(arc(m, 21.7, r, 8.6, -132, 160), t)]),
        "6": six,
        "7": unary_union([box(.8, 0, 16.2, t), line([(14, 2), (5.6, 36)], t).intersection(clip)]),
        "8": unary_union([ring(m, 8.9, 5.3, 6.2, t), ring(m, 22.9, r, 7.4, t)]),
        "9": affinity.rotate(six, 180, origin=(m, 16.5)),
    }
    for k, g in D.items():
        ART[k] = (affinity.translate(g, 2, 5), 3, 3)
    ART[","] = (affinity.translate(Polygon([(1, 27.6), (6.6, 27.6), (6.6, 32), (3.6, 38), (.4, 38), (2.2, 33), (1, 33)]), 0, 5), 1, 3)
digits()

# The swirl: the logo's own shape, in dots. It looks the same after a quarter turn, so TURNS drawings of one quarter make
# it spin without end.
TURNS = 24
def logo():
    im = Image.open(os.path.join(os.path.dirname(os.path.abspath(__file__)), "swirl.png")).convert("RGBA").getchannel("A")
    return im.crop(im.getbbox())
def swirl(key, cols, rows):
    size = min(cols * CW, rows * CH) - 1.5
    ox, oy, dots = cols * CW / 2, rows * CH / 2, []
    small = logo().resize((160, 160), Image.BOX)
    step = 3.5
    for k in range(4, int(size / 2 / step * 2) + 1, 2):
        rad = k * step / 2
        n = 4 * round(math.pi * rad / step / 2)  # the same dots in each quarter
        for i in range(n):
            a = 2 * math.pi * i / n + k * .37
            x, y = rad * math.cos(a), rad * math.sin(a)
            px, py = (x / size + .5) * 160, (y / size + .5) * 160
            spots = [small.getpixel((min(159, max(0, int(px + dx))), min(159, max(0, int(py + dy))))) / 255 for dx in (-3, 0, 3) for dy in (-3, 0, 3)]
            c = sum(spots) / 9
            if c > .22:
                dots.append(Point(ox + x, oy + y).buffer(.66 + .95 * c * min(1, .45 + rad / size * 1.3), quad_segs=4))
    whole = unary_union(dots)
    for i in range(TURNS):
        ART["%s-%d" % (key, i)] = (affinity.rotate(whole, 90 * i / TURNS, origin=(ox, oy)), cols, rows)
swirl("swirl", 11, 5)

# The same for other terminals, in braille dots.
def braille(rows, cut):
    cols, big, out = 2 * rows, logo().resize((512, 512), Image.LANCZOS), []
    for t in range(TURNS):
        im = big.rotate(-90 * t / TURNS, Image.BICUBIC).resize((2 * cols, 4 * rows), Image.BOX)
        out.append(["".join(chr(0x2800 + sum(bit for dx, dy, bit in ((0, 0, 1), (0, 1, 2), (0, 2, 4), (1, 0, 8), (1, 1, 16), (1, 2, 32), (0, 3, 64), (1, 3, 128))
                    if im.getpixel((2 * x + dx, 4 * y + dy)) > cut)) for x in range(cols)) for y in range(rows)])
    return out
DOTS = {"swirlTall": braille(8, 118), "swirlSmall": braille(7, 118)}

# Icons: two cells wide, one high.
def icons():
    t = 1.25
    p = lambda pts, cap="round", join="round": line(pts, t, cap, join)
    c = lambda x, y, r: ring(x, y, r, r, t)
    loop = lambda x: affinity.rotate(frame(x, 5.3, 7.2, 4.6, 2.3, t), -42, origin=(7, 7.6))
    I = {
        "live": p([(3.4, 2.6), (11.2, 7.5), (3.4, 12.4), (3.4, 2.6)]),
        "app": unary_union([frame(x, y, 4.7, 4.7, .8, t) for x in (1.7, 7.6) for y in (2.2, 8.1)]),
        "check": unary_union([loop(1.1), loop(5.7)]),
        "who": unary_union([c(7, 4.8, 2.6), p(arc(7, 13.2, 4.9, 4.2, 180, 360) + [(2.1, 13.2)])]),
        "plan": unary_union([c(7, 7.5, 5.6), c(7, 6, 1.8), p(arc(7, 12, 3.4, 2.6, 200, 340))]),
        "help": unary_union([frame(1.1, 2.4, 11.8, 10.2, 1.5, t), p([(3.6, 5.6), (5.7, 7.5), (3.6, 9.4)]), p([(7.2, 9.8), (10, 9.8)])]),
        "quit": unary_union([p(arc(7, 8.2, 4.8, 4.8, -52, 232)), p([(7, 1.9), (7, 7)])]),
        "block": unary_union([p([(7, 1.6), (12, 3.4), (12, 7.6)] + arc(7, 7.6, 5, 5.8, 0, 180) + [(2, 3.4), (7, 1.6)]), p([(4.8, 7.4), (6.4, 9), (9.4, 5.8)])]),
        "allow": unary_union([frame(2.2, 7, 9.6, 6.4, 1.2, t), p([(4.3, 7)] + [(4.3, 4.6)] + arc(7, 4.6, 2.7, 2.7, 180, 350))]),
        "shield": p([(7, 1.6), (12, 3.4), (12, 7.6)] + arc(7, 7.6, 5, 5.8, 0, 180) + [(2, 3.4), (7, 1.6)]),
        "layers": unary_union([p([(7, 1.9), (12.4, 4.9), (7, 7.9), (1.6, 4.9), (7, 1.9)]), p([(1.8, 7.8), (7, 10.7), (12.2, 7.8)]), p([(1.8, 10.5), (7, 13.4), (12.2, 10.5)])]),
        "clock": unary_union([c(7, 7.5, 5.4), p([(7, 4.4), (7, 7.7), (9.2, 8.9)])]),
        "warn": unary_union([p([(7, 2), (12.8, 12.6), (1.2, 12.6), (7, 2)]), p([(7, 6), (7, 8.9)]), Point(7, 10.8).buffer(.75)]),
        "dot": Point(7, 7.6).buffer(5.1, quad_segs=24),
        "off": c(7, 7.6, 4.2),
        "small": Point(7, 7.5).buffer(3.1, quad_segs=24),
    }
    I["link"], I["email"] = I["app"], unary_union([frame(1.2, 2.9, 11.6, 9.2, 1.4, t), p([(1.9, 4), (7, 8.2), (12.1, 4)])])
    I["back"], I["skip"] = p([(8.8, 3.4), (4.6, 7.5), (8.8, 11.6)]), p([(5.2, 3.4), (9.4, 7.5), (5.2, 11.6)])
    for k, g in I.items():
        ART["i-" + k] = (g, 2, 1)
icons()

# The chosen item: a rounded bar half as tall again as a line; and one line tall where there's no room.
R = 4.6
far = 10 * CW
bar = rounded(0, CH - 5, far, CH + 10, R)
ART["pill-l"] = (bar, 1, 3)
ART["pill-m"] = (affinity.translate(bar, -3 * CW, 0), 1, 3)
ART["pill-r"] = (affinity.translate(bar, CW - far, 0), 1, 3)
low = rounded(0, 0, far, CH, 3.6)
ART["bar-l"], ART["bar-r"] = (low, 1, 1), (affinity.translate(low, CW - far, 0), 1, 1)

# Slanted lights: one every two cells.
ART["light"] = (Polygon([(5.6, 2.6), (13.2, 2.6), (8.4, 12.6), (.8, 12.6)]), 2, 1)
ART["dash"] = (Polygon([(3.9, 3.4), (6.9, 3.4), (3.3, 11.8), (.3, 11.8)]), 1, 1)

# Bars, in eighths of a line, over a thin floor.
# Two bars to a cell.
for a in range(9):
    for b in range(9):
        g = unary_union([box(x, CH - k * CH / 8, x + 2.4, CH + 1) for x, k in ((.6, a), (4.1, b)) if k])
        if a or b:
            ART["b%d%d" % (a, b)] = (g, 1, 1)
        ART["f%d%d" % (a, b)] = (unary_union([g, box(-1, CH - .8, CW + 1, CH + 1)]), 1, 1)  # the lowest row

# Frames, with rounder corners than the letters' own.
def edges():
    t, r, cx, cy = .95, 6.2, 3.5, 7.5
    p = lambda pts: line(pts, t)
    ART["frame-h"], ART["frame-v"] = (p([(-2, cy), (9, cy)]), 1, 1), (p([(cx, -2), (cx, 17)]), 1, 1)
    q = p([(9, cy)] + [(cx + 3.4 - 3.4 * math.sin(math.radians(a)), cy + r - r * math.cos(math.radians(a))) for a in range(0, 91, 5)] + [(cx, 17)])
    for k, (sx, sy) in {"tl": (1, 1), "tr": (-1, 1), "bl": (1, -1), "br": (-1, -1)}.items():
        ART["frame-" + k] = (affinity.scale(q, sx, sy, origin=(cx, cy)), 1, 1)
edges()

# Keys, drawn whole.
def keys():
    t = 1.3
    p = lambda pts: line(pts, t, "round", "round")
    up = lambda x, d: unary_union([p([(x, 7.5 - 3.6 * d), (x, 7.5 + 3.6 * d)]), p([(x - 2.4, 7.5 - 1.2 * d), (x, 7.5 - 3.6 * d), (x + 2.4, 7.5 - 1.2 * d)])])
    k = lambda n, g: (unary_union([frame(.7, .3, n * CW - 1.4, CH - .6, 3, 1.1), g]), n, 1)
    ART["k-move"] = k(5, unary_union([up(11, 1), up(24, -1)]))
    ART["k-enter"] = k(4, unary_union([p([(19.6, 4.2), (19.6, 8.4), (9, 8.4)]), p([(11.8, 5.6), (9, 8.4), (11.8, 11.2)])]))
    ART["k-q"] = k(3, unary_union([ring(10.2, 7.2, 2.4, 2.7, t), p([(12.6, 4.4), (12.6, 13)])]))
    c = lambda x, a, b: p(arc(x, 7.8, 2.1, 2.6, a, b))
    ART["k-esc"] = k(4, unary_union([c(8, 35, 360), p([(6, 7.8), (10, 7.8)]), p(arc(14, 6.5, 1.7, 1.3, 330, 90) + arc(14, 9.1, 1.7, 1.3, -90, 150)), c(20.3, 45, 315)]))
    ART["k-w"] = k(3, p([(6.4, 4.6), (8.4, 10), (10.5, 5.4), (12.6, 10), (14.6, 4.6)]))
keys()

def pen_of(g):
    pen = TTGlyphPen(None)
    for poly in (g.geoms if hasattr(g, "geoms") else [g]):
        if not isinstance(poly, Polygon) or poly.area < .01:
            continue
        for ringv, cw in [(poly.exterior, True)] + [(i, False) for i in poly.interiors]:
            pts = []
            for x, y in list(ringv.coords)[:-1]:
                q = (round(x * UNIT), round((CH - 3 - y) * UNIT))  # the letters stand three points above a cell's foot
                if not pts or q != pts[-1]:
                    pts.append(q)
            if len(pts) < 3:
                continue
            area = sum(a[0] * b[1] - b[0] * a[1] for a, b in zip(pts, pts[1:] + pts[:1]))
            if (area < 0) != cw:
                pts.reverse()
            pen.moveTo(pts[0])
            for q in pts[1:]:
                pen.lineTo(q)
            pen.closePath()
    return pen.glyph()

glyphs, cmap, table, seen, nextc = {".notdef": TTGlyphPen(None).glyph()}, {}, {}, {}, FIRST
for key, (g, cols, rows) in ART.items():
    g = g.simplify(.012)
    out = []
    for y in range(rows):
        s = ""
        for x in range(cols):
            tile = g.intersection(box(x * CW - EDGE, y * CH - EDGE, (x + 1) * CW + EDGE, (y + 1) * CH + EDGE))
            if g.intersection(box(x * CW + .05, y * CH + .05, (x + 1) * CW - .05, (y + 1) * CH - .05)).area < .02:
                s += " "
                continue
            tile = affinity.translate(tile, -x * CW, -y * CH)
            if tile.wkb not in seen:
                n = "a%d" % (nextc - FIRST)
                glyphs[n], cmap[nextc], seen[tile.wkb] = pen_of(tile), n, nextc
                nextc += 1
            s += chr(seen[tile.wkb])
        out.append(s)
    table[key] = out

assert nextc - FIRST <= 0x1000
out = sys.argv[1]
fb = FontBuilder(12 * UNIT, isTTF=True)
fb.setupGlyphOrder(list(glyphs))
fb.setupCharacterMap(cmap)
fb.setupGlyf(glyphs)
fb.setupHorizontalMetrics({n: (CW * UNIT, getattr(glyphs[n], "xMin", 0) or 0) for n in glyphs})
fb.setupHorizontalHeader(ascent=12 * UNIT, descent=-3 * UNIT)
fb.setupNameTable({"familyName": "Privatize Art", "styleName": "Regular", "uniqueFontIdentifier": "Privatize Art %d" % REV, "fullName": "Privatize Art",
                   "psName": "PrivatizeArt", "version": "Version %d.0" % REV, "copyright": "The Okay Company LLC", "description": "The artwork of the privatize command's menu."})
fb.setupOS2(sTypoAscender=12 * UNIT, sTypoDescender=-3 * UNIT, usWinAscent=12 * UNIT, usWinDescent=3 * UNIT)
fb.setupPost(isFixedPitch=1)
fb.setupHead(unitsPerEm=12 * UNIT, created=3849984000, modified=3849984000)
fb.font.recalcTimestamp = False
fb.save(os.path.join(out, "art.ttf"))
esc = lambda s: "".join(c if c == " " else "\\U%08X" % ord(c) for c in s)
with open(os.path.join(out, "art_table.go"), "w") as f:
    f.write("// Code generated by tools/art/art.py; DO NOT EDIT.\n\npackage cli\n\n// artTable is where each drawing is in art.ttf, row by row.\nvar artTable = map[string][]string{\n")
    for k, rows in table.items():
        f.write('\t"%s": {%s},\n' % (k, ", ".join('"%s"' % esc(r) for r in rows)))
    f.write("}\n\n// The swirl in braille dots, a quarter turn in steps.\nvar (\n")
    for k, turns in DOTS.items():
        f.write("\t%s = [][]string{\n%s\t}\n" % (k, "".join("\t\t{%s},\n" % ", ".join('"%s"' % r for r in t) for t in turns)))
    f.write(")\n")
subprocess.run(["gofmt", "-w", os.path.join(out, "art_table.go")], check=True)
print(nextc - FIRST, "glyphs", os.path.getsize(os.path.join(out, "art.ttf")), "bytes", {k: (len(v[0]), len(v)) for k, v in table.items() if k in ("name", "swirl-0")})
if len(sys.argv) > 2:  # a sheet to look at
    o, y = ["\x1b[2J"], 1
    def put(x, y, k, col="150;244;150"):
        for i, r in enumerate(table[k]):
            for j, ch in enumerate(r):
                if ch != " ": o.append("\x1b[%d;%dH\x1b[38;2;%sm%s" % (y + i, x + j, col, ch))
    put(2, 1, "swirl-0"); put(16, 2, "name", "240;228;196"); put(52, 1, "swirl-6"); put(66, 1, "swirl-12"); put(80, 1, "swirl-18")
    x = 2
    for d in "12,847 40,244 6903,5": 
        if d != " ": put(x, 8, d); x += len(table[d][0])
        else: x += 2
    x = 2
    for k in table:
        if k.startswith("i-"): put(x, 13, k, "236;233;220"); x += 4
    x = 2
    for k in ("k-move", "k-enter", "k-q", "k-w", "k-esc"): put(x, 15, k); x += 7
    for i in range(6): put(34 + 2 * i, 15, "light"); put(50 + i, 15, "dash")
    put(60, 14, "pill-l"); [put(61 + i, 14, "pill-m") for i in range(8)]; put(69, 14, "pill-r")
    for i in range(48):
        v = int(12 + 11 * math.sin(i * .5) * math.sin(i * .13))
        for r in range(3):
            k = max(0, min(8, v - 8 * r))
            if r and not k: continue
            put(2 + i, 20 - r, ("b%d%d" if r else "f%d%d") % (k, k), "%d;%d;%d" % (70 + 40 * r, 150 + 47 * r, 80 + 35 * r))
    open(sys.argv[2], "w").write("".join(o))
