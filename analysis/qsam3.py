#!/usr/bin/env python3
"""Summarize a QSAM3 sweep (scripts/netbench/qsam3.sh) as Markdown tables.

Usage: python3 analysis/qsam3.py data/qsam3-<ts> [> summary.md]

Standard library only. Expects OUT/q<Q>/<run-id>/ with env.json,
storm.csv and storm_pods.csv.gz from `qsambench -storm`.

Statistics per server CPU quota, pod count and system (warmup storms are
not in the files):
  - time to all ready: median over storms of the time from the start of
    the storm (all pod connections closed) until every pod is ready or
    has given up; marked ">" if any storm had pods not ready;
  - pod ready time: p50 and p99 over all pods of all storms, pooled;
    pods not ready within the timeout count as infinitely slow;
  - pods not ready: timed out or failed, summed over storms;
  - background RPCs (B1, QSAM and QSAM-nocache only): medians over
    storms of each window's p50 and p99, for calls started in the quiet
    window before the storm (baseline) and during the storm, and their
    ratio (storm / baseline);
  - CPU: median over storms of the CPU used during a storm, per storm
    and divided by the pod count (server CPU includes the background
    RPCs it served during the storm).
"""
import csv
import glob
import gzip
import json
import math
import os
import re
import statistics
import sys
from collections import defaultdict

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from summarize import order, pct  # noqa: E402

QUOTA = re.compile(r"^q(\d+)$")
# Systems whose background RPCs are compared across the storm.
BG_SYSTEMS = ["B1", "QSAM", "QSAM-nocache"]


def read_csv(path):
    opener = gzip.open if path.endswith(".gz") else open
    with opener(path, "rt", newline="") as f:
        return list(csv.DictReader(f))


def load(root):
    storms = defaultdict(list)  # (quota, pods, system) -> storm.csv rows
    pods = defaultdict(list)    # (quota, pods, system) -> ready ns (inf if not ready)
    envs = {}                   # quota -> env.json
    for env in sorted(glob.glob(os.path.join(root, "q*", "*", "env.json"))):
        run = os.path.dirname(env)
        m = QUOTA.match(os.path.basename(os.path.dirname(run)))
        if not m or not os.path.exists(os.path.join(run, "storm.csv")):
            continue
        q = int(m.group(1))
        with open(env) as f:
            envs[q] = json.load(f)
        for r in read_csv(os.path.join(run, "storm.csv")):
            storms[(q, int(r["pods"]), r["system"])].append(r)
        for r in read_csv(os.path.join(run, "storm_pods.csv.gz")):
            ns = int(r["ready_ns"]) if r["status"] == "ok" else math.inf
            pods[(q, int(r["pods"]), r["system"])].append(ns)
    return storms, pods, envs


def table(title, rows, systems, cell, note=""):
    out = [f"## {title}", "", "| quota % | pods | " + " | ".join(systems) + " |",
           "| ---: | ---: |" + " ---: |" * len(systems)]
    for q, n in rows:
        out.append(f"| {q} | {n} | " + " | ".join(cell(q, n, s) for s in systems) + " |")
    if note:
        out += ["", note]
    return out + [""]


def ms(ns):
    if ns == math.inf:
        return "∞"
    return f"{ns / 1e6:.1f}" if ns >= 1e6 else f"{ns / 1e6:.2f}"


def med(rows, col):
    vals = [float(r[col]) for r in rows if r[col] != ""]
    return statistics.median(vals) if vals else None


def main():
    if len(sys.argv) != 2:
        sys.exit(__doc__)
    root = sys.argv[1]
    storms, pods, envs = load(root)
    if not storms:
        sys.exit("no QSAM3 runs found")
    rows = sorted({(q, n) for q, n, _ in storms})
    systems = order({s for _, _, s in storms})

    def cell(f):
        def g(q, n, s):
            x = storms.get((q, n, s))
            return f(x, q, n, s) if x else ""
        return g

    def all_ready(x, q, n, s):
        incomplete = any(int(r["pods_ok"]) < n for r in x)
        return (">" if incomplete else "") + ms(med(x, "all_ready_ns"))

    def ready(p):
        def f(x, q, n, s):
            return ms(pct(pods[(q, n, s)], p))
        return f

    def not_ready(x, q, n, s):
        bad = sum(int(r["pods_timeout"]) + int(r["pods_failed"]) for r in x)
        errs = sum(int(r["pod_errors"]) for r in x)
        out = f"{bad}/{n * len(x)}"
        return out + (f" ({errs} err)" if errs else "")

    def bg(p):
        def f(x, q, n, s):
            b, d = med(x, f"bg_base_p{p}_ns"), med(x, f"bg_storm_p{p}_ns")
            ratio = f"{d / b:.1f}×" if b else "–"
            return f"{ratio} ({b / 1e3:.0f} → {d / 1e3:.0f})"
        return f

    def bg_n(x, q, n, s):
        errs = sum(int(r["bg_storm_errors"]) for r in x)
        return f"{med(x, 'bg_storm_n'):.0f}" + (f" ({errs} err)" if errs else "")

    def cpu(col):
        def f(x, q, n, s):
            v = med(x, col)
            return "" if v is None else f"{v / 1e6:.0f} ({v / n / 1e6:.2f})"
        return f

    name = os.path.basename(os.path.normpath(root))
    any_env = envs[min(envs)]
    lines = [f"# QSAM3 reconnect storms {name}", "",
             "Client and server in separate network namespaces joined by a veth pair, pinned to "
             "disjoint cores, no netem. The server runs in a systemd scope with CPUQuota=<quota>% "
             "(pinned to 2 hardware threads, so 200 % is no limit). A storm closes all pod "
             "connections at once and reopens them concurrently; a pod is ready after its first "
             "successful RPC. Background clients send 0 B unary RPCs back to back throughout.", "",
             "## Environment", ""]
    for k in ["git_commit", "git_dirty", "go_version", "cpu_model", "kernel", "args"]:
        lines.append(f"- {k}: `{any_env.get(k)}`")
    lines += ["", "| quota % | run started (UTC) | server cgroup cpu.max | server cpus | client cpus |",
              "| ---: | --- | --- | --- | --- |"]
    for q in sorted(envs):
        e = envs[q]
        srv = e.get("server_env") or {}
        lines.append(f"| {q} | {e.get('started_utc')} | `{srv.get('cgroup_cpu_max', '')}` | "
                     f"{srv.get('cpus_allowed', '')} | {e.get('cpus_allowed', '')} |")
    n_storms = sorted({len(x) for x in storms.values()})
    lines += ["", f"Measured storms per cell: {', '.join(map(str, n_storms))}.", ""]

    lines += table("Time to all pods ready (ms)", rows, systems, cell(all_ready),
                   "Median over storms. \">\": at least one storm had pods that were not ready "
                   "within the timeout, so the time includes waiting for them to give up.")
    lines += table("Pod ready time p50 (ms)", rows, systems, cell(ready(50)))
    lines += table("Pod ready time p99 (ms)", rows, systems, cell(ready(99)),
                   "Pooled over all pods of all storms; ∞: pods not ready within the timeout "
                   "reach this percentile.")
    lines += table("Pods not ready (timed out or failed) / pods", rows, systems, cell(not_ready),
                   "Summed over storms; \"err\": failed RPC attempts, each retried after 100 ms.")
    bg_systems = [s for s in BG_SYSTEMS if s in systems]
    bg_note = "Background-RPC comparisons use B1, QSAM and QSAM-nocache only. "
    lines += table("Background RPC p50: storm / baseline (µs baseline → storm)", rows, bg_systems,
                   cell(bg(50)), bg_note.strip())
    lines += table("Background RPC p99: storm / baseline (µs baseline → storm)", rows, bg_systems,
                   cell(bg(99)), bg_note +
                   "Ratio of the medians over storms of each window's percentile. Baseline: calls "
                   "started in the quiet window before the storm; storm: calls started between the "
                   "storm's start and the last pod being done.")
    lines += table("Background calls during a storm", rows, bg_systems, cell(bg_n),
                   bg_note + "Median over storms of the calls started in the storm window; with "
                   "few calls, the storm-window p99 is close to the maximum.")
    lines += table("Server CPU per storm, ms (per pod)", rows, systems, cell(cpu("server_cpu_ns")),
                   "Median over storms; includes closing the old connections and serving the "
                   "background RPCs during the storm.")
    lines += table("Client CPU per storm, ms (per pod)", rows, systems, cell(cpu("cpu_ns")),
                   "The client process, background clients included.")

    lines += ["## Systems", ""]
    for s in systems:
        lines.append(f"- **{s}**: {any_env.get('systems', {}).get(s, '')}")
    print("\n".join(lines))


if __name__ == "__main__":
    main()
