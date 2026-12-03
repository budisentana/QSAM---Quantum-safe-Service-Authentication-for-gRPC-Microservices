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

Phase 0: project setup. The credential format (spec Section 3) and a
simple ML-DSA-65 issuer are implemented and tested. The handshake,
interceptors, registry and baselines are placeholders.

## Layout

| Path | Contents |
| --- | --- |
| `qsam/credential` | Credential encoding, verification, ML-DSA-65 CA |
| `qsam/handshake` | Channel setup (Section 4), not yet implemented |
| `qsam/interceptor` | Per-RPC tags (Section 5), not yet implemented |
| `qsam/registry` | Credential lookup interface |
| `baselines/` | B0, B1, B2 comparison configurations (Section 10) |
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
