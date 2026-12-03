package tlswire

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	"testing"
	"time"
)

// TestAnalyzeClassicalControl is a control for the post-quantum tests: on
// a classical ECDSA P-256 / X25519 handshake the analyzer must report
// exactly that, so a passing ML-DSA-65 check cannot come from a parser
// that always returns the expected answer.
func TestAnalyzeClassicalControl(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "control"},
		DNSNames:     []string{"control.test"},
		NotBefore:    time.Now().Add(-time.Minute),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		IsCA:         true, BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
	leaf, _ := x509.ParseCertificate(der)
	pool := x509.NewCertPool()
	pool.AddCert(leaf)

	srvCfg := &tls.Config{
		MinVersion: tls.VersionTLS13, CurvePreferences: []tls.CurveID{tls.X25519},
		Certificates: []tls.Certificate{cert}, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: pool,
	}
	keyLog := &KeyLog{}
	cliCfg := &tls.Config{
		MinVersion: tls.VersionTLS13, CurvePreferences: []tls.CurveID{tls.X25519},
		Certificates: []tls.Certificate{cert}, RootCAs: pool, ServerName: "control.test",
		KeyLogWriter: keyLog,
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	errc := make(chan error, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			errc <- err
			return
		}
		defer c.Close()
		tc := tls.Server(c, srvCfg)
		if err := tc.Handshake(); err != nil {
			errc <- err
			return
		}
		_, err = tc.Write([]byte{1})
		errc <- err
	}()
	raw, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	rec := Record(raw)
	tc := tls.Client(rec, cliCfg)
	if err := tc.Handshake(); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.Read(make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	if err := <-errc; err != nil {
		t.Fatal(err)
	}

	c2s, s2c := rec.Bytes()
	h, err := Analyze(c2s, s2c, keyLog)
	if err != nil {
		t.Fatal(err)
	}
	if h.ServerGroup != tls.X25519 || h.ServerKeyShareLen != 32 {
		t.Errorf("group = %v (%d B), want X25519 (32 B)", h.ServerGroup, h.ServerKeyShareLen)
	}
	for side, cv := range map[string]*CertVerify{"server": h.ServerCertVerify, "client": h.ClientCertVerify} {
		if cv == nil || cv.Scheme != tls.ECDSAWithP256AndSHA256 {
			t.Errorf("%s CertificateVerify = %+v, want ECDSAWithP256AndSHA256", side, cv)
		}
	}
	if h.ServerLeaf == nil || h.ServerLeaf.PublicKeyAlgorithm != x509.ECDSA {
		t.Error("server leaf is not the ECDSA certificate")
	}
	if !h.ServerFinishedSeen || !h.ClientFinishedSeen {
		t.Error("Finished messages not found")
	}
}
