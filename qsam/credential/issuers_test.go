package credential

import (
	"bytes"
	"errors"
	"testing"
)

func TestIssuers(t *testing.T) {
	sigSize := map[string]int{SigAlgMLDSA44: 2420, SigAlgMLDSA65: 3309, SigAlgMLDSA87: 4627, SigAlgEd25519: 64}
	_, ek := newEK(t)
	for _, alg := range SigAlgs {
		t.Run(alg, func(t *testing.T) {
			seed := bytes.Repeat([]byte{7}, IssuerSeedSize)
			iss, err := NewIssuer(alg, "issuer-"+alg, seed)
			if err != nil {
				t.Fatal(err)
			}
			if iss.SigAlg() != alg || iss.Key().SigAlg() != alg {
				t.Fatalf("sig_alg %q / key %q, want %q", iss.SigAlg(), iss.Key().SigAlg(), alg)
			}
			if !bytes.Equal(iss.Seed(), seed) {
				t.Fatal("seed not kept")
			}
			c, err := Issue(iss, "orders.prod", ek, t0, t1)
			if err != nil {
				t.Fatal(err)
			}
			if len(c.Sig) != sigSize[alg] {
				t.Fatalf("sig %d B, want %d", len(c.Sig), sigSize[alg])
			}
			key, err := ParseIssuerKey(alg, iss.Key().Bytes())
			if err != nil {
				t.Fatal(err)
			}
			trust := TrustStore{iss.IssuerID(): key}
			enc, err := c.Marshal()
			if err != nil {
				t.Fatal(err)
			}
			got, err := Unmarshal(enc)
			if err != nil {
				t.Fatal(err)
			}
			if err := got.Verify(trust, t0); err != nil {
				t.Fatal(err)
			}
			got.Sig[0] ^= 1
			if err := got.Verify(trust, t0); !errors.Is(err, ErrBadSignature) {
				t.Fatalf("tampered sig: %v", err)
			}
			// A key of another algorithm under the same issuer_id is rejected
			// before the signature check.
			other := SigAlgEd25519
			if alg == SigAlgEd25519 {
				other = SigAlgMLDSA65
			}
			o, _ := NewIssuer(other, iss.IssuerID(), seed)
			if err := c.Verify(TrustStore{iss.IssuerID(): o.Key()}, t0); !errors.Is(err, ErrSigAlgMismatch) {
				t.Fatalf("wrong key algorithm: %v", err)
			}
		})
	}
}

func TestIssuerMLDSA65MatchesCA(t *testing.T) {
	ca := newTestCA(t)
	iss, err := NewIssuer(SigAlgMLDSA65, ca.IssuerID(), ca.sk.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(iss.Key().Bytes(), ca.PublicKey().Bytes()) {
		t.Fatal("ML-DSA-65 issuer and CA derive different keys from one seed")
	}
	_, ek := newEK(t)
	c, err := Issue(iss, "orders.prod", ek, t0, t1)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Verify(TrustStore{ca.IssuerID(): ca.PublicKey()}, t0); err != nil {
		t.Fatal(err)
	}
}

func TestNewIssuerErrors(t *testing.T) {
	if _, err := NewIssuer("RSA", "x", nil); err == nil {
		t.Fatal("unsupported sig_alg accepted")
	}
	if _, err := NewIssuer(SigAlgMLDSA44, "x", make([]byte, 31)); err == nil {
		t.Fatal("short seed accepted")
	}
	if _, err := ParseIssuerKey(SigAlgEd25519, make([]byte, 31)); err == nil {
		t.Fatal("short Ed25519 key accepted")
	}
}
