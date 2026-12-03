# experiments

Measurement code for QSAM and the baselines B0, B1 and B2. Results go to
`data/<run-id>/`; `analysis/` turns them into tables.

## Runs

```sh
go run ./experiments/cmd/qsambench -out data        # full run, about 15 min
go test -run '^$' -bench . -benchtime 2s -count 5 ./experiments/micro
```

`qsambench` measures, with client and server in one process over
loopback TCP:

- **setup:** a new TLS connection (plus, for QSAM, the handshake, and
  for QSAM-fetch the credential fetch) up to the first successful RPC.
  Latency, bytes each way, process CPU per setup.
- **rpc:** on an established connection, sequential call latency and
  bytes per call, then throughput and CPU per call with 32 concurrent
  workers, for payloads of 0, 1 KiB and 16 KiB (request and response).

Systems are interleaved within each repetition. Tokens for B0 and B2 are
minted before measuring and reused, as from a token service.

Each run writes `env.json` (Go version, CPU, governor, turbo state,
kernel, load, git commit, flags), `setup.csv`, `setup_cpu.csv`,
`rpc_summary.csv` and `rpc_latency.csv.gz` (every sequential call).

`micro/` benchmarks the primitives and QSAM's per-handshake and per-RPC
cryptographic work.

## Systems

| Name | What |
| --- | --- |
| B0, B1, B2 | Baselines (spec Section 10) |
| QSAM | Default mode, cred_B from the registry |
| QSAM-fetch | cred_B fetched with Credentials/Get (Section 5.4) |
| QSAM-nocache | Server credential cache off (QSAM's default is on) |
| QSAM-body, QSAM-resp, QSAM-body-resp | Optional modes (Section 5.2) |
| QSAM-rekey1000, QSAM-rekey100 | N_max = 1000 and 100 (rekey ablation) |

## Not yet covered

- ML-KEM-512 and ML-KEM-1024 credentials (QSAM1/QSAM2 KEM variants):
  the credential format is ML-KEM-768 only; Go's standard library has
  no ML-KEM-512.
- Issuer signature variants (QSAM5).
- Client and server on separate processes or hosts.
