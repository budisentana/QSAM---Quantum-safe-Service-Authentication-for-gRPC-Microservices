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

```sh
python3 analysis/qsam5.py data/qsam5-<ts>    # writes data/qsam5-<ts>/summary.md
```

`qsam5.py` tabulates a QSAM5 run: credential, signature and issuer key
sizes with issuer sign and peer verify times (from `micro.txt`), setup
p50/p99, bytes and client and server CPU per issuer (credential cache
off), and the code-path record from `codepath.txt`. Differences are
against ML-DSA-65.
