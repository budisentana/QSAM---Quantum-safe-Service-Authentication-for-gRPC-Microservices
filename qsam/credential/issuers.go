package credential

import (
	"crypto/ed25519"
	"crypto/mldsa"
	"crypto/rand"
	"errors"
	"fmt"
)

// Issuer signature algorithms besides the default SigAlgMLDSA65 (spec
// Section 8: varied in QSAM5). QSAM treats the issuer as a black box
// (Section 1): only Signer and IssuerKey change between them; the
// credential format, the handshake and the interceptors do not.
const (
	SigAlgMLDSA44 = "ML-DSA-44"
	SigAlgMLDSA87 = "ML-DSA-87"
	// SigAlgEd25519 is a classical (not quantum-safe) reference issuer.
	SigAlgEd25519 = "Ed25519"
)

// IssuerSeedSize is the size of the seed every Issuer is derived from
// (mldsa.PrivateKeySize and ed25519.SeedSize are both 32).
const IssuerSeedSize = 32

// SigAlgs lists the issuer signature algorithms NewIssuer supports.
var SigAlgs = []string{SigAlgMLDSA44, SigAlgMLDSA65, SigAlgMLDSA87, SigAlgEd25519}

// Issuer is a Signer that also exposes its verification key and the seed
// its private key is derived from.
type Issuer interface {
	Signer
	// Key returns the verification key to place in peers' TrustStore.
	Key() PublicIssuerKey
	// Seed returns the 32-byte seed of the private key (test material).
	Seed() []byte
}

// PublicIssuerKey is an IssuerKey with an encoding, so it can be stored
// and parsed back with ParseIssuerKey.
type PublicIssuerKey interface {
	IssuerKey
	Bytes() []byte
}

// NewIssuer returns an issuer named id for sigAlg, one of SigAlgs. The key
// is derived from seed (IssuerSeedSize bytes), or generated when seed is
// nil.
func NewIssuer(sigAlg, id string, seed []byte) (Issuer, error) {
	if id == "" {
		return nil, errors.New("qsam/credential: empty issuer_id")
	}
	if seed == nil {
		seed = make([]byte, IssuerSeedSize)
		rand.Read(seed)
	}
	if len(seed) != IssuerSeedSize {
		return nil, fmt.Errorf("qsam/credential: issuer seed must be %d bytes", IssuerSeedSize)
	}
	if sigAlg == SigAlgEd25519 {
		return &Ed25519Issuer{id: id, sk: ed25519.NewKeyFromSeed(seed)}, nil
	}
	params, err := mldsaParams(sigAlg)
	if err != nil {
		return nil, err
	}
	sk, err := mldsa.NewPrivateKey(params, seed)
	if err != nil {
		return nil, err
	}
	return &MLDSAIssuer{id: id, sk: sk}, nil
}

// ParseIssuerKey parses an encoded issuer verification key for sigAlg.
func ParseIssuerKey(sigAlg string, b []byte) (PublicIssuerKey, error) {
	if sigAlg == SigAlgEd25519 {
		if len(b) != ed25519.PublicKeySize {
			return nil, errors.New("qsam/credential: bad Ed25519 public key length")
		}
		return &Ed25519Key{pk: append(ed25519.PublicKey{}, b...)}, nil
	}
	params, err := mldsaParams(sigAlg)
	if err != nil {
		return nil, err
	}
	pk, err := mldsa.NewPublicKey(params, b)
	if err != nil {
		return nil, err
	}
	return &MLDSAKey{pk: pk}, nil
}

func mldsaParams(sigAlg string) (mldsa.Parameters, error) {
	switch sigAlg {
	case SigAlgMLDSA44:
		return mldsa.MLDSA44(), nil
	case SigAlgMLDSA65:
		return mldsa.MLDSA65(), nil
	case SigAlgMLDSA87:
		return mldsa.MLDSA87(), nil
	}
	return mldsa.Parameters{}, fmt.Errorf("qsam/credential: unsupported sig_alg %q", sigAlg)
}

// MLDSAIssuer signs with ML-DSA-44, -65 or -87 (FIPS 204), pure and
// hedged, with an empty context string, as CA does for ML-DSA-65.
type MLDSAIssuer struct {
	id string
	sk *mldsa.PrivateKey
}

func (s *MLDSAIssuer) IssuerID() string { return s.id }
func (s *MLDSAIssuer) SigAlg() string   { return s.sk.PublicKey().Parameters().String() }
func (s *MLDSAIssuer) Seed() []byte     { return s.sk.Bytes() }

func (s *MLDSAIssuer) Sign(tbs []byte) ([]byte, error) { return s.sk.Sign(nil, tbs, nil) }

func (s *MLDSAIssuer) Key() PublicIssuerKey { return &MLDSAKey{pk: s.sk.PublicKey()} }

// MLDSAKey is an ML-DSA verification key of any parameter set.
type MLDSAKey struct {
	pk *mldsa.PublicKey
}

func (k *MLDSAKey) SigAlg() string { return k.pk.Parameters().String() }
func (k *MLDSAKey) Bytes() []byte  { return k.pk.Bytes() }

func (k *MLDSAKey) Verify(tbs, sig []byte) bool {
	return mldsa.Verify(k.pk, tbs, sig, nil) == nil
}

// Ed25519Issuer signs tbs with pure Ed25519 (RFC 8032). It is a classical
// reference point for QSAM5, not a quantum-safe issuer.
type Ed25519Issuer struct {
	id string
	sk ed25519.PrivateKey
}

func (s *Ed25519Issuer) IssuerID() string { return s.id }
func (s *Ed25519Issuer) SigAlg() string   { return SigAlgEd25519 }
func (s *Ed25519Issuer) Seed() []byte     { return s.sk.Seed() }

func (s *Ed25519Issuer) Sign(tbs []byte) ([]byte, error) { return ed25519.Sign(s.sk, tbs), nil }

func (s *Ed25519Issuer) Key() PublicIssuerKey {
	return &Ed25519Key{pk: s.sk.Public().(ed25519.PublicKey)}
}

// Ed25519Key is an Ed25519 verification key.
type Ed25519Key struct {
	pk ed25519.PublicKey
}

func (k *Ed25519Key) SigAlg() string { return SigAlgEd25519 }
func (k *Ed25519Key) Bytes() []byte  { return append([]byte{}, k.pk...) }

func (k *Ed25519Key) Verify(tbs, sig []byte) bool {
	return len(sig) == ed25519.SignatureSize && ed25519.Verify(k.pk, tbs, sig)
}
