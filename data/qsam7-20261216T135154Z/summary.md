# QSAM7 summary

# Part 1: split run, no netem
# qsambench run 20261216T135154Z

## Environment

- started_utc: `2026-12-16T13:51:54Z`
- git_commit: `d610164cbc374e1a2ba178caae86346355d3c060`
- git_dirty: `False`
- go_version: `go1.27.4`
- cpu_model: `12th Gen Intel(R) Core(TM) i3-12100`
- num_cpu: `2`
- gomaxprocs: `2`
- cpus_allowed: `4-5`
- cpu_governor: `performance`
- intel_no_turbo: `1`
- kernel: `7.0.0-44-generic`
- loadavg_at_start: `0.07 0.02 0.00 2/1050 869772`
- setup: `client and server in separate processes; server at 10.77.0.1`
- label: `split, no netem`
- args: `['-role', 'client', '-fixture', '/home/budi/projects/qsam/build/fixture.json', '-server', '10.77.0.1', '-label', 'split, no netem', '-out', 'data/qsam7-20261216T135154Z/split', '-systems', 'B1,B2,B3,QSAM', '-reps', '3']`
- server: cpus_allowed `2-3`, gomaxprocs `2`, net namespace `net:[4026532675]` (client `net:[4026533007]`)

## Connection setup (new TLS connection to first successful RPC)

| System | n | p50 ms | p90 ms | p99 ms | bytes C→S | bytes S→C | client CPU ms | server CPU ms |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| B1 | 900 | 4.75 | 6.77 | 9.28 | 10647 | 10553 | 3.41 | 3.04 |
| B2 | 900 | 5.26 | 7.22 | 9.59 | 14307 | 10553 | 3.54 | 3.43 |
| B3 | 900 | 4.92 | 7.00 | 9.25 | 14307 | 10553 | 3.51 | 3.17 |
| QSAM | 900 | 4.09 | 5.53 | 7.84 | 7755 | 11754 | 3.13 | 2.79 |

CPU per setup: client and server processes separately. Bytes are raw TCP (TLS records, HTTP/2 framing), medians.

## Per-RPC cost on an established connection

### Payload 0 B (request and response)

| System | p50 µs | p99 µs | Δp50 vs B1 µs | B/call | ΔB/call vs B1 | calls/s (range) | CPU µs/call | ΔCPU vs B1 µs | server CPU µs/call |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| B1 | 86.4 | 212.8 | +0.0 | 265 | +0 | 42,450 (41,087–42,642) | 28.3 | +0.0 | 34.7 |
| B2 | 517.7 | 826.9 | +431.4 | 3952 | +3687 | 3,068 (3,040–3,089) | 74.7 | +46.4 | 640.6 |
| B3 | 187.5 | 414.6 | +101.1 | 3953 | +3688 | 12,617 (12,528–12,633) | 90.0 | +61.6 | 122.3 |
| QSAM | 100.5 | 293.1 | +14.2 | 329 | +64 | 30,205 (30,115–30,469) | 37.8 | +9.5 | 47.7 |

### Payload 1024 B (request and response)

| System | p50 µs | p99 µs | Δp50 vs B1 µs | B/call | ΔB/call vs B1 | calls/s (range) | CPU µs/call | ΔCPU vs B1 µs | server CPU µs/call |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| B1 | 82.3 | 255.0 | +0.0 | 2315 | +0 | 36,006 (35,860–36,078) | 36.5 | +0.0 | 45.8 |
| B2 | 518.6 | 845.2 | +436.2 | 6011 | +3696 | 3,026 (3,019–3,030) | 90.0 | +53.6 | 659.2 |
| B3 | 190.5 | 436.5 | +108.1 | 6012 | +3697 | 12,218 (12,199–12,230) | 94.4 | +57.9 | 128.7 |
| QSAM | 100.9 | 314.0 | +18.6 | 2392 | +77 | 26,156 (26,064–26,189) | 45.9 | +9.5 | 60.5 |

### Payload 16384 B (request and response)

| System | p50 µs | p99 µs | Δp50 vs B1 µs | B/call | ΔB/call vs B1 | calls/s (range) | CPU µs/call | ΔCPU vs B1 µs | server CPU µs/call |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| B1 | 180.2 | 524.2 | +0.0 | 33152 | +0 | 13,177 (13,005–13,272) | 113.2 | +0.0 | 134.4 |
| B2 | 622.2 | 1248.9 | +442.0 | 36829 | +3677 | 2,647 (2,637–2,648) | 162.8 | +49.6 | 751.1 |
| B3 | 280.7 | 666.7 | +100.4 | 36823 | +3671 | 8,006 (7,899–8,079) | 161.7 | +48.5 | 231.2 |
| QSAM | 198.6 | 573.1 | +18.3 | 33201 | +49 | 11,692 (11,495–11,721) | 125.3 | +12.1 | 152.8 |

p50/p99: sequential calls on one connection; medians of the 3 repetitions' values. Throughput and CPU per call: 32 concurrent workers; CPU µs/call and its Δ are the client process; server CPU is the server process.


## Systems

- **B1**: TLS 1.3 X25519MLKEM768, ML-DSA-65 mTLS, no per-RPC credential
- **B2**: TLS 1.3 X25519MLKEM768, ML-DSA-65 mTLS, ML-DSA-65 JWT
- **B3**: TLS 1.3 X25519MLKEM768, ML-DSA-65 mTLS, ML-DSA-65 JWT, server caches verified tokens
- **QSAM**: TLS 1.3 X25519MLKEM768 server-only (ML-DSA-65 cert), QSAM body=false resp=false, cred_B from registry

# Part 2: network conditions
# QSAM4 sweep net

Client and server in separate network namespaces joined by a veth pair, pinned to disjoint cores; netem delay, rate and loss on both ends (each direction).

## Connection setup p50 (ms)

| delay ms | RTT ms | Mbit/s | loss % | B1 | B2 | B3 | QSAM |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 1 | 2 | 1 | 0 | 198.0 | 229.5 | 229.6 | 187.6 |
| 1 | 2 | 10 | 0 | 29.8 | 33.4 | 33.2 | 30.1 |
| 1 | 2 | 100 | 0 | 13.9 | 15.1 | 14.6 | 15.4 |
| 10 | 20 | 1 | 0 | 270.3 | 301.1 | 301.3 | 277.2 |
| 10 | 20 | 10 | 0 | 102.5 | 105.9 | 105.5 | 121.2 |
| 10 | 20 | 100 | 0 | 86.5 | 87.4 | 87.1 | 106.2 |
| 50 | 100 | 1 | 0 | 590.7 | 620.9 | 621.7 | 678.0 |
| 50 | 100 | 10 | 0 | 422.4 | 425.9 | 425.8 | 521.8 |
| 50 | 100 | 100 | 0 | 406.7 | 407.4 | 407.2 | 506.9 |
| 100 | 200 | 1 | 0 | 991.2 | 1021.1 | 1021.4 | 1177.9 |
| 100 | 200 | 10 | 0 | 823.0 | 826.7 | 826.4 | 1021.8 |
| 100 | 200 | 100 | 0 | 807.1 | 807.5 | 807.1 | 1006.8 |

## Connection setup p99 (ms)

| delay ms | RTT ms | Mbit/s | loss % | B1 | B2 | B3 | QSAM |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 1 | 2 | 1 | 0 | 204.6 | 234.4 | 233.1 | 189.4 |
| 1 | 2 | 10 | 0 | 33.5 | 36.3 | 36.8 | 31.7 |
| 1 | 2 | 100 | 0 | 16.9 | 18.1 | 19.7 | 18.5 |
| 10 | 20 | 1 | 0 | 273.5 | 305.2 | 305.1 | 279.2 |
| 10 | 20 | 10 | 0 | 106.8 | 110.8 | 112.3 | 123.2 |
| 10 | 20 | 100 | 0 | 90.2 | 92.2 | 92.2 | 107.8 |
| 50 | 100 | 1 | 0 | 593.0 | 625.4 | 624.7 | 680.5 |
| 50 | 100 | 10 | 0 | 425.9 | 427.9 | 428.7 | 524.7 |
| 50 | 100 | 100 | 0 | 412.3 | 412.3 | 411.9 | 508.6 |
| 100 | 200 | 1 | 0 | 994.5 | 1023.6 | 1028.5 | 1181.3 |
| 100 | 200 | 10 | 0 | 825.7 | 833.8 | 830.8 | 1023.1 |
| 100 | 200 | 100 | 0 | 810.0 | 810.4 | 811.0 | 1009.1 |

Under loss, setup p99 reflects TCP retransmission timeouts (a lost segment waits for the RTO, at least 200 ms on Linux), not handshake cost.

## Per-RPC p50 (ms), payload 0 B

| delay ms | RTT ms | Mbit/s | loss % | B1 | B2 | B3 | QSAM |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 1 | 2 | 1 | 0 | 4.96 | 37.06 | 37.07 | 5.92 |
| 1 | 2 | 10 | 0 | 2.43 | 5.85 | 5.63 | 2.50 |
| 1 | 2 | 100 | 0 | 2.19 | 2.86 | 2.53 | 2.16 |
| 10 | 20 | 1 | 0 | 25.15 | 55.16 | 55.16 | 25.29 |
| 10 | 20 | 10 | 0 | 20.72 | 24.17 | 23.89 | 20.73 |
| 10 | 20 | 100 | 0 | 20.60 | 21.16 | 20.71 | 20.58 |
| 50 | 100 | 1 | 0 | 105.21 | 135.40 | 135.40 | 105.31 |
| 50 | 100 | 10 | 0 | 100.73 | 104.21 | 103.92 | 100.76 |
| 50 | 100 | 100 | 0 | 100.66 | 101.22 | 100.72 | 100.65 |
| 100 | 200 | 1 | 0 | 205.22 | 235.42 | 235.42 | 205.32 |
| 100 | 200 | 10 | 0 | 200.77 | 204.22 | 203.92 | 200.79 |
| 100 | 200 | 100 | 0 | 200.69 | 201.23 | 200.72 | 200.69 |

## Throughput (calls/s), payload 0 B

| delay ms | RTT ms | Mbit/s | loss % | B1 | B2 | B3 | QSAM |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 1 | 2 | 1 | 0 | 968 | 32 | 32 | 710 |
| 1 | 2 | 10 | 0 | 9,482 | 318 | 318 | 7,075 |
| 1 | 2 | 100 | 0 | 14,128 | 3,081 | 3,174 | 12,917 |
| 10 | 20 | 1 | 0 | 943 | 32 | 32 | 699 |
| 10 | 20 | 10 | 0 | 1,558 | 317 | 317 | 1,554 |
| 10 | 20 | 100 | 0 | 1,569 | 1,385 | 1,532 | 1,568 |
| 50 | 100 | 1 | 0 | 301 | 32 | 32 | 298 |
| 50 | 100 | 10 | 0 | 310 | 277 | 289 | 314 |
| 50 | 100 | 100 | 0 | 316 | 299 | 305 | 316 |
| 100 | 200 | 1 | 0 | 155 | 31 | 31 | 152 |
| 100 | 200 | 10 | 0 | 158 | 139 | 142 | 159 |
| 100 | 200 | 100 | 0 | 159 | 147 | 148 | 159 |

## Per-RPC p50 (ms), payload 16384 B

| delay ms | RTT ms | Mbit/s | loss % | B1 | B2 | B3 | QSAM |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 1 | 2 | 1 | 0 | 284.29 | 314.86 | 314.86 | 284.55 |
| 1 | 2 | 10 | 0 | 30.52 | 33.46 | 33.23 | 30.22 |
| 1 | 2 | 100 | 0 | 5.01 | 5.59 | 5.27 | 5.02 |
| 10 | 20 | 1 | 0 | 302.29 | 332.82 | 332.81 | 302.71 |
| 10 | 20 | 10 | 0 | 48.06 | 51.47 | 51.20 | 48.14 |
| 10 | 20 | 100 | 0 | 23.02 | 23.65 | 23.30 | 23.02 |
| 50 | 100 | 1 | 0 | 382.55 | 412.85 | 412.85 | 382.97 |
| 50 | 100 | 10 | 0 | 128.55 | 131.82 | 131.52 | 128.58 |
| 50 | 100 | 100 | 0 | 103.12 | 103.76 | 103.40 | 103.17 |
| 100 | 200 | 1 | 0 | 482.03 | 512.55 | 512.57 | 482.47 |
| 100 | 200 | 10 | 0 | 228.55 | 231.83 | 231.54 | 228.57 |
| 100 | 200 | 100 | 0 | 203.13 | 203.75 | 203.40 | 203.16 |

## Throughput (calls/s), payload 16384 B

| delay ms | RTT ms | Mbit/s | loss % | B1 | B2 | B3 | QSAM |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 1 | 2 | 1 | 0 | 5 | 4 | 4 | 5 |
| 1 | 2 | 10 | 0 | 63 | 54 | 54 | 64 |
| 1 | 2 | 100 | 0 | 695 | 577 | 570 | 698 |
| 10 | 20 | 1 | 0 | 5 | 4 | 4 | 5 |
| 10 | 20 | 10 | 0 | 61 | 52 | 53 | 57 |
| 10 | 20 | 100 | 0 | 692 | 568 | 569 | 691 |
| 50 | 100 | 1 | 0 | 4 | 4 | 4 | 4 |
| 50 | 100 | 10 | 0 | 61 | 42 | 42 | 61 |
| 50 | 100 | 100 | 0 | 244 | 250 | 250 | 244 |
| 100 | 200 | 1 | 0 | 4 | 4 | 4 | 4 |
| 100 | 200 | 10 | 0 | 49 | 23 | 23 | 49 |
| 100 | 200 | 100 | 0 | 108 | 100 | 101 | 100 |


# Part 3: reconnect storms
# QSAM3 reconnect storms storm

Client and server in separate network namespaces joined by a veth pair, pinned to disjoint cores, no netem. The server runs in a systemd scope with CPUQuota=<quota>% (pinned to 2 hardware threads, so 200 % is no limit). A storm closes all pod connections at once and reopens them concurrently; a pod is ready after its first successful RPC. Background clients send 0 B unary RPCs back to back throughout.

## Environment

- git_commit: `d610164cbc374e1a2ba178caae86346355d3c060`
- git_dirty: `False`
- go_version: `go1.27.4`
- cpu_model: `12th Gen Intel(R) Core(TM) i3-12100`
- kernel: `7.0.0-44-generic`
- args: `['-role', 'client', '-fixture', '/home/budi/projects/qsam/build/fixture.json', '-server', '10.77.0.1', '-out', 'data/qsam7-20261216T135154Z/storm/q25', '-label', 'QSAM3 server CPUQuota=25%', '-storm', '-systems', 'B1,B2,B3,QSAM-nocache', '-storm-pods', '50,200', '-storm-n', '5', '-storm-warmup', '1', '-storm-gap', '5s', '-storm-timeout', '30s', '-storm-bg', '4']`

| quota % | run started (UTC) | server cgroup cpu.max | server cpus | client cpus |
| ---: | --- | --- | --- | --- |
| 25 | 2026-12-16T15:07:02Z | `2500 10000` | 2-3 | 4-5 |
| 50 | 2026-12-16T15:12:46Z | `5000 10000` | 2-3 | 4-5 |
| 100 | 2026-12-16T15:17:30Z | `10000 10000` | 2-3 | 4-5 |
| 200 | 2026-12-16T15:22:00Z | `20000 10000` | 2-3 | 4-5 |

Measured storms per cell: 5.

## Time to all pods ready (ms)

| quota % | pods | B1 | B2 | B3 | QSAM-nocache |
| ---: | ---: | ---: | ---: | ---: | ---: |
| 25 | 50 | 701.5 | 880.4 | 738.9 | 700.9 |
| 25 | 200 | 2740.1 | 3209.1 | 2800.3 | 2730.5 |
| 50 | 50 | 310.0 | 351.6 | 308.6 | 320.0 |
| 50 | 200 | 1138.2 | 1311.8 | 1151.4 | 1150.4 |
| 100 | 50 | 195.1 | 221.7 | 188.7 | 198.9 |
| 100 | 200 | 700.0 | 830.6 | 750.9 | 779.9 |
| 200 | 50 | 110.6 | 132.7 | 115.7 | 122.4 |
| 200 | 200 | 436.4 | 480.5 | 447.7 | 481.5 |

Median over storms. ">": at least one storm had pods that were not ready within the timeout, so the time includes waiting for them to give up.

## Pod ready time p50 (ms)

| quota % | pods | B1 | B2 | B3 | QSAM-nocache |
| ---: | ---: | ---: | ---: | ---: | ---: |
| 25 | 50 | 671.3 | 740.4 | 691.4 | 680.4 |
| 25 | 200 | 2581.7 | 2930.1 | 2611.2 | 2630.6 |
| 50 | 50 | 280.4 | 320.5 | 284.4 | 294.5 |
| 50 | 200 | 1082.5 | 1207.3 | 1083.3 | 1112.2 |
| 100 | 50 | 183.3 | 212.4 | 172.9 | 189.4 |
| 100 | 200 | 663.8 | 801.0 | 719.2 | 713.4 |
| 200 | 50 | 108.2 | 124.1 | 109.0 | 118.3 |
| 200 | 200 | 430.1 | 462.7 | 435.5 | 470.7 |

## Pod ready time p99 (ms)

| quota % | pods | B1 | B2 | B3 | QSAM-nocache |
| ---: | ---: | ---: | ---: | ---: | ---: |
| 25 | 50 | 731.4 | 921.5 | 761.7 | 751.2 |
| 25 | 200 | 2821.6 | 3220.3 | 2862.0 | 2861.0 |
| 50 | 50 | 311.5 | 370.4 | 320.3 | 350.8 |
| 50 | 200 | 1152.9 | 1313.8 | 1152.6 | 1221.5 |
| 100 | 50 | 207.5 | 233.2 | 197.6 | 220.1 |
| 100 | 200 | 748.6 | 881.3 | 780.2 | 821.5 |
| 200 | 50 | 113.4 | 134.8 | 120.3 | 134.9 |
| 200 | 200 | 444.8 | 499.7 | 474.1 | 498.0 |

Pooled over all pods of all storms; ∞: pods not ready within the timeout reach this percentile.

## Pods not ready (timed out or failed) / pods

| quota % | pods | B1 | B2 | B3 | QSAM-nocache |
| ---: | ---: | ---: | ---: | ---: | ---: |
| 25 | 50 | 0/250 | 0/250 | 0/250 | 0/250 |
| 25 | 200 | 0/1000 | 0/1000 | 0/1000 | 0/1000 |
| 50 | 50 | 0/250 | 0/250 | 0/250 | 0/250 |
| 50 | 200 | 0/1000 | 0/1000 | 0/1000 | 0/1000 |
| 100 | 50 | 0/250 | 0/250 | 0/250 | 0/250 |
| 100 | 200 | 0/1000 | 0/1000 | 0/1000 | 0/1000 |
| 200 | 50 | 0/250 | 0/250 | 0/250 | 0/250 |
| 200 | 200 | 0/1000 | 0/1000 | 0/1000 | 0/1000 |

Summed over storms; "err": failed RPC attempts, each retried after 100 ms.

## Background RPC p50: storm / baseline (µs baseline → storm)

| quota % | pods | B1 | QSAM-nocache |
| ---: | ---: | ---: | ---: |
| 25 | 50 | 2.0× (107 → 217) | 67.0× (132 → 8869) |
| 25 | 200 | 58.7× (107 → 6278) | 377.7× (133 → 50290) |
| 50 | 50 | 2.2× (106 → 231) | 5.8× (129 → 757) |
| 50 | 200 | 5.1× (103 → 531) | 6.5× (127 → 828) |
| 100 | 50 | 1.9× (103 → 193) | 5.1× (126 → 638) |
| 100 | 200 | 2.6× (103 → 263) | 25.1× (125 → 3147) |
| 200 | 50 | 36.8× (102 → 3766) | 6.6× (125 → 823) |
| 200 | 200 | 65.1× (103 → 6675) | 50.1× (125 → 6236) |

Background-RPC comparisons use B1, QSAM and QSAM-nocache only.

## Background RPC p99: storm / baseline (µs baseline → storm)

| quota % | pods | B1 | QSAM-nocache |
| ---: | ---: | ---: | ---: |
| 25 | 50 | 51.7× (9862 → 510229) | 48.6× (10015 → 486715) |
| 25 | 200 | 195.7× (9902 → 1937691) | 176.5× (9996 → 1764350) |
| 50 | 50 | 26.1× (7673 → 200161) | 21.1× (8574 → 180863) |
| 50 | 200 | 134.6× (7436 → 1000929) | 97.2× (8457 → 822234) |
| 100 | 50 | 43.7× (3264 → 142706) | 36.2× (3851 → 139462) |
| 100 | 200 | 196.9× (2892 → 569332) | 78.1× (3629 → 283336) |
| 200 | 50 | 167.0× (522 → 87225) | 91.4× (655 → 59858) |
| 200 | 200 | 851.6× (450 → 383113) | 511.6× (606 → 310053) |

Background-RPC comparisons use B1, QSAM and QSAM-nocache only. Ratio of the medians over storms of each window's percentile. Baseline: calls started in the quiet window before the storm; storm: calls started between the storm's start and the last pod being done.

## Background calls during a storm

| quota % | pods | B1 | QSAM-nocache |
| ---: | ---: | ---: | ---: |
| 25 | 50 | 58 | 50 |
| 25 | 200 | 80 | 37 |
| 50 | 50 | 62 | 57 |
| 50 | 200 | 31 | 65 |
| 100 | 50 | 66 | 54 |
| 100 | 200 | 122 | 67 |
| 200 | 50 | 23 | 55 |
| 200 | 200 | 24 | 44 |

Background-RPC comparisons use B1, QSAM and QSAM-nocache only. Median over storms of the calls started in the storm window; with few calls, the storm-window p99 is close to the maximum.

## Server CPU per storm, ms (per pod)

| quota % | pods | B1 | B2 | B3 | QSAM-nocache |
| ---: | ---: | ---: | ---: | ---: | ---: |
| 25 | 50 | 178 (3.56) | 223 (4.47) | 185 (3.71) | 177 (3.53) |
| 25 | 200 | 685 (3.42) | 803 (4.01) | 700 (3.50) | 674 (3.37) |
| 50 | 50 | 150 (3.00) | 174 (3.47) | 148 (2.96) | 148 (2.96) |
| 50 | 200 | 558 (2.79) | 648 (3.24) | 568 (2.84) | 555 (2.78) |
| 100 | 50 | 191 (3.83) | 226 (4.53) | 190 (3.80) | 183 (3.65) |
| 100 | 200 | 698 (3.49) | 830 (4.15) | 751 (3.75) | 712 (3.56) |
| 200 | 50 | 200 (4.00) | 257 (5.13) | 207 (4.14) | 193 (3.85) |
| 200 | 200 | 791 (3.96) | 916 (4.58) | 794 (3.97) | 757 (3.79) |

Median over storms; includes closing the old connections and serving the background RPCs during the storm.

## Client CPU per storm, ms (per pod)

| quota % | pods | B1 | B2 | B3 | QSAM-nocache |
| ---: | ---: | ---: | ---: | ---: | ---: |
| 25 | 50 | 194 (3.87) | 200 (4.00) | 193 (3.85) | 188 (3.76) |
| 25 | 200 | 760 (3.80) | 781 (3.90) | 803 (4.01) | 734 (3.67) |
| 50 | 50 | 206 (4.13) | 204 (4.08) | 206 (4.11) | 182 (3.65) |
| 50 | 200 | 779 (3.89) | 799 (4.00) | 768 (3.84) | 708 (3.54) |
| 100 | 50 | 211 (4.22) | 209 (4.18) | 209 (4.19) | 176 (3.51) |
| 100 | 200 | 823 (4.12) | 845 (4.23) | 826 (4.13) | 710 (3.55) |
| 200 | 50 | 219 (4.38) | 217 (4.33) | 224 (4.48) | 178 (3.56) |
| 200 | 200 | 871 (4.36) | 879 (4.40) | 880 (4.40) | 715 (3.58) |

The client process, background clients included.

## Systems

- **B1**: TLS 1.3 X25519MLKEM768, ML-DSA-65 mTLS, no per-RPC credential
- **B2**: TLS 1.3 X25519MLKEM768, ML-DSA-65 mTLS, ML-DSA-65 JWT
- **B3**: TLS 1.3 X25519MLKEM768, ML-DSA-65 mTLS, ML-DSA-65 JWT, server caches verified tokens
- **QSAM-nocache**: TLS 1.3 X25519MLKEM768 server-only (ML-DSA-65 cert), QSAM body=false resp=false, server credential cache off, cred_B from registry
