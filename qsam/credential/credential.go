// Package credential implements QSAM credentials (protocol spec, Section 3):
// the binding of a service identity to its long-term ML-KEM encapsulation
// key, signed once by an issuer at enrolment.
package credential

import (
	"crypto/mlkem"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"time"
)

const (
	// Version is the only credential version defined by the spec.
	Version uint8 = 1

	// KEMAlgMLKEM768 is the default (and currently only supported) KEM.
	KEMAlgMLKEM768 = "ML-KEM-768"

	// SigAlgMLDSA65 is the default issuer signature algorithm.
	SigAlgMLDSA65 = "ML-DSA-65"

	// EKSizeMLKEM768 is the encapsulation key size for ML-KEM-768.
	EKSizeMLKEM768 = mlkem.EncapsulationKeySize768

	// ClockSkew is the tolerance applied to the validity window (Section 3.3).
	ClockSkew = 60 * time.Second

	// tbsLabel is the domain-separation prefix of the signed bytes.
	tbsLabel = "QSAM-CRED-v1"
)

// ErrMalformed is returned when an encoded credential cannot be parsed.
var ErrMalformed = errors.New("qsam/credential: malformed encoding")

// Credential is a QSAM credential (Section 3.1).
type Credential struct {
	Version   uint8
	ServiceID string
	KEMAlg    string
	EK        []byte
	NotBefore uint64 // Unix seconds
	NotAfter  uint64 // Unix seconds
	IssuerID  string
	SigAlg    string
	Sig       []byte
}

// TBS returns the bytes the issuer signs (Section 3.2):
//
//	"QSAM-CRED-v1" || u8(version) || lp(service_id) || lp(kem_alg) || lp(ek)
//	  || u64(not_before) || u64(not_after) || lp(issuer_id) || lp(sig_alg)
//
// The encoding is fixed and deterministic, so the same credential fields
// always produce the same bytes, in any language.
func (c *Credential) TBS() ([]byte, error) {
	if err := checkLP(c.ServiceID, c.KEMAlg, c.IssuerID, c.SigAlg); err != nil {
		return nil, err
	}
	if uint64(len(c.EK)) > math.MaxUint32 {
		return nil, errors.New("qsam/credential: ek too long")
	}
	n := len(tbsLabel) + 1 + 4*5 + 8*2 +
		len(c.ServiceID) + len(c.KEMAlg) + len(c.EK) + len(c.IssuerID) + len(c.SigAlg)
	b := make([]byte, 0, n)
	b = append(b, tbsLabel...)
	b = append(b, c.Version)
	b = appendLP(b, []byte(c.ServiceID))
	b = appendLP(b, []byte(c.KEMAlg))
	b = appendLP(b, c.EK)
	b = binary.BigEndian.AppendUint64(b, c.NotBefore)
	b = binary.BigEndian.AppendUint64(b, c.NotAfter)
	b = appendLP(b, []byte(c.IssuerID))
	b = appendLP(b, []byte(c.SigAlg))
	return b, nil
}

// Marshal returns the wire encoding tbs || lp(sig). This is also the form
// used for cred_A and cred_B in the handshake transcript (Section 4.2).
func (c *Credential) Marshal() ([]byte, error) {
	tbs, err := c.TBS()
	if err != nil {
		return nil, err
	}
	if uint64(len(c.Sig)) > math.MaxUint32 {
		return nil, errors.New("qsam/credential: sig too long")
	}
	return appendLP(tbs, c.Sig), nil
}

// Unmarshal parses the encoding produced by Marshal. Trailing bytes are
// rejected. It does not verify the credential; call Verify for that.
func Unmarshal(b []byte) (*Credential, error) {
	r := reader{buf: b}
	if string(r.take(len(tbsLabel))) != tbsLabel {
		return nil, ErrMalformed
	}
	c := &Credential{}
	if v := r.take(1); v != nil {
		c.Version = v[0]
	}
	c.ServiceID = string(r.lp())
	c.KEMAlg = string(r.lp())
	c.EK = r.lp()
	c.NotBefore = r.u64()
	c.NotAfter = r.u64()
	c.IssuerID = string(r.lp())
	c.SigAlg = string(r.lp())
	c.Sig = r.lp()
	if r.err || len(r.buf) != 0 {
		return nil, ErrMalformed
	}
	return c, nil
}

// EncapsulationKey parses EK as an ML-KEM-768 encapsulation key.
func (c *Credential) EncapsulationKey() (*mlkem.EncapsulationKey768, error) {
	if c.KEMAlg != KEMAlgMLKEM768 {
		return nil, fmt.Errorf("qsam/credential: unsupported kem_alg %q", c.KEMAlg)
	}
	return mlkem.NewEncapsulationKey768(c.EK)
}

func appendLP(b, x []byte) []byte {
	b = binary.BigEndian.AppendUint32(b, uint32(len(x)))
	return append(b, x...)
}

func checkLP(fields ...string) error {
	for _, f := range fields {
		if uint64(len(f)) > math.MaxUint32 {
			return errors.New("qsam/credential: field too long")
		}
	}
	return nil
}

// reader is a bounds-checked cursor; after the first error every read
// returns zero values and err stays set.
type reader struct {
	buf []byte
	err bool
}

func (r *reader) take(n int) []byte {
	if r.err || n < 0 || n > len(r.buf) {
		r.err = true
		return nil
	}
	out := r.buf[:n:n]
	r.buf = r.buf[n:]
	return out
}

func (r *reader) u64() uint64 {
	b := r.take(8)
	if b == nil {
		return 0
	}
	return binary.BigEndian.Uint64(b)
}

func (r *reader) lp() []byte {
	b := r.take(4)
	if b == nil {
		return nil
	}
	n := binary.BigEndian.Uint32(b)
	if uint64(n) > uint64(len(r.buf)) {
		r.err = true
		return nil
	}
	out := r.take(int(n))
	if out == nil {
		return nil
	}
	return append([]byte{}, out...)
}
