package credential

import (
	"errors"
	"time"
)

// Verification errors. They are distinct so callers and tests can tell
// them apart; an RPC layer must still map all of them to a single
// UNAUTHENTICATED response (Section 5.3).
var (
	ErrUnsupportedVersion = errors.New("qsam/credential: unsupported version")
	ErrUnsupportedKEM     = errors.New("qsam/credential: unsupported kem_alg")
	ErrUnknownIssuer      = errors.New("qsam/credential: untrusted issuer_id")
	ErrSigAlgMismatch     = errors.New("qsam/credential: sig_alg does not match issuer key")
	ErrBadSignature       = errors.New("qsam/credential: invalid signature")
	ErrNotYetValid        = errors.New("qsam/credential: not yet valid")
	ErrExpired            = errors.New("qsam/credential: expired")
	ErrBadEKLength        = errors.New("qsam/credential: wrong ek length")
)

// IssuerKey verifies issuer signatures over tbs. The issuer is a black box
// to QSAM: any scheme the peer can verify works (Section 1).
type IssuerKey interface {
	SigAlg() string
	Verify(tbs, sig []byte) bool
}

// TrustStore maps an issuer_id to the issuer key trusted for it.
type TrustStore map[string]IssuerKey

// Verify checks a credential as in Section 3.3 at time now.
func (c *Credential) Verify(trusted TrustStore, now time.Time) error {
	key, err := c.checkFields(trusted, now)
	if err != nil {
		return err
	}
	return c.checkSignature(key)
}

// checkFields runs every check of Section 3.3 except the signature, and
// returns the issuer key to verify the signature with.
func (c *Credential) checkFields(trusted TrustStore, now time.Time) (IssuerKey, error) {
	// 1. version and kem_alg.
	if c.Version != Version {
		return nil, ErrUnsupportedVersion
	}
	if c.KEMAlg != KEMAlgMLKEM768 {
		return nil, ErrUnsupportedKEM
	}
	// 5. ek length.
	if len(c.EK) != EKSizeMLKEM768 {
		return nil, ErrBadEKLength
	}
	// 2. issuer_id names a trusted issuer key.
	key, ok := trusted[c.IssuerID]
	if !ok || key == nil {
		return nil, ErrUnknownIssuer
	}
	if key.SigAlg() != c.SigAlg {
		return nil, ErrSigAlgMismatch
	}
	// 4. validity window with clock skew.
	if err := checkValidity(c.NotBefore, c.NotAfter, now); err != nil {
		return nil, err
	}
	return key, nil
}

// checkSignature is check 3: the issuer's signature over tbs.
func (c *Credential) checkSignature(key IssuerKey) error {
	tbs, err := c.TBS()
	if err != nil {
		return err
	}
	if !key.Verify(tbs, c.Sig) {
		return ErrBadSignature
	}
	return nil
}

// checkValidity reports whether not_before <= now <= not_after, allowing
// ClockSkew on both ends, without overflowing uint64.
func checkValidity(notBefore, notAfter uint64, now time.Time) error {
	skew := uint64(ClockSkew / time.Second)
	unix := now.Unix()
	if unix < 0 {
		return ErrNotYetValid
	}
	t := uint64(unix)
	if notBefore > t && notBefore-t > skew {
		return ErrNotYetValid
	}
	if t > notAfter && t-notAfter > skew {
		return ErrExpired
	}
	return nil
}
