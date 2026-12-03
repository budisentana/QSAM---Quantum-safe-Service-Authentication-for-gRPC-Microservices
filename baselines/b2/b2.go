// Package b2 is baseline B2 (protocol spec, Section 10): the same channel
// as B1 (TLS 1.3, X25519MLKEM768, ML-DSA-65 mutual TLS; use
// b1.ServerTLSConfig and b1.ClientTLSConfig), plus an ML-DSA-65 signed JWT
// as the per-RPC bearer token (JOSE alg "ML-DSA-65").
//
// The token's 3,309-byte signature makes it about 4.6 KB, sent with every
// RPC; the server verifies an ML-DSA-65 signature per RPC.
package b2

import (
	"crypto/mldsa"
	"time"

	"google.golang.org/grpc"

	"github.com/budisentana/qsam/baselines/bearer"
)

// NewTokenIssuer returns an ML-DSA-65 JWT issuer with a fresh key, and
// the verifier for its tokens.
func NewTokenIssuer(id string, lifetime time.Duration) (*bearer.Issuer, bearer.Verifier, error) {
	key, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		return nil, nil, err
	}
	return &bearer.Issuer{ID: id, Signer: bearer.MLDSA65{Key: key}, Lifetime: lifetime},
		bearer.MLDSA65Verifier{Key: key.PublicKey()}, nil
}

// ServerOptions validates an ML-DSA-65 JWT on every RPC.
func ServerOptions(v *bearer.Validator) []grpc.ServerOption { return bearer.ServerOptions(v) }

// DialOptions attaches the token from src to every RPC.
func DialOptions(src bearer.Source) []grpc.DialOption { return bearer.DialOptions(src) }
