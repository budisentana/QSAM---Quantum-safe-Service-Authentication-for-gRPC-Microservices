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

## Split setup: separate processes, namespaces, pinned cores

`scripts/netbench/` runs the server and the client as separate
processes in two network namespaces (`qsam-srv` 10.77.0.1, `qsam-cli`
10.77.0.2) joined by a veth pair. Each process is pinned with `taskset`
to its own physical core (defaults: server CPUs 2,3; client CPUs 4,5;
cores 0 and 3 left to the OS; override with `SERVER_CPUS` and
`CLIENT_CPUS`). Segmentation offloads are off on the veth pair, so netem
acts on real 1500-byte packets. Only `ip netns exec`, `ip` and `tc` need
root; both benchmark processes drop back to the invoking user.

The client reads the server's CPU time through a small HTTP control
endpoint, so the CSVs then have separate client and server CPU columns
(`server_cpu_ns_per_setup`, `server_cpu_ns_per_call`). Both processes
load the same fixture file (`-gen-fixture`), which holds test private
keys and is kept out of git under `build/`.

```sh
scripts/netbench/build.sh                     # no sudo: binaries + fixture in build/
sudo scripts/netbench/netns.sh up             # namespaces and veth pair
sudo scripts/netbench/split-run.sh -out data  # full run, no netem
sudo scripts/netbench/qsam4.sh                # QSAM4 sweep (2.5 to 3 h)
sudo scripts/netbench/qsam3.sh                # QSAM3 storms (45 to 60 min)
sudo scripts/netbench/qsam5.sh                # QSAM5 issuers (about 2.5 min)
sudo scripts/netbench/qsam7.sh                # QSAM7 cached-token baseline B3 (about 1.5 h)
sudo scripts/netbench/netns.sh down
```

With the server pinned to 2 hardware threads (GOMAXPROCS 2),
throughput is not comparable with the single-process runs, which use all
8.

## QSAM4: network conditions

`scripts/netbench/qsam4.sh` repeats a reduced run (B0, B1, B2, QSAM,
QSAM-fetch; payloads 0 and 16 KiB; 30 setups, 200 sequential calls and
5 s of throughput per system) for every combination of:

| Parameter | Values |
| --- | --- |
| delay (each direction; RTT is twice this) | 1, 10, 50, 100 ms |
| bandwidth (each direction) | 1, 10, 100 Mbit/s |
| loss (each direction) | 0, 1 % |

That's 24 conditions, with one server process for the whole sweep.
Results go to `data/qsam4-<ts>/rep<k>/d<D>ms_r<R>mbit_l<L>pct/<run-id>/`,
with `netem.txt` (qdiscs and a ping) per condition;
`python3 analysis/qsam4.py data/qsam4-<ts>` makes the tables.

## QSAM5: issuer independence

QSAM treats the credential issuer as a black box (spec Sections 1 and 3).
`qsam/credential` has four issuers behind the same `Signer` and
`IssuerKey` interfaces: ML-DSA-44, ML-DSA-65 (the default) and ML-DSA-87
(`crypto/mldsa`), and Ed25519 as a classical reference. Nothing in
`qsam/handshake` or `qsam/interceptor` changes. There is no X.509
variant: Go 1.27's `crypto/x509` cannot carry an ML-KEM public key in a
certificate (its public key types are RSA, DSA, ECDSA, Ed25519 and
ML-DSA).

The fixture enrols A and B, with the same ML-KEM keys as the other
systems, with one issuer per algorithm (`qsam5_issuers`; fixtures
written before QSAM5 lack it, and the QSAM5 systems are then left out).
The QSAM5 systems are QSAM-nocache with only the credentials and the
trust store swapped.

`scripts/netbench/qsam5.sh` writes to `data/qsam5-<ts>/`:

- `codepath.txt`: the git tree ids of `qsam/handshake` and
  `qsam/interceptor`, their diff since the commit before QSAM5 (empty),
  and the output of `TestQSAM5SameCodePath` (each QSAM5 system is
  QSAM-nocache plus an issuer, the same handshake completes with each,
  and a client trusting another issuer is rejected) and
  `TestHandshakeIssuerAgnostic` (the two packages import no signature
  package and name no `sig_alg`).
- `micro.txt` and `env.txt`: `BenchmarkIssuerSign` (the issuer's
  signature over tbs) and `BenchmarkIssuerVerify` (a peer's full
  credential check), with credential, signature and issuer key sizes,
  pinned with `taskset -c 4` like `micro/` (`-benchtime 2s -count 5`).
- `<run-id>/`: a split run with no netem and QSAM1's setup settings
  (3 repetitions of 30 warmup and 300 measured setups), setup only,
  for the four QSAM5 systems: latency, bytes, client and server CPU.

`build.sh` builds the test binaries (`build/micro.test`,
`build/bench.test`) the script runs, so no Go toolchain is needed under
sudo. `python3 analysis/qsam5.py data/qsam5-<ts>` writes
`data/qsam5-<ts>/summary.md`.

## QSAM3: reconnect storms under server CPU limits

`scripts/netbench/qsam3.sh` runs `qsambench -storm` (B0, B1, B2, QSAM,
QSAM-nocache) in the split setup, no netem, with the server restarted
for each CPU quota in a transient scope,
`systemd-run --scope -p CPUQuota=<q>% -p CPUQuotaPeriodSec=10ms` (a
10 ms period instead of the default 100 ms, so throttling stalls are
short; `QUOTA_PERIOD` overrides it):

| Parameter | Values |
| --- | --- |
| server CPU quota | 25, 50, 100, 200 % (server pinned to 2 hardware threads, so 200 % is no limit) |
| pods | 10, 50, 100, 200 |

For each system and pod count, the client opens N pod connections and
4 background clients (each on its own connection, sending 0 B unary
RPCs back to back). Then, 1 warmup and 5 measured times: 5 s of quiet,
close all N pod connections at once and reopen them concurrently. A pod
is ready after its first successful RPC; failed attempts are retried
after 100 ms, and a pod gives up 30 s after the storm started.

Per storm (`storm.csv`): time until every pod is ready or has given up,
ready-time p50/p99, pods ok / timed out / failed, background RPC count,
errors, p50 and p99 for calls started during the storm and in the 5 s
before it (the tables compare these for B1, QSAM and QSAM-nocache only,
as storm / baseline ratios), and client and server CPU over the storm (server CPU includes
the background RPCs it served). `storm_pods.csv.gz` has every pod's
ready time. Results go to `data/qsam3-<ts>/q<Q>/<run-id>/`, with
`quota.txt` (the scope's quota and period as systemd reports them, and
its cgroup `cpu.max`) and `server.log` per quota. The server's
`env.json` entry `server_env.cgroup_cpu_max` records the quota the
server actually ran under; the script reads it inside the scope before
`ip netns exec`, whose fresh `/sys` hides `/sys/fs/cgroup` from the
server, and passes it with `-cgroup-cpu-max`. (In runs before this
change, such as `data/qsam3-20261205T033556Z`, it is empty; that run's
`quota.txt` has the quota.)
`python3 analysis/qsam3.py data/qsam3-<ts>` makes the tables.

The client stays pinned to 2 hardware threads with no quota; the client
CPU per storm in the tables shows when the client, not the server, is
the limit.

## QSAM7: cached token verification (B3) and server-enforced limits

`scripts/netbench/qsam7.sh` adds baseline B3, an ML-DSA-65 bearer
token whose server caches verified tokens (`bearer.CachingValidator`),
and repeats three earlier measurements with it, next to B1, B2 and
QSAM:

1. the split run with no netem (as QSAM1/QSAM2): setup, and per-RPC
   cost for 0 B, 1 KiB and 16 KiB payloads, 3 repetitions;
2. the QSAM4 network grid without loss: delays 1, 10, 50 and 100 ms and
   rates 1, 10 and 100 Mbit/s;
3. reconnect storms (as QSAM3) with 50 and 200 pods at server CPU
   quotas of 25, 50, 100 and 200 %, with QSAM-nocache.

Storm clients run on 4 hardware threads (4 to 7), as in QSAM3; the
first QSAM7 run (data/qsam7-20261216T135154Z) gave them only 2, so its
storm part is not comparable with QSAM3 and was repeated with
`PARTS=3`.

QSAM in these runs also has the server-enforced session limits of spec
Section 6.1, which are on by default, so the first part shows their
per-call cost. Results go to `data/qsam7-<ts>/` (`split/`, `net/`,
`storm/`); `python3 analysis/qsam7.py data/qsam7-<ts>` writes
`summary.md` there.

## Systems

| Name | What |
| --- | --- |
| B0, B1, B2, B3 | Baselines (spec Section 10); B3 is B2 with a server cache of verified tokens (QSAM7) |
| QSAM | Default mode, cred_B from the registry |
| QSAM-fetch | cred_B fetched with Credentials/Get (Section 5.4) |
| QSAM-nocache | Server credential cache off (QSAM's default is on) |
| QSAM-body, QSAM-resp, QSAM-body-resp | Optional modes (Section 5.2) |
| QSAM-rekey1000, QSAM-rekey100 | N_max = 1000 and 100 (rekey ablation) |
| QSAM5-mldsa44, QSAM5-mldsa65, QSAM5-mldsa87, QSAM5-ed25519 | QSAM-nocache with credentials from an ML-DSA-44, ML-DSA-65, ML-DSA-87 or Ed25519 issuer (QSAM5) |

A run without `-systems` includes every system, the QSAM5 ones too.

## Not yet covered

- ML-KEM-512 and ML-KEM-1024 credentials (QSAM1/QSAM2 KEM variants):
  the credential format is ML-KEM-768 only; Go's standard library has
  no ML-KEM-512.
- QSAM credentials in X.509 certificates (QSAM5): Go 1.27's
  `crypto/x509` has no ML-KEM public key type.
- Client and server on separate hosts (separate processes and namespaces
  on one host: see above).
