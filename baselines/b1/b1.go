// Package b1 is baseline B1 (protocol spec, Section 10): TLS 1.3 with the
// hybrid X25519MLKEM768 key exchange and ML-DSA-65 mutual TLS. The mTLS
// identity is the only per-RPC credential.
//
// Certificates come from an ML-DSA-65 X.509 PKI built with crypto/x509
// (see internal/pqpki); crypto/tls signs and verifies the TLS 1.3
// CertificateVerify with ML-DSA-65 (SignatureScheme 0x0905).
//
// Note on Go 1.27: crypto/tls leaves ML-DSA out of the
// signature_algorithms_cert extension (go.dev/issue/82536). That extension
// only advertises which certificate-chain signatures a peer accepts; the
// chains here are still ML-DSA-65 signed and verified by crypto/x509, and
// the handshake signatures use ML-DSA-65.
package b1

import (
	"crypto/tls"
	"crypto/x509"

	"github.com/budisentana/qsam/internal/pqpki"
)

// ServerTLSConfig returns the B1 server configuration: TLS 1.3 only,
// X25519MLKEM768 only, and a required, verified client certificate from
// clientCAs. cert should be an ML-DSA-65 certificate (pqpki.CA.IssueServer).
func ServerTLSConfig(cert tls.Certificate, clientCAs *x509.CertPool) *tls.Config {
	return pqpki.MutualServerConfig(cert, clientCAs)
}

// ClientTLSConfig returns the B1 client configuration. cert should be an
// ML-DSA-65 client certificate (pqpki.CA.IssueClient).
func ClientTLSConfig(cert tls.Certificate, roots *x509.CertPool, serverName string) *tls.Config {
	return pqpki.MutualClientConfig(cert, roots, serverName)
}
