// Package b1 is baseline B1 (protocol spec, Section 10): TLS 1.3 with
// hybrid key exchange (X25519MLKEM768) and ML-DSA-65 mutual TLS; the mTLS
// identity is the only per-RPC credential.
//
// Open issue: crypto/tls in Go 1.24 negotiates X25519MLKEM768 but cannot
// authenticate with ML-DSA-65 certificates. How to provide ML-DSA mTLS is
// still to be decided.
//
// Phase 0: package placeholder only.
package b1
