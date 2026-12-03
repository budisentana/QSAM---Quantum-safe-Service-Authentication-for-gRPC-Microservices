package b0

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"

	"github.com/budisentana/qsam/baselines/bearer"
	"github.com/budisentana/qsam/internal/tlswire"
)

const serverName = "b0.test"

type pki struct {
	ca             *CA
	server, client tls.Certificate
}

func newPKI(t *testing.T) *pki {
	t.Helper()
	ca, err := NewCA("qsam-b0-test-ca", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	srv, err := ca.IssueServer("b0-server", []string{serverName}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	cli, err := ca.IssueClient("b0-client", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return &pki{ca: ca, server: srv, client: cli}
}

// TestB0IsClassicalMutualTLS checks, on both sides and on the wire, that
// B0 is TLS 1.3 with X25519 and ECDSA P-256 mutual authentication, with no
// post-quantum component.
func TestB0IsClassicalMutualTLS(t *testing.T) {
	p := newPKI(t)
	r, err := tlswire.Run(ServerTLSConfig(p.server, p.ca.Pool()), ClientTLSConfig(p.client, p.ca.Pool(), serverName))
	if err != nil {
		t.Fatal(err)
	}
	if r.ServerErr != nil || r.ClientErr != nil {
		t.Fatalf("handshake failed: server=%v client=%v", r.ServerErr, r.ClientErr)
	}
	for side, st := range map[string]tls.ConnectionState{"server": r.Server, "client": r.Client} {
		if st.Version != tls.VersionTLS13 || st.CurveID != tls.X25519 {
			t.Errorf("%s: version=%x group=%v, want TLS 1.3 / X25519", side, st.Version, st.CurveID)
		}
		if len(st.VerifiedChains) == 0 {
			t.Fatalf("%s: peer not verified", side)
		}
		leaf := st.PeerCertificates[0]
		if leaf.PublicKeyAlgorithm != x509.ECDSA || leaf.SignatureAlgorithm != x509.ECDSAWithSHA256 {
			t.Errorf("%s: peer leaf %v signed with %v", side, leaf.PublicKeyAlgorithm, leaf.SignatureAlgorithm)
		}
	}
	w := r.Wire
	if r.WireErr != nil {
		t.Fatalf("wire analysis: %v", r.WireErr)
	}
	if w.ServerGroup != tls.X25519 || w.ServerKeyShareLen != 32 {
		t.Errorf("wire: group %v (%d B), want X25519 (32 B)", w.ServerGroup, w.ServerKeyShareLen)
	}
	if _, hybrid := w.ClientKeyShares[tls.X25519MLKEM768]; hybrid {
		t.Error("wire: client offered an X25519MLKEM768 key share")
	}
	for side, cv := range map[string]*tlswire.CertVerify{"server": w.ServerCertVerify, "client": w.ClientCertVerify} {
		if cv == nil || cv.Scheme != tls.ECDSAWithP256AndSHA256 {
			t.Errorf("wire: %s CertificateVerify = %+v, want ECDSAWithP256AndSHA256", side, cv)
		}
	}
	t.Logf("B0 handshake on the wire: group=%v (%d B), server CertificateVerify=%v (%d B), client CertificateVerify=%v (%d B)",
		w.ServerGroup, w.ServerKeyShareLen, w.ServerCertVerify.Scheme, w.ServerCertVerify.SignatureLen,
		w.ClientCertVerify.Scheme, w.ClientCertVerify.SignatureLen)
}

func TestB0RequiresClientCertificate(t *testing.T) {
	p := newPKI(t)
	cli := ClientTLSConfig(p.client, p.ca.Pool(), serverName)
	cli.Certificates = nil
	r, err := tlswire.Run(ServerTLSConfig(p.server, p.ca.Pool()), cli)
	if err != nil {
		t.Fatal(err)
	}
	if r.ServerErr == nil {
		t.Fatal("server accepted a client without a certificate")
	}
}

// TestB0OverGRPC runs B0 end to end: mTLS plus an ES256 JWT per RPC.
func TestB0OverGRPC(t *testing.T) {
	p := newPKI(t)
	iss, ver, err := NewTokenIssuer("b0-token-issuer", 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	val := &bearer.Validator{Issuer: "b0-token-issuer", Audience: "payments.prod", Verifier: ver}

	seen := make(chan string, 16)
	opts := append([]grpc.ServerOption{grpc.Creds(credentials.NewTLS(ServerTLSConfig(p.server, p.ca.Pool())))},
		ServerOptions(val)...)
	opts = append(opts, grpc.ChainUnaryInterceptor(func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, h grpc.UnaryHandler) (any, error) {
		if c, ok := bearer.ClaimsFromContext(ctx); ok {
			seen <- c.Subject
		}
		return h(ctx, req)
	}))
	srv := grpc.NewServer(opts...)
	healthpb.RegisterHealthServer(srv, health.NewServer())
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve(ln)
	defer srv.Stop()

	dial := func(src bearer.Source) healthpb.HealthClient {
		dopts := []grpc.DialOption{grpc.WithTransportCredentials(
			credentials.NewTLS(ClientTLSConfig(p.client, p.ca.Pool(), serverName)))}
		if src != nil {
			dopts = append(dopts, DialOptions(src)...)
		}
		cc, err := grpc.NewClient(ln.Addr().String(), dopts...)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { cc.Close() })
		return healthpb.NewHealthClient(cc)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	src := &bearer.CachedSource{Issuer: iss, Subject: "orders.prod", Audience: "payments.prod", RefreshBefore: time.Minute}
	hc := dial(src)
	for i := 0; i < 3; i++ {
		if _, err := hc.Check(ctx, &healthpb.HealthCheckRequest{}); err != nil {
			t.Fatal(err)
		}
		if sub := <-seen; sub != "orders.prod" {
			t.Errorf("subject = %q", sub)
		}
	}
	if src.Mints() != 1 {
		t.Errorf("minted %d tokens for 3 calls, want 1 (cached)", src.Mints())
	}
	if _, err := dial(nil).Check(ctx, &healthpb.HealthCheckRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Errorf("no token: err = %v, want Unauthenticated", err)
	}
	wrongAud := &bearer.CachedSource{Issuer: iss, Subject: "orders.prod", Audience: "inventory.prod"}
	if _, err := dial(wrongAud).Check(ctx, &healthpb.HealthCheckRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Errorf("wrong audience: err = %v, want Unauthenticated", err)
	}
}
