# Draws the app icon (an antenna mast with radio waves) in the Sailfish launcher sizes.
# Usage: python3 make_icon.py <out dir>  ->  <out dir>/<s>x<s>/toh-lora.png
import os, sys
from PIL import Image, ImageDraw
out = sys.argv[1]
for s in (86, 108, 128, 172):
    S = s * 4
    im = Image.new("RGBA", (S, S), (0, 0, 0, 0))
    d = ImageDraw.Draw(im)
    d.ellipse([0, 0, S - 1, S - 1], fill=(30, 70, 60, 255))
    cx, top = S * 0.5, S * 0.40
    w = max(6, int(S * 0.045))
    d.line([cx, top, cx, S * 0.80], fill=(235, 240, 245, 255), width=w)            # mast
    d.line([cx, top + S * 0.10, cx - S * 0.12, S * 0.80], fill=(235, 240, 245, 255), width=w // 2)
    d.line([cx, top + S * 0.10, cx + S * 0.12, S * 0.80], fill=(235, 240, 245, 255), width=w // 2)
    r0 = S * 0.035
    d.ellipse([cx - r0, top - r0, cx + r0, top + r0], fill=(255, 200, 80, 255))
    for i, rad in enumerate((0.11, 0.18, 0.25)):
        bb = [cx - S * rad, top - S * rad, cx + S * rad, top + S * rad]
        a = 255 - 50 * i
        d.arc(bb, 200, 250, fill=(255, 200, 80, a), width=max(4, int(S * 0.025)))
        d.arc(bb, 290, 340, fill=(255, 200, 80, a), width=max(4, int(S * 0.025)))
    p = os.path.join(out, f"{s}x{s}")
    os.makedirs(p, exist_ok=True)
    im.resize((s, s), Image.LANCZOS).save(os.path.join(p, "toh-lora.png"))
print(out)
