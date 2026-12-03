// Package qsamtest sets up QSAM end-to-end test environments: an ML-DSA-65
// TLS PKI, a QSAM credential issuer, service identities, a fake clock, and
// gRPC servers and clients over loopback TCP with TLS 1.3 + X25519MLKEM768.
package qsamtest

import (
	"context"
	"crypto/mlkem"
	"net"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"

	"github.com/budisentana/qsam/internal/pqpki"
	"github.com/budisentana/qsam/qsam/credential"
	"github.com/budisentana/qsam/qsam/handshake"
	"github.com/budisentana/qsam/qsam/interceptor"
)

// Service names used by the tests: A is the client, B the server.
const (
	ClientID   = "orders.prod"
	ServerID   = "payments.prod"
	ServerName = "payments.test" // TLS server name
)

// Clock is a settable clock, safe for concurrent use.
type Clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *Clock) Advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// Env is one test environment.
type Env struct {
	T      testing.TB
	TLSCA  *pqpki.CA
	Issuer *credential.CA
	Trust  credential.TrustStore
	Clock  *Clock
	// Start is the clock's initial time; identities are valid for a day
	// from one hour before it.
	Start time.Time
}

// New creates an environment.
func New(t testing.TB) *Env {
	t.Helper()
	ca, err := pqpki.NewCA("qsam-test-tls-ca", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	issuer, err := credential.NewCA("qsam-test-issuer")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now().Truncate(time.Second)
	return &Env{
		T: t, TLSCA: ca, Issuer: issuer,
		Trust: credential.TrustStore{issuer.IssuerID(): issuer.PublicKey()},
		Clock: &Clock{t: start}, Start: start,
	}
}

// Identity enrols serviceID with issuer (Section 3.4), valid for a day.
func (e *Env) Identity(issuer *credential.CA, serviceID string) handshake.Identity {
	return e.IdentityValid(issuer, serviceID, e.Start.Add(-time.Hour), e.Start.Add(23*time.Hour))
}

// IdentityValid enrols serviceID with an explicit validity window.
func (e *Env) IdentityValid(issuer *credential.CA, serviceID string, notBefore, notAfter time.Time) handshake.Identity {
	e.T.Helper()
	dk, err := mlkem.GenerateKey768()
	if err != nil {
		e.T.Fatal(err)
	}
	cred, err := issuer.Issue(serviceID, dk.EncapsulationKey().Bytes(), notBefore, notAfter)
	if err != nil {
		e.T.Fatal(err)
	}
	return handshake.Identity{Credential: cred, DecapsulationKey: dk}
}

// Server is a running QSAM gRPC server with the health service as the
// application service.
type Server struct {
	Addr   string
	QSAM   *handshake.Server
	GRPC   *grpc.Server
	Health *health.Server

	mu    sync.Mutex
	peers []string // authenticated caller service_ids, in order
}

// Peers returns the caller service_ids seen by application handlers.
func (s *Server) Peers() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.peers...)
}

// StartServer starts a QSAM server with identity id. cfg.Identity,
// cfg.Trust and cfg.Now are filled in when unset. Extra options are added
// after the QSAM ones.
func (e *Env) StartServer(id handshake.Identity, cfg handshake.ServerConfig, extra ...grpc.ServerOption) *Server {
	e.T.Helper()
	if cfg.Identity.Credential == nil {
		cfg.Identity = id
	}
	if cfg.Trust == nil {
		cfg.Trust = e.Trust
	}
	if cfg.Now == nil {
		cfg.Now = e.Clock.Now
	}
	hs, err := handshake.NewServer(cfg)
	if err != nil {
		e.T.Fatal(err)
	}
	cert, err := e.TLSCA.IssueServer("qsam-server", []string{ServerName}, time.Hour)
	if err != nil {
		e.T.Fatal(err)
	}
	s := &Server{QSAM: hs, Health: health.NewServer()}
	record := func(ctx context.Context) {
		if id, ok := interceptor.PeerServiceID(ctx); ok {
			s.mu.Lock()
			s.peers = append(s.peers, id)
			s.mu.Unlock()
		}
	}
	opts := interceptor.ServerOptions(hs, credentials.NewTLS(pqpki.ServerOnlyServerConfig(cert)))
	opts = append(opts,
		grpc.ChainUnaryInterceptor(func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, h grpc.UnaryHandler) (any, error) {
			record(ctx)
			return h(ctx, req)
		}),
		grpc.ChainStreamInterceptor(func(srv any, ss grpc.ServerStream, _ *grpc.StreamServerInfo, h grpc.StreamHandler) error {
			record(ss.Context())
			return h(srv, ss)
		}))
	opts = append(opts, extra...)
	s.GRPC = grpc.NewServer(opts...)
	hs.Register(s.GRPC)
	healthpb.RegisterHealthServer(s.GRPC, s.Health)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		e.T.Fatal(err)
	}
	s.Addr = ln.Addr().String()
	go s.GRPC.Serve(ln)
	e.T.Cleanup(s.GRPC.Stop)
	return s
}

// NewClient builds a QSAM client for identity id talking to ServerID.
// cfg fields left unset are filled in.
func (e *Env) NewClient(id handshake.Identity, cfg handshake.ClientConfig) *handshake.Client {
	e.T.Helper()
	if cfg.Identity.Credential == nil {
		cfg.Identity = id
	}
	if cfg.Trust == nil {
		cfg.Trust = e.Trust
	}
	if cfg.ServerID == "" {
		cfg.ServerID = ServerID
	}
	if cfg.Now == nil {
		cfg.Now = e.Clock.Now
	}
	c, err := handshake.NewClient(cfg)
	if err != nil {
		e.T.Fatal(err)
	}
	return c
}

func (e *Env) tlsCreds() credentials.TransportCredentials {
	return credentials.NewTLS(pqpki.ServerOnlyClientConfig(e.TLSCA.Pool(), ServerName))
}

// Dial connects to addr over TLS 1.3 (server-only, X25519MLKEM768). With a
// non-nil client QSAM is installed (interceptor.DialOptions); with nil it
// is a plain TLS client.
func (e *Env) Dial(addr string, c *handshake.Client) *grpc.ClientConn {
	e.T.Helper()
	opts := []grpc.DialOption{grpc.WithTransportCredentials(e.tlsCreds())}
	if c != nil {
		opts = interceptor.DialOptions(c, e.tlsCreds())
	}
	return e.newConn(addr, opts)
}

// DialRaw connects with c's wrapped TLS credentials but no QSAM
// interceptors, so tests can drive c's sessions and set QSAM metadata by
// hand.
func (e *Env) DialRaw(addr string, c *handshake.Client) *grpc.ClientConn {
	e.T.Helper()
	return e.newConn(addr, []grpc.DialOption{grpc.WithTransportCredentials(c.Credentials(e.tlsCreds()))})
}

func (e *Env) newConn(addr string, opts []grpc.DialOption) *grpc.ClientConn {
	e.T.Helper()
	cc, err := grpc.NewClient(addr, opts...)
	if err != nil {
		e.T.Fatal(err)
	}
	e.T.Cleanup(func() { cc.Close() })
	return cc
}
