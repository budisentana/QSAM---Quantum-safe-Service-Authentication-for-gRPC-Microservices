# analysis

Scripts that turn raw results in `data/` into tables (Python standard
library only).

```sh
python3 analysis/summarize.py data/<run-id> > data/<run-id>/summary.md
```

`summarize.py` reads one `qsambench` run directory (`env.json`,
`setup.csv`, `setup_cpu.csv`, `rpc_summary.csv`, and `micro.txt` if
present) and prints Markdown tables for connection setup, per-RPC cost
(with differences from B1) and the micro-benchmarks.

`summarize.py` shows client and server CPU separately for split runs
(`-role client`).

```sh
python3 analysis/qsam4.py data/qsam4-<ts> > data/qsam4-<ts>/summary.md
```

`qsam4.py` tabulates a QSAM4 sweep: setup p50/p99, per-RPC p50 and
throughput for each network condition and system.
