// Package b2 is baseline B2 (protocol spec, Section 10): the same channel
// as B1 (TLS 1.3, X25519MLKEM768, ML-DSA-65 mutual TLS; use
// b1.ServerTLSConfig and b1.ClientTLSConfig), plus an ML-DSA-65 signed
// bearer token as the per-RPC credential.
//
// The bearer token is not implemented yet.
package b2
