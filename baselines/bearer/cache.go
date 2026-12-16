package bearer

import (
	"sync"
	"time"
)

// TokenValidator validates a bearer token and returns its claims.
// *Validator and *CachingValidator implement it.
type TokenValidator interface {
	Validate(token string) (*Claims, error)
}

// DefaultTokenCacheSize bounds a CachingValidator when Size is 0.
const DefaultTokenCacheSize = 4096

// CachingValidator is baseline B3's server side: a Validator that
// remembers tokens whose signature and claims it has already checked, so
// a client that reuses its token costs one signature verification per
// token rather than per call. The cache is keyed by the complete token,
// so any change to header, claims or signature misses it. On a hit only
// the lifetime is checked again: issuer and audience were checked before
// the token was stored and cannot change without changing the key.
//
// This is the most favourable caching a server can do for a signed
// token; the token still travels with every call.
type CachingValidator struct {
	V    *Validator
	Size int // 0 means DefaultTokenCacheSize

	mu      sync.Mutex
	entries map[string]*Claims
	hits    uint64
	misses  uint64
}

// NewCachingValidator returns a CachingValidator around v.
func NewCachingValidator(v *Validator, size int) *CachingValidator {
	return &CachingValidator{V: v, Size: size}
}

// Validate implements TokenValidator.
func (c *CachingValidator) Validate(token string) (*Claims, error) {
	c.mu.Lock()
	cl, ok := c.entries[token]
	if ok {
		c.hits++
	} else {
		c.misses++
	}
	c.mu.Unlock()
	if ok {
		if !c.inLifetime(cl) {
			c.mu.Lock()
			delete(c.entries, token)
			c.mu.Unlock()
			return nil, ErrInvalid
		}
		return cl, nil
	}
	cl, err := c.V.Validate(token)
	if err != nil {
		return nil, err
	}
	size := c.Size
	if size <= 0 {
		size = DefaultTokenCacheSize
	}
	c.mu.Lock()
	if c.entries == nil {
		c.entries = make(map[string]*Claims)
	}
	if len(c.entries) >= size {
		for k := range c.entries { // evict an arbitrary entry
			delete(c.entries, k)
			break
		}
	}
	c.entries[token] = cl
	c.mu.Unlock()
	return cl, nil
}

func (c *CachingValidator) inLifetime(cl *Claims) bool {
	skew := c.V.Skew
	if skew == 0 {
		skew = DefaultSkew
	}
	now := nowOr(c.V.Now)()
	return !now.Before(time.Unix(cl.IssuedAt, 0).Add(-skew)) &&
		!now.After(time.Unix(cl.ExpiresAt, 0).Add(skew))
}

// Stats reports cache hits and misses.
func (c *CachingValidator) Stats() (hits, misses uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.hits, c.misses
}
