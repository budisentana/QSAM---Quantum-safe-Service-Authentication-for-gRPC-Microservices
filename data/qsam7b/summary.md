# QSAM7 summary

# Part 3: reconnect storms
# QSAM3 reconnect storms storm

Client and server in separate network namespaces joined by a veth pair, pinned to disjoint cores, no netem. The server runs in a systemd scope with CPUQuota=<quota>% (pinned to 2 hardware threads, so 200 % is no limit). A storm closes all pod connections at once and reopens them concurrently; a pod is ready after its first successful RPC. Background clients send 0 B unary RPCs back to back throughout.

## Environment

- git_commit: `009151f0569ada227520c5f816012f98fcf71b8d`
- git_dirty: `False`
- go_version: `go1.27.4`
- cpu_model: `12th Gen Intel(R) Core(TM) i3-12100`
- kernel: `7.0.0-44-generic`
- args: `['-role', 'client', '-fixture', '/home/budi/projects/qsam/build/fixture.json', '-server', '10.77.0.1', '-out', 'data/qsam7b/storm/q25', '-label', 'QSAM3 server CPUQuota=25%', '-storm', '-systems', 'B0,B1,B2,B3,QSAM,QSAM-nocache', '-storm-pods', '50,200', '-storm-n', '5', '-storm-warmup', '1', '-storm-gap', '5s', '-storm-timeout', '30s', '-storm-bg', '4']`

| quota % | run started (UTC) | server cgroup cpu.max | server cpus | client cpus |
| ---: | --- | --- | --- | --- |
| 25 | 2026-12-16T15:34:37Z | `2500 10000` | 2-3 | 4-7 |
| 50 | 2026-12-16T15:42:36Z | `5000 10000` | 2-3 | 4-7 |
| 100 | 2026-12-16T15:49:35Z | `10000 10000` | 2-3 | 4-7 |
| 200 | 2026-12-16T15:56:12Z | `20000 10000` | 2-3 | 4-7 |

Measured storms per cell: 5.

## Time to all pods ready (ms)

| quota % | pods | B0 | B1 | B2 | B3 | QSAM | QSAM-nocache |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 25 | 50 | 270.3 | 640.1 | 812.1 | 660.0 | 550.9 | 609.3 |
| 25 | 200 | 920.2 | 2388.8 | 2861.1 | 2400.2 | 2029.7 | 2390.3 |
| 50 | 50 | 137.2 | 298.7 | 368.5 | 330.2 | 260.4 | 311.2 |
| 50 | 200 | 480.2 | 1128.2 | 1380.5 | 1219.4 | 980.1 | 1143.0 |
| 100 | 50 | 73.0 | 170.7 | 225.7 | 182.2 | 161.9 | 180.0 |
| 100 | 200 | 273.4 | 706.9 | 842.7 | 712.7 | 600.8 | 709.5 |
| 200 | 50 | 41.3 | 104.9 | 124.8 | 107.0 | 89.5 | 110.1 |
| 200 | 200 | 150.3 | 394.6 | 455.8 | 407.4 | 349.2 | 393.7 |

Median over storms. ">": at least one storm had pods that were not ready within the timeout, so the time includes waiting for them to give up.

## Pod ready time p50 (ms)

| quota % | pods | B0 | B1 | B2 | B3 | QSAM | QSAM-nocache |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 25 | 50 | 231.3 | 599.6 | 680.8 | 620.1 | 519.9 | 561.7 |
| 25 | 200 | 831.2 | 2259.9 | 2620.0 | 2279.7 | 1872.4 | 2250.4 |
| 50 | 50 | 120.7 | 251.6 | 327.6 | 282.8 | 239.9 | 290.8 |
| 50 | 200 | 421.0 | 1073.4 | 1170.4 | 1042.6 | 901.3 | 1083.5 |
| 100 | 50 | 64.1 | 160.2 | 200.8 | 168.9 | 144.0 | 174.1 |
| 100 | 200 | 242.6 | 672.6 | 790.7 | 676.8 | 542.2 | 680.5 |
| 200 | 50 | 37.5 | 98.7 | 114.5 | 100.6 | 86.7 | 104.5 |
| 200 | 200 | 140.3 | 369.0 | 439.5 | 386.4 | 336.4 | 369.6 |

## Pod ready time p99 (ms)

| quota % | pods | B0 | B1 | B2 | B3 | QSAM | QSAM-nocache |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 25 | 50 | 279.4 | 690.0 | 860.9 | 681.3 | 571.7 | 640.0 |
| 25 | 200 | 932.0 | 2480.2 | 2930.6 | 2480.5 | 2061.1 | 2460.5 |
| 50 | 50 | 160.3 | 357.7 | 410.2 | 331.8 | 280.6 | 320.9 |
| 50 | 200 | 480.6 | 1280.7 | 1442.0 | 1262.2 | 1030.7 | 1218.9 |
| 100 | 50 | 78.8 | 190.9 | 230.0 | 195.2 | 171.2 | 195.1 |
| 100 | 200 | 288.6 | 727.7 | 860.5 | 731.6 | 630.9 | 748.1 |
| 200 | 50 | 43.6 | 110.0 | 136.3 | 112.5 | 97.9 | 114.0 |
| 200 | 200 | 158.4 | 414.1 | 471.9 | 429.2 | 394.8 | 419.4 |

Pooled over all pods of all storms; ∞: pods not ready within the timeout reach this percentile.

## Pods not ready (timed out or failed) / pods

| quota % | pods | B0 | B1 | B2 | B3 | QSAM | QSAM-nocache |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 25 | 50 | 0/250 | 0/250 | 0/250 | 0/250 | 0/250 | 0/250 |
| 25 | 200 | 0/1000 | 0/1000 | 0/1000 | 0/1000 | 0/1000 | 0/1000 |
| 50 | 50 | 0/250 | 0/250 | 0/250 | 0/250 | 0/250 | 0/250 |
| 50 | 200 | 0/1000 | 0/1000 | 0/1000 | 0/1000 | 0/1000 | 0/1000 |
| 100 | 50 | 0/250 | 0/250 | 0/250 | 0/250 | 0/250 | 0/250 |
| 100 | 200 | 0/1000 | 0/1000 | 0/1000 | 0/1000 | 0/1000 | 0/1000 |
| 200 | 50 | 0/250 | 0/250 | 0/250 | 0/250 | 0/250 | 0/250 |
| 200 | 200 | 0/1000 | 0/1000 | 0/1000 | 0/1000 | 0/1000 | 0/1000 |

Summed over storms; "err": failed RPC attempts, each retried after 100 ms.

## Background RPC p50: storm / baseline (µs baseline → storm)

| quota % | pods | B1 | QSAM | QSAM-nocache |
| ---: | ---: | ---: | ---: | ---: |
| 25 | 50 | 1.4× (109 → 152) | 2.2× (132 → 291) | 10.0× (133 → 1336) |
| 25 | 200 | 1.4× (109 → 152) | 68.5× (132 → 9023) | 18.9× (132 → 2485) |
| 50 | 50 | 1.2× (100 → 123) | 1.2× (126 → 150) | 9.2× (127 → 1168) |
| 50 | 200 | 3.6× (95 → 345) | 11.1× (125 → 1386) | 3.0× (125 → 378) |
| 100 | 50 | 1.6× (106 → 175) | 1.5× (128 → 194) | 2.8× (128 → 363) |
| 100 | 200 | 6.6× (106 → 701) | 13.8× (127 → 1758) | 95.5× (127 → 12160) |
| 200 | 50 | 1.6× (105 → 164) | 6.5× (126 → 825) | 3.8× (126 → 484) |
| 200 | 200 | 5.9× (105 → 622) | 5.6× (126 → 709) | 7.1× (127 → 902) |

Background-RPC comparisons use B1, QSAM and QSAM-nocache only.

## Background RPC p99: storm / baseline (µs baseline → storm)

| quota % | pods | B1 | QSAM | QSAM-nocache |
| ---: | ---: | ---: | ---: | ---: |
| 25 | 50 | 40.4× (9850 → 398431) | 42.0× (10023 → 421387) | 35.5× (10031 → 356612) |
| 25 | 200 | 156.1× (9795 → 1528917) | 98.6× (9986 → 984691) | 141.8× (9951 → 1410936) |
| 50 | 50 | 30.2× (7732 → 233214) | 14.8× (8881 → 131801) | 18.5× (9221 → 170184) |
| 50 | 200 | 127.3× (7089 → 902697) | 53.8× (8462 → 455561) | 69.7× (8364 → 583385) |
| 100 | 50 | 38.2× (3148 → 120310) | 16.9× (4116 → 69705) | 20.4× (4072 → 83218) |
| 100 | 200 | 152.6× (3057 → 466452) | 96.0× (3771 → 361866) | 87.1× (3639 → 316844) |
| 200 | 50 | 194.6× (401 → 78027) | 123.7× (565 → 69936) | 71.2× (567 → 40356) |
| 200 | 200 | 828.4× (338 → 279753) | 486.8× (495 → 241068) | 241.2× (492 → 118750) |

Background-RPC comparisons use B1, QSAM and QSAM-nocache only. Ratio of the medians over storms of each window's percentile. Baseline: calls started in the quiet window before the storm; storm: calls started between the storm's start and the last pod being done.

## Background calls during a storm

| quota % | pods | B1 | QSAM | QSAM-nocache |
| ---: | ---: | ---: | ---: | ---: |
| 25 | 50 | 101 | 76 | 49 |
| 25 | 200 | 110 | 58 | 72 |
| 50 | 50 | 114 | 176 | 89 |
| 50 | 200 | 90 | 126 | 66 |
| 100 | 50 | 66 | 123 | 42 |
| 100 | 200 | 47 | 81 | 41 |
| 200 | 50 | 99 | 46 | 70 |
| 200 | 200 | 68 | 76 | 81 |

Background-RPC comparisons use B1, QSAM and QSAM-nocache only. Median over storms of the calls started in the storm window; with few calls, the storm-window p99 is close to the maximum.

## Server CPU per storm, ms (per pod)

| quota % | pods | B0 | B1 | B2 | B3 | QSAM | QSAM-nocache |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 25 | 50 | 69 (1.38) | 160 (3.20) | 205 (4.10) | 168 (3.35) | 140 (2.81) | 151 (3.02) |
| 25 | 200 | 232 (1.16) | 597 (2.99) | 717 (3.59) | 603 (3.01) | 508 (2.54) | 596 (2.98) |
| 50 | 50 | 69 (1.37) | 146 (2.93) | 176 (3.52) | 163 (3.27) | 126 (2.53) | 145 (2.91) |
| 50 | 200 | 229 (1.14) | 559 (2.79) | 687 (3.44) | 595 (2.97) | 480 (2.40) | 561 (2.80) |
| 100 | 50 | 76 (1.52) | 173 (3.47) | 223 (4.46) | 182 (3.64) | 160 (3.20) | 179 (3.58) |
| 100 | 200 | 277 (1.38) | 707 (3.53) | 845 (4.23) | 715 (3.58) | 596 (2.98) | 687 (3.43) |
| 200 | 50 | 81 (1.61) | 207 (4.14) | 248 (4.95) | 209 (4.18) | 159 (3.18) | 200 (4.00) |
| 200 | 200 | 288 (1.44) | 775 (3.87) | 908 (4.54) | 801 (4.00) | 655 (3.27) | 758 (3.79) |

Median over storms; includes closing the old connections and serving the background RPCs during the storm.

## Client CPU per storm, ms (per pod)

| quota % | pods | B0 | B1 | B2 | B3 | QSAM | QSAM-nocache |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 25 | 50 | 84 (1.68) | 186 (3.71) | 209 (4.18) | 187 (3.74) | 183 (3.65) | 190 (3.80) |
| 25 | 200 | 334 (1.67) | 708 (3.54) | 760 (3.80) | 724 (3.62) | 699 (3.50) | 718 (3.59) |
| 50 | 50 | 82 (1.65) | 186 (3.73) | 188 (3.77) | 188 (3.76) | 185 (3.69) | 174 (3.49) |
| 50 | 200 | 323 (1.61) | 704 (3.52) | 751 (3.75) | 763 (3.81) | 678 (3.39) | 690 (3.45) |
| 100 | 50 | 82 (1.65) | 178 (3.57) | 185 (3.69) | 212 (4.24) | 174 (3.48) | 171 (3.42) |
| 100 | 200 | 307 (1.54) | 726 (3.63) | 740 (3.70) | 777 (3.89) | 680 (3.40) | 679 (3.39) |
| 200 | 50 | 78 (1.55) | 196 (3.93) | 200 (4.01) | 201 (4.03) | 173 (3.46) | 178 (3.56) |
| 200 | 200 | 325 (1.62) | 754 (3.77) | 827 (4.13) | 818 (4.09) | 683 (3.41) | 690 (3.45) |

The client process, background clients included.

## Systems

- **B0**: TLS 1.3 X25519, ECDSA P-256 mTLS, ES256 JWT
- **B1**: TLS 1.3 X25519MLKEM768, ML-DSA-65 mTLS, no per-RPC credential
- **B2**: TLS 1.3 X25519MLKEM768, ML-DSA-65 mTLS, ML-DSA-65 JWT
- **B3**: TLS 1.3 X25519MLKEM768, ML-DSA-65 mTLS, ML-DSA-65 JWT, server caches verified tokens
- **QSAM**: TLS 1.3 X25519MLKEM768 server-only (ML-DSA-65 cert), QSAM body=false resp=false, cred_B from registry
- **QSAM-nocache**: TLS 1.3 X25519MLKEM768 server-only (ML-DSA-65 cert), QSAM body=false resp=false, server credential cache off, cred_B from registry
