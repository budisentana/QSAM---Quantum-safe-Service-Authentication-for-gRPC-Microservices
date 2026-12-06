data/qsam5-20261206T082712Z/summary.md
206T082712Z

QSAM with four credential issuers: ML-DSA-44, ML-DSA-65 (default), ML-DSA-87 and Ed25519 (classical reference). No X.509 variant: Go 1.27's crypto/x509 cannot carry an ML-KEM public key.

## Credentials and issuer cost (micro-benchmarks)

| Issuer | Signature B | Issuer key B | Credential B | vs ML-DSA-65 B | Issuer sign us | Peer verify us | vs ML-DSA-65 us |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| ML-DSA-44 | 2420 | 1312 | 3699 | -889 | 611.6 | 177.8 | -102.2 |
| ML-DSA-65 | 3309 | 1952 | 4588 | +0 | 988.2 | 280.0 | +0.0 |
| ML-DSA-87 | 4627 | 2592 | 5906 | +1318 | 1118.6 | 451.7 | +171.7 |
| Ed25519 | 64 | 32 | 1341 | -3247 | 40.1 | 79.4 | -200.6 |

Credential = tbs || lp(sig) with an ML-KEM-768 key (Section 3.2). Sign: the issuer's signature over tbs. Verify: a peer's full credential check (Section 3.3). Median of 5 runs, pinned to one CPU (env.txt).

## Connection setup, server credential cache off

| System | Issuer | n | p50 ms | vs ML-DSA-65 | p99 ms | Bytes sent | Bytes recv | vs ML-DSA-65 B | Client CPU ms | Server CPU ms | vs ML-DSA-65 |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| QSAM5-mldsa44 | ML-DSA-44 | 900 | 4.133 | -0.193 | 7.324 | 6877 | 11754 | -889 | 3.008 | 2.975 | -0.093 |
| QSAM5-mldsa65 | ML-DSA-65 | 900 | 4.327 | +0.000 | 7.801 | 7766 | 11754 | +0 | 3.142 | 3.068 | +0.000 |
| QSAM5-mldsa87 | ML-DSA-87 | 900 | 4.791 | +0.464 | 8.221 | 9084 | 11754 | +1318 | 3.337 | 3.327 | +0.258 |
| QSAM5-ed25519 | Ed25519 | 900 | 3.824 | -0.503 | 7.210 | 4494 | 11754 | -3272 | 2.837 | 2.748 | -0.320 |

New TLS connection, QSAM handshake and first 0 B RPC; cred_B from the registry. With the cache off the server verifies cred_A on every setup, and each new client verifies cred_B. Bytes are raw TCP (both directions, medians); CPU per setup is the median over repetitions. Differences are against ML-DSA-65.

## Same QSAM code path for every issuer

- `HEAD:qsam/handshake` = `434cd412e2aa028b931f0011e70924c8d5f10849`
- `HEAD:qsam/interceptor` = `31ee5ce804b1373e46915aef17db3bb9f5218e39`
- `HEAD:qsam/credential` = `a9508504ef9f33e5760970b1f34ec0db273f76cc`
- `git diff 9484454..HEAD -- qsam/handshake qsam/interceptor`: empty (unchanged)

| Test | Result |
| --- | --- |
| TestQSAM5SameCodePath | PASS |
| TestQSAM5SameCodePath/ML-DSA-44 | PASS |
| TestQSAM5SameCodePath/ML-DSA-65 | PASS |
| TestQSAM5SameCodePath/ML-DSA-87 | PASS |
| TestQSAM5SameCodePath/Ed25519 | PASS |
| TestHandshakeIssuerAgnostic | PASS |

All four systems run in one server binary through the same handshake.Server, handshake.Client and interceptors; only the credentials and the trust store differ (experiments/bench, QSAMVariant.Issuer). TestQSAM5SameCodePath checks that, and that a client trusting another issuer is rejected; TestHandshakeIssuerAgnostic checks that qsam/handshake and qsam/interceptor import no signature package and name no sig_alg.

## Environment

- started_utc: `2026-12-06T08:28:47Z`
- git_commit: `d620dc08683ef6123ce072280ffcfba547f6925f`
- git_dirty: `False`
- go_version: `go1.27.4`
- cpu_model: `12th Gen Intel(R) Core(TM) i3-12100`
- cpu_governor: `performance`
- intel_no_turbo: `1`
- kernel: `7.0.0-44-generic`
- cpus_allowed: `4-5`
- setup: `client and server in separate processes; server at 10.77.0.1`
- label: `QSAM5 split, no netem`
- args: `['-role', 'client', '-fixture', '/home/budi/projects/qsam/build/fixture.json', '-server', '10.77.0.1', '-out', 'data/qsam5-20261206T082712Z', '-label', 'QSAM5 split, no netem', '-systems', 'QSAM5-mldsa44,QSAM5-mldsa65,QSAM5-mldsa87,QSAM5-ed25519', '-skip', 'rpc', '-reps', '3', '-setup-n', '300', '-setup-warmup', '30']`
- server: cpus_allowed `2-3`, gomaxprocs `2`
