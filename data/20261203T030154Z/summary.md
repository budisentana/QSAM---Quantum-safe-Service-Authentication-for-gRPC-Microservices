# qsambench run 20261203T030154Z

## Environment

- started_utc: `2026-12-03T03:01:54Z`
- git_commit: `8374322127d1f40695aba2328b78e0d0bf7d5612`
- git_dirty: `False`
- go_version: `go1.27.4`
- cpu_model: `12th Gen Intel(R) Core(TM) i3-12100`
- num_cpu: `2`
- gomaxprocs: `2`
- cpus_allowed: `4-5`
- cpu_governor: `performance`
- intel_no_turbo: `1`
- kernel: `7.0.0-44-generic`
- loadavg_at_start: `0.34 0.36 0.44 2/1012 3957765`
- setup: `client and server in separate processes; server at 10.77.0.1`
- label: `split, no netem`
- args: `['-role', 'client', '-fixture', '/home/budi/projects/qsam/build/fixture.json', '-server', '10.77.0.1', '-label', 'split, no netem', '-out', 'data']`
- server: cpus_allowed `2-3`, gomaxprocs `2`, net namespace `net:[4026533396]` (client `net:[4026533458]`)

## Connection setup (new TLS connection to first successful RPC)

| System | n | p50 ms | p90 ms | p99 ms | bytes C→S | bytes S→C | client CPU ms | server CPU ms |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| B0 | 900 | 1.85 | 2.10 | 2.56 | 1312 | 1102 | 1.54 | 1.42 |
| B1 | 900 | 4.68 | 6.83 | 9.13 | 10647 | 10553 | 3.43 | 2.95 |
| B2 | 900 | 5.28 | 7.17 | 9.30 | 14320 | 10553 | 3.55 | 3.44 |
| QSAM | 900 | 4.00 | 5.55 | 8.24 | 7756 | 11754 | 3.12 | 2.76 |
| QSAM-fetch | 900 | 4.17 | 5.53 | 7.43 | 7896 | 16468 | 3.22 | 2.88 |
| QSAM-nocache | 900 | 4.40 | 5.88 | 8.14 | 7756 | 11754 | 3.11 | 3.11 |
| QSAM-body | 900 | 4.11 | 5.64 | 11.95 | 7761 | 11759 | 3.11 | 2.76 |
| QSAM-resp | 900 | 4.06 | 5.70 | 7.48 | 7786 | 11802 | 3.15 | 2.82 |
| QSAM-body-resp | 900 | 4.01 | 5.39 | 7.67 | 7812 | 11807 | 3.12 | 2.70 |
| QSAM-rekey1000 | 900 | 4.01 | 5.52 | 7.34 | 7756 | 11754 | 3.10 | 2.79 |
| QSAM-rekey100 | 900 | 4.07 | 5.78 | 12.75 | 7756 | 11754 | 3.11 | 2.78 |

CPU per setup: client and server processes separately. Bytes are raw TCP (TLS records, HTTP/2 framing), medians.

## Per-RPC cost on an established connection

### Payload 0 B (request and response)

| System | p50 µs | p99 µs | Δp50 vs B1 µs | B/call | ΔB/call vs B1 | calls/s (range) | CPU µs/call | ΔCPU vs B1 µs | server CPU µs/call |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| B0 | 242.0 | 344.8 | +157.1 | 283 | +16 | 7,949 (7,909–7,962) | 31.9 | +3.6 | 249.1 |
| B1 | 84.9 | 197.1 | +0.0 | 267 | +0 | 42,657 (42,527–42,818) | 28.3 | +0.0 | 34.1 |
| B2 | 503.2 | 799.7 | +418.3 | 3966 | +3699 | 3,113 (3,103–3,116) | 76.0 | +47.6 | 633.2 |
| QSAM | 100.1 | 291.3 | +15.2 | 333 | +66 | 30,692 (30,634–30,740) | 38.0 | +9.7 | 46.6 |
| QSAM-fetch | 99.6 | 285.2 | +14.7 | 331 | +64 | 30,791 (30,654–30,977) | 37.9 | +9.6 | 46.3 |
| QSAM-nocache | 99.9 | 292.1 | +15.0 | 333 | +66 | 30,847 (30,498–30,992) | 38.0 | +9.7 | 46.4 |
| QSAM-body | 101.6 | 284.7 | +16.7 | 333 | +65 | 30,104 (30,034–30,217) | 39.3 | +11.0 | 47.4 |
| QSAM-resp | 108.8 | 325.9 | +23.8 | 366 | +99 | 26,790 (26,625–26,822) | 47.1 | +18.8 | 55.5 |
| QSAM-body-resp | 110.9 | 334.4 | +26.0 | 365 | +97 | 26,059 (26,002–26,185) | 49.0 | +20.6 | 57.1 |
| QSAM-rekey1000 | 100.2 | 300.1 | +15.3 | 340 | +73 | 29,749 (29,735–29,754) | 39.2 | +10.9 | 47.0 |
| QSAM-rekey100 | 101.2 | 806.9 | +16.2 | 404 | +136 | 23,969 (23,904–23,989) | 48.8 | +20.5 | 52.3 |

### Payload 1024 B (request and response)

| System | p50 µs | p99 µs | Δp50 vs B1 µs | B/call | ΔB/call vs B1 | calls/s (range) | CPU µs/call | ΔCPU vs B1 µs | server CPU µs/call |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| B0 | 243.2 | 434.8 | +160.9 | 2345 | +27 | 7,592 (7,589–7,602) | 60.3 | +23.9 | 262.7 |
| B1 | 82.2 | 233.1 | +0.0 | 2318 | +0 | 36,593 (36,401–36,605) | 36.4 | +0.0 | 45.0 |
| B2 | 506.2 | 838.8 | +424.0 | 6025 | +3707 | 3,052 (3,048–3,053) | 90.0 | +53.6 | 653.1 |
| QSAM | 99.2 | 309.5 | +17.0 | 2400 | +82 | 26,366 (26,359–26,518) | 46.1 | +9.7 | 58.7 |
| QSAM-fetch | 99.2 | 308.1 | +17.0 | 2396 | +77 | 26,429 (26,398–26,450) | 46.1 | +9.7 | 58.8 |
| QSAM-nocache | 99.2 | 306.4 | +17.0 | 2398 | +80 | 26,390 (26,340–26,395) | 46.1 | +9.7 | 58.7 |
| QSAM-body | 103.2 | 314.1 | +20.9 | 2398 | +80 | 25,305 (25,256–25,324) | 50.8 | +14.5 | 60.8 |
| QSAM-resp | 109.1 | 346.4 | +26.9 | 2430 | +112 | 23,317 (23,254–23,405) | 55.8 | +19.5 | 68.8 |
| QSAM-body-resp | 116.3 | 380.6 | +34.1 | 2429 | +111 | 21,197 (21,165–21,229) | 62.5 | +26.1 | 75.6 |
| QSAM-rekey1000 | 100.2 | 322.9 | +17.9 | 2406 | +88 | 25,975 (25,829–25,993) | 47.5 | +11.1 | 59.5 |
| QSAM-rekey100 | 100.2 | 925.6 | +18.0 | 2468 | +150 | 22,204 (21,555–22,205) | 58.5 | +22.1 | 66.5 |

### Payload 16384 B (request and response)

| System | p50 µs | p99 µs | Δp50 vs B1 µs | B/call | ΔB/call vs B1 | calls/s (range) | CPU µs/call | ΔCPU vs B1 µs | server CPU µs/call |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| B0 | 347.0 | 819.1 | +168.6 | 33175 | +25 | 5,632 (5,614–5,634) | 131.4 | +17.1 | 349.9 |
| B1 | 178.3 | 502.5 | +0.0 | 33150 | +0 | 13,156 (13,050–13,303) | 114.3 | +0.0 | 133.4 |
| B2 | 616.9 | 1203.8 | +438.6 | 36843 | +3693 | 2,650 (2,647–2,661) | 166.2 | +51.9 | 746.5 |
| QSAM | 197.7 | 562.3 | +19.3 | 33202 | +52 | 11,726 (11,723–11,730) | 125.2 | +10.9 | 152.5 |
| QSAM-fetch | 197.5 | 565.3 | +19.1 | 33201 | +51 | 11,680 (11,626–11,866) | 125.8 | +11.5 | 152.3 |
| QSAM-nocache | 197.4 | 564.1 | +19.1 | 33202 | +52 | 11,767 (11,663–11,792) | 125.1 | +10.8 | 152.0 |
| QSAM-body | 240.2 | 659.3 | +61.9 | 33208 | +58 | 10,004 (9,968–10,075) | 161.1 | +46.8 | 175.8 |
| QSAM-resp | 209.1 | 611.6 | +30.7 | 33236 | +86 | 11,014 (10,881–11,049) | 134.0 | +19.7 | 162.5 |
| QSAM-body-resp | 290.6 | 761.2 | +112.3 | 33269 | +118 | 8,042 (8,006–8,091) | 196.8 | +82.5 | 227.8 |
| QSAM-rekey1000 | 198.0 | 571.0 | +19.6 | 33209 | +59 | 11,562 (11,476–11,626) | 126.7 | +12.4 | 153.2 |
| QSAM-rekey100 | 198.9 | 1245.0 | +20.6 | 33274 | +123 | 10,625 (10,581–10,626) | 137.9 | +23.6 | 162.7 |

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
