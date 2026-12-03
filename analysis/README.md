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
