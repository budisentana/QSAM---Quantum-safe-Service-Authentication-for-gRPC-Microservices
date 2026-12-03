package credential

import (
	"bytes"
	"crypto/mldsa"
	"crypto/mlkem"
	"errors"
	"testing"
	"time"
)

var (
	t0 = time.Unix(1767225600, 0) // 2026-01-01T00:00:00Z
	t1 = t0.Add(365 * 24 * time.Hour)
)

func newTestCA(t *testing.T) *CA {
	t.Helper()
	seed := make([]byte, mldsa.PrivateKeySize)
	copy(seed, "qsam test issuer seed, not real")
	ca, err := NewCAFromSeed("qsam-test-ca", seed)
	if err != nil {
		t.Fatal(err)
	}
	return ca
}

func newEK(t *testing.T) (*mlkem.DecapsulationKey768, []byte) {
	t.Helper()
	dk, err := mlkem.GenerateKey768()
	if err != nil {
		t.Fatal(err)
	}
	return dk, dk.EncapsulationKey().Bytes()
}

func issue(t *testing.T, ca *CA) (*Credential, *mlkem.DecapsulationKey768) {
	t.Helper()
	dk, ek := newEK(t)
	c, err := ca.Issue("orders.prod", ek, t0, t1)
	if err != nil {
		t.Fatal(err)
	}
	return c, dk
}

func TestIssueAndVerify(t *testing.T) {
	ca := newTestCA(t)
	c, dk := issue(t, ca)
	trust := TrustStore{ca.IssuerID(): ca.PublicKey()}

	if c.Version != 1 || c.KEMAlg != "ML-KEM-768" || c.SigAlg != "ML-DSA-65" ||
		c.IssuerID != "qsam-test-ca" || len(c.EK) != 1184 || len(c.Sig) != mldsa.MLDSA65SignatureSize {
		t.Fatalf("unexpected credential fields: %+v", c)
	}
	if err := c.Verify(trust, t0.Add(time.Hour)); err != nil {
		t.Fatalf("Verify: %v", err)
	}

	// Survives the wire encoding.
	enc, _ := c.Marshal()
	c2, err := Unmarshal(enc)
	if err != nil {
		t.Fatal(err)
	}
	if err := c2.Verify(trust, t0.Add(time.Hour)); err != nil {
		t.Fatalf("Verify after round trip: %v", err)
	}

	// The certified ek is usable: Encaps against it, Decaps with dk.
	ek, err := c2.EncapsulationKey()
	if err != nil {
		t.Fatal(err)
	}
	ss, ct := ek.Encapsulate()
	ss2, err := dk.Decapsulate(ct)
	if err != nil || !bytes.Equal(ss, ss2) {
		t.Fatal("encaps/decaps through credential ek failed")
	}
}

// Signatures are hedged, so they differ between issuances, but the signed
// bytes for identical inputs are identical, and each signature verifies.
func TestTBSReproducibleAcrossIssuance(t *testing.T) {
	ca := newTestCA(t)
	_, ek := newEK(t)
	a, err := ca.Issue("orders.prod", ek, t0, t1)
	if err != nil {
		t.Fatal(err)
	}
	b, err := ca.Issue("orders.prod", ek, t0, t1)
	if err != nil {
		t.Fatal(err)
	}
	ta, _ := a.TBS()
	tb, _ := b.TBS()
	if !bytes.Equal(ta, tb) {
		t.Fatal("tbs differs for identical inputs")
	}
	trust := TrustStore{ca.IssuerID(): ca.PublicKey()}
	for _, c := range []*Credential{a, b} {
		if err := c.Verify(trust, t0); err != nil {
			t.Fatal(err)
		}
	}
}

func TestVerifyDetectsTampering(t *testing.T) {
	ca := newTestCA(t)
	trust := TrustStore{ca.IssuerID(): ca.PublicKey()}
	now := t0.Add(time.Hour)

	cases := []struct {
		name string
		mod  func(*Credential)
		want error
	}{
		{"service_id", func(c *Credential) { c.ServiceID = "payments.prod" }, ErrBadSignature},
		{"ek", func(c *Credential) { c.EK[100] ^= 1 }, ErrBadSignature},
		{"not_before", func(c *Credential) { c.NotBefore-- }, ErrBadSignature},
		{"not_after", func(c *Credential) { c.NotAfter += 3600 }, ErrBadSignature},
		{"sig", func(c *Credential) { c.Sig[0] ^= 1 }, ErrBadSignature},
		{"sig_truncated", func(c *Credential) { c.Sig = c.Sig[:len(c.Sig)-1] }, ErrBadSignature},
		{"version", func(c *Credential) { c.Version = 2 }, ErrUnsupportedVersion},
		{"kem_alg", func(c *Credential) { c.KEMAlg = "ML-KEM-1024" }, ErrUnsupportedKEM},
		{"ek_length", func(c *Credential) { c.EK = c.EK[:1183] }, ErrBadEKLength},
		{"issuer_id", func(c *Credential) { c.IssuerID = "evil-ca" }, ErrUnknownIssuer},
		{"sig_alg", func(c *Credential) { c.SigAlg = "ML-DSA-87" }, ErrSigAlgMismatch},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := issue(t, ca)
			tc.mod(c)
			if err := c.Verify(trust, now); !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestVerifyRejectsOtherIssuerKey(t *testing.T) {
	ca := newTestCA(t)
	c, _ := issue(t, ca)
	other, err := NewCA("qsam-test-ca") // same id, different key
	if err != nil {
		t.Fatal(err)
	}
	trust := TrustStore{"qsam-test-ca": other.PublicKey()}
	if err := c.Verify(trust, t0); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("err = %v, want ErrBadSignature", err)
	}
	if err := c.Verify(TrustStore{}, t0); !errors.Is(err, ErrUnknownIssuer) {
		t.Fatalf("empty trust store: err = %v", err)
	}
}

func TestValidityWindow(t *testing.T) {
	ca := newTestCA(t)
	c, _ := issue(t, ca)
	trust := TrustStore{ca.IssuerID(): ca.PublicKey()}

	cases := []struct {
		name string
		now  time.Time
		want error
	}{
		{"at not_before", t0, nil},
		{"60s before not_before", t0.Add(-60 * time.Second), nil},
		{"61s before not_before", t0.Add(-61 * time.Second), ErrNotYetValid},
		{"at not_after", t1, nil},
		{"60s after not_after", t1.Add(60 * time.Second), nil},
		{"61s after not_after", t1.Add(61 * time.Second), ErrExpired},
		{"pre-1970 clock", time.Unix(-1, 0), ErrNotYetValid},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := c.Verify(trust, tc.now); !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestValidityNoOverflow(t *testing.T) {
	const max = ^uint64(0)
	if err := checkValidity(0, max, time.Unix(1<<40, 0)); err != nil {
		t.Errorf("not_after = max: %v", err)
	}
	if err := checkValidity(max, max, time.Unix(0, 0)); !errors.Is(err, ErrNotYetValid) {
		t.Errorf("not_before = max: %v", err)
	}
}

func TestIssueRejects(t *testing.T) {
	ca := newTestCA(t)
	_, ek := newEK(t)
	if _, err := ca.Issue("", ek, t0, t1); err == nil {
		t.Error("empty service_id accepted")
	}
	if _, err := ca.Issue("orders.prod", ek[:1000], t0, t1); err == nil {
		t.Error("short ek accepted")
	}
	bad := bytes.Repeat([]byte{0xff}, EKSizeMLKEM768) // coefficients out of range
	if _, err := ca.Issue("orders.prod", bad, t0, t1); err == nil {
		t.Error("invalid ek accepted")
	}
	if _, err := ca.Issue("orders.prod", ek, t1, t0); err == nil {
		t.Error("not_after before not_before accepted")
	}
	if _, err := NewCA(""); err == nil {
		t.Error("empty issuer_id accepted")
	}
	if _, err := NewCAFromSeed("x", make([]byte, 31)); err == nil {
		t.Error("short seed accepted")
	}
}

func TestCAFromSeedIsDeterministic(t *testing.T) {
	a := newTestCA(t)
	b := newTestCA(t)
	if !bytes.Equal(a.PublicKey().Bytes(), b.PublicKey().Bytes()) {
		t.Fatal("same seed produced different keys")
	}
}

func TestParseMLDSA65Key(t *testing.T) {
	ca := newTestCA(t)
	c, _ := issue(t, ca)
	k, err := ParseMLDSA65Key(ca.PublicKey().Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Verify(TrustStore{ca.IssuerID(): k}, t0); err != nil {
		t.Fatalf("Verify with parsed key: %v", err)
	}
	if _, err := ParseMLDSA65Key([]byte("short")); err == nil {
		t.Error("short key accepted")
	}
	if len(ca.PublicKey().Bytes()) != mldsa.MLDSA65PublicKeySize {
		t.Error("unexpected public key size")
	}
}
