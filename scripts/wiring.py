# Breadboard wiring of the LoRa prototype on the TOH DevKit: Waveshare Core1262-868M ("SX1262 LoRa Node (HF)")
# on the DevKit's RP2040-Zero, powered from the Zero's own 3V3 pin (ME6217 regulator, 800 mA; module <= ~120 mA).
# Zero: SPI0 on GP2 (SCK), GP3 (MOSI), GP4 (MISO), CS on GP1; RESET 5, BUSY 6, RXEN 27, DIO1 14 (firmware/listen-fw);
# TXEN jumpered to the module's DIO2. Physical layout: scripts/breadboard.py.
# Usage (repo root): python3 scripts/wiring.py renders/wiring.png
import sys
from PIL import Image, ImageDraw, ImageFont

out = sys.argv[1]
F = "/usr/share/fonts/TTF/DejaVuSans.ttf"; FB = "/usr/share/fonts/TTF/DejaVuSans-Bold.ttf"
f22, f26, b26, b30, b44 = (ImageFont.truetype(F, 22), ImageFont.truetype(F, 26), ImageFont.truetype(FB, 26),
                           ImageFont.truetype(FB, 30), ImageFont.truetype(FB, 44))
INK, GREY, RED, BLUE, GREEN, ORANGE, PURPLE, LGREY = ((25, 25, 30), (110, 110, 120), (210, 40, 40), (30, 90, 200),
                                                     (20, 140, 70), (220, 120, 20), (150, 40, 160), (190, 190, 196))
W, H = 2300, 1560
cv = Image.new("RGB", (W, H), "white"); d = ImageDraw.Draw(cv)
LW = 5

def line(*pts, col=INK, w=LW): d.line(pts, fill=col, width=w, joint="curve")
def dot(x, y, col=INK): d.ellipse([x - 9, y - 9, x + 9, y + 9], fill=col)
def pin(x, y, name, side, col=BLUE, font=b30):
    dot(x, y, col)
    d.text((x + (16 if side == "l" else -16), y), name, fill=col, font=font, anchor="lm" if side == "l" else "rm")

d.text((40, 20), "LoRa prototype on the TOH DevKit: wiring", fill=INK, font=b44)
d.text((40, 82), "Zero pin numbers = the labels printed on the Zero. Module pin names = the labels on the module's back.", fill=GREY, font=f26)

# --- DevKit breakout header ---
HB = (60, 260, 330, 700)
d.rounded_rectangle(HB, radius=14, outline=GREEN, width=LW, fill=(236, 248, 240))
d.text(((HB[0] + HB[2]) / 2, HB[1] + 32), "DevKit", fill=GREEN, font=b30, anchor="mm")
d.text(((HB[0] + HB[2]) / 2, HB[1] + 66), "breakout header", fill=GREY, font=f22, anchor="mm")
T = {"5V": 360, "GND": 430, "SDA": 500, "SCL": 570}
for n, y in T.items(): pin(HB[2], y, n, "r", GREEN)

# --- RP2040-Zero ---
Z = (760, 300, 1060, 1040)
d.rounded_rectangle(Z, radius=14, outline=BLUE, width=LW, fill=(234, 241, 255))
d.text(((Z[0] + Z[2]) / 2, Z[1] + 34), "RP2040-Zero", fill=BLUE, font=b30, anchor="mm")
ZL = {"5V": 360, "GND": 430, "26": 500, "15": 570, "3V3": 980}
for n, y in ZL.items(): pin(Z[0], y, n, "l", BLUE if n == "3V3" else LGREY)
# existing DevKit wires (already on the breadboard): grey
for n in ("5V", "GND", "SDA", "SCL"):
    zn = {"SDA": "26", "SCL": "15"}.get(n, n)
    line((HB[2], T[n]), (Z[0], ZL[zn]), col=LGREY)
d.text((HB[0], HB[3] + 20), "grey = already wired on the DevKit", fill=GREY, font=f22, anchor="lt")

# --- module ---
M = (1640, 300, 1940, 1200)
d.rounded_rectangle(M, radius=14, outline=PURPLE, width=LW, fill=(248, 238, 250))
d.text(((M[0] + M[2]) / 2, M[1] + 34), "Core1262", fill=PURPLE, font=b30, anchor="mm")
d.text(((M[0] + M[2]) / 2, M[1] + 68), "SX1262 LoRa Node (HF)", fill=GREY, font=f22, anchor="mm")
SIG = [("1", "CS"), ("2", "CLK"), ("3", "MOSI"), ("4", "MISO"), ("5", "RESET"), ("6", "BUSY"),
       ("27", "RXEN"), ("14", "DIO1")]
y0, dy = 420, 66
for i, (zp, mp) in enumerate(SIG):
    y = y0 + i * dy
    pin(Z[2], y, zp, "r")
    pin(M[0], y, mp, "l", PURPLE)
    line((Z[2], y), (M[0], y), col=ORANGE)
# power pins of the module
YP3, YPG = 1100, 1150
pin(M[0], YPG, "GND ×4", "l", PURPLE); pin(M[0], YP3, "3V3", "l", PURPLE)
d.text((M[2] + 20, 440), "leave empty:", fill=GREY, font=b26, anchor="lm")
d.text((M[2] + 20, 476), "ANT (Zero GP0, 7, 8 unused)", fill=GREY, font=f22, anchor="lm")
# TXEN <-> DIO2 jumper on the module
yj = y0 + 8 * dy
pin(M[0], yj, "TXEN", "l", PURPLE); pin(M[0], yj + 50, "DIO2", "l", PURPLE)
line((M[0], yj), (M[0] - 40, yj), (M[0] - 40, yj + 50), (M[0], yj + 50), col=INK)
d.text((M[0] - 50, yj + 25), "jumper", fill=INK, font=b26, anchor="rm")

# u.FL + antenna
AX, AY = 1890, 300
d.ellipse([AX - 16, AY - 16, AX + 16, AY + 16], outline=INK, width=4, fill="white")
line((AX, AY - 16), (AX, 200), (2080, 200), col=INK, w=4)
line((2080, 200), (2080, 130), col=INK, w=8)
d.text((2060, 150), "stick antenna", fill=INK, font=b26, anchor="rm")
d.text((2060, 182), "via u.FL→SMA cable", fill=GREY, font=f22, anchor="rm")
d.text((1870, 270), "u.FL", fill=GREY, font=f22, anchor="rm")

# --- power: module from the Zero's own 3V3 pin ---
line((Z[0], ZL["3V3"]), (720, ZL["3V3"]), (720, 1150), (1560, 1150), (1560, YP3), (M[0], YP3), col=RED)
d.text((1140, 1140), "3.3 V from the Zero", fill=RED, font=b26, anchor="mb")
YG = 1230
dot(620, T["GND"]); line((620, T["GND"]), (620, YG), (1600, YG), w=7)
line((1600, YG), (1600, YPG), (M[0], YPG))
d.text((660, YG + 12), "GND", fill=INK, font=b30, anchor="lt")

# --- notes ---
NY = 1310
d.text((40, NY), "Notes", fill=INK, font=b30)
notes = ["1. Antenna on before power. Sending without one can damage the SX1262.",
         "2. Module 3V3 from the Zero's 3V3 pin, never from 5V (the SX1262 runs on 1.8–3.7 V).",
         "3. Connect all four GND pads of the module to GND.",
         "4. RXEN / TXEN switch the antenna path: RXEN from GP27 (high while listening), TXEN from the module's own DIO2.",
         "5. CHIP mode (the phone recognises the cover): also wire Zero 28 → 26 and 29 → 15, DevKit ID jumper on CHIP."]
for i, t in enumerate(notes):
    d.text((40, NY + 46 + i * 36), t, fill=INK, font=f26)
cv.save(out)
