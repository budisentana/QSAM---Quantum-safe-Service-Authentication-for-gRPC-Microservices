#!/usr/bin/env python3
"""Summarize a QSAM4 sweep (scripts/netbench/qsam4.sh) as Markdown tables.

Usage: python3 analysis/qsam4.py data/qsam4-<ts> [> summary.md]

Standard library only. Expects OUT/rep<k>/d<D>ms_r<R>mbit_l<L>pct/<run-id>/
with the usual qsambench files. Netem is applied in each direction, so
the round-trip time is 2 x D.

Statistics per condition and system, pooled over repetitions:
  - setup: p50 and p99 over all measured setups;
  - setup tail (loss > 0 only): share of setups slower than that
    condition and system's pooled p50 + 200 ms;
  - per-RPC: median over repetitions of each run's p50, and of
    throughput.
"""
import csv
import glob
import os
import re
import statistics
import sys
from collections import defaultdict

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from summarize import order, pct  # noqa: E402

COND = re.compile(r"^d(\d+)ms_r(\d+)mbit_l(\d+)pct$")
SLOW_NS = 200_000_000  # setup tail threshold above p50


def read_csv(path):
    with open(path, newline="") as f:
        return list(csv.DictReader(f))


def load(root):
    setup = defaultdict(list)    # (cond, system) -> latencies ns
    rpc = defaultdict(list)      # (cond, payload, system) -> rows
    for run in sorted(glob.glob(os.path.join(root, "rep*", "*", "*", "env.json"))):
        run = os.path.dirname(run)
        m = COND.match(os.path.basename(os.path.dirname(run)))
        if not m:
            continue
        cond = tuple(int(x) for x in m.groups())
        if os.path.exists(os.path.join(run, "setup.csv")):
            for r in read_csv(os.path.join(run, "setup.csv")):
                setup[(cond, r["system"])].append(int(r["nanos"]))
        if os.path.exists(os.path.join(run, "rpc_summary.csv")):
            for r in read_csv(os.path.join(run, "rpc_summary.csv")):
                rpc[(cond, int(r["payload"]), r["system"])].append(r)
    return setup, rpc


def cond_label(c):
    d, r, l = c
    return f"| {d} | {2 * d} | {r} | {l} |"


def table(title, conds, systems, cell, note=""):
    out = [f"## {title}", "", "| delay ms | RTT ms | Mbit/s | loss % | " + " | ".join(systems) + " |",
           "| ---: | ---: | ---: | ---: |" + " ---: |" * len(systems)]
    for c in conds:
        out.append(cond_label(c) + " " + " | ".join(cell(c, s) for s in systems) + " |")
    if note:
        out += ["", note]
    return out + [""]


def main():
    if len(sys.argv) != 2:
        sys.exit(__doc__)
    setup, rpc = load(sys.argv[1])
    if not setup and not rpc:
        sys.exit("no QSAM4 runs found")
    conds = sorted({k[0] for k in setup} | {k[0] for k in rpc})
    systems = order({k[1] for k in setup} | {k[2] for k in rpc})
    payloads = sorted({k[1] for k in rpc})

    def setup_cell(p):
        def f(c, s):
            x = setup.get((c, s))
            return f"{pct(x, p) / 1e6:.1f}" if x else ""
        return f

    def rpc_cell(payload, col, scale, fmt):
        def f(c, s):
            rows = rpc.get((c, payload, s))
            return fmt.format(statistics.median(float(r[col]) for r in rows) / scale) if rows else ""
        return f

    lines = [f"# QSAM4 sweep {os.path.basename(os.path.normpath(sys.argv[1]))}", "",
             "Client and server in separate network namespaces joined by a veth pair, pinned to "
             "disjoint cores; netem delay, rate and loss on both ends (each direction).", ""]
    lines += table("Connection setup p50 (ms)", conds, systems, setup_cell(50))
    lines += table("Connection setup p99 (ms)", conds, systems, setup_cell(99),
                   note="Under loss, setup p99 reflects TCP retransmission timeouts "
                        "(a lost segment waits for the RTO, at least 200 ms on Linux), "
                        "not handshake cost.")

    def slow_cell(c, s):
        x = setup.get((c, s))
        if not x:
            return ""
        cut = pct(x, 50) + SLOW_NS
        return f"{100 * sum(v > cut for v in x) / len(x):.2f}"

    lossy = [c for c in conds if c[2] > 0]
    if lossy:
        lines += table("Connection setups slower than p50 + 200 ms (% of setups)", lossy, systems,
                       slow_cell,
                       note="Loss > 0 conditions only; p50 is that condition and system's pooled "
                            "setup p50, and the share is pooled over repetitions.")
    for p in payloads:
        lines += table(f"Per-RPC p50 (ms), payload {p} B", conds, systems,
                       rpc_cell(p, "p50_ns", 1e6, "{:.2f}"))
        lines += table(f"Throughput (calls/s), payload {p} B", conds, systems,
                       rpc_cell(p, "throughput_per_s", 1, "{:,.0f}"))
    print("\n".join(lines))


if __name__ == "__main__":
    main()
