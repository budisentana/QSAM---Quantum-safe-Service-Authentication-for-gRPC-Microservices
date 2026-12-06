#!/usr/bin/env python3
"""Summarize a QSAM5 run (scripts/netbench/qsam5.sh) into OUT/summary.md.

Usage: python3 analysis/qsam5.py data/qsam5-<ts>

Standard library only. Reads OUT/micro.txt (issuer micro-benchmarks),
OUT/codepath.txt and the one qsambench run directory OUT/<run-id>/
(env.json, setup.csv, setup_cpu.csv). Writes OUT/summary.md and prints
its path.

Statistics:
  - micro-benchmarks: median ns/op over the -count runs; sizes are exact;
  - setup latency: p50 and p99 over all measured setups of all reps;
  - bytes per setup: median over setups; CPU per setup: median over reps.
Differences are against the default issuer, ML-DSA-65.
"""
import glob
import json
import os
import re
import statistics
import sys
from collections import defaultdict

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from summarize import pct, read_csv  # noqa: E402

ALGS = ["ML-DSA-44", "ML-DSA-65", "ML-DSA-87", "Ed25519"]
REF = "ML-DSA-65"
BENCH = re.compile(r"^BenchmarkIssuer(Sign|Verify)/(\S+)\s+\d+\s+([\d.]+) ns/op(.*)$")
METRIC = re.compile(r"([\d.]+) (\S+)")


def alg_of(name):
    """Strip go test's -GOMAXPROCS suffix, which ML-DSA-44 also resembles."""
    if name in ALGS:
        return name
    base = re.sub(r"-\d+$", "", name)
    return base if base in ALGS else None


def load_micro(path):
    ns = defaultdict(list)  # (op, alg) -> ns/op per run
    sizes = {}              # alg -> {metric: value}
    with open(path) as f:
        for line in f:
            m = BENCH.match(line.strip())
            if not m or not alg_of(m.group(2)):
                continue
            op, alg = m.group(1), alg_of(m.group(2))
            ns[(op, alg)].append(float(m.group(3)))
            sizes.setdefault(alg, {}).update({k: float(v) for v, k in METRIC.findall(m.group(4))})
    return ns, sizes


def fmt_delta(x, ref, fmt):
    if ref is None or x is None:
        return ""
    return ("+" if x >= ref else "") + fmt.format(x - ref)


def micro_section(ns, sizes):
    lines = ["## Credentials and issuer cost (micro-benchmarks)", "",
             "| Issuer | Signature B | Issuer key B | Credential B | vs ML-DSA-65 B | Issuer sign us | Peer verify us | vs ML-DSA-65 us |",
             "| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |"]
    med = {k: statistics.median(v) / 1e3 for k, v in ns.items()}
    ref_cred = sizes.get(REF, {}).get("cred-bytes")
    ref_ver = med.get(("Verify", REF))
    for alg in ALGS:
        if alg not in sizes:
            continue
        s = sizes[alg]
        sign, ver = med.get(("Sign", alg)), med.get(("Verify", alg))
        lines.append(f"| {alg} | {s.get('sig-bytes', 0):.0f} | {s.get('issuer-pk-bytes', 0):.0f} | "
                     f"{s.get('cred-bytes', 0):.0f} | {fmt_delta(s.get('cred-bytes'), ref_cred, '{:.0f}')} | "
                     f"{sign:.1f} | {ver:.1f} | {fmt_delta(ver, ref_ver, '{:.1f}')} |")
    runs = sorted({len(v) for v in ns.values()})
    lines += ["", f"Credential = tbs || lp(sig) with an ML-KEM-768 key (Section 3.2). Sign: the issuer's "
              f"signature over tbs. Verify: a peer's full credential check (Section 3.3). Median of "
              f"{'/'.join(map(str, runs))} runs, pinned to one CPU (env.txt).", ""]
    return lines


def setup_section(run):
    with open(os.path.join(run, "env.json")) as f:
        env = json.load(f)
    issuer = {}
    for name, desc in env.get("systems", {}).items():
        m = re.search(r"issuer ([^,\s]+)", desc)
        if m:
            issuer[name] = m.group(1)
    lat, sent, recv = defaultdict(list), defaultdict(list), defaultdict(list)
    for r in read_csv(os.path.join(run, "setup.csv")):
        s = r["system"]
        lat[s].append(int(r["nanos"]))
        sent[s].append(int(r["bytes_sent"]))
        recv[s].append(int(r["bytes_recv"]))
    cli, srv = defaultdict(list), defaultdict(list)
    for r in read_csv(os.path.join(run, "setup_cpu.csv")):
        cli[r["system"]].append(int(r["cpu_ns_per_setup"]))
        if r["server_cpu_ns_per_setup"]:
            srv[r["system"]].append(int(r["server_cpu_ns_per_setup"]))

    systems = sorted(lat, key=lambda s: ALGS.index(issuer[s]) if issuer.get(s) in ALGS else len(ALGS))
    row = {}
    for s in systems:
        row[s] = {
            "n": len(lat[s]),
            "p50": pct(lat[s], 50) / 1e6,
            "p99": pct(lat[s], 99) / 1e6,
            "sent": statistics.median(sent[s]),
            "recv": statistics.median(recv[s]),
            "cli": statistics.median(cli[s]) / 1e6 if cli[s] else None,
            "srv": statistics.median(srv[s]) / 1e6 if srv[s] else None,
        }
    ref = next((row[s] for s in systems if issuer.get(s) == REF), None)
    g = (lambda k: ref[k]) if ref else (lambda k: None)
    lines = ["## Connection setup, server credential cache off", "",
             "| System | Issuer | n | p50 ms | vs ML-DSA-65 | p99 ms | Bytes sent | Bytes recv | vs ML-DSA-65 B | "
             "Client CPU ms | Server CPU ms | vs ML-DSA-65 |",
             "| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |"]
    for s in systems:
        x = row[s]
        tot = x["sent"] + x["recv"]
        reftot = g("sent") + g("recv") if ref else None
        cpu = lambda v: f"{v:.3f}" if v is not None else ""  # noqa: E731
        lines.append(f"| {s} | {issuer.get(s, '')} | {x['n']} | {x['p50']:.3f} | {fmt_delta(x['p50'], g('p50'), '{:.3f}')} | "
                     f"{x['p99']:.3f} | {x['sent']:.0f} | {x['recv']:.0f} | {fmt_delta(tot, reftot, '{:.0f}')} | "
                     f"{cpu(x['cli'])} | {cpu(x['srv'])} | {fmt_delta(x['srv'], g('srv'), '{:.3f}')} |")
    lines += ["", "New TLS connection, QSAM handshake and first 0 B RPC; cred_B from the registry. "
              "With the cache off the server verifies cred_A on every setup, and each new client verifies "
              "cred_B. Bytes are raw TCP (both directions, medians); CPU per setup is the median over "
              "repetitions. Differences are against ML-DSA-65.", ""]
    return lines, env


def env_lines(env):
    srv = env.get("server_env") or {}
    keep = ["started_utc", "git_commit", "git_dirty", "go_version", "cpu_model", "cpu_governor",
            "intel_no_turbo", "kernel", "cpus_allowed", "setup", "label", "args"]
    out = ["## Environment", ""] + [f"- {k}: `{env.get(k)}`" for k in keep if k in env]
    if srv:
        out.append(f"- server: cpus_allowed `{srv.get('cpus_allowed')}`, gomaxprocs `{srv.get('gomaxprocs')}`")
    return out + [""]


def codepath_section(path):
    with open(path) as f:
        text = f.read()
    lines = ["## Same QSAM code path for every issuer", ""]
    trees = re.findall(r"^tree (HEAD:\S+) (\S+)$", text, re.M)
    lines += [f"- `{p}` = `{t}`" for p, t in trees]
    m = re.search(r"\(empty: unchanged\):\n(.*?)^tests", text, re.M | re.S)
    if m is not None:
        diff = m.group(1).strip()
        base = re.search(r"diff --stat (\S+)\.\.HEAD", text)
        lines.append(f"- `git diff {base.group(1) if base else '?'}..HEAD -- qsam/handshake qsam/interceptor`: "
                     + ("empty (unchanged)" if not diff else f"**not empty**:\n\n```\n{diff}\n```"))
    dirty = re.search(r"uncommitted changes \(tracked files\):\n(.*?)^tree", text, re.M | re.S)
    if dirty and dirty.group(1).strip():
        lines.append("- **uncommitted changes at run time:** " + ", ".join(
            f"`{x.split()[-1]}`" for x in dirty.group(1).strip().splitlines()))
    tests = re.findall(r"^\s*--- (PASS|FAIL): (\S+)", text, re.M)
    if tests:
        lines += ["", "| Test | Result |", "| --- | --- |"] + [f"| {n} | {r} |" for r, n in tests]
    lines += ["", "All four systems run in one server binary through the same handshake.Server, "
              "handshake.Client and interceptors; only the credentials and the trust store differ "
              "(experiments/bench, QSAMVariant.Issuer). TestQSAM5SameCodePath checks that, and that a client "
              "trusting another issuer is rejected; TestHandshakeIssuerAgnostic checks that qsam/handshake "
              "and qsam/interceptor import no signature package and name no sig_alg.", ""]
    return lines


def main():
    if len(sys.argv) != 2:
        sys.exit(__doc__)
    root = sys.argv[1]
    runs = sorted(os.path.dirname(p) for p in glob.glob(os.path.join(root, "*", "env.json")))
    if len(runs) != 1:
        sys.exit(f"expected one run directory with env.json under {root}, found {len(runs)}")
    lines = [f"# QSAM5 issuer independence {os.path.basename(os.path.normpath(root))}", "",
             "QSAM with four credential issuers: ML-DSA-44, ML-DSA-65 (default), ML-DSA-87 and Ed25519 "
             "(classical reference). No X.509 variant: Go 1.27's crypto/x509 cannot carry an ML-KEM public "
             "key.", ""]
    micro = os.path.join(root, "micro.txt")
    if os.path.exists(micro):
        lines += micro_section(*load_micro(micro))
    setup, env = setup_section(runs[0])
    lines += setup
    code = os.path.join(root, "codepath.txt")
    if os.path.exists(code):
        lines += codepath_section(code)
    lines += env_lines(env)
    out = os.path.join(root, "summary.md")
    with open(out, "w") as f:
        f.write("\n".join(lines))
    print(out)


if __name__ == "__main__":
    main()
