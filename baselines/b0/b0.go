// Package b0 is baseline B0 (protocol spec, Section 10): classical TLS 1.3
// with ECDSA P-256 mutual TLS, and an ES256 JWT as the per-RPC credential.
//
// B0 is the pre-quantum reference point. Its key exchange is X25519 only
// (no hybrid ML-KEM), and its certificates and handshake signatures are
// ECDSA P-256 with SHA-256.
package b0

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"time"

	"google.golang.org/grpc"

	"github.com/budisentana/qsam/baselines/bearer"
)

// Group and Scheme are the only key exchange and handshake signature
// scheme B0 allows.
const (
	Group  = tls.X25519
	Scheme = tls.ECDSAWithP256AndSHA256
)

// CA is an ECDSA P-256 certificate authority.
type CA struct {
	Cert *x509.Certificate
	Key  *ecdsa.PrivateKey
}

// NewCA creates a self-signed ECDSA P-256 root certificate.
func NewCA(commonName string, validFor time.Duration) (*CA, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber:          serial(),
		Subject:               pkix.Name{CommonName: commonName},
		NotBefore:             now.Add(-time.Minute),
		NotAfter:              now.Add(validFor),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLenZero:        true,
		SignatureAlgorithm:    x509.ECDSAWithSHA256,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	return &CA{Cert: cert, Key: key}, nil
}

// Pool returns a certificate pool containing only this CA.
func (ca *CA) Pool() *x509.CertPool {
	p := x509.NewCertPool()
	p.AddCert(ca.Cert)
	return p
}

// IssueServer issues an ECDSA P-256 server certificate for dnsNames.
func (ca *CA) IssueServer(commonName string, dnsNames []string, validFor time.Duration) (tls.Certificate, error) {
	return ca.issue(commonName, dnsNames, x509.ExtKeyUsageServerAuth, validFor)
}

// IssueClient issues an ECDSA P-256 client certificate.
func (ca *CA) IssueClient(commonName string, validFor time.Duration) (tls.Certificate, error) {
	return ca.issue(commonName, nil, x509.ExtKeyUsageClientAuth, validFor)
}

func (ca *CA) issue(cn string, dnsNames []string, eku x509.ExtKeyUsage, validFor time.Duration) (tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber:       serial(),
		Subject:            pkix.Name{CommonName: cn},
		DNSNames:           dnsNames,
		NotBefore:          now.Add(-time.Minute),
		NotAfter:           now.Add(validFor),
		KeyUsage:           x509.KeyUsageDigitalSignature,
		ExtKeyUsage:        []x509.ExtKeyUsage{eku},
		SignatureAlgorithm: x509.ECDSAWithSHA256,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.Cert, &key.PublicKey, ca.Key)
	if err != nil {
		return tls.Certificate{}, err
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{
		Certificate:                  [][]byte{der},
		PrivateKey:                   key,
		Leaf:                         leaf,
		SupportedSignatureAlgorithms: []tls.SignatureScheme{Scheme},
	}, nil
}

// ServerTLSConfig returns the B0 server configuration: TLS 1.3, X25519,
// and a required, verified client certificate from clientCAs.
func ServerTLSConfig(cert tls.Certificate, clientCAs *x509.CertPool) *tls.Config {
	return &tls.Config{
		MinVersion:       tls.VersionTLS13,
		MaxVersion:       tls.VersionTLS13,
		CurvePreferences: []tls.CurveID{Group},
		Certificates:     []tls.Certificate{cert},
		ClientAuth:       tls.RequireAndVerifyClientCert,
		ClientCAs:        clientCAs,
	}
}

// ClientTLSConfig returns the B0 client configuration.
func ClientTLSConfig(cert tls.Certificate, roots *x509.CertPool, serverName string) *tls.Config {
	return &tls.Config{
		MinVersion:       tls.VersionTLS13,
		MaxVersion:       tls.VersionTLS13,
		CurvePreferences: []tls.CurveID{Group},
		Certificates:     []tls.Certificate{cert},
		RootCAs:          roots,
		ServerName:       serverName,
	}
}

// NewTokenIssuer returns an ES256 JWT issuer with a fresh P-256 key, and
// the verifier for its tokens.
func NewTokenIssuer(id string, lifetime time.Duration) (*bearer.Issuer, bearer.Verifier, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	return &bearer.Issuer{ID: id, Signer: bearer.ES256{Key: key}, Lifetime: lifetime},
		bearer.ES256Verifier{Key: &key.PublicKey}, nil
}

// ServerOptions validates an ES256 JWT on every RPC.
func ServerOptions(v *bearer.Validator) []grpc.ServerOption { return bearer.ServerOptions(v) }

// DialOptions attaches the token from src to every RPC.
func DialOptions(src bearer.Source) []grpc.DialOption { return bearer.DialOptions(src) }

func serial() *big.Int {
	n, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		panic(err)
	}
	return n
}
