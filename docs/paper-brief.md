# QSAM paper brief

Everything needed to write the paper. Experiments are finished; nothing
below needs re-running.

## The system

QSAM (Quantum-Safe Authentication for Microservices) authenticates gRPC
services to each other with ML-KEM instead of signatures. An issuer
signs each service's ML-KEM key once at enrolment; two services then
establish a channel key with ML-KEM; every RPC afterwards carries a
32-byte MAC tag instead of a multi-kilobyte signed token. It runs at the
application layer over unmodified TLS 1.3, as a pair of gRPC
interceptors. Protocol spec: `docs/protocol.md`.

## Baselines

| ID | Channel | Per-RPC credential |
| --- | --- | --- |
| B0 | TLS 1.3, ECDSA P-256 mTLS | ES256 JWT (classical reference) |
| B1 | TLS 1.3 hybrid KEX, ML-DSA-65 mTLS | none (mTLS identity only) |
| B2 | TLS 1.3 hybrid KEX, ML-DSA-65 mTLS | ML-DSA-65 bearer token |
| QSAM | TLS 1.3 hybrid KEX, server-only | QSAM handshake + 32 B tag |

B2 is the main comparison: what a team gets today by swapping in PQ
algorithms without redesign. B1 has no per-call credential at all, so it
is not a like-for-like comparison on per-RPC cost — say so.

## Environment

Go 1.27.4 (ML-DSA arrived in `crypto/mldsa`, and ML-DSA certificates in
`crypto/tls` and `crypto/x509`, in Go 1.27 — worth a sentence, since it
is why this is implementable in pure Go today). Ubuntu, one machine,
client and server in separate processes in separate network namespaces
joined by a veth pair, pinned to disjoint cores (client 4-7),
performance governor, turbo off. Three repetitions for QSAM1/QSAM2,
five storms per condition for QSAM3, three repetitions for QSAM4, five
for the micro-benchmarks. No TLS session resumption is configured for
any system: Go's client session cache is left nil, so every reconnect
is a full handshake throughout.

## Results

Run folders under `data/`, each with `summary.md`.

### QSAM1 connection setup, QSAM2 per-RPC (`data/20261205T024218Z`)

Setup, per connection:

| | p50 latency | server CPU | bytes C->S | bytes S->C | total |
| --- | ---: | ---: | ---: | ---: | ---: |
| QSAM | 4.08 ms | 2.72 ms | 7,755 B | 11,754 B | 19,509 B |
| B1 | 4.75 ms | 3.03 ms | 10,647 B | 10,553 B | 21,200 B |
| B2 | 5.18 ms | 3.38 ms | 14,323 B | 10,553 B | 24,876 B |

Report both directions. QSAM sends 27% fewer bytes client-to-server but
*more* back, so the honest headline is 8% fewer total bytes than B1 and
22% fewer than B2 -- not 27%.

The credential cache saves about 0.37 ms of server CPU per setup
(QSAM without it: 3.09 ms).

Per RPC, added over B1, 0 B payload:

| | added latency | added bytes | throughput |
| --- | ---: | ---: | ---: |
| QSAM | +15.5 us | +66 B | 30,452 calls/s |
| B2 | +421 us | +3,701 B | 3,098 calls/s |

(B1 itself: 42,656 calls/s.)

**Important caveat.** B2 re-verifies the token on every call: the
verifier in `baselines/bearer/token.go` calls `Verify` per request with
no verification cache, and ML-DSA-65 verification alone is 279 us, so
roughly two thirds of B2's +421 us is uncached signature verification.
A deployment that cached verification results per token would close
much of the latency and throughput gap. The byte overhead (+3.7 kB per
call) is unavoidable regardless, and the slow-link results below are
bytes-bound rather than CPU-bound, so those are the robust claims.
Decided: no further experiments. State the limitation plainly and lead
the per-call section on bytes rather than latency. The pattern holds at 1 KiB and 16 KiB
payloads: QSAM +16-19 us and +52-79 B throughout.

Reproducibility: an independent run two days earlier
(`data/20261203T030154Z`) agrees within about 2% on every figure. Worth
one sentence in the paper.

### Micro-benchmarks (`data/20261205T025509Z-micro`)

ML-KEM-768 encapsulate 61.8 us, decapsulate 91.4 us. ML-DSA-65 sign
about 1.01 ms, verify 279 us. QSAM tag 1.25 us. QSAM handshake 494 us
server side, 173 us client side.

### QSAM3 reconnect storms (`data/qsam3-20261205T073843Z`)

Server under a cgroup CPU quota, 10 ms quota period. Time until all
pods are ready again after a simultaneous reconnect, 200 pods:

| server CPU | B1 | B2 | QSAM | vs B1 | vs B2 |
| ---: | ---: | ---: | ---: | ---: | ---: |
| 25% | 2,591 ms | 3,070 ms | 2,160 ms | -17% | -30% |
| 50% | 1,162 | 1,318 | 1,011 | -13% | -23% |
| 100% | 663 | 795 | 609 | -8% | -23% |
| 200% | 393 | 457 | 347 | -12% | -24% |

Same ordering at 50 and 100 pods. Zero failed or timed-out reconnects
across all 7,200.

**The comparison is not yet fair.** Almost all of QSAM's lead is its
credential cache. Without it, QSAM beats B1 by 4.2%, 2.7%, 2.2% and
1.1% at the four quotas (200 pods: 2,480.8 ms against 2,590.5 ms at
25%). Meanwhile B1 and B2 have no equivalent mechanism available,
because their identity check happens inside TLS and TLS session
resumption is switched off for every system. The fair experiment would enable a client session cache for all
systems, so B1 and B2 could skip certificate verification on reconnect
too. Decided: not run. Report QSAM-nocache as the headline, present
the cache as a separate, clearly labelled optimisation that benefits
restarting pods but not newly scaled-out ones, and name the missing
experiment in the limitations.

Caveats: background-traffic impact is a secondary result only, since
each storm window contains only 35-170 background calls; report p99
pooled across the five storms. B0 and B2 background baselines are
already degraded at low quotas, so compare only B1, QSAM and
QSAM-nocache. An earlier run at the default 100 ms quota period is also
in the repo (`qsam3-20261205T033556Z`) and shows how the quota period
distorts small storms — useful for one sentence on methodology.

### QSAM4 network conditions (`data/qsam4-20261205T140300Z`, 3 reps)

The headline trade: QSAM's setup costs exactly one extra round trip,
and saves about 3.7 kB and 0.42 ms on every call thereafter.

- Slow links: at 1 Mbit/s, 1 ms delay, 0 B payload, QSAM sustains 708
  calls/s against B2's 32 — about 22x. At 10 Mbit/s, 7,110 against 318.
- Setup at 100 ms delay / 100 Mbit/s: QSAM 1,006.6 ms, B1 807.3 ms —
  exactly one extra RTT. Fetching the peer credential first adds a
  second.
- On slow, short-delay links QSAM sets up *faster* than B1 (1 Mbit/s,
  1 ms: 187.6 ms against 198.4 ms), because it sends fewer bytes.
- Break-even against B2, computed within single network cells at
  100 Mbit/s and no loss: at 20 ms RTT, QSAM pays 19.3 ms more at setup
  (106.7 against 87.4) and saves 0.57 ms per call (20.62 against
  21.19), so it breaks even after about **34 calls**. At 200 ms RTT:
  199.3 ms extra, 0.54 ms saved, about **369 calls**. On slow links it
  is ahead immediately. This deserves its own figure. Do not mix
  loopback per-call savings with networked setup deltas, which gives
  the wrong answer.

Caveats: setup p99 under 1% loss reflects TCP retransmission timeouts,
not the protocols — report p50 and the share of setups delayed past
p50+200 ms (all systems land at 1-20%, and the differences are within
noise at 90 setups per cell). Also, at 1 Mbit/s throughput is *higher*
with 1% loss than without, because loss keeps the netem queue short;
worth a footnote so a reader does not think it is an error.

### QSAM5 issuer independence (`data/qsam5-*`)

QSAM works unchanged with any issuer. The handshake and interceptor
code is byte-identical across issuers (empty diff recorded in
`codepath.txt`, plus six passing tests, including one that rejects a
peer trusting a different issuer and one that checks the core packages
depend on no signature algorithm).

| Issuer | credential | verify | setup p50 | server CPU |
| --- | ---: | ---: | ---: | ---: |
| ML-DSA-44 | 3,699 B | 178 us | 4.13 ms | 2.98 ms |
| ML-DSA-65 (default) | 4,588 B | 280 us | 4.33 ms | 3.07 ms |
| ML-DSA-87 | 5,906 B | 452 us | 4.79 ms | 3.33 ms |
| Ed25519 (classical ref.) | 1,341 B | 79 us | 3.82 ms | 2.75 ms |

Measured with the credential cache off, so these are worst-case. The
issuer affects one-time setup only; per-RPC cost is identical. No X.509
variant: Go 1.27 cannot carry an ML-KEM key in an X.509 certificate.
QTIM (a threshold ML-DSA issuer, the author's companion paper) drops in
unchanged because it emits standard ML-DSA-65 signatures.

### QSAM6 formal analysis (`formal/`)

Tamarin 1.12.0, Maude 3.5.1. Every security property is machine-checked
over the real handshake with real derived keys:

| Property | Lemma | Theory |
| --- | --- | --- |
| Key secrecy, A's side | `secrecy_channel_key` | handshake |
| Key secrecy, B's side | `secrecy_channel_key_B` | handshake |
| A authenticates B, injectively | `injective_agreement_B_to_A` | handshake |
| B authenticates A | `agreement_A_to_B` | bauth |
| Channel binding | `channel_binding` | bauth |
| TLS exporter binding | `tls_exporter_binding` | handshake |

Plus executability checks in each theory. Adversary: controls the
network, may be either endpoint of the TLS session, may reveal
long-term decapsulation keys, may forge or rebind credentials.

B gets no explicit proof of A's identity during the handshake, so
B-side authentication rests on `secrecy_channel_key_B` -- the key B
derives in a session naming A is unknown to the adversary -- which is
what makes the first valid tag authenticate A. `agreement_A_to_B`
states that directly.

**What is not covered.** The `bauth` theory models one call per
channel; its per-call rules consume their session state rather than
looping. Protection against replaying a tag *within* a channel
therefore rests on the sequence window of spec Section 5.3, which is
not machine-checked. The `rpc` theory does model the loop and the
window, but two of its lemmas exhausted a 3.5 GB heap, and its
`composition_session_exists` is vacuous by construction. Say this
plainly; do not cite the rpc theory as a result.

Timings and the reason the model is split across theories are in
`formal/README.md`.

## Positioning

The novelty is not KEM-based authentication — KEMTLS (Celi, Schwabe,
Stebila, Wiggers) did that, and it is now the IETF individual draft
AuthKEM (`draft-celi-wiggers-tls-authkem-07`, May 2026) with a
companion AuthKEM-PSK (`draft-wiggers-tls-authkem-psk-05`). Both use
experimental code points and require a modified TLS stack.

What is new in QSAM:

1. Application-layer KEM authentication for gRPC over unmodified TLS,
   so it deploys today.
2. Issuer-agnostic credentials, demonstrated across four issuers with
   no code change, and proved for a generic signature scheme.
3. Per-RPC authentication as a 32 B tag that fits HPACK and the gRPC
   metadata limits.
4. Evaluation under microservice conditions — pod churn, reconnect
   storms, CPU-limited servers, constrained links — which KEMTLS and
   AuthKEM did not measure.

Expect the first reviewer question to be whether composing a KEM
handshake at the application layer with TLS underneath is sound, and
whether the channel binding is tight. The verified lemmas answer it.

## Limitations to state openly

- A MAC gives no non-repudiation. Audit-heavy deployments would need an
  occasional signed record. Not implemented, not measured -- say so
  rather than implying it was evaluated.
- Key-compromise impersonation is not claimed, and the lemmas exclude
  it explicitly.
- Forward secrecy is inherited from TLS and is not modelled.
- B retains an ML-DSA-65 TLS certificate, so it still pays one
  signature per connection; KEMTLS avoids this and QSAM does not.
- One machine with split processes, not a real cluster.
- No TLS session resumption anywhere, which disadvantages B1 and B2 in
  the storm experiment (above).
- B2's per-call CPU is uncached signature verification (above).

## Settled: no further experiments

Two fairness improvements were considered and deliberately not run: a
cached-verifier B2 variant, and the storm experiment with TLS session
resumption enabled for every system. Both are named in the limitations
instead. Do not propose them again.

## Open decisions

- **Venue.** Not settled. Must be subscription / no APC, and the author
  prefers to look beyond Elsevier, Springer and IEEE. Leading
  candidate: International Journal of Network Management (Wiley) —
  hybrid so the subscription route is free, free-format submission, no
  page limit, and its scope is defined by the same IFIP WG6.6 taxonomy
  as TNSM and JNSM; the drawback is modest citation metrics (5-year IF
  around 2.1) and a small annual volume. Alternatives considered: IEEE
  TNSM (Q1, but only 10 free pages, which would force heavy cuts) and
  Springer JNSM (fast, no page limit, scope demands a management
  framing). Verify the current quartile on Scimago before committing.
- **Authorship.** Not settled. Bagus Santoso is the natural owner of
  the formal section and has not yet been approached about QSAM.
- **Framing.** Whichever venue: lead on managing service identity and
  authentication across a fleet — enrolment, rekeying, recovery from
  reconnect storms, behaviour across network conditions — with the
  cryptography as the mechanism rather than the headline.

## Working conventions

Commits under `I Wayan Budi Sentana <budisentana@pnb.ac.id>`, no
co-author or tool trailers, and no mention of AI assistance in
committed files. The author runs every `sudo` step himself.
