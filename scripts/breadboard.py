# Breadboard layout of the LoRa prototype on the TOH DevKit, as placed on the user's board (photo 2026-12-06 19:32):
# RP2040-Zero in rows 1-9 (USB up, pins in columns c and h), Core1262 module in rows 11-18, labels up but turned
# 180 degrees (user, 2026-12-06: top left = 3V3, top right = BUSY, u.FL at the bottom right), so CS..BUSY face the
# Zero's GP pins. Hole-to-hole wires for listen firmware 0.3. Rows checked against photos 2026-12-06 20:06.
# Usage (repo root): python3 scripts/breadboard.py renders/breadboard.png
import sys
from PIL import Image, ImageDraw, ImageFont

out = sys.argv[1]
F = "/usr/share/fonts/TTF/DejaVuSans.ttf"; FB = "/usr/share/fonts/TTF/DejaVuSans-Bold.ttf"
f20, f24, b22, b26, b30, b44 = (ImageFont.truetype(F, 20), ImageFont.truetype(F, 24), ImageFont.truetype(FB, 22),
                                ImageFont.truetype(FB, 26), ImageFont.truetype(FB, 30), ImageFont.truetype(FB, 44))
INK, GREY, LGREY, RED, BLUE, PURPLE, ORANGE, GREEN = ((25, 25, 30), (110, 110, 120), (200, 200, 205), (210, 40, 40),
                                                      (30, 90, 200), (150, 40, 160), (220, 120, 20), (20, 140, 70))
W, H = 2400, 1640
cv = Image.new("RGB", (W, H), "white"); d = ImageDraw.Draw(cv)

S = 62                    # hole pitch in px
X0, Y0 = 330, 230         # hole a1
ROWS = 22
COLS = "abcdefghij"
def cx(c):                # x of a column letter or rail ("L+", "L-", "R+", "R-")
    if c == "L+": return X0 - 2.6 * S
    if c == "L-": return X0 - 1.8 * S
    if c == "R+": return X0 + 12.4 * S
    if c == "R-": return X0 + 13.2 * S
    i = COLS.index(c)
    return X0 + i * S + (2 * S if i >= 5 else 0)
def ry(r): return Y0 + (r - 1) * S
def hole(c, r): return (cx(c), ry(r))

d.text((40, 20), "LoRa prototype: breadboard layout (as on your board)", fill=INK, font=b44)
d.text((40, 80), "Zero in rows 1–9, module in rows 11–18 (checked on your photos). "
                 "Listen firmware 0.3. Existing DevKit wires not shown.", fill=GREY, font=f24)

# board
d.rounded_rectangle([cx("L+") - 45, Y0 - 70, cx("R-") + 85, ry(ROWS) + 40], radius=16, fill=(247, 247, 244), outline=LGREY, width=3)
for c in ("L+", "R+"): d.line([cx(c), Y0 - 30, cx(c), ry(ROWS) + 10], fill=RED, width=3)
for c in ("L-", "R-"): d.line([cx(c), Y0 - 30, cx(c), ry(ROWS) + 10], fill=BLUE, width=3)
d.text((cx("L+"), Y0 - 50), "+", fill=RED, font=b26, anchor="mm"); d.text((cx("L-"), Y0 - 50), "−", fill=BLUE, font=b26, anchor="mm")
d.text((cx("R+"), Y0 - 50), "+", fill=RED, font=b26, anchor="mm"); d.text((cx("R-"), Y0 - 50), "−", fill=BLUE, font=b26, anchor="mm")
for c in COLS: d.text((cx(c), Y0 - 50), c, fill=GREY, font=b22, anchor="mm")
for r in range(1, ROWS + 1):
    d.text((X0 - 0.95 * S, ry(r)), str(r), fill=GREY, font=f20, anchor="mm")
    d.text((cx("R-") + 0.75 * S, ry(r)), str(r), fill=GREY, font=f20, anchor="mm")
    for c in COLS: d.rectangle([cx(c) - 6, ry(r) - 6, cx(c) + 6, ry(r) + 6], fill=(205, 205, 200))
    for c in ("L+", "L-", "R+", "R-"):
        if r % 6 != 0: d.rectangle([cx(c) - 6, ry(r) - 6, cx(c) + 6, ry(r) + 6], fill=(205, 205, 200))
d.rectangle([cx("e") + 0.6 * S, Y0 - 30, cx("f") - 0.6 * S, ry(ROWS) + 10], fill=(232, 232, 228))

def chip(r0, r1, col, fill, title, sub, left, right, body=True):
    x0, x1 = cx("c") - 24, cx("h") + 24
    if body:
        d.rounded_rectangle([x0, ry(r0) - 34, x1, ry(r1) + 34], radius=12, fill=fill, outline=col, width=4)
        d.text(((x0 + x1) / 2, (ry(r0) + ry(r1)) / 2 - 18), title, fill=col, font=b30, anchor="mm")
        d.text(((x0 + x1) / 2, (ry(r0) + ry(r1)) / 2 + 18), sub, fill=GREY, font=f20, anchor="mm")
    for i, n in enumerate(left):
        d.ellipse([cx("c") - 11, ry(r0 + i) - 11, cx("c") + 11, ry(r0 + i) + 11], fill=(200, 170, 60))
        d.text((cx("c") + 20, ry(r0 + i)), n, fill=col, font=b22, anchor="lm", stroke_width=4, stroke_fill="white")
    for i, n in enumerate(right):
        d.ellipse([cx("h") - 11, ry(r0 + i) - 11, cx("h") + 11, ry(r0 + i) + 11], fill=(200, 170, 60))
        d.text((cx("h") - 20, ry(r0 + i)), n, fill=col, font=b22, anchor="rm", stroke_width=4, stroke_fill="white")

chip(1, 9, BLUE, (226, 236, 255), "RP2040-Zero", "USB-C up", ["5V", "GND", "3V3", "29", "28", "27", "26", "15", "14"],
     [str(i) for i in range(9)])
chip(11, 18, PURPLE, (246, 234, 250), "Core1262", "labels up, turned 180°", ["3V3", "GND", "DIO1", "DIO2", "TXEN", "RXEN", "GND", "GND"],
     ["BUSY", "RESET", "MISO", "MOSI", "CLK", "CS", "GND", "ANT"])
ux, uy = cx("h") - 40, ry(18) + 62           # u.FL socket (underneath), now at the bottom right
d.ellipse([ux - 16, uy - 16, ux + 16, uy + 16], fill="white", outline=INK, width=4)
d.text((ux - 26, uy), "u.FL (antenna)", fill=INK, font=b22, anchor="rm")

def bez(p0, p1, p2, n=40):
    return [((1 - t) ** 2 * p0[0] + 2 * (1 - t) * t * p1[0] + t * t * p2[0],
             (1 - t) ** 2 * p0[1] + 2 * (1 - t) * t * p1[1] + t * t * p2[1]) for t in [i / n for i in range(n + 1)]]
def wire(a, b, col, ctrl=None, w=7, dash=False):
    pts = bez(a, ctrl, b) if ctrl else [a, b]
    d.line(pts, fill=col, width=w, joint="curve")
    for p in (a, b): d.ellipse([p[0] - 10, p[1] - 10, p[0] + 10, p[1] + 10], fill=col, outline="white", width=2)

# Zero 1-6 -> CS..BUSY: all on the right half, each 11 rows straight down (drawn bowed so they don't overlap)
# nested: Zero 1 (row 2) -> CS (row 16) outermost ... Zero 6 (row 7) -> BUSY (row 11) innermost: no crossings
SIG = [(1, 16, "CS"), (2, 15, "CLK"), (3, 14, "MOSI"), (4, 13, "MISO"), (5, 12, "RESET"), (6, 11, "BUSY")]
for k, (zp, mr, name) in enumerate(SIG):
    a = hole("j", zp + 1); b = hole("j", mr)
    xo = cx("j") + (0.22 + 0.17 * (5 - k)) * S
    d.line([a, (xo, a[1]), (xo, b[1]), b], fill=ORANGE, width=6, joint="curve")
    for pnt in (a, b): d.ellipse([pnt[0] - 10, pnt[1] - 10, pnt[0] + 10, pnt[1] + 10], fill=ORANGE, outline="white", width=2)
# left half: GP27 -> RXEN, GP14 -> DIO1, Zero 3V3 -> module 3V3
def ribbon(a, b, xo, col, w=6):
    d.line([a, (xo, a[1]), (xo, b[1]), b], fill=col, width=w, joint="curve")
    for pnt in (a, b): d.ellipse([pnt[0] - 10, pnt[1] - 10, pnt[0] + 10, pnt[1] + 10], fill=col, outline="white", width=2)
ribbon(hole("b", 6), hole("b", 16), cx("b") - 0.55 * S, GREEN)   # 27 -> RXEN (outer)
ribbon(hole("b", 9), hole("b", 13), cx("b") - 0.3 * S, GREEN)    # 14 -> DIO1 (inner)
ribbon(hole("a", 3), hole("a", 11), cx("a") - 0.45 * S, RED, w=7)
# jumper TXEN <-> DIO2
wire(hole("a", 14), hole("a", 15), INK, w=8)
# GND: module GND pads to the − rails
for c, r, rail in (("a", 12, "L-"), ("a", 17, "L-"), ("a", 18, "L-"), ("j", 17, "R-")):
    wire(hole(c, r), (cx(rail), ry(r)), (90, 90, 95), w=6)

# pin labels again on top of the wires
chip(1, 9, BLUE, None, "", "", ["5V", "GND", "3V3", "29", "28", "27", "26", "15", "14"], [str(i) for i in range(9)], body=False)
chip(11, 18, PURPLE, None, "", "", ["3V3", "GND", "DIO1", "DIO2", "TXEN", "RXEN", "GND", "GND"], ["BUSY", "RESET", "MISO", "MOSI", "CLK", "CS", "GND", "ANT"], body=False)

# wire table
TX = cx("R-") + 110
d.text((TX, 200), "Wires (hole → hole)", fill=INK, font=b30)
rows = [("j2 → j16", "Zero 1 → CS", ORANGE), ("j3 → j15", "Zero 2 → CLK", ORANGE), ("j4 → j14", "Zero 3 → MOSI", ORANGE),
        ("j5 → j13", "Zero 4 → MISO", ORANGE), ("j6 → j12", "Zero 5 → RESET", ORANGE), ("j7 → j11", "Zero 6 → BUSY", ORANGE),
        ("b6 → b16", "Zero 27 → RXEN", GREEN), ("b9 → b13", "Zero 14 → DIO1", GREEN), ("a14 → a15", "DIO2 ↔ TXEN (jumper)", INK),
        ("a3 → a11", "Zero 3V3 → module 3V3", RED), ("a12, a17, a18 → left −", "module GND pads", GREY),
        ("j17 → right −", "module GND pad", GREY)]
for i, (h_, t, col) in enumerate(rows):
    y = 250 + i * 62
    d.rectangle([TX, y + 6, TX + 26, y + 32], fill=col)
    d.text((TX + 40, y), h_, fill=INK, font=b26)
    d.text((TX + 40, y + 30), t, fill=GREY, font=f20)
NY = 250 + len(rows) * 62 + 30
notes = ["Antenna on before power.", "Both − rails must be GND.", "Never put 3V3 on a rail:", "the rails carry 5V.",
         "a or b: any free hole of that", "row works (same strip).", "Unused: GP0, 7, 8, ANT."]
d.text((TX, NY), "Check", fill=INK, font=b30)
for i, t in enumerate(notes): d.text((TX, NY + 44 + i * 32), t, fill=INK, font=f24)
cv.save(out)
