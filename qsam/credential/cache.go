package credential

import (
	"crypto/sha256"
	"sync"
	"sync/atomic"
	"time"
)

// DefaultCacheSize is the default number of entries in a Cache.
const DefaultCacheSize = 4096

// Cache remembers credentials whose issuer signature has verified, so a
// peer that reconnects or rekeys does not cost another signature check.
//
// Entries are keyed by SHA-256 of the full encoding (tbs || lp(sig)), so
// any change to any field or to the signature is a miss. A hit skips only
// the signature check (Section 3.3, check 3): version, kem_alg, ek length,
// a trusted issuer with a matching sig_alg, and the validity window are
// checked on every call. An entry expires at not_after plus ClockSkew.
// When the cache is full, expired entries are dropped first, then an
// arbitrary one.
//
// The trust store passed to Verify must be the one the entries were
// verified against; a cache is meant for one verifier with a fixed trust
// store.
type Cache struct {
	max     int
	mu      sync.Mutex
	entries map[[sha256.Size]byte]int64 // expiry, Unix seconds
	hits    atomic.Uint64
	misses  atomic.Uint64
}

// NewCache returns a cache holding up to max entries (0 means
// DefaultCacheSize).
func NewCache(max int) *Cache {
	if max <= 0 {
		max = DefaultCacheSize
	}
	return &Cache{max: max, entries: map[[sha256.Size]byte]int64{}}
}

// Verify is c.Verify(trusted, now) with the signature check skipped when
// the same encoding has verified before and has not expired.
func (k *Cache) Verify(c *Credential, trusted TrustStore, now time.Time) error {
	enc, err := c.Marshal()
	if err != nil {
		return err
	}
	return k.VerifyEncoded(c, enc, trusted, now)
}

// VerifyEncoded is Verify for a caller that already holds c's encoding
// (c.Marshal()); enc must be that encoding.
func (k *Cache) VerifyEncoded(c *Credential, enc []byte, trusted TrustStore, now time.Time) error {
	key, err := c.checkFields(trusted, now)
	if err != nil {
		return err
	}
	id := sha256.Sum256(enc)
	t := now.Unix()

	k.mu.Lock()
	exp, ok := k.entries[id]
	if ok && t > exp {
		delete(k.entries, id)
		ok = false
	}
	k.mu.Unlock()
	if ok {
		k.hits.Add(1)
		return nil
	}

	k.misses.Add(1)
	if err := c.checkSignature(key); err != nil {
		return err
	}
	expiry := int64(c.NotAfter) + int64(ClockSkew/time.Second)
	if c.NotAfter > 1<<62 { // far future: avoid overflow
		expiry = 1 << 62
	}
	k.mu.Lock()
	if len(k.entries) >= k.max {
		k.evict(t)
	}
	k.entries[id] = expiry
	k.mu.Unlock()
	return nil
}

// evict drops expired entries, or one arbitrary entry if none expired.
// Called with k.mu held.
func (k *Cache) evict(now int64) {
	for id, exp := range k.entries {
		if now > exp {
			delete(k.entries, id)
		}
	}
	if len(k.entries) < k.max {
		return
	}
	for id := range k.entries {
		delete(k.entries, id)
		return
	}
}

// Len reports the number of entries.
func (k *Cache) Len() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return len(k.entries)
}

// Stats reports cache hits and misses (misses include failed checks of
// the signature, not failed field checks).
func (k *Cache) Stats() (hits, misses uint64) { return k.hits.Load(), k.misses.Load() }
