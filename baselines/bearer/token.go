// Package bearer implements the per-RPC bearer tokens of baselines B0 and
// B2 (protocol spec, Section 10): compact JWS JSON Web Tokens (RFC 7515,
// RFC 7519) signed with ES256 (B0) or ML-DSA-65 (B2), sent in the gRPC
// "authorization" metadata entry as "Bearer <token>".
//
// It uses only the standard library. The server validates the token on
// every RPC: signature, alg, issuer, audience and lifetime.
package bearer

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"strings"
	"sync"
	"time"
)

// JOSE algorithm names.
const (
	AlgES256    = "ES256"     // RFC 7518, Section 3.4
	AlgMLDSA65  = "ML-DSA-65" // draft-ietf-cose-dilithium (JOSE)
	DefaultSkew = 60 * time.Second
)

var b64 = base64.RawURLEncoding

// Signer signs the JWS signing input.
type Signer interface {
	Alg() string
	Sign(msg []byte) ([]byte, error)
}

// Verifier verifies a JWS signature.
type Verifier interface {
	Alg() string
	Verify(msg, sig []byte) bool
}

// ES256 signs with ECDSA P-256 and SHA-256; the signature is R || S, 64
// bytes (RFC 7518, Section 3.4).
type ES256 struct {
	Key *ecdsa.PrivateKey
}

func (ES256) Alg() string { return AlgES256 }

func (s ES256) Sign(msg []byte) ([]byte, error) {
	d := sha256.Sum256(msg)
	r, ss, err := ecdsa.Sign(rand.Reader, s.Key, d[:])
	if err != nil {
		return nil, err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	ss.FillBytes(sig[32:])
	return sig, nil
}

// ES256Verifier verifies ES256 signatures.
type ES256Verifier struct {
	Key *ecdsa.PublicKey
}

func (ES256Verifier) Alg() string { return AlgES256 }

func (v ES256Verifier) Verify(msg, sig []byte) bool {
	if len(sig) != 64 {
		return false
	}
	d := sha256.Sum256(msg)
	r := new(big.Int).SetBytes(sig[:32])
	s := new(big.Int).SetBytes(sig[32:])
	return ecdsa.Verify(v.Key, d[:], r, s)
}

// MLDSA65 signs with pure ML-DSA-65 and an empty context (FIPS 204).
type MLDSA65 struct {
	Key *mldsa.PrivateKey
}

func (MLDSA65) Alg() string { return AlgMLDSA65 }

func (s MLDSA65) Sign(msg []byte) ([]byte, error) {
	return s.Key.Sign(nil, msg, crypto.Hash(0))
}

// MLDSA65Verifier verifies ML-DSA-65 signatures.
type MLDSA65Verifier struct {
	Key *mldsa.PublicKey
}

func (MLDSA65Verifier) Alg() string { return AlgMLDSA65 }

func (v MLDSA65Verifier) Verify(msg, sig []byte) bool {
	return mldsa.Verify(v.Key, msg, sig, nil) == nil
}

type header struct {
	Alg string `json:"alg"`
	Typ string `json:"typ"`
}

// Claims are the registered claims the baselines use.
type Claims struct {
	Issuer    string `json:"iss"`
	Subject   string `json:"sub"`
	Audience  string `json:"aud"`
	IssuedAt  int64  `json:"iat"`
	ExpiresAt int64  `json:"exp"`
}

// Issuer mints tokens.
type Issuer struct {
	ID       string
	Signer   Signer
	Lifetime time.Duration
	Now      func() time.Time // nil means time.Now
}

// Mint returns a signed token for subject, valid for audience.
func (i *Issuer) Mint(subject, audience string) (string, error) {
	now := nowOr(i.Now)()
	h, err := json.Marshal(header{Alg: i.Signer.Alg(), Typ: "JWT"})
	if err != nil {
		return "", err
	}
	c, err := json.Marshal(Claims{
		Issuer: i.ID, Subject: subject, Audience: audience,
		IssuedAt: now.Unix(), ExpiresAt: now.Add(i.Lifetime).Unix(),
	})
	if err != nil {
		return "", err
	}
	input := b64.EncodeToString(h) + "." + b64.EncodeToString(c)
	sig, err := i.Signer.Sign([]byte(input))
	if err != nil {
		return "", err
	}
	return input + "." + b64.EncodeToString(sig), nil
}

// ErrInvalid is returned for any token that does not validate.
var ErrInvalid = errors.New("bearer: invalid token")

// Validator checks tokens from one issuer for one audience.
type Validator struct {
	Issuer   string
	Audience string
	Verifier Verifier
	Now      func() time.Time // nil means time.Now
	Skew     time.Duration    // 0 means DefaultSkew
}

// Validate parses and checks token and returns its claims. The alg in the
// header must equal the verifier's, so a token cannot choose its own
// algorithm.
func (v *Validator) Validate(token string) (*Claims, error) {
	hb, rest, ok := strings.Cut(token, ".")
	if !ok {
		return nil, ErrInvalid
	}
	cb, sb, ok := strings.Cut(rest, ".")
	if !ok || strings.Contains(sb, ".") {
		return nil, ErrInvalid
	}
	hj, err1 := b64.DecodeString(hb)
	cj, err2 := b64.DecodeString(cb)
	sig, err3 := b64.DecodeString(sb)
	if err1 != nil || err2 != nil || err3 != nil {
		return nil, ErrInvalid
	}
	var h header
	if json.Unmarshal(hj, &h) != nil || h.Alg != v.Verifier.Alg() || h.Typ != "JWT" {
		return nil, ErrInvalid
	}
	if !v.Verifier.Verify([]byte(token[:len(hb)+1+len(cb)]), sig) {
		return nil, ErrInvalid
	}
	var c Claims
	if json.Unmarshal(cj, &c) != nil {
		return nil, ErrInvalid
	}
	skew := v.Skew
	if skew == 0 {
		skew = DefaultSkew
	}
	now := nowOr(v.Now)()
	if c.Issuer != v.Issuer || c.Audience != v.Audience ||
		now.Before(time.Unix(c.IssuedAt, 0).Add(-skew)) ||
		now.After(time.Unix(c.ExpiresAt, 0).Add(skew)) {
		return nil, ErrInvalid
	}
	return &c, nil
}

// Source supplies the token for outgoing RPCs.
type Source interface {
	Token() (string, error)
}

// CachedSource mints a token and reuses it until RefreshBefore its expiry,
// as a client of a token service would.
type CachedSource struct {
	Issuer        *Issuer
	Subject       string
	Audience      string
	RefreshBefore time.Duration

	mu      sync.Mutex
	token   string
	refresh time.Time
	mints   int
}

func (s *CachedSource) Token() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := nowOr(s.Issuer.Now)()
	if s.token != "" && now.Before(s.refresh) {
		return s.token, nil
	}
	t, err := s.Issuer.Mint(s.Subject, s.Audience)
	if err != nil {
		return "", err
	}
	s.token = t
	s.refresh = now.Add(s.Issuer.Lifetime - s.RefreshBefore)
	s.mints++
	return t, nil
}

// Mints reports how many tokens the source has minted.
func (s *CachedSource) Mints() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mints
}

func nowOr(f func() time.Time) func() time.Time {
	if f == nil {
		return time.Now
	}
	return f
}
