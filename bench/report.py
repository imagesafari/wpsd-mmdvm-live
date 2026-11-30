#!/usr/bin/env python3
"""Turns bench/run.sh's raw samples into a JSON result, or a result into Markdown.

  report.py <workdir> <hold_seconds>   -> JSON on stdout
  report.py --markdown <result.json>   -> Markdown table on stdout
"""
import json
import statistics
import sys


def parse(line):
    return {k: float(v) for k, v in (kv.split("=", 1) for kv in line.split())}


def phase(b, a):
    secs = a["time"] - b["time"]
    return {
        "seconds": secs,
        # Share of the whole Pi (all cores) that was busy.
        "system_cpu_pct": 100 * (a["cpu_busy"] - b["cpu_busy"]) / (a["cpu_total"] - b["cpu_total"]),
        # CPU used by each dashboard's services, as % of ONE core.
        "web_cpu_pct_core": 100 * (a["web_usec"] - b["web_usec"]) / 1e6 / secs,
        "live_cpu_pct_core": 100 * (a["live_usec"] - b["live_usec"]) / 1e6 / secs,
        "web_rss_mb": a["web_rss_kb"] / 1024,
        "live_rss_mb": a["live_rss_kb"] / 1024,
        "load1_end": a["load1"],
        "cores": a["cores"],
    }


def build(work, hold):
    phases = {}
    for line in open(f"{work}/samples.tsv"):
        name, b, a = line.rstrip("\n").split("\t")
        phases[name] = phase(parse(b), parse(a))
    holds = {k: json.load(open(f"{work}/hold-{k}.json")) for k in ("wpsd", "live")}
    loads = {k: json.load(open(f"{work}/load-{k}.json")) for k in ("wpsd", "live")}
    server = {"wpsd": [], "live": []}
    for line in open(f"{work}/server.txt"):
        k, v = line.split()
        server[k].append(float(v) * 1000)
    model, os_name, arch = open(f"{work}/info.txt").read().splitlines()[:3]
    return {
        "hardware": model, "os": os_name, "arch": arch, "hold_seconds": hold,
        "phases": phases,
        "tab_traffic": {k: {"requests_per_min": v["requests"] * 60 / v["seconds"],
                            "kb_per_min": v["bytes"] / 1024 * 60 / v["seconds"]} for k, v in holds.items()},
        "cold_load_ms": {k: [r["readyMs"] for r in v["runs"]] for k, v in loads.items()},
        "cold_load_kb": {k: [r["bytes"] / 1024 for r in v["runs"]] for k, v in loads.items()},
        "cold_load_requests": {k: [r["requests"] for r in v["runs"]] for k, v in loads.items()},
        "server_ms": server,
    }


def md(path):
    r = json.load(open(path))
    p, t = r["phases"], r["tab_traffic"]
    med = statistics.median
    b1, b2 = p["base1"], p["base2"]

    def avg(k):
        return (b1[k] + b2[k]) / 2

    def extra(ph, k):
        return p[ph][k] - avg(k)

    def plus(v, unit="%"):
        # A change smaller than this is inside the run-to-run noise of the baseline.
        return f"within noise ({v:+.1f}{unit})" if abs(v) < 0.5 else f"+{v:.1f}{unit}"

    def rng(xs):
        return f"{med(xs):.0f} ms ({min(xs):.0f}–{max(xs):.0f})"

    rows = [
        ("Time until the last-heard list shows on a cold load: median (range)",
         rng(r["cold_load_ms"]["wpsd"]), rng(r["cold_load_ms"]["live"])),
        ("Data downloaded for that first load", f'{med(r["cold_load_kb"]["wpsd"]):.0f} KB', f'{med(r["cold_load_kb"]["live"]):.0f} KB'),
        ("Requests for that first load", f'{med(r["cold_load_requests"]["wpsd"]):.0f}', f'{med(r["cold_load_requests"]["live"]):.0f}'),
        ("Time to build the page, measured on the Pi itself (median)",
         f'{med(r["server_ms"]["wpsd"]):.0f} ms for `/`', f'{med(r["server_ms"]["live"]):.0f} ms for `/api/status`'),
        ("Extra CPU on the Pi while one tab is open (% of the whole Pi, all cores)",
         plus(extra("wpsd", "system_cpu_pct")), plus(extra("live", "system_cpu_pct"))),
        ("Extra CPU in the dashboard's own services while one tab is open (% of one core)",
         plus(extra("wpsd", "web_cpu_pct_core")) + " (nginx + PHP)", plus(extra("live", "live_cpu_pct_core"))),
        ("CPU of the dashboard's services with no tab of ours open (% of one core)",
         f'{avg("web_cpu_pct_core"):.1f}%', f'{avg("live_cpu_pct_core"):.1f}%'),
        ("Memory of the dashboard's service processes",
         f'{p["wpsd"]["web_rss_mb"]:.0f} MB (nginx + PHP)', f'{p["live"]["live_rss_mb"]:.0f} MB'),
        ("Requests per minute from one open tab", f'{t["wpsd"]["requests_per_min"]:.0f}', f'{t["live"]["requests_per_min"]:.0f}'),
        ("Data per minute to one open tab", f'{t["wpsd"]["kb_per_min"]:.0f} KB', f'{t["live"]["kb_per_min"]:.1f} KB'),
    ]
    out = [f'Measured on a {r["hardware"]} ({r["os"]}, {r["arch"]}): {int(r["hold_seconds"])} s per phase, '
           f'{len(r["cold_load_ms"]["wpsd"])} cold loads of each page.', "",
           "| | WPSD dashboard | mmdvm-live |", "|---|---|---|"]
    out += [f"| {a} | {b} | {c} |" for a, b, c in rows]
    drift = abs(b1["system_cpu_pct"] - b2["system_cpu_pct"])
    out += ["", f'Baseline with no tab of ours open: {b1["system_cpu_pct"]:.1f}% and {b2["system_cpu_pct"]:.1f}% of the whole Pi '
            f'(before and after the WPSD phase).']
    if drift > 3:
        out.append(f"WARNING: the two baselines differ by {drift:.1f} points; something else changed during the run.")
    return "\n".join(out)


if __name__ == "__main__":
    if sys.argv[1] == "--markdown":
        print(md(sys.argv[2]))
    else:
        print(json.dumps(build(sys.argv[1], float(sys.argv[2])), indent=2))
