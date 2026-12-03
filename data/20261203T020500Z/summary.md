# qsambench run 20261203T020500Z

## Environment

- started_utc: `2026-12-03T02:05:00Z`
- git_commit: `4749e49d2b8fb4303239a3175a08a1ba4e6909b0`
- git_dirty: `False`
- go_version: `go1.27.4`
- cpu_model: `12th Gen Intel(R) Core(TM) i3-12100`
- num_cpu: `8`
- gomaxprocs: `8`
- cpu_governor: `performance`
- intel_no_turbo: `1`
- kernel: `7.0.0-44-generic`
- loadavg_at_start: `1.23 1.93 1.43 2/1298 3951234`
- setup: `client and server in one process, loopback TCP`
- args: `['-out', 'data']`

## Connection setup (new TLS connection to first successful RPC)

| System | n | p50 ms | p90 ms | p99 ms | bytes C→S | bytes S→C | CPU ms/setup |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| B0 | 900 | 1.93 | 2.42 | 2.57 | 1313 | 1102 | 3.89 |
| B1 | 900 | 4.82 | 6.57 | 8.60 | 10647 | 10553 | 7.63 |
| B2 | 900 | 5.47 | 7.26 | 10.03 | 14323 | 10553 | 8.67 |
| QSAM | 900 | 4.60 | 6.03 | 8.07 | 7755 | 11754 | 7.92 |
| QSAM-fetch | 900 | 4.75 | 6.08 | 8.32 | 7895 | 16468 | 8.19 |
| QSAM-body | 900 | 4.59 | 5.96 | 7.74 | 7760 | 11759 | 7.90 |
| QSAM-resp | 900 | 4.64 | 6.21 | 8.72 | 7756 | 11802 | 8.02 |
| QSAM-body-resp | 900 | 4.61 | 5.95 | 7.76 | 7761 | 11807 | 7.93 |
| QSAM-rekey1000 | 900 | 4.58 | 5.95 | 8.37 | 7755 | 11754 | 7.93 |
| QSAM-rekey100 | 900 | 4.63 | 6.03 | 7.75 | 7755 | 11754 | 7.96 |

CPU is process CPU (client and server together) per setup; bytes are raw TCP (TLS records, HTTP/2 framing), medians.

## Per-RPC cost on an established connection

### Payload 0 B (request and response)

| System | p50 µs | p99 µs | Δp50 vs B1 µs | B/call | ΔB/call vs B1 | calls/s (range) | CPU µs/call | ΔCPU vs B1 µs |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| B0 | 235.3 | 369.8 | +161.2 | 296 | +53 | 24,417 (22,041–24,553) | 306.1 | +219.5 |
| B1 | 74.1 | 192.8 | +0.0 | 243 | +0 | 60,557 (60,434–60,660) | 86.6 | +0.0 |
| B2 | 490.8 | 899.7 | +416.7 | 3972 | +3728 | 10,616 (10,560–10,620) | 738.1 | +651.5 |
| QSAM | 96.1 | 329.5 | +21.9 | 312 | +68 | 50,408 (50,329–50,488) | 113.4 | +26.8 |
| QSAM-fetch | 94.4 | 320.3 | +20.2 | 309 | +66 | 50,521 (50,187–50,622) | 113.1 | +26.6 |
| QSAM-body | 99.2 | 335.0 | +25.1 | 318 | +75 | 49,474 (48,967–49,487) | 117.1 | +30.6 |
| QSAM-resp | 105.1 | 371.7 | +31.0 | 364 | +120 | 43,420 (43,211–43,764) | 138.4 | +51.8 |
| QSAM-body-resp | 108.5 | 376.1 | +34.4 | 366 | +123 | 42,460 (42,310–42,532) | 142.6 | +56.0 |
| QSAM-rekey1000 | 95.4 | 339.1 | +21.2 | 318 | +74 | 46,787 (46,706–46,883) | 114.9 | +28.3 |
| QSAM-rekey100 | 96.3 | 787.6 | +22.2 | 385 | +142 | 29,136 (29,002–29,291) | 133.1 | +46.5 |

### Payload 1024 B (request and response)

| System | p50 µs | p99 µs | Δp50 vs B1 µs | B/call | ΔB/call vs B1 | calls/s (range) | CPU µs/call | ΔCPU vs B1 µs |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| B0 | 235.2 | 430.1 | +161.0 | 2355 | +64 | 23,306 (23,127–23,349) | 322.3 | +219.3 |
| B1 | 74.2 | 272.3 | +0.0 | 2292 | +0 | 55,685 (55,608–55,864) | 103.0 | +0.0 |
| B2 | 496.5 | 926.0 | +422.3 | 6030 | +3739 | 10,354 (10,294–10,431) | 752.3 | +649.3 |
| QSAM | 100.6 | 352.6 | +26.4 | 2376 | +84 | 45,239 (45,231–45,361) | 130.4 | +27.4 |
| QSAM-fetch | 100.4 | 352.4 | +26.2 | 2377 | +85 | 45,398 (45,293–45,624) | 129.4 | +26.4 |
| QSAM-body | 106.0 | 382.0 | +31.8 | 2386 | +94 | 42,948 (42,889–43,117) | 140.3 | +37.3 |
| QSAM-resp | 110.0 | 399.4 | +35.8 | 2422 | +130 | 39,746 (39,720–39,795) | 154.3 | +51.3 |
| QSAM-body-resp | 116.2 | 411.7 | +42.0 | 2424 | +132 | 36,482 (36,437–36,655) | 171.9 | +68.9 |
| QSAM-rekey1000 | 102.4 | 369.8 | +28.2 | 2386 | +94 | 42,888 (42,702–42,970) | 132.1 | +29.1 |
| QSAM-rekey100 | 100.8 | 784.5 | +26.7 | 2448 | +156 | 28,217 (28,180–28,243) | 152.9 | +49.9 |

### Payload 16384 B (request and response)

| System | p50 µs | p99 µs | Δp50 vs B1 µs | B/call | ΔB/call vs B1 | calls/s (range) | CPU µs/call | ΔCPU vs B1 µs |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| B0 | 304.3 | 729.9 | +141.9 | 33148 | -13 | 16,073 (16,055–16,114) | 465.6 | +227.7 |
| B1 | 162.4 | 458.8 | +0.0 | 33161 | +0 | 26,251 (26,122–26,257) | 237.9 | +0.0 |
| B2 | 588.4 | 1100.3 | +425.9 | 36849 | +3688 | 7,483 (7,162–7,963) | 898.9 | +660.9 |
| QSAM | 183.7 | 519.9 | +21.3 | 33216 | +56 | 22,224 (22,211–22,283) | 278.3 | +40.3 |
| QSAM-fetch | 184.2 | 521.6 | +21.8 | 33216 | +55 | 22,119 (22,066–22,202) | 279.2 | +41.3 |
| QSAM-body | 225.0 | 617.0 | +62.6 | 33226 | +66 | 18,598 (16,846–18,801) | 361.8 | +123.8 |
| QSAM-resp | 194.7 | 558.2 | +32.3 | 33253 | +92 | 21,349 (21,255–21,477) | 299.7 | +61.7 |
| QSAM-body-resp | 282.2 | 768.1 | +119.7 | 33278 | +117 | 16,143 (15,875–16,243) | 436.3 | +198.4 |
| QSAM-rekey1000 | 183.7 | 525.3 | +21.3 | 33222 | +61 | 21,511 (21,390–21,562) | 282.9 | +45.0 |
| QSAM-rekey100 | 184.8 | 785.1 | +22.3 | 33288 | +127 | 17,332 (16,928–17,444) | 307.8 | +69.8 |

p50/p99: sequential calls on one connection; medians of the 3 repetitions' values. Throughput and CPU per call: 32 concurrent workers; CPU is the whole process (client and server).

## Micro-benchmarks

| Benchmark | median µs/op | runs | note |
| --- | ---: | ---: | --- |
| MLKEM768KeyGen | 88.0 | 5 |  |
| MLKEM768Encaps | 61.8 | 5 |  |
| MLKEM768Decaps | 90.9 | 5 |  |
| MLKEM1024Encaps | 93.6 | 5 |  |
| MLKEM1024Decaps | 142.8 | 5 |  |
| MLDSA65Sign | 1011.9 | 5 |  |
| MLDSA65Verify | 278.9 | 5 |  |
| ECDSAP256Sign | 53.6 | 5 |  |
| ECDSAP256Verify | 121.7 | 5 |  |
| QSAMCredentialVerify | 285.3 | 5 |  |
| QSAMHandshakeServer | 485.0 | 5 |  |
| QSAMHandshakeClient | 172.5 | 5 |  |
| QSAMTag | 1.1 | 5 |  |
| TokenES256Validate | 124.0 | 5 |  |
| TokenMLDSA65Validate | 282.4 | 5 |  |
| TokenES256Mint | 57.2 | 5 |  |
| TokenMLDSA65Mint | 977.8 | 5 |  |

## Systems

- **B0**: TLS 1.3 X25519, ECDSA P-256 mTLS, ES256 JWT
- **B1**: TLS 1.3 X25519MLKEM768, ML-DSA-65 mTLS, no per-RPC credential
- **B2**: TLS 1.3 X25519MLKEM768, ML-DSA-65 mTLS, ML-DSA-65 JWT
- **QSAM**: TLS 1.3 X25519MLKEM768 server-only (ML-DSA-65 cert), QSAM body=false resp=false, cred_B from registry
- **QSAM-fetch**: TLS 1.3 X25519MLKEM768 server-only (ML-DSA-65 cert), QSAM body=false resp=false, cred_B fetched
- **QSAM-body**: TLS 1.3 X25519MLKEM768 server-only (ML-DSA-65 cert), QSAM body=true resp=false, cred_B from registry
- **QSAM-resp**: TLS 1.3 X25519MLKEM768 server-only (ML-DSA-65 cert), QSAM body=false resp=true, cred_B from registry
- **QSAM-body-resp**: TLS 1.3 X25519MLKEM768 server-only (ML-DSA-65 cert), QSAM body=true resp=true, cred_B from registry
- **QSAM-rekey1000**: TLS 1.3 X25519MLKEM768 server-only (ML-DSA-65 cert), QSAM body=false resp=false N_max=1000, cred_B from registry
- **QSAM-rekey100**: TLS 1.3 X25519MLKEM768 server-only (ML-DSA-65 cert), QSAM body=false resp=false N_max=100, cred_B from registry
