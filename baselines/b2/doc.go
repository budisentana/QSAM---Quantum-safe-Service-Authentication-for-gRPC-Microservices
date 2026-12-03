// Package b2 is baseline B2 (protocol spec, Section 10): TLS 1.3 with
// hybrid key exchange (X25519MLKEM768) and ML-DSA-65 mutual TLS, plus an
// ML-DSA-65 signed bearer token as the per-RPC credential.
//
// Open issue: as for B1, crypto/tls in Go 1.24 cannot authenticate with
// ML-DSA-65 certificates.
//
// Phase 0: package placeholder only.
package b2
