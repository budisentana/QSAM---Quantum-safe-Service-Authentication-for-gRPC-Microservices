package bearer

import (
	"crypto/mldsa"
	"testing"
	"time"
)

func TestCachingValidator(t *testing.T) {
	key, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_000, 0)
	clock := func() time.Time { return now }
	iss := &Issuer{ID: "iss", Signer: MLDSA65{Key: key}, Lifetime: time.Hour, Now: clock}
	n := 0
	ver := countingVerifier{MLDSA65Verifier{Key: key.PublicKey()}, &n}
	c := NewCachingValidator(&Validator{Issuer: "iss", Audience: "aud", Verifier: ver, Now: clock}, 2)

	tok, err := iss.Mint("sub", "aud")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		if _, err := c.Validate(tok); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	if n != 1 {
		t.Fatalf("signature verifications = %d, want 1", n)
	}
	if h, m := c.Stats(); h != 4 || m != 1 {
		t.Fatalf("hits, misses = %d, %d, want 4, 1", h, m)
	}

	// A token with a changed signature byte misses the cache and fails.
	bad := []byte(tok)
	bad[len(bad)-2] ^= 1
	if _, err := c.Validate(string(bad)); err == nil {
		t.Fatal("tampered token accepted")
	}
	// A token for another audience is not accepted from the cache.
	other, _ := iss.Mint("sub", "other")
	if _, err := c.Validate(other); err == nil {
		t.Fatal("wrong audience accepted")
	}
	// A cached token is rejected once it has expired.
	now = now.Add(time.Hour + DefaultSkew + time.Second)
	if _, err := c.Validate(tok); err == nil {
		t.Fatal("expired cached token accepted")
	}
	// The cache stays within its size.
	for i := 0; i < 5; i++ {
		tk, _ := iss.Mint("sub", "aud")
		c.Validate(tk)
	}
	if len(c.entries) > 2 {
		t.Fatalf("cache holds %d entries, size 2", len(c.entries))
	}
}

type countingVerifier struct {
	MLDSA65Verifier
	n *int
}

func (v countingVerifier) Verify(msg, sig []byte) bool {
	*v.n++
	return v.MLDSA65Verifier.Verify(msg, sig)
}
