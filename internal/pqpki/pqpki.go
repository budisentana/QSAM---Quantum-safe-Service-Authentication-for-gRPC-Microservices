// Package pqpki builds a small ML-DSA-65 X.509 PKI (FIPS 204 keys, signed
// with crypto/x509) and TLS 1.3 configurations restricted to the hybrid
// X25519MLKEM768 key exchange. It is shared by the baselines and by QSAM's
// own transport.
package pqpki

import (
	"crypto/mldsa"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"time"
)

// Group is the only TLS key exchange the configurations allow.
const Group = tls.X25519MLKEM768

// Scheme is the only TLS signature scheme the certificates allow.
const Scheme = tls.MLDSA65

// CA is an ML-DSA-65 certificate authority.
type CA struct {
	Cert *x509.Certificate
	Key  *mldsa.PrivateKey
}

// NewCA creates a self-signed ML-DSA-65 root certificate.
func NewCA(commonName string, validFor time.Duration) (*CA, error) {
	key, err := mldsa.GenerateKey(mldsa.MLDSA65())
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
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, key.PublicKey(), key)
	if err != nil {
		return nil, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	if cert.SignatureAlgorithm != x509.MLDSA65 {
		return nil, errors.New("pqpki: CA certificate is not signed with ML-DSA-65")
	}
	return &CA{Cert: cert, Key: key}, nil
}

// Pool returns a certificate pool containing only this CA.
func (ca *CA) Pool() *x509.CertPool {
	p := x509.NewCertPool()
	p.AddCert(ca.Cert)
	return p
}

// IssueServer issues an ML-DSA-65 server certificate for dnsNames.
func (ca *CA) IssueServer(commonName string, dnsNames []string, validFor time.Duration) (tls.Certificate, error) {
	return ca.issue(commonName, dnsNames, x509.ExtKeyUsageServerAuth, validFor)
}

// IssueClient issues an ML-DSA-65 client certificate.
func (ca *CA) IssueClient(commonName string, validFor time.Duration) (tls.Certificate, error) {
	return ca.issue(commonName, nil, x509.ExtKeyUsageClientAuth, validFor)
}

func (ca *CA) issue(cn string, dnsNames []string, eku x509.ExtKeyUsage, validFor time.Duration) (tls.Certificate, error) {
	key, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		return tls.Certificate{}, err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber: serial(),
		Subject:      pkix.Name{CommonName: cn},
		DNSNames:     dnsNames,
		NotBefore:    now.Add(-time.Minute),
		NotAfter:     now.Add(validFor),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{eku},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.Cert, key.PublicKey(), ca.Key)
	if err != nil {
		return tls.Certificate{}, err
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{
		Certificate: [][]byte{der},
		PrivateKey:  key,
		Leaf:        leaf,
		// Only ever sign the TLS CertificateVerify with ML-DSA-65.
		SupportedSignatureAlgorithms: []tls.SignatureScheme{Scheme},
	}, nil
}

// MutualServerConfig is a TLS 1.3 server configuration that requires and
// verifies an ML-DSA-65 client certificate from clientCAs.
func MutualServerConfig(cert tls.Certificate, clientCAs *x509.CertPool) *tls.Config {
	c := base()
	c.Certificates = []tls.Certificate{cert}
	c.ClientAuth = tls.RequireAndVerifyClientCert
	c.ClientCAs = clientCAs
	return c
}

// MutualClientConfig is the client side of MutualServerConfig.
func MutualClientConfig(cert tls.Certificate, roots *x509.CertPool, serverName string) *tls.Config {
	c := ServerOnlyClientConfig(roots, serverName)
	c.Certificates = []tls.Certificate{cert}
	return c
}

// ServerOnlyServerConfig is a TLS 1.3 server configuration with server-only
// authentication, as used under QSAM (spec Section 1).
func ServerOnlyServerConfig(cert tls.Certificate) *tls.Config {
	c := base()
	c.Certificates = []tls.Certificate{cert}
	c.ClientAuth = tls.NoClientCert
	return c
}

// ServerOnlyClientConfig is the client side of ServerOnlyServerConfig.
func ServerOnlyClientConfig(roots *x509.CertPool, serverName string) *tls.Config {
	c := base()
	c.RootCAs = roots
	c.ServerName = serverName
	return c
}

func base() *tls.Config {
	return &tls.Config{
		MinVersion:       tls.VersionTLS13,
		MaxVersion:       tls.VersionTLS13,
		CurvePreferences: []tls.CurveID{Group},
	}
}

func serial() *big.Int {
	n, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		panic(err) // crypto/rand does not fail
	}
	return n
}
