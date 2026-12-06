package micro

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/mldsa"
	"crypto/mlkem"
	"crypto/rand"
	"crypto/sha256"
	"testing"
	"time"

	"github.com/budisentana/qsam/baselines/bearer"
	"github.com/budisentana/qsam/qsam/credential"
	"github.com/budisentana/qsam/qsam/handshake"
)

var sink any

func BenchmarkMLKEM768KeyGen(b *testing.B) {
	for b.Loop() {
		sink, _ = mlkem.GenerateKey768()
	}
}

func BenchmarkMLKEM768Encaps(b *testing.B) {
	dk, _ := mlkem.GenerateKey768()
	ek := dk.EncapsulationKey()
	for b.Loop() {
		sink, _ = ek.Encapsulate()
	}
}

func BenchmarkMLKEM768Decaps(b *testing.B) {
	dk, _ := mlkem.GenerateKey768()
	_, ct := dk.EncapsulationKey().Encapsulate()
	for b.Loop() {
		sink, _ = dk.Decapsulate(ct)
	}
}

func BenchmarkMLKEM1024Encaps(b *testing.B) {
	dk, _ := mlkem.GenerateKey1024()
	ek := dk.EncapsulationKey()
	for b.Loop() {
		sink, _ = ek.Encapsulate()
	}
}

func BenchmarkMLKEM1024Decaps(b *testing.B) {
	dk, _ := mlkem.GenerateKey1024()
	_, ct := dk.EncapsulationKey().Encapsulate()
	for b.Loop() {
		sink, _ = dk.Decapsulate(ct)
	}
}

var msg = make([]byte, 1275) // the size of a QSAM credential's tbs

func BenchmarkMLDSA65Sign(b *testing.B) {
	sk, _ := mldsa.GenerateKey(mldsa.MLDSA65())
	for b.Loop() {
		sink, _ = sk.Sign(nil, msg, nil)
	}
}

func BenchmarkMLDSA65Verify(b *testing.B) {
	sk, _ := mldsa.GenerateKey(mldsa.MLDSA65())
	sig, _ := sk.Sign(nil, msg, nil)
	pk := sk.PublicKey()
	for b.Loop() {
		sink = mldsa.Verify(pk, msg, sig, nil)
	}
}

func BenchmarkECDSAP256Sign(b *testing.B) {
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	d := sha256.Sum256(msg)
	for b.Loop() {
		sink, _ = ecdsa.SignASN1(rand.Reader, k, d[:])
	}
}

func BenchmarkECDSAP256Verify(b *testing.B) {
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	d := sha256.Sum256(msg)
	sig, _ := ecdsa.SignASN1(rand.Reader, k, d[:])
	for b.Loop() {
		sink = ecdsa.VerifyASN1(&k.PublicKey, d[:], sig)
	}
}

type fixture struct {
	trust          credential.TrustStore
	credA, credB   *credential.Credential
	encA, encB     []byte
	dkA, dkB       *mlkem.DecapsulationKey768
	now            time.Time
	exporter       []byte
	nonceA, nonceB []byte
}

func newFixture(b *testing.B) *fixture {
	ca, err := credential.NewCA("bench-issuer")
	if err != nil {
		b.Fatal(err)
	}
	f := &fixture{trust: credential.TrustStore{ca.IssuerID(): ca.PublicKey()}, now: time.Now()}
	mk := func(id string) (*credential.Credential, *mlkem.DecapsulationKey768, []byte) {
		dk, _ := mlkem.GenerateKey768()
		c, err := ca.Issue(id, dk.EncapsulationKey().Bytes(), f.now.Add(-time.Hour), f.now.Add(time.Hour))
		if err != nil {
			b.Fatal(err)
		}
		enc, _ := c.Marshal()
		return c, dk, enc
	}
	f.credA, f.dkA, f.encA = mk("orders.prod")
	f.credB, f.dkB, f.encB = mk("payments.prod")
	f.exporter = make([]byte, 32)
	f.nonceA, f.nonceB = make([]byte, 32), make([]byte, 32)
	rand.Read(f.exporter)
	rand.Read(f.nonceA)
	rand.Read(f.nonceB)
	return f
}

func BenchmarkQSAMCredentialVerify(b *testing.B) {
	f := newFixture(b)
	for b.Loop() {
		if err := f.credA.Verify(f.trust, f.now); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkQSAMHandshakeServer is B's cryptographic work in Establish:
// verify cred_A, decapsulate ct_B, encapsulate to cred_A, transcript,
// key schedule and conf_B.
func BenchmarkQSAMHandshakeServer(b *testing.B) {
	f := newFixture(b)
	ekB := f.dkB.EncapsulationKey()
	_, ctB := ekB.Encapsulate()
	for b.Loop() {
		if err := f.credA.Verify(f.trust, f.now); err != nil {
			b.Fatal(err)
		}
		ssB, _ := f.dkB.Decapsulate(ctB)
		ekA, _ := f.credA.EncapsulationKey()
		ssA, ctA := ekA.Encapsulate()
		encA, _ := f.credA.Marshal()
		th := handshake.TranscriptHash(encA, f.encB, ctB, ctA, f.nonceA, f.nonceB)
		k, _ := handshake.DeriveKeys(f.exporter, ssB, ssA, th)
		sink = handshake.ConfB(k.Conf, th)
	}
}

// BenchmarkQSAMHandshakeClient is A's work per handshake with cred_B
// already verified and cached: encapsulate to cred_B, decapsulate ct_A,
// transcript, key schedule and the conf_B check.
func BenchmarkQSAMHandshakeClient(b *testing.B) {
	f := newFixture(b)
	ekB, _ := f.credB.EncapsulationKey()
	_, ctA := f.dkA.EncapsulationKey().Encapsulate()
	for b.Loop() {
		ssB, ctB := ekB.Encapsulate()
		ssA, _ := f.dkA.Decapsulate(ctA)
		th := handshake.TranscriptHash(f.encA, f.encB, ctB, ctA, f.nonceA, f.nonceB)
		k, _ := handshake.DeriveKeys(f.exporter, ssB, ssA, th)
		c := handshake.ConfB(k.Conf, th)
		sink = hmac.Equal(c[:], c[:])
	}
}

// BenchmarkQSAMTag is the per-RPC MAC (computed by the client and again by
// the server), default mode.
func BenchmarkQSAMTag(b *testing.B) {
	var key [32]byte
	var sid [16]byte
	seq := uint64(0)
	for b.Loop() {
		seq++
		sink = handshake.Tag(key, sid, seq, "/grpc.testing.TestService/UnaryCall", nil)
	}
}

func benchToken(b *testing.B, s bearer.Signer, v bearer.Verifier, validate bool) {
	iss := &bearer.Issuer{ID: "iss", Signer: s, Lifetime: time.Hour}
	val := &bearer.Validator{Issuer: "iss", Audience: "payments.prod", Verifier: v}
	tok, err := iss.Mint("orders.prod", "payments.prod")
	if err != nil {
		b.Fatal(err)
	}
	b.ReportMetric(float64(len(tok)), "token-bytes")
	for b.Loop() {
		if validate {
			if _, err := val.Validate(tok); err != nil {
				b.Fatal(err)
			}
		} else {
			sink, _ = iss.Mint("orders.prod", "payments.prod")
		}
	}
}

func BenchmarkTokenES256Validate(b *testing.B) {
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	benchToken(b, bearer.ES256{Key: k}, bearer.ES256Verifier{Key: &k.PublicKey}, true)
}

func BenchmarkTokenMLDSA65Validate(b *testing.B) {
	k, _ := mldsa.GenerateKey(mldsa.MLDSA65())
	benchToken(b, bearer.MLDSA65{Key: k}, bearer.MLDSA65Verifier{Key: k.PublicKey()}, true)
}

func BenchmarkTokenES256Mint(b *testing.B) {
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	benchToken(b, bearer.ES256{Key: k}, bearer.ES256Verifier{Key: &k.PublicKey}, false)
}

func BenchmarkTokenMLDSA65Mint(b *testing.B) {
	k, _ := mldsa.GenerateKey(mldsa.MLDSA65())
	benchToken(b, bearer.MLDSA65{Key: k}, bearer.MLDSA65Verifier{Key: k.PublicKey()}, false)
}

// issuerCred enrols a fresh ML-KEM-768 key with a new issuer for sigAlg
// (QSAM5).
func issuerCred(b *testing.B, sigAlg string) (credential.Issuer, *credential.Credential, credential.TrustStore) {
	iss, err := credential.NewIssuer(sigAlg, "bench-issuer", nil)
	if err != nil {
		b.Fatal(err)
	}
	dk, _ := mlkem.GenerateKey768()
	now := time.Now()
	c, err := credential.Issue(iss, "orders.prod", dk.EncapsulationKey().Bytes(), now.Add(-time.Hour), now.Add(time.Hour))
	if err != nil {
		b.Fatal(err)
	}
	return iss, c, credential.TrustStore{iss.IssuerID(): iss.Key()}
}

// reportSizes adds the credential's sizes as metrics. Call it after the
// b.Loop loop: b.Loop's first call resets the timer, which drops metrics
// reported earlier.
func reportSizes(b *testing.B, iss credential.Issuer, c *credential.Credential) {
	enc, _ := c.Marshal()
	b.ReportMetric(float64(len(enc)), "cred-bytes")
	b.ReportMetric(float64(len(c.Sig)), "sig-bytes")
	b.ReportMetric(float64(len(iss.Key().Bytes())), "issuer-pk-bytes")
}

// BenchmarkIssuerSign is the issuer's signature over a credential's tbs,
// per issuer algorithm (QSAM5).
func BenchmarkIssuerSign(b *testing.B) {
	for _, alg := range credential.SigAlgs {
		b.Run(alg, func(b *testing.B) {
			iss, c, _ := issuerCred(b, alg)
			tbs, _ := c.TBS()
			for b.Loop() {
				sink, _ = iss.Sign(tbs)
			}
			reportSizes(b, iss, c)
		})
	}
}

// BenchmarkIssuerVerify is a peer's full credential check (Section 3.3,
// signature included), per issuer algorithm (QSAM5).
func BenchmarkIssuerVerify(b *testing.B) {
	for _, alg := range credential.SigAlgs {
		b.Run(alg, func(b *testing.B) {
			iss, c, trust := issuerCred(b, alg)
			now := time.Now()
			for b.Loop() {
				if err := c.Verify(trust, now); err != nil {
					b.Fatal(err)
				}
			}
			reportSizes(b, iss, c)
		})
	}
}
