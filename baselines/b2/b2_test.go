package b2

import (
	"context"
	"crypto/tls"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"

	"github.com/budisentana/qsam/baselines/b0"
	"github.com/budisentana/qsam/baselines/b1"
	"github.com/budisentana/qsam/baselines/bearer"
	"github.com/budisentana/qsam/internal/pqpki"
)

// TestB2OverGRPC runs B2 end to end: B1's PQ mutual TLS plus an ML-DSA-65
// JWT per RPC.
func TestB2OverGRPC(t *testing.T) {
	ca, err := pqpki.NewCA("qsam-b2-test-ca", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	srvCert, _ := ca.IssueServer("b2-server", []string{"b2.test"}, time.Hour)
	cliCert, _ := ca.IssueClient("b2-client", time.Hour)

	iss, ver, err := NewTokenIssuer("b2-token-issuer", 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	val := &bearer.Validator{Issuer: "b2-token-issuer", Audience: "payments.prod", Verifier: ver}

	type seenRPC struct {
		sub   string
		state tls.ConnectionState
	}
	seen := make(chan seenRPC, 16)
	opts := append([]grpc.ServerOption{grpc.Creds(credentials.NewTLS(b1.ServerTLSConfig(srvCert, ca.Pool())))},
		ServerOptions(val)...)
	opts = append(opts, grpc.ChainUnaryInterceptor(func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, h grpc.UnaryHandler) (any, error) {
		c, _ := bearer.ClaimsFromContext(ctx)
		pr, _ := peer.FromContext(ctx)
		ti, _ := pr.AuthInfo.(credentials.TLSInfo)
		seen <- seenRPC{c.Subject, ti.State}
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
			credentials.NewTLS(b1.ClientTLSConfig(cliCert, ca.Pool(), "b2.test")))}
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
		s := <-seen
		if s.sub != "orders.prod" {
			t.Errorf("subject = %q", s.sub)
		}
		if s.state.CurveID != tls.X25519MLKEM768 || len(s.state.VerifiedChains) == 0 {
			t.Errorf("channel is not B1's PQ mutual TLS: group=%v verified=%d", s.state.CurveID, len(s.state.VerifiedChains))
		}
	}
	tok, _ := src.Token()
	t.Logf("B2 token: %d bytes per RPC", len(tok))

	if _, err := dial(nil).Check(ctx, &healthpb.HealthCheckRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Errorf("no token: err = %v, want Unauthenticated", err)
	}
	// A valid B0 (ES256) token is not accepted by B2.
	es, _, err := b0.NewTokenIssuer("b2-token-issuer", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	esSrc := &bearer.CachedSource{Issuer: es, Subject: "orders.prod", Audience: "payments.prod"}
	if _, err := dial(esSrc).Check(ctx, &healthpb.HealthCheckRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Errorf("ES256 token: err = %v, want Unauthenticated", err)
	}
}
