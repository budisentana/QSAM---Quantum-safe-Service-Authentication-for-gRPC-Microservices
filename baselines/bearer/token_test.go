package bearer

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/mldsa"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

type pair struct {
	name     string
	signer   Signer
	verifier Verifier
	sigLen   int
}

func pairs(t *testing.T) []pair {
	t.Helper()
	ek, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	mk, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		t.Fatal(err)
	}
	return []pair{
		{"ES256", ES256{ek}, ES256Verifier{&ek.PublicKey}, 64},
		{"ML-DSA-65", MLDSA65{mk}, MLDSA65Verifier{mk.PublicKey()}, mldsa.MLDSA65SignatureSize},
	}
}

var t0 = time.Unix(1767225600, 0)

func setup(p pair) (*Issuer, *Validator, *time.Time) {
	now := t0
	clock := func() time.Time { return now }
	iss := &Issuer{ID: "token-issuer", Signer: p.signer, Lifetime: 5 * time.Minute, Now: clock}
	val := &Validator{Issuer: "token-issuer", Audience: "payments.prod", Verifier: p.verifier, Now: clock}
	return iss, val, &now
}

func TestMintValidate(t *testing.T) {
	for _, p := range pairs(t) {
		t.Run(p.name, func(t *testing.T) {
			iss, val, _ := setup(p)
			tok, err := iss.Mint("orders.prod", "payments.prod")
			if err != nil {
				t.Fatal(err)
			}
			c, err := val.Validate(tok)
			if err != nil {
				t.Fatal(err)
			}
			if c.Subject != "orders.prod" || c.ExpiresAt-c.IssuedAt != 300 {
				t.Errorf("claims = %+v", c)
			}
			parts := strings.Split(tok, ".")
			sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
			if len(sig) != p.sigLen {
				t.Errorf("signature is %d bytes, want %d", len(sig), p.sigLen)
			}
			var h header
			hj, _ := base64.RawURLEncoding.DecodeString(parts[0])
			_ = json.Unmarshal(hj, &h)
			if h.Alg != p.signer.Alg() {
				t.Errorf("alg = %q", h.Alg)
			}
			t.Logf("%s token: %d bytes", p.name, len(tok))
		})
	}
}

func TestValidateRejects(t *testing.T) {
	ps := pairs(t)
	for i, p := range ps {
		t.Run(p.name, func(t *testing.T) {
			iss, val, now := setup(p)
			good, _ := iss.Mint("orders.prod", "payments.prod")

			reject := func(name, tok string) {
				t.Helper()
				if _, err := val.Validate(tok); !errors.Is(err, ErrInvalid) {
					t.Errorf("%s: err = %v, want ErrInvalid", name, err)
				}
			}
			parts := strings.Split(good, ".")
			flip := []byte(parts[2])
			flip[5] ^= 1
			reject("tampered signature", parts[0]+"."+parts[1]+"."+string(flip))
			otherClaims, _ := json.Marshal(Claims{Issuer: "token-issuer", Subject: "admin", Audience: "payments.prod",
				IssuedAt: t0.Unix(), ExpiresAt: t0.Add(time.Hour).Unix()})
			reject("swapped claims", parts[0]+"."+base64.RawURLEncoding.EncodeToString(otherClaims)+"."+parts[2])
			reject("missing part", parts[0]+"."+parts[1])
			reject("extra part", good+".x")
			reject("padded base64", good+"=")
			reject("empty", "")

			wrongAud, _ := iss.Mint("orders.prod", "inventory.prod")
			reject("wrong audience", wrongAud)
			otherIss := *iss
			otherIss.ID = "someone-else"
			wrongIss, _ := otherIss.Mint("orders.prod", "payments.prod")
			reject("wrong issuer", wrongIss)

			// A token signed with the other algorithm (and its own valid key)
			// is refused: the header alg must match the validator's.
			o := ps[1-i]
			cross := &Issuer{ID: "token-issuer", Signer: o.signer, Lifetime: time.Minute, Now: iss.Now}
			crossTok, _ := cross.Mint("orders.prod", "payments.prod")
			reject("other algorithm", crossTok)
			// Same algorithm, untrusted key.
			fresh := pairs(t)[i]
			rogue := &Issuer{ID: "token-issuer", Signer: fresh.signer, Lifetime: time.Minute, Now: iss.Now}
			rogueTok, _ := rogue.Mint("orders.prod", "payments.prod")
			reject("untrusted key", rogueTok)

			*now = t0.Add(5*time.Minute + 60*time.Second)
			if _, err := val.Validate(good); err != nil {
				t.Errorf("at exp + 60 s skew: %v", err)
			}
			*now = t0.Add(5*time.Minute + 61*time.Second)
			reject("expired", good)
			*now = t0.Add(-61 * time.Second)
			reject("issued in the future", good)
		})
	}
}

func TestCachedSource(t *testing.T) {
	p := pairs(t)[0]
	iss, val, now := setup(p)
	src := &CachedSource{Issuer: iss, Subject: "orders.prod", Audience: "payments.prod", RefreshBefore: time.Minute}
	a, _ := src.Token()
	b, _ := src.Token()
	if a != b || src.Mints() != 1 {
		t.Fatal("token not reused")
	}
	*now = t0.Add(4 * time.Minute) // lifetime 5 min, refresh 1 min before
	c, _ := src.Token()
	if c == a || src.Mints() != 2 {
		t.Fatal("token not refreshed")
	}
	if _, err := val.Validate(c); err != nil {
		t.Fatal(err)
	}
}
