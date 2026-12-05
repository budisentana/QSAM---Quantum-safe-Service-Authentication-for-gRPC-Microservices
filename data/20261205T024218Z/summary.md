# qsambench run 20261205T024218Z

## Environment

- started_utc: `2026-12-05T02:42:18Z`
- git_commit: `a0cb0d0e0fb1e934be4af962bc56a83adfba26ce`
- git_dirty: `True`
- go_version: `go1.27.4`
- cpu_model: `12th Gen Intel(R) Core(TM) i3-12100`
- num_cpu: `2`
- gomaxprocs: `2`
- cpus_allowed: `4-5`
- cpu_governor: `performance`
- intel_no_turbo: `1`
- kernel: `7.0.0-44-generic`
- loadavg_at_start: `0.08 0.14 0.09 2/1004 3983559`
- setup: `client and server in separate processes; server at 10.77.0.1`
- label: `split, no netem`
- args: `['-role', 'client', '-fixture', '/home/budi/projects/qsam/build/fixture.json', '-server', '10.77.0.1', '-label', 'split, no netem', '-out', 'data']`
- server: cpus_allowed `2-3`, gomaxprocs `2`, net namespace `net:[4026533396]` (client `net:[4026533458]`)

## Connection setup (new TLS connection to first successful RPC)

| System | n | p50 ms | p90 ms | p99 ms | bytes C→S | bytes S→C | client CPU ms | server CPU ms |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| B0 | 900 | 1.86 | 2.07 | 2.57 | 1311 | 1102 | 1.53 | 1.41 |
| B1 | 900 | 4.75 | 6.80 | 8.91 | 10647 | 10553 | 3.39 | 3.03 |
| B2 | 900 | 5.18 | 7.10 | 9.66 | 14323 | 10553 | 3.46 | 3.38 |
| QSAM | 900 | 4.08 | 5.46 | 7.55 | 7755 | 11754 | 3.09 | 2.72 |
| QSAM-fetch | 900 | 4.13 | 5.53 | 7.94 | 7896 | 16468 | 3.21 | 2.87 |
| QSAM-nocache | 900 | 4.34 | 5.71 | 7.47 | 7755 | 11754 | 3.11 | 3.09 |
| QSAM-body | 900 | 3.99 | 5.50 | 7.34 | 7761 | 11759 | 3.10 | 2.75 |
| QSAM-resp | 900 | 3.99 | 5.49 | 7.79 | 7757 | 11802 | 3.10 | 2.75 |
| QSAM-body-resp | 900 | 4.05 | 5.45 | 7.85 | 7811 | 11807 | 3.12 | 2.77 |
| QSAM-rekey1000 | 900 | 4.01 | 5.54 | 7.31 | 7756 | 11754 | 3.08 | 2.74 |
| QSAM-rekey100 | 900 | 3.98 | 5.36 | 7.17 | 7755 | 11754 | 3.08 | 2.72 |

CPU per setup: client and server processes separately. Bytes are raw TCP (TLS records, HTTP/2 framing), medians.

## Per-RPC cost on an established connection

### Payload 0 B (request and response)

| System | p50 µs | p99 µs | Δp50 vs B1 µs | B/call | ΔB/call vs B1 | calls/s (range) | CPU µs/call | ΔCPU vs B1 µs | server CPU µs/call |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| B0 | 243.0 | 357.2 | +157.7 | 284 | +16 | 7,931 (7,907–7,938) | 32.3 | +3.9 | 249.3 |
| B1 | 85.2 | 212.3 | +0.0 | 267 | +0 | 42,656 (42,582–42,662) | 28.4 | +0.0 | 34.1 |
| B2 | 506.4 | 788.2 | +421.1 | 3968 | +3701 | 3,098 (3,097–3,101) | 76.2 | +47.8 | 635.7 |
| QSAM | 100.7 | 292.0 | +15.5 | 333 | +66 | 30,452 (30,248–30,684) | 38.1 | +9.7 | 46.7 |
| QSAM-fetch | 100.4 | 285.4 | +15.2 | 331 | +63 | 30,470 (30,371–30,516) | 38.1 | +9.7 | 46.8 |
| QSAM-nocache | 100.1 | 293.2 | +14.8 | 332 | +65 | 30,655 (30,635–30,667) | 38.1 | +9.7 | 46.6 |
| QSAM-body | 102.5 | 297.6 | +17.2 | 332 | +65 | 29,949 (29,860–30,025) | 39.3 | +11.0 | 47.6 |
| QSAM-resp | 109.3 | 332.9 | +24.1 | 366 | +98 | 26,648 (26,593–26,685) | 47.2 | +18.8 | 55.8 |
| QSAM-body-resp | 111.6 | 346.7 | +26.4 | 365 | +98 | 25,936 (25,866–26,036) | 49.1 | +20.7 | 57.5 |
| QSAM-rekey1000 | 100.7 | 294.1 | +15.4 | 337 | +70 | 29,560 (29,534–29,580) | 39.3 | +10.9 | 47.3 |
| QSAM-rekey100 | 101.5 | 610.0 | +16.3 | 401 | +134 | 23,900 (23,866–23,948) | 48.9 | +20.5 | 52.5 |

### Payload 1024 B (request and response)

| System | p50 µs | p99 µs | Δp50 vs B1 µs | B/call | ΔB/call vs B1 | calls/s (range) | CPU µs/call | ΔCPU vs B1 µs | server CPU µs/call |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| B0 | 243.4 | 446.2 | +160.5 | 2344 | +27 | 7,576 (7,487–7,578) | 61.3 | +24.7 | 263.2 |
| B1 | 82.9 | 250.0 | +0.0 | 2316 | +0 | 36,335 (35,397–36,354) | 36.6 | +0.0 | 45.3 |
| B2 | 509.1 | 853.1 | +426.2 | 6028 | +3712 | 3,051 (3,038–3,053) | 91.3 | +54.7 | 653.9 |
| QSAM | 99.9 | 328.0 | +17.0 | 2395 | +79 | 26,143 (26,132–26,300) | 46.3 | +9.7 | 59.4 |
| QSAM-fetch | 100.3 | 306.5 | +17.4 | 2397 | +80 | 26,134 (26,132–26,427) | 46.5 | +10.0 | 59.2 |
| QSAM-nocache | 100.3 | 318.4 | +17.4 | 2397 | +81 | 26,313 (26,164–26,384) | 46.3 | +9.8 | 59.2 |
| QSAM-body | 104.4 | 313.1 | +21.5 | 2398 | +82 | 25,131 (25,085–25,189) | 51.1 | +14.5 | 61.0 |
| QSAM-resp | 110.0 | 350.4 | +27.1 | 2430 | +114 | 23,290 (23,198–23,330) | 56.1 | +19.5 | 68.8 |
| QSAM-body-resp | 117.2 | 371.0 | +34.3 | 2429 | +112 | 21,175 (21,104–21,306) | 62.9 | +26.3 | 75.9 |
| QSAM-rekey1000 | 100.6 | 319.1 | +17.7 | 2405 | +89 | 25,818 (25,660–25,852) | 47.7 | +11.2 | 59.7 |
| QSAM-rekey100 | 100.7 | 735.2 | +17.8 | 2468 | +152 | 22,140 (22,117–22,225) | 58.7 | +22.1 | 66.4 |

### Payload 16384 B (request and response)

| System | p50 µs | p99 µs | Δp50 vs B1 µs | B/call | ΔB/call vs B1 | calls/s (range) | CPU µs/call | ΔCPU vs B1 µs | server CPU µs/call |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| B0 | 348.2 | 830.2 | +167.7 | 33176 | +25 | 5,611 (5,579–5,615) | 131.6 | +18.3 | 351.2 |
| B1 | 180.6 | 522.1 | +0.0 | 33150 | +0 | 13,011 (12,901–13,322) | 113.3 | +0.0 | 134.6 |
| B2 | 620.2 | 1222.6 | +439.6 | 36845 | +3694 | 2,650 (2,626–2,654) | 170.0 | +56.7 | 747.3 |
| QSAM | 199.4 | 566.9 | +18.9 | 33202 | +52 | 11,627 (11,615–11,671) | 126.7 | +13.4 | 153.0 |
| QSAM-fetch | 199.2 | 564.9 | +18.7 | 33202 | +52 | 11,645 (11,600–11,683) | 125.6 | +12.3 | 153.4 |
| QSAM-nocache | 198.9 | 566.3 | +18.4 | 33202 | +52 | 11,677 (11,650–11,767) | 125.6 | +12.2 | 152.7 |
| QSAM-body | 241.5 | 652.7 | +61.0 | 33208 | +58 | 9,930 (9,818–9,935) | 162.8 | +49.5 | 176.5 |
| QSAM-resp | 210.4 | 590.6 | +29.8 | 33236 | +86 | 10,874 (10,856–10,942) | 135.4 | +22.0 | 163.7 |
| QSAM-body-resp | 291.3 | 773.2 | +110.7 | 33268 | +118 | 8,067 (7,910–8,124) | 197.0 | +83.7 | 228.3 |
| QSAM-rekey1000 | 199.9 | 577.9 | +19.4 | 33208 | +58 | 11,517 (11,515–11,537) | 127.5 | +14.1 | 154.5 |
| QSAM-rekey100 | 200.9 | 1112.3 | +20.4 | 33274 | +123 | 10,583 (10,559–10,614) | 138.5 | +25.1 | 163.5 |

p50/p99: sequential calls on one connection; medians of the 3 repetitions' values. Throughput and CPU per call: 32 concurrent workers; CPU µs/call and its Δ are the client process; server CPU is the server process.


## Systems

- **B0**: TLS 1.3 X25519, ECDSA P-256 mTLS, ES256 JWT
- **B1**: TLS 1.3 X25519MLKEM768, ML-DSA-65 mTLS, no per-RPC credential
- **B2**: TLS 1.3 X25519MLKEM768, ML-DSA-65 mTLS, ML-DSA-65 JWT
- **QSAM**: TLS 1.3 X25519MLKEM768 server-only (ML-DSA-65 cert), QSAM body=false resp=false, cred_B from registry
- **QSAM-fetch**: TLS 1.3 X25519MLKEM768 server-only (ML-DSA-65 cert), QSAM body=false resp=false, cred_B fetched
- **QSAM-nocache**: TLS 1.3 X25519MLKEM768 server-only (ML-DSA-65 cert), QSAM body=false resp=false, server credential cache off, cred_B from registry
- **QSAM-body**: TLS 1.3 X25519MLKEM768 server-only (ML-DSA-65 cert), QSAM body=true resp=false, cred_B from registry
- **QSAM-resp**: TLS 1.3 X25519MLKEM768 server-only (ML-DSA-65 cert), QSAM body=false resp=true, cred_B from registry
- **QSAM-body-resp**: TLS 1.3 X25519MLKEM768 server-only (ML-DSA-65 cert), QSAM body=true resp=true, cred_B from registry
- **QSAM-rekey1000**: TLS 1.3 X25519MLKEM768 server-only (ML-DSA-65 cert), QSAM body=false resp=false N_max=1000, cred_B from registry
- **QSAM-rekey100**: TLS 1.3 X25519MLKEM768 server-only (ML-DSA-65 cert), QSAM body=false resp=false N_max=100, cred_B from registry
