package b1

import (
	"context"
	"crypto/mldsa"
	"crypto/tls"
	"crypto/x509"
	"net"
	"slices"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/peer"

	"github.com/budisentana/qsam/internal/pqpki"
	"github.com/budisentana/qsam/internal/tlswire"
)

const serverName = "b1.test"

type pki struct {
	ca     *pqpki.CA
	server tls.Certificate
	client tls.Certificate
}

func newPKI(t *testing.T) *pki {
	t.Helper()
	ca, err := pqpki.NewCA("qsam-b1-test-ca", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	srv, err := ca.IssueServer("b1-server", []string{serverName}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	cli, err := ca.IssueClient("b1-client", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return &pki{ca: ca, server: srv, client: cli}
}

func runHandshake(t *testing.T, serverCfg, clientCfg *tls.Config) tlswire.Result {
	t.Helper()
	r, err := tlswire.Run(serverCfg, clientCfg)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// TestB1IsPostQuantumMutualTLS is the evidence that baseline B1 is
// post-quantum mutual TLS. It checks crypto/tls's view on both sides and,
// independently, the decrypted handshake bytes on the wire.
func TestB1IsPostQuantumMutualTLS(t *testing.T) {
	p := newPKI(t)
	r := runHandshake(t,
		ServerTLSConfig(p.server, p.ca.Pool()),
		ClientTLSConfig(p.client, p.ca.Pool(), serverName))
	if r.ServerErr != nil || r.ClientErr != nil {
		t.Fatalf("handshake failed: server=%v client=%v", r.ServerErr, r.ClientErr)
	}

	// 1. What crypto/tls reports on each side.
	for side, st := range map[string]tls.ConnectionState{"server": r.Server, "client": r.Client} {
		if st.Version != tls.VersionTLS13 {
			t.Errorf("%s: version = %x, want TLS 1.3", side, st.Version)
		}
		if st.CurveID != tls.X25519MLKEM768 {
			t.Errorf("%s: group = %v, want X25519MLKEM768", side, st.CurveID)
		}
		if st.DidResume || st.HelloRetryRequest {
			t.Errorf("%s: unexpected resume=%v hrr=%v", side, st.DidResume, st.HelloRetryRequest)
		}
		if len(st.PeerCertificates) == 0 || len(st.VerifiedChains) == 0 {
			t.Fatalf("%s: peer certificate not presented or not verified", side)
		}
		leaf := st.PeerCertificates[0]
		assertMLDSA65Leaf(t, side+" peer leaf", leaf)
		chain := st.VerifiedChains[0]
		if root := chain[len(chain)-1]; !root.Equal(p.ca.Cert) || root.SignatureAlgorithm != x509.MLDSA65 {
			t.Errorf("%s: chain does not end at the ML-DSA-65 test CA", side)
		}
	}

	// 2. What was actually on the wire.
	w := r.Wire
	if r.WireErr != nil {
		t.Fatalf("wire analysis: %v", r.WireErr)
	}
	if w.HelloRetryRequest {
		t.Error("wire: HelloRetryRequest seen")
	}
	if w.ServerGroup != tls.X25519MLKEM768 {
		t.Errorf("wire: ServerHello key_share group = %v, want X25519MLKEM768", w.ServerGroup)
	}
	// X25519MLKEM768 shares: client = ML-KEM-768 ek (1184) + X25519 (32);
	// server = ML-KEM-768 ciphertext (1088) + X25519 (32).
	if w.ServerKeyShareLen != 1088+32 {
		t.Errorf("wire: server key share is %d bytes, want 1120", w.ServerKeyShareLen)
	}
	if n := w.ClientKeyShares[tls.X25519MLKEM768]; n != 1184+32 {
		t.Errorf("wire: client X25519MLKEM768 key share is %d bytes, want 1216", n)
	}
	if !slices.Equal(w.ClientSupportedGroups, []tls.CurveID{tls.X25519MLKEM768}) {
		t.Errorf("wire: client offered groups %v, want only X25519MLKEM768", w.ClientSupportedGroups)
	}
	if !w.CertificateRequest || !slices.Contains(w.CertRequestSigAlgs, tls.MLDSA65) {
		t.Errorf("wire: CertificateRequest=%v with sigalgs %v, want one offering ML-DSA-65",
			w.CertificateRequest, w.CertRequestSigAlgs)
	}
	for side, cv := range map[string]*tlswire.CertVerify{"server": w.ServerCertVerify, "client": w.ClientCertVerify} {
		if cv == nil {
			t.Errorf("wire: no %s CertificateVerify", side)
			continue
		}
		if cv.Scheme != tls.MLDSA65 {
			t.Errorf("wire: %s CertificateVerify scheme = %v, want ML-DSA-65 (0x0905)", side, cv.Scheme)
		}
		if cv.SignatureLen != mldsa.MLDSA65SignatureSize {
			t.Errorf("wire: %s signature is %d bytes, want %d", side, cv.SignatureLen, mldsa.MLDSA65SignatureSize)
		}
	}
	if w.ServerLeaf == nil || w.ClientLeaf == nil {
		t.Fatal("wire: a Certificate message is missing")
	}
	assertMLDSA65Leaf(t, "wire server leaf", w.ServerLeaf)
	assertMLDSA65Leaf(t, "wire client leaf", w.ClientLeaf)

	t.Logf("B1 handshake on the wire: suite=%s group=%v (client share %d B, server share %d B), "+
		"server CertificateVerify=%v (%d B), client CertificateVerify=%v (%d B), certs signed with %v",
		tls.CipherSuiteName(w.CipherSuite), w.ServerGroup,
		w.ClientKeyShares[tls.X25519MLKEM768], w.ServerKeyShareLen,
		w.ServerCertVerify.Scheme, w.ServerCertVerify.SignatureLen,
		w.ClientCertVerify.Scheme, w.ClientCertVerify.SignatureLen,
		w.ServerLeaf.SignatureAlgorithm)
}

func assertMLDSA65Leaf(t *testing.T, what string, c *x509.Certificate) {
	t.Helper()
	if c.PublicKeyAlgorithm != x509.MLDSA {
		t.Errorf("%s: public key algorithm = %v, want ML-DSA", what, c.PublicKeyAlgorithm)
	}
	pk, ok := c.PublicKey.(*mldsa.PublicKey)
	if !ok || pk.Parameters() != mldsa.MLDSA65() {
		t.Errorf("%s: public key is %T, want ML-DSA-65", what, c.PublicKey)
	}
	if c.SignatureAlgorithm != x509.MLDSA65 {
		t.Errorf("%s: signed with %v, want ML-DSA-65", what, c.SignatureAlgorithm)
	}
}

func TestB1RequiresClientCertificate(t *testing.T) {
	p := newPKI(t)
	cli := ClientTLSConfig(p.client, p.ca.Pool(), serverName)
	cli.Certificates = nil
	r := runHandshake(t, ServerTLSConfig(p.server, p.ca.Pool()), cli)
	if r.ServerErr == nil {
		t.Fatal("server accepted a client without a certificate")
	}
}

func TestB1RejectsClientFromOtherCA(t *testing.T) {
	p := newPKI(t)
	other := newPKI(t)
	r := runHandshake(t,
		ServerTLSConfig(p.server, p.ca.Pool()),
		ClientTLSConfig(other.client, p.ca.Pool(), serverName))
	if r.ServerErr == nil {
		t.Fatal("server accepted a client certificate from an untrusted CA")
	}
}

func TestB1RequiresHybridGroup(t *testing.T) {
	p := newPKI(t)
	cli := ClientTLSConfig(p.client, p.ca.Pool(), serverName)
	cli.CurvePreferences = []tls.CurveID{tls.X25519} // classical only
	r := runHandshake(t, ServerTLSConfig(p.server, p.ca.Pool()), cli)
	if r.ServerErr == nil || r.ClientErr == nil {
		t.Fatal("handshake succeeded without X25519MLKEM768")
	}
}

// TestB1OverGRPC checks that the same properties hold for a real gRPC call
// with grpc-go's TLS transport credentials.
func TestB1OverGRPC(t *testing.T) {
	p := newPKI(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	seen := make(chan credentials.TLSInfo, 1)
	srv := grpc.NewServer(
		grpc.Creds(credentials.NewTLS(ServerTLSConfig(p.server, p.ca.Pool()))),
		grpc.UnaryInterceptor(func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, h grpc.UnaryHandler) (any, error) {
			if pr, ok := peer.FromContext(ctx); ok {
				if ti, ok := pr.AuthInfo.(credentials.TLSInfo); ok {
					seen <- ti
				}
			}
			return h(ctx, req)
		}))
	healthpb.RegisterHealthServer(srv, health.NewServer())
	go srv.Serve(ln)
	defer srv.Stop()

	cc, err := grpc.NewClient(ln.Addr().String(), grpc.WithTransportCredentials(
		credentials.NewTLS(ClientTLSConfig(p.client, p.ca.Pool(), serverName))))
	if err != nil {
		t.Fatal(err)
	}
	defer cc.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var pr peer.Peer
	if _, err := healthpb.NewHealthClient(cc).Check(ctx, &healthpb.HealthCheckRequest{}, grpc.Peer(&pr)); err != nil {
		t.Fatal(err)
	}

	var srvInfo credentials.TLSInfo
	select {
	case srvInfo = <-seen:
	default:
		t.Fatal("server saw no TLS peer info")
	}
	cliInfo, ok := pr.AuthInfo.(credentials.TLSInfo)
	if !ok {
		t.Fatal("client saw no TLS peer info")
	}
	for side, st := range map[string]tls.ConnectionState{"server": srvInfo.State, "client": cliInfo.State} {
		if st.Version != tls.VersionTLS13 || st.CurveID != tls.X25519MLKEM768 {
			t.Errorf("%s: version=%x group=%v", side, st.Version, st.CurveID)
		}
		if len(st.VerifiedChains) == 0 {
			t.Errorf("%s: peer not verified", side)
			continue
		}
		assertMLDSA65Leaf(t, side+" peer leaf", st.PeerCertificates[0])
	}
}
