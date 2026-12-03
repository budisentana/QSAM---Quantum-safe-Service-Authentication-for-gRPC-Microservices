#!/usr/bin/env python3
"""Summarize one qsambench run directory as Markdown tables.

Usage: python3 analysis/summarize.py data/<run-id> [> summary.md]

Standard library only. Reads env.json, setup.csv, setup_cpu.csv,
rpc_summary.csv and, if present, micro.txt (go test -bench output).

Statistics:
  - setup latency percentiles over all measured setups of all repetitions;
  - per-RPC: for each repetition the run's own p50/p99, throughput and CPU
    per call, then the median across repetitions, with the range
    (min-max) across repetitions for throughput;
  - micro-benchmarks: median ns/op over the -count runs.
"""
import csv
import json
import os
import re
import statistics
import sys
from collections import defaultdict


def pct(xs, p):
    """Nearest-rank percentile, as in experiments/bench.Percentile."""
    s = sorted(xs)
    k = int(p / 100 * len(s) + 0.5) - 1
    return s[min(max(k, 0), len(s) - 1)]


def order(names):
    pref = ["B0", "B1", "B2", "QSAM", "QSAM-fetch", "QSAM-body", "QSAM-resp",
            "QSAM-body-resp", "QSAM-rekey1000", "QSAM-rekey100"]
    return sorted(names, key=lambda n: (pref.index(n) if n in pref else len(pref), n))


def read_csv(path):
    with open(path, newline="") as f:
        return list(csv.DictReader(f))


def env_section(run):
    with open(os.path.join(run, "env.json")) as f:
        e = json.load(f)
    lines = ["## Environment", ""]
    for k in ["started_utc", "git_commit", "git_dirty", "go_version", "cpu_model", "num_cpu",
              "gomaxprocs", "cpu_governor", "intel_no_turbo", "kernel", "loadavg_at_start", "setup", "args"]:
        lines.append(f"- {k}: `{e.get(k)}`")
    return lines, e


def setup_section(run):
    rows = read_csv(os.path.join(run, "setup.csv"))
    cpu = read_csv(os.path.join(run, "setup_cpu.csv"))
    lat, sent, recv = defaultdict(list), defaultdict(list), defaultdict(list)
    for r in rows:
        lat[r["system"]].append(int(r["nanos"]))
        sent[r["system"]].append(int(r["bytes_sent"]))
        recv[r["system"]].append(int(r["bytes_recv"]))
    cpus = defaultdict(list)
    for r in cpu:
        cpus[r["system"]].append(int(r["cpu_ns_per_setup"]))
    out = ["## Connection setup (new TLS connection to first successful RPC)", "",
           "| System | n | p50 ms | p90 ms | p99 ms | bytes C→S | bytes S→C | CPU ms/setup |",
           "| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |"]
    for s in order(lat):
        x = lat[s]
        out.append(f"| {s} | {len(x)} | {pct(x, 50) / 1e6:.2f} | {pct(x, 90) / 1e6:.2f} | {pct(x, 99) / 1e6:.2f} "
                   f"| {statistics.median(sent[s]):.0f} | {statistics.median(recv[s]):.0f} "
                   f"| {statistics.median(cpus[s]) / 1e6:.2f} |")
    out += ["", "CPU is process CPU (client and server together) per setup; bytes are raw TCP "
            "(TLS records, HTTP/2 framing), medians."]
    return out


def rpc_section(run):
    rows = read_csv(os.path.join(run, "rpc_summary.csv"))
    by = defaultdict(list)  # (payload, system) -> rows (one per rep)
    for r in rows:
        by[(int(r["payload"]), r["system"])].append(r)
    out = ["## Per-RPC cost on an established connection", ""]
    for payload in sorted({p for p, _ in by}):
        systems = order([s for p, s in by if p == payload])

        def med(s, col):
            return statistics.median(float(r[col]) for r in by[(payload, s)])

        base = {c: med("B1", c) for c in ["p50_ns", "cpu_ns_per_call", "bytes_sent_per_call",
                                          "bytes_recv_per_call"]} if "B1" in systems else None
        out += [f"### Payload {payload} B (request and response)", "",
                "| System | p50 µs | p99 µs | Δp50 vs B1 µs | B/call | ΔB/call vs B1 | calls/s (range) "
                "| CPU µs/call | ΔCPU vs B1 µs |",
                "| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |"]
        for s in systems:
            p50, p99 = med(s, "p50_ns") / 1e3, med(s, "p99_ns") / 1e3
            bpc = med(s, "bytes_sent_per_call") + med(s, "bytes_recv_per_call")
            tps = [float(r["throughput_per_s"]) for r in by[(payload, s)]]
            cpu = med(s, "cpu_ns_per_call") / 1e3
            if base:
                b_bpc = base["bytes_sent_per_call"] + base["bytes_recv_per_call"]
                d50 = f"{p50 - base['p50_ns'] / 1e3:+.1f}"
                db = f"{bpc - b_bpc:+.0f}"
                dc = f"{cpu - base['cpu_ns_per_call'] / 1e3:+.1f}"
            else:
                d50 = db = dc = ""
            out.append(f"| {s} | {p50:.1f} | {p99:.1f} | {d50} | {bpc:.0f} | {db} "
                       f"| {statistics.median(tps):,.0f} ({min(tps):,.0f}–{max(tps):,.0f}) | {cpu:.1f} | {dc} |")
        out.append("")
    reps = max(len(v) for v in by.values())
    out.append(f"p50/p99: sequential calls on one connection; medians of the {reps} repetitions' "
               "values. Throughput and CPU per call: 32 concurrent workers; CPU is the whole "
               "process (client and server).")
    return out


def micro_section(run):
    path = os.path.join(run, "micro.txt")
    if not os.path.exists(path):
        return []
    res = defaultdict(list)
    extra = {}
    pat = re.compile(r"^Benchmark(\S+?)-\d+\s+\d+\s+([\d.]+) ns/op(.*)$")
    with open(path) as f:
        for line in f:
            m = pat.match(line.strip())
            if m:
                res[m.group(1)].append(float(m.group(2)))
                t = re.search(r"([\d.]+) token-bytes", m.group(3))
                if t:
                    extra[m.group(1)] = f"{float(t.group(1)):.0f} B token"
    out = ["## Micro-benchmarks", "", "| Benchmark | median µs/op | runs | note |",
           "| --- | ---: | ---: | --- |"]
    for name, xs in res.items():
        out.append(f"| {name} | {statistics.median(xs) / 1e3:.1f} | {len(xs)} | {extra.get(name, '')} |")
    return out


def main():
    if len(sys.argv) != 2:
        sys.exit(__doc__)
    run = sys.argv[1]
    env_lines, env = env_section(run)
    lines = [f"# qsambench run {os.path.basename(os.path.normpath(run))}", ""]
    lines += env_lines + [""]
    lines += setup_section(run) + [""]
    lines += rpc_section(run) + [""]
    lines += micro_section(run)
    lines += ["", "## Systems", ""]
    for name in order(env.get("systems", {})):
        lines.append(f"- **{name}**: {env['systems'][name]}")
    print("\n".join(lines))


if __name__ == "__main__":
    main()
