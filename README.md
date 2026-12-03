# QSAM

QSAM (Quantum-Safe Authentication for Microservices) is a gRPC library
that authenticates services to each other with ML-KEM instead of
signatures. An issuer signs each service's ML-KEM-768 key once, at
enrolment. Two services then set up a channel key with ML-KEM over a
TLS 1.3 connection, and every RPC carries only a short HMAC tag.
QSAM needs no change to TLS or to grpc-go.

The protocol is specified in [`docs/protocol.md`](docs/protocol.md)
(v0.1, draft).

## Status

Phase 0: project setup.

- Credential format (spec Section 3) and an ML-DSA-65 issuer: done.
- Baselines B1 and B2 channel (TLS 1.3, X25519MLKEM768, ML-DSA-65 mutual
  TLS): done, with a test that proves it from the wire (below).
- Handshake and key schedule (Section 4), per-RPC tags with replay
  window (Section 5, default mode), credential fetch (Section 5.4) and
  rekeying (Section 6): done.
- Baselines B0 (ECDSA P-256 mTLS over X25519, ES256 JWT) and B2 (B1's
  channel plus an ML-DSA-65 JWT): done.
- Optional modes of Section 5.2 (body binding, response tags): done.
- First measurement run (single host, loopback):
  `data/20261203T020500Z/summary.md`. See `experiments/README.md`.

## Layout

| Path | Contents |
| --- | --- |
| `qsam/credential` | Credential encoding, verification, ML-DSA-65 CA |
| `qsam/handshake` | Establish and Credentials RPCs, key schedule, sessions, rekeying |
| `qsam/interceptor` | gRPC interceptors: per-RPC tags and their checks |
| `qsam/registry` | Credential lookup interface |
| `qsam/qsampb` | Generated code for `proto/qsam/v1/qsam.proto` (Section 7) |
| `qsam/internal/replay` | 1,024-entry sliding replay window |
| `qsam/internal/qsamtest` | End-to-end test environment |
| `proto/` | Protobuf service definition |
| `scripts/` | Code generation and test-vector cross-check |
| `baselines/b0`, `b1`, `b2` | Comparison configurations (Section 10) |
| `baselines/bearer` | ES256 / ML-DSA-65 JWT bearer tokens and their gRPC interceptors |
| `internal/pqpki` | ML-DSA-65 X.509 PKI and TLS 1.3 configurations |
| `internal/tlswire` | Test-only TLS 1.3 handshake inspector |
| `experiments/` | Benchmark drivers |
| `formal/` | Formal models |
| `analysis/` | Result processing |
| `data/` | Raw results |

## Requirements

- Go 1.27. `go.mod` declares `go 1.27` and `toolchain go1.27.4`, so the
  `go` command downloads Go 1.27.4 for this repository only; the system
  Go installation is not changed.
- All cryptography is from the Go standard library: `crypto/mlkem`
  (ML-KEM-768), `crypto/mldsa` (ML-DSA-65), `crypto/x509` and
  `crypto/tls` (ML-DSA-65 certificates, X25519MLKEM768).
- `google.golang.org/grpc` v1.85.0.

Go version used for the results in this repository:

```
$ go version
go version go1.27.4 linux/amd64
```

If your Go environment sets `GOTOOLCHAIN=local` (check with
`go env GOTOOLCHAIN`), the toolchain line is ignored. Run commands with
`GOTOOLCHAIN=auto` instead, for example `GOTOOLCHAIN=auto go test ./...`.
This affects only that command.

## Running the tests

```sh
go build ./...
go test ./...
```

Run only the credential tests, verbosely:

```sh
go test -v ./qsam/credential
```

The signed bytes (`tbs`) of a fixed credential are pinned in
`qsam/credential/testdata/tbs_golden.hex`. If the encoding is changed
on purpose, regenerate the file with:

```sh
go test ./qsam/credential -run TestTBSGolden -update
```

Run everything with the race detector:

```sh
go test -race ./...
```

## Using QSAM

```go
// Server (B): serverTLS is TLS 1.3 transport credentials.
hs, _ := handshake.NewServer(handshake.ServerConfig{Identity: idB, Trust: trust})
gs := grpc.NewServer(interceptor.ServerOptions(hs, serverTLS)...)
hs.Register(gs)

// Client (A): one handshake.Client per ClientConn.
hc, _ := handshake.NewClient(handshake.ClientConfig{
	Identity: idA, Trust: trust, ServerID: "payments.prod"})
cc, _ := grpc.NewClient(addr, interceptor.DialOptions(hc, clientTLS)...)
```

Handlers read the authenticated caller with `interceptor.PeerServiceID(ctx)`.
QSAM wraps the TLS credentials to bind sessions to their TLS connection,
so a connection's `peer.AuthInfo` is a `handshake.AuthInfo` (embedding
`credentials.TLSInfo`). Use `handshake.TLSState(ctx)` to read the TLS
state.

The optional modes are set with `handshake.Mode{BodyBinding, ResponseTags}`
in both `ServerConfig.Mode` and `ClientConfig.Mode`; the two sides must
match.

- **Body binding:** the request tag also covers `H(request_bytes)`. It
  hashes the exact bytes on the wire, through a codec wrapper, without
  encoding any message twice.
- **Response tags:** the server tags OK unary responses with `K_s2c`
  (and `H(response_bytes)` under body binding) in the trailer
  `qsam-rtag-bin`, and the client rejects a response whose tag is
  missing or wrong.

Implementation choices not fixed by the spec:

- One `handshake.Client` per `grpc.ClientConn`, which is assumed to use
  one TLS connection at a time (grpc-go's default `pick_first`).
- Sessions are bound to TLS connections through the wrapped transport
  credentials, not a gRPC stats handler: gRPC calls stats handlers on
  every RPC event, which cost about 7.5 µs of latency and 17 µs of CPU
  per call in our measurements.
- If grpc-go moves to a new TLS connection before the client notices, a
  unary RPC is rejected because the old sid is unknown on the new
  connection. The client then re-handshakes and retries once. It does this
  only when `grpc.Peer` shows the RPC used a different connection, where
  the server cannot have run a handler. Streams are not retried.
- Streams are tagged once, when they open, so under body binding their
  tags cover no body. Response tags apply to OK unary responses only,
  not to errors or streams.
- The response tag uses the request tag's formula with `K_s2c` and the
  request's `seq`, and travels in a new trailer key, `qsam-rtag-bin`.
- Under body binding, QSAM's client interceptor should be the last in
  the chain, because it passes on an already encoded request.
- The server keeps at most 8 sessions per TLS connection.
- The server caches verified client credentials (on by default;
  `ServerConfig.DisableCredentialCache`). The key is SHA-256 of the full
  credential encoding, so any change is a miss. A hit skips only the
  issuer signature check; every other check of Section 3.3 still runs,
  and entries expire at `not_after` plus the 60 s skew.
- The rekey 5 minutes before a credential's `not_after` happens once per
  session; credential rotation is out of scope (Section 1).

## Test vectors

`qsam/credential/testdata/tbs_golden.hex` (credential signed bytes) and
`qsam/handshake/testdata/key_schedule_v1.json` (transcript hash, key
schedule, `conf_B` and RPC tag) are language-neutral test vectors.
`scripts/crosscheck_vectors.py` recomputes both from the spec with the
Python standard library only:

```sh
python3 scripts/crosscheck_vectors.py
```

## Regenerating protobuf code

```sh
./scripts/gen-proto.sh
```

This builds pinned versions of `buf`, `protoc-gen-go` and
`protoc-gen-go-grpc` into a temporary directory and removes them
afterwards. The generated code is committed, so building does not need it.
`buf.yaml` turns off the naming lint rules that would rename the
services in Section 7 (for example `qsam.v1.Credentials/Get`).

## Baselines

| ID | Channel | Per-RPC credential | Token size |
| --- | --- | --- | --- |
| B0 | TLS 1.3, X25519, ECDSA P-256 mTLS | ES256 JWT | about 255 B |
| B1 | TLS 1.3, X25519MLKEM768, ML-DSA-65 mTLS | none (mTLS identity) | none |
| B2 | as B1 | ML-DSA-65 JWT (JOSE alg `ML-DSA-65`) | about 4.6 KB |

Choices not fixed by the spec:

- B0 uses X25519 only, so it has no post-quantum component at all.
- Tokens carry `iss`, `sub`, `aud`, `iat` and `exp`. The client mints one
  token and reuses it until 1 minute before it expires, as a client of a
  token service would. The server verifies the signature on every RPC,
  with no cache.
- The token's `sub` is not checked against the mTLS client certificate.

`TestB0IsClassicalMutualTLS` checks B0 on the wire, the same way as the
B1 test below.

## Evidence that B1/B2 use post-quantum mutual TLS

`crypto/tls` reports the negotiated key exchange group
(`ConnectionState.CurveID`) but not the negotiated signature scheme. So
`TestB1IsPostQuantumMutualTLS` checks both the API view on each side and
the handshake as sent on the wire: it records the client's TCP stream,
decrypts the handshake flight with the client's TLS key log (as Wireshark
does), and reads each CertificateVerify message.

```sh
go test -v -run TestB1IsPostQuantumMutualTLS ./baselines/b1
```

It checks that the ServerHello key share is X25519MLKEM768 (1,120 bytes),
that both CertificateVerify messages use SignatureScheme ML-DSA-65
(0x0905) with 3,309-byte signatures, and that both certificate chains are
ML-DSA-65. `TestAnalyzeClassicalControl` in `internal/tlswire` runs the
same inspector on a classical ECDSA/X25519 handshake as a control.

Go 1.27 leaves ML-DSA out of the TLS `signature_algorithms_cert`
extension (go.dev/issue/82536). The certificate chains are still
ML-DSA-65 signed and verified by `crypto/x509`.
