# data

One directory per `qsambench` run, named by its UTC start time. Each has
`env.json` (environment and git commit), the raw CSVs, `run.log`,
`micro.txt` (micro-benchmarks run right after) and `summary.md`
(`python3 analysis/summarize.py data/<run-id>`).

| Run | Notes |
| --- | --- |
| `20261203T020500Z` | First full run at commit 4749e49. Single host (i3-12100, performance governor, turbo off), client and server in one process over loopback; 3 repetitions. Load average 1.23 at start. |
