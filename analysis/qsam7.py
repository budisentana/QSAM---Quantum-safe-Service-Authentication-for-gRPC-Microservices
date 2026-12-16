#!/usr/bin/env python3
"""Summarize a QSAM7 run (scripts/netbench/qsam7.sh) as one Markdown file.

Usage: python3 analysis/qsam7.py data/qsam7-<ts>

Standard library only. Runs the existing summaries on the three parts
and writes OUT/summary.md:
  split/<run-id>/  analysis/summarize.py
  net/             analysis/qsam4.py
  storm/           analysis/qsam3.py
"""
import glob
import os
import subprocess
import sys

here = os.path.dirname(os.path.abspath(__file__))


def run(script, path):
    r = subprocess.run([sys.executable, os.path.join(here, script), path],
                       capture_output=True, text=True)
    if r.returncode != 0:
        return f"(summary failed: {r.stderr.strip()})\n"
    return r.stdout


def main():
    if len(sys.argv) != 2:
        sys.exit(__doc__)
    root = sys.argv[1]
    parts = ["# QSAM7 summary\n"]
    for run_dir in sorted(glob.glob(os.path.join(root, "split", "*", "env.json"))):
        parts += ["\n# Part 1: split run, no netem\n", run("summarize.py", os.path.dirname(run_dir))]
    if glob.glob(os.path.join(root, "net", "rep*")):
        parts += ["\n# Part 2: network conditions\n", run("qsam4.py", os.path.join(root, "net"))]
    if glob.glob(os.path.join(root, "storm", "q*")):
        parts += ["\n# Part 3: reconnect storms\n", run("qsam3.py", os.path.join(root, "storm"))]
    out = os.path.join(root, "summary.md")
    with open(out, "w") as f:
        f.write("".join(parts))
    print("wrote", out)


if __name__ == "__main__":
    main()
