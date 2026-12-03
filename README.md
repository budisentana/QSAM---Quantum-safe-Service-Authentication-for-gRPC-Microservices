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
- B0, the B2 bearer token, the handshake, interceptors and registry: in
  progress.

## Layout

| Path | Contents |
| --- | --- |
| `qsam/credential` | Credential encoding, verification, ML-DSA-65 CA |
| `qsam/handshake` | Channel setup (Section 4), not yet implemented |
| `qsam/interceptor` | Per-RPC tags (Section 5), not yet implemented |
| `qsam/registry` | Credential lookup interface |
| `baselines/` | B0, B1, B2 comparison configurations (Section 10) |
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
