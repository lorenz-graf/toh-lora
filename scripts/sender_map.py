#!/usr/bin/env python3
"""Map of where the senders in a toh-lorad packet log said they were.

Usage: sender_map.py <packets.jsonl> <basemap dir> <out.png> ["label@lat,lon" ...]

Extra "label@lat,lon" arguments mark other nodes (e.g. one from the public
map) as blue rings; they are not senders from the log.

Only Meshtastic position packets carry a place, and only of the original
sender (often rounded, usually several hops away), not of the node that
was heard directly. Basemap: Natural Earth GeoJSON files
(ne_10m_admin_0_countries, ne_10m_admin_1_states_provinces_lines,
ne_10m_rivers_lake_centerlines) in <basemap dir>. Optional towns.json there
({"name": [lat, lon], ...}) labels reference towns; a name starting with "~"
is a label only (e.g. a lake), without a marker.
"""
import json
import math
import os
import sys
from collections import defaultdict

import matplotlib
matplotlib.use("Agg")
import matplotlib.pyplot as plt



def place(ax, renderer, taken, xy, text, offsets, **kw):
    """Annotate at the first offset whose text box (arrow not counted) doesn't
    overlap an earlier label or a dot."""
    from matplotlib.text import Text
    for dx, dy in offsets:
        a = ax.annotate(text, xy, xytext=(dx, dy), textcoords="offset points",
                        ha="left" if dx >= 0 else "right", va="center", **kw)
        a.update_positions(renderer)
        bb = Text.get_window_extent(a, renderer).expanded(1.04, 1.2)
        box = ax.get_window_extent(renderer)
        fits = box.x0 < bb.x0 and bb.x1 < box.x1 and box.y0 < bb.y0 and bb.y1 < box.y1
        if fits and not any(bb.overlaps(t) for t in taken):
            taken.append(bb)
            return a
        a.remove()
    a = ax.annotate(text, xy, xytext=offsets[0], textcoords="offset points", va="center", **kw)
    taken.append(Text.get_window_extent(a, renderer))
    return a


def dot_box(ax, x, y, r=7):
    from matplotlib.transforms import Bbox
    px, py = ax.transData.transform((x, y))
    return Bbox([[px - r, py - r], [px + r, py + r]])


OFFSETS = [(dx * sx, dy) for dy in (6, -6, 18, -18, 30, -30, 42, -42, 56, -56) for dx in (9, 30) for sx in (1, -1)]


def senders(path):
    """id -> {name, pos[(lat, lon)], n, rssi[]} for good received packets."""
    out = defaultdict(lambda: {"name": "", "pos": [], "n": 0, "rssi": []})
    for line in open(path):
        if not line.strip():
            continue
        r = json.loads(line)
        if r.get("sent") or r.get("crc") or not r.get("node", "").startswith("mt:"):
            continue
        s = out[r["node"][3:]]
        s["n"] += 1
        s["rssi"].append(r["rssi"])
        summ = r["summary"]
        if r.get("port") == "node info" and summ.count('"') >= 2:
            name = summ.split('"')[1]
            if name:
                s["name"] = name
        if r.get("port") == "position" and "(hidden)" not in summ:
            lat, lon = summ.split("position ", 1)[1].split("  ")[0].split(", ")
            p = (float(lat), float(lon))
            if p not in s["pos"]:
                s["pos"].append(p)
    return out


def geoms(path):
    for f in json.load(open(path))["features"]:
        g = f["geometry"]
        if g is None:
            continue
        yield f["properties"], g


def lines(g):
    t, c = g["type"], g["coordinates"]
    if t == "LineString":
        return [c]
    if t == "MultiLineString":
        return c
    if t == "Polygon":
        return c
    if t == "MultiPolygon":
        return [ring for poly in c for ring in poly]
    return []


def main():
    log, base, out = sys.argv[1:4]
    extra = []
    for arg in sys.argv[4:]:
        label, ll = arg.rsplit("@", 1)
        extra.append((label, tuple(map(float, ll.split(",")))))
    data = senders(log)
    pts = [(p, sid, s) for sid, s in data.items() for p in s["pos"]]
    lats = [p[0] for p, _, _ in pts]
    lons = [p[1] for p, _, _ in pts]
    pad = 0.25
    lat0, lat1 = min(lats) - pad, max(lats) + pad
    lon0, lon1 = min(lons) - pad * 1.5, max(lons) + pad * 1.5
    inside = lambda x, y: lon0 - 1 < x < lon1 + 1 and lat0 - 1 < y < lat1 + 1

    fig, ax = plt.subplots(figsize=(14, 14 * (lat1 - lat0) / ((lon1 - lon0) * math.cos(math.radians((lat0 + lat1) / 2)))))
    ax.set_facecolor("#f4f1ea")
    for _, g in geoms(f"{base}/ne_10m_rivers_lake_centerlines.geojson"):
        for ln in lines(g):
            if any(inside(x, y) for x, y in ln):
                ax.plot([x for x, _ in ln], [y for _, y in ln], color="#7fb3d5", lw=0.9, zorder=1)
    for _, g in geoms(f"{base}/ne_10m_admin_1_states_provinces_lines.geojson"):
        for ln in lines(g):
            if any(inside(x, y) for x, y in ln):
                ax.plot([x for x, _ in ln], [y for _, y in ln], color="#999", lw=0.7, ls=(0, (4, 3)), zorder=2)
    for props, g in geoms(f"{base}/ne_10m_admin_0_countries.geojson"):
        for ln in lines(g):
            if any(inside(x, y) for x, y in ln):
                ax.plot([x for x, _ in ln], [y for _, y in ln], color="#555", lw=1.6, zorder=2)
    ax.set_xlim(lon0, lon1)
    ax.set_ylim(lat0, lat1)
    ax.set_aspect(1 / math.cos(math.radians((lat0 + lat1) / 2)))
    ax.set_xlabel("longitude (°E)")
    ax.set_ylabel("latitude (°N)")
    heard = len(data)
    ax.set_title(f"Where Meshtastic senders said they were ({len({sid for _, sid, _ in pts})} of {heard} senders sent a position)\n"
                 "label = name or node ID (packets heard); positions are the senders' own, often rounded, "
                 "usually several hops away, not where the phone was", fontsize=10, loc="left")
    ax.grid(color="#ddd", lw=0.5, zorder=0)
    fig.tight_layout()
    ax.apply_aspect()
    renderer = fig.canvas.get_renderer()
    taken = []
    at = defaultdict(list)
    for p, sid, s in pts:
        at[p].append((sid, s))
    for p, group in at.items():
        n = sum(s["n"] for _, s in group)
        ax.plot(p[1], p[0], "o", color="#c0392b", ms=6 + 2 * min(n, 4), mec="white", mew=1, zorder=5)
        taken.append(dot_box(ax, p[1], p[0]))
    tf = os.path.join(base, "towns.json")
    known = json.load(open(tf)) if os.path.exists(tf) else {}
    towns = {n: (y, x) for n, (y, x) in known.items() if lon0 < x < lon1 and lat0 < y < lat1}
    for name, (y, x) in towns.items():
        if not name.startswith("~"):
            ax.plot(x, y, "s", color="#555", ms=4, zorder=3)
            taken.append(dot_box(ax, x, y, 3))
    for _, (y, x) in extra:
        ax.plot(x, y, "o", mfc="none", mec="#1f618d", mew=2, ms=11, zorder=5)
        taken.append(dot_box(ax, x, y))
    # sender labels first (they matter most), towns where room is left
    for p, group in at.items():
        for sid, s in sorted(group):
            place(ax, renderer, taken, (p[1], p[0]), f"{s['name'] or '!' + sid} ({s['n']})", OFFSETS,
                  fontsize=9, color="#7b241c", weight="bold", zorder=6,
                  arrowprops=dict(arrowstyle="-", color="#7b241c", lw=0.6),
                  bbox=dict(boxstyle="round,pad=0.15", fc="white", ec="none", alpha=0.8))
    for label, (y, x) in extra:
        place(ax, renderer, taken, (x, y), label, OFFSETS, fontsize=9, color="#1f618d", weight="bold", zorder=6,
              arrowprops=dict(arrowstyle="-", color="#1f618d", lw=0.6),
              bbox=dict(boxstyle="round,pad=0.15", fc="white", ec="none", alpha=0.8))
    for name, (y, x) in towns.items():
            place(ax, renderer, taken, (x, y), name.lstrip("~"), [(6, -12), (6, 12), (-6, -12), (-6, 12), (6, -24), (-6, -24), (6, 24), (-6, 24)] if not name.startswith("~") else [(0, 0)],
                  fontsize=9, color="#555", style="italic", zorder=3)

    fig.savefig(out, dpi=110)


if __name__ == "__main__":
    main()
