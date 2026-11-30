#!/usr/bin/env python3
"""Draws the README's benchmark charts from a bench result, as plain SVG.

  bench/charts.py bench/results/2026-11-30-pi-zero-2w.json docs/bench

Writes, for each theme (light and dark, for GitHub's <picture> switch):
  compare-<theme>.svg   one small panel per measure, each on its own scale
  phases-<theme>.svg    whole-Pi CPU in each phase of the run

Colours are the dataviz reference palette's first two categorical slots,
validated for both surfaces (GitHub light #ffffff, dark #0d1117). The orange is
below 3:1 on white, so every bar carries its name and value as text.
"""
import json
import os
import statistics
import sys
from xml.sax.saxutils import escape

THEMES = {
    "light": {"surface": "#ffffff", "ink": "#191919", "ink2": "#666666", "grid": "#e7e7e7",
              "axis": "#c2c2c2", "wpsd": "#257de0", "live": "#f47230", "idle": "#b4b4b4"},
    "dark": {"surface": "#0d1117", "ink": "#efefef", "ink2": "#9c9c9c", "grid": "#262c36",
             "axis": "#474747", "wpsd": "#338ced", "live": "#e76624", "idle": "#5c5c5c"},
}
FONT = 'font-family="system-ui, -apple-system, Segoe UI, Roboto, sans-serif"'
NAMES = {"wpsd": "WPSD dashboard", "live": "mmdvm-live"}


def bar_h(x, y, w, h, r, fill):
    """Horizontal bar: square at the baseline (left), 4px rounded data-end (right)."""
    if w <= 0:
        return ""
    r = min(r, w, h / 2)
    return (f'<path d="M{x},{y} H{x + w - r} A{r},{r} 0 0 1 {x + w},{y + r} V{y + h - r} '
            f'A{r},{r} 0 0 1 {x + w - r},{y + h} H{x} Z" fill="{fill}"/>')


def bar_v(x, y0, w, h, r, fill):
    """Vertical column from baseline y0 up by h, rounded at the top."""
    if h <= 0:
        return ""
    r = min(r, h, w / 2)
    top = y0 - h
    return (f'<path d="M{x},{y0} V{top + r} A{r},{r} 0 0 1 {x + r},{top} H{x + w - r} '
            f'A{r},{r} 0 0 1 {x + w},{top + r} V{y0} Z" fill="{fill}"/>')


def text(x, y, s, fill, size=13, weight=400, anchor="start"):
    return (f'<text x="{x}" y="{y}" {FONT} font-size="{size}" font-weight="{weight}" '
            f'fill="{fill}" text-anchor="{anchor}">{escape(s)}</text>')


def svg(w, h, body, title, t):
    return (f'<svg xmlns="http://www.w3.org/2000/svg" width="{w}" height="{h}" viewBox="0 0 {w} {h}" '
            f'role="img" aria-label="{escape(title)}">\n<title>{escape(title)}</title>\n'
            f'<rect width="{w}" height="{h}" rx="8" fill="{t["surface"]}"/>\n' + "\n".join(body) + "\n</svg>\n")


def measures(r):
    med = statistics.median
    p = r["phases"]
    base = (p["base1"]["system_cpu_pct"] + p["base2"]["system_cpu_pct"]) / 2
    return [
        # title, unit formatter, wpsd value, live value, how to state the gap
        ("Time until the last-heard list shows", lambda v: f"{v / 1000:.2f} s",
         med(r["cold_load_ms"]["wpsd"]), med(r["cold_load_ms"]["live"]), "faster"),
        ("Extra CPU with one tab open (whole Pi)", lambda v: f"{v:.1f}%",
         p["wpsd"]["system_cpu_pct"] - base, p["live"]["system_cpu_pct"] - base, "less"),
        ("Data downloaded on first load", lambda v: f"{v:.0f} KB",
         med(r["cold_load_kb"]["wpsd"]), med(r["cold_load_kb"]["live"]), "less"),
        ("Requests per minute from one open tab", lambda v: f"{v:.0f}",
         r["tab_traffic"]["wpsd"]["requests_per_min"], r["tab_traffic"]["live"]["requests_per_min"], "less"),
        ("Memory of the dashboard's server", lambda v: f"{v:.0f} MB",
         p["wpsd"]["web_rss_mb"], p["live"]["live_rss_mb"], "less"),
    ]


def compare(r, t):
    W, left, right = 760, 132, 90       # label column; room for the value label
    plot = W - left - right
    bh, gap, panel_gap = 18, 2, 30
    body, y = [], 22
    body.append(text(20, y, "WPSD dashboard vs mmdvm-live — lower is better on every row", t["ink"], 15, 600))
    y += 22
    # Legend (two series): swatch + name, in text ink.
    lx = 20
    for k in ("wpsd", "live"):
        body.append(f'<rect x="{lx}" y="{y - 10}" width="12" height="12" rx="3" fill="{t[k]}"/>')
        body.append(text(lx + 18, y, NAMES[k], t["ink2"], 12))
        lx += 160
    y += 26
    for title, fmt, wv, lv, word in measures(r):
        if "CPU" in title and abs(lv) < 0.5:
            note = "within noise"  # below what the baseline itself varies by
        elif lv > 0:
            ratio = wv / lv
            note = f"{ratio:.0f}× {word}" if ratio >= 2 else f"{ratio:.1f}× {word}"
        else:
            note = "none: one connection stays open"
        # The gap goes on the title line, clear of the bars and their values.
        body.append(text(20, y, title, t["ink"], 13, 600))
        body.append(text(W - 20, y, note, t["ink"], 13, 700, "end"))
        y += 10
        top = max(wv, lv) or 1
        for k, v in (("wpsd", wv), ("live", lv)):
            v = max(v, 0.0)  # a negative "extra" is noise; draw it as nothing
            w = plot * v / top
            body.append(text(left - 10, y + bh - 5, NAMES[k], t["ink2"], 12, 400, "end"))
            body.append(bar_h(left, y, w, bh, 4, t[k]))
            label = "≈0%" if "CPU" in title and v < 0.5 else fmt(v)
            body.append(text(left + max(w, 0) + 8, y + bh - 5, label, t["ink"], 12, 600))
            y += bh + gap
        # Baseline for this panel's scale.
        body.append(f'<line x1="{left}" y1="{y - 2 * (bh + gap) - 4}" x2="{left}" y2="{y + 2}" '
                    f'stroke="{t["axis"]}" stroke-width="1"/>')
        y += panel_gap
    body.append(text(20, y - 8, "Each row has its own scale. Raspberry Pi Zero 2 W, WPSD on Raspbian 13; "
                     "medians of 5 cold loads, 180 s per CPU phase.", t["ink2"], 11))
    return svg(W, y, body, "WPSD dashboard vs mmdvm-live, five measures", t)


def phases(r, t):
    p = r["phases"]
    cols = [("No tab open", p["base1"]["system_cpu_pct"], "idle"),
            ("One WPSD tab", p["wpsd"]["system_cpu_pct"], "wpsd"),
            ("No tab open", p["base2"]["system_cpu_pct"], "idle"),
            ("One mmdvm-live tab", p["live"]["system_cpu_pct"], "live")]
    W, H = 760, 300
    left, top, bottom = 56, 58, 252
    plot_h = bottom - top
    vmax = 40.0
    while vmax < max(v for _, v, _ in cols):
        vmax += 10
    body = [text(20, 24, "How busy the whole Pi was during each 3-minute phase", t["ink"], 15, 600),
            text(20, 44, "% of all four cores, measured in order from left to right", t["ink2"], 12)]
    for g in range(0, int(vmax) + 1, 10):
        gy = bottom - plot_h * g / vmax
        if g:
            body.append(f'<line x1="{left}" y1="{gy}" x2="{W - 20}" y2="{gy}" stroke="{t["grid"]}" stroke-width="1"/>')
        body.append(text(left - 8, gy + 4, f"{g}%", t["ink2"], 11, 400, "end"))
    body.append(f'<line x1="{left}" y1="{bottom}" x2="{W - 20}" y2="{bottom}" stroke="{t["axis"]}" stroke-width="1"/>')
    slot = (W - 20 - left) / len(cols)
    cw = 24 * 2  # column width; air either side
    for i, (label, v, k) in enumerate(cols):
        cx = left + slot * i + slot / 2
        h = plot_h * v / vmax
        body.append(bar_v(cx - cw / 2, bottom, cw, h, 4, t[k]))
        body.append(text(cx, bottom - h - 8, f"{v:.1f}%", t["ink"], 13, 700, "middle"))
        body.append(text(cx, bottom + 20, label, t["ink2"], 12, 400, "middle"))
    return svg(W, H, body, "Whole-Pi CPU in each phase: no tab, one WPSD tab, no tab, one mmdvm-live tab", t)


def main():
    src, outdir = sys.argv[1], sys.argv[2]
    r = json.load(open(src))
    os.makedirs(outdir, exist_ok=True)
    for name, t in THEMES.items():
        for kind, fn in (("compare", compare), ("phases", phases)):
            path = os.path.join(outdir, f"{kind}-{name}.svg")
            with open(path, "w") as f:
                f.write(fn(r, t))
            print(path)


if __name__ == "__main__":
    main()
