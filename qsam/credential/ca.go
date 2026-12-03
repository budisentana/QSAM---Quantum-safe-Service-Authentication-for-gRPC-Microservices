package credential

import (
	"crypto/mlkem"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/cloudflare/circl/sign/mldsa/mldsa65"
)

// Signer is the issuing side of an issuer. The default implementation is
// CA (plain ML-DSA-65); threshold issuers such as QTIM can implement the
// same interface.
type Signer interface {
	IssuerID() string
	SigAlg() string
	Sign(tbs []byte) ([]byte, error)
}

// Issue builds and signs a credential for serviceID and ek (Section 3.4,
// step 3). ek must be a valid ML-KEM-768 encapsulation key.
func Issue(s Signer, serviceID string, ek []byte, notBefore, notAfter time.Time) (*Credential, error) {
	if serviceID == "" {
		return nil, errors.New("qsam/credential: empty service_id")
	}
	if _, err := mlkem.NewEncapsulationKey768(ek); err != nil {
		return nil, fmt.Errorf("qsam/credential: invalid ML-KEM-768 ek: %w", err)
	}
	nb, na := notBefore.Unix(), notAfter.Unix()
	if nb < 0 || na < nb {
		return nil, errors.New("qsam/credential: invalid validity window")
	}
	c := &Credential{
		Version:   Version,
		ServiceID: serviceID,
		KEMAlg:    KEMAlgMLKEM768,
		EK:        append([]byte{}, ek...),
		NotBefore: uint64(nb),
		NotAfter:  uint64(na),
		IssuerID:  s.IssuerID(),
		SigAlg:    s.SigAlg(),
	}
	tbs, err := c.TBS()
	if err != nil {
		return nil, err
	}
	if c.Sig, err = s.Sign(tbs); err != nil {
		return nil, err
	}
	return c, nil
}

// CA is a simple ML-DSA-65 certificate authority (FIPS 204). It signs tbs
// with an empty context string, as SIG.Sign(issuer_sk, tbs) in Section 3.2;
// domain separation comes from the "QSAM-CRED-v1" prefix.
type CA struct {
	id string
	sk *mldsa65.PrivateKey
	pk *mldsa65.PublicKey
}

// NewCA generates a fresh ML-DSA-65 issuer key named id.
func NewCA(id string, rand io.Reader) (*CA, error) {
	if id == "" {
		return nil, errors.New("qsam/credential: empty issuer_id")
	}
	pk, sk, err := mldsa65.GenerateKey(rand)
	if err != nil {
		return nil, err
	}
	return &CA{id: id, sk: sk, pk: pk}, nil
}

// NewCAFromSeed derives the issuer key deterministically from a 32-byte
// seed. Intended for tests and reproducible experiments.
func NewCAFromSeed(id string, seed *[mldsa65.SeedSize]byte) (*CA, error) {
	if id == "" {
		return nil, errors.New("qsam/credential: empty issuer_id")
	}
	pk, sk := mldsa65.NewKeyFromSeed(seed)
	return &CA{id: id, sk: sk, pk: pk}, nil
}

func (ca *CA) IssuerID() string { return ca.id }
func (ca *CA) SigAlg() string   { return SigAlgMLDSA65 }

// Sign signs tbs using hedged (randomized) ML-DSA-65, the FIPS 204 default.
// Signatures therefore differ between calls; the signed bytes do not.
func (ca *CA) Sign(tbs []byte) ([]byte, error) {
	sig := make([]byte, mldsa65.SignatureSize)
	if err := mldsa65.SignTo(ca.sk, tbs, nil, true, sig); err != nil {
		return nil, err
	}
	return sig, nil
}

// Issue is shorthand for Issue(ca, ...).
func (ca *CA) Issue(serviceID string, ek []byte, notBefore, notAfter time.Time) (*Credential, error) {
	return Issue(ca, serviceID, ek, notBefore, notAfter)
}

// PublicKey returns the verification key to place in peers' TrustStore.
func (ca *CA) PublicKey() *MLDSA65Key { return &MLDSA65Key{pk: ca.pk} }

// MLDSA65Key is an ML-DSA-65 issuer verification key.
type MLDSA65Key struct {
	pk *mldsa65.PublicKey
}

// ParseMLDSA65Key parses a packed ML-DSA-65 public key.
func ParseMLDSA65Key(b []byte) (*MLDSA65Key, error) {
	var pk mldsa65.PublicKey
	if err := pk.UnmarshalBinary(b); err != nil {
		return nil, err
	}
	return &MLDSA65Key{pk: &pk}, nil
}

func (k *MLDSA65Key) SigAlg() string { return SigAlgMLDSA65 }
func (k *MLDSA65Key) Bytes() []byte  { return k.pk.Bytes() }

func (k *MLDSA65Key) Verify(tbs, sig []byte) bool {
	return mldsa65.Verify(k.pk, tbs, nil, sig)
}
