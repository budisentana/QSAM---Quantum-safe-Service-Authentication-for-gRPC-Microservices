package credential

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

// countingKey counts signature verifications.
type countingKey struct {
	IssuerKey
	n atomic.Int64
}

func (k *countingKey) Verify(tbs, sig []byte) bool {
	k.n.Add(1)
	return k.IssuerKey.Verify(tbs, sig)
}

func TestCacheSkipsOnlyTheSignature(t *testing.T) {
	ca := newTestCA(t)
	key := &countingKey{IssuerKey: ca.PublicKey()}
	trust := TrustStore{ca.IssuerID(): key}
	c, _ := issue(t, ca)
	k := NewCache(0)
	now := t0.Add(time.Hour)

	for i := 0; i < 3; i++ {
		if err := k.Verify(c, trust, now); err != nil {
			t.Fatal(err)
		}
	}
	if key.n.Load() != 1 {
		t.Fatalf("signature verified %d times, want 1", key.n.Load())
	}
	if h, m := k.Stats(); h != 2 || m != 1 {
		t.Errorf("hits=%d misses=%d, want 2 and 1", h, m)
	}

	// A different signature on the same fields is a miss and fails.
	forged := *c
	forged.Sig = append([]byte(nil), c.Sig...)
	forged.Sig[10] ^= 1
	if err := k.Verify(&forged, trust, now); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("forged signature: err = %v", err)
	}
	if err := k.Verify(&forged, trust, now); !errors.Is(err, ErrBadSignature) {
		t.Fatal("a failed credential was cached")
	}

	// Field checks still run on a hit.
	if err := k.Verify(c, TrustStore{}, now); !errors.Is(err, ErrUnknownIssuer) {
		t.Errorf("issuer no longer trusted: err = %v", err)
	}
	if err := k.Verify(c, trust, t1.Add(61*time.Second)); !errors.Is(err, ErrExpired) {
		t.Errorf("after not_after + skew: err = %v", err)
	}
	if err := k.Verify(c, trust, t0.Add(-61*time.Second)); !errors.Is(err, ErrNotYetValid) {
		t.Errorf("before not_before - skew: err = %v", err)
	}
}

func TestCacheEntryExpiresAtNotAfter(t *testing.T) {
	ca := newTestCA(t)
	key := &countingKey{IssuerKey: ca.PublicKey()}
	trust := TrustStore{ca.IssuerID(): key}
	c, _ := issue(t, ca)
	k := NewCache(0)
	if err := k.Verify(c, trust, t1); err != nil { // cached at not_after
		t.Fatal(err)
	}
	if err := k.Verify(c, trust, t1.Add(60*time.Second)); err != nil || key.n.Load() != 1 {
		t.Fatalf("inside skew: err=%v verifications=%d", err, key.n.Load())
	}
	// Past expiry the field check fails first; the stale entry goes when
	// the cache is next used after its expiry.
	if err := k.Verify(c, trust, t1.Add(61*time.Second)); !errors.Is(err, ErrExpired) {
		t.Fatalf("err = %v, want ErrExpired", err)
	}
}

func TestCacheBounded(t *testing.T) {
	ca := newTestCA(t)
	trust := TrustStore{ca.IssuerID(): ca.PublicKey()}
	k := NewCache(2)
	for i := 0; i < 5; i++ {
		c, _ := issue(t, ca)
		if err := k.Verify(c, trust, t0); err != nil {
			t.Fatal(err)
		}
		if k.Len() > 2 {
			t.Fatalf("cache holds %d entries, max 2", k.Len())
		}
	}
}
