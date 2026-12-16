package interceptor_test

import (
	"context"
	"encoding/binary"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/budisentana/qsam/qsam/credential"
	"github.com/budisentana/qsam/qsam/handshake"
	"github.com/budisentana/qsam/qsam/interceptor"
	"github.com/budisentana/qsam/qsam/internal/qsamtest"
	"github.com/budisentana/qsam/qsam/registry"
)

func ctxT(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func check(ctx context.Context, cc grpc.ClientConnInterface) error {
	_, err := healthpb.NewHealthClient(cc).Check(ctx, &healthpb.HealthCheckRequest{})
	return err
}

type setup struct {
	env    *qsamtest.Env
	a, b   handshake.Identity
	server *qsamtest.Server
}

func newSetup(t *testing.T, scfg handshake.ServerConfig, extra ...grpc.ServerOption) *setup {
	env := qsamtest.New(t)
	s := &setup{env: env,
		a: env.Identity(env.Issuer, qsamtest.ClientID),
		b: env.Identity(env.Issuer, qsamtest.ServerID)}
	s.server = env.StartServer(s.b, scfg, extra...)
	return s
}

func TestEndToEnd(t *testing.T) {
	s := newSetup(t, handshake.ServerConfig{})
	c := s.env.NewClient(s.a, handshake.ClientConfig{})
	cc := s.env.Dial(s.server.Addr, c)
	ctx := ctxT(t)
	for i := 0; i < 5; i++ {
		if err := check(ctx, cc); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	if c.Handshakes() != 1 {
		t.Errorf("handshakes = %d, want 1", c.Handshakes())
	}
	if c.Fetches() != 1 {
		t.Errorf("credential fetches = %d, want 1 (no registry)", c.Fetches())
	}
	if p := s.server.Peers(); len(p) != 5 || p[0] != qsamtest.ClientID {
		t.Errorf("server saw callers %v, want 5 x %s", p, qsamtest.ClientID)
	}
}

type mapRegistry map[string]*credential.Credential

func (m mapRegistry) Lookup(_ context.Context, id string) (*credential.Credential, error) {
	if c, ok := m[id]; ok {
		return c, nil
	}
	return nil, registry.ErrNotFound
}

func TestRegistryAvoidsFetch(t *testing.T) {
	s := newSetup(t, handshake.ServerConfig{})
	c := s.env.NewClient(s.a, handshake.ClientConfig{
		Registry: mapRegistry{qsamtest.ServerID: s.b.Credential}})
	if err := check(ctxT(t), s.env.Dial(s.server.Addr, c)); err != nil {
		t.Fatal(err)
	}
	if c.Fetches() != 0 {
		t.Errorf("fetches = %d, want 0 with the credential in the registry", c.Fetches())
	}
}

func TestStreamingRPC(t *testing.T) {
	s := newSetup(t, handshake.ServerConfig{})
	cc := s.env.Dial(s.server.Addr, s.env.NewClient(s.a, handshake.ClientConfig{}))
	st, err := healthpb.NewHealthClient(cc).Watch(ctxT(t), &healthpb.HealthCheckRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Recv(); err != nil {
		t.Fatalf("stream: %v", err)
	}
	if p := s.server.Peers(); !slices.Equal(p, []string{qsamtest.ClientID}) {
		t.Errorf("server saw %v", p)
	}
}

func TestConcurrentRPCs(t *testing.T) {
	s := newSetup(t, handshake.ServerConfig{})
	c := s.env.NewClient(s.a, handshake.ClientConfig{})
	cc := s.env.Dial(s.server.Addr, c)
	ctx := ctxT(t)
	var wg sync.WaitGroup
	errs := make(chan error, 64*20)
	for g := 0; g < 64; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				if err := check(ctx, cc); err != nil {
					errs <- err
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent call failed: %v", err)
	}
	if c.Handshakes() != 1 {
		t.Errorf("handshakes = %d, want 1", c.Handshakes())
	}
}

func TestClientWithoutQSAMRejected(t *testing.T) {
	s := newSetup(t, handshake.ServerConfig{})
	err := check(ctxT(t), s.env.Dial(s.server.Addr, nil))
	if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("err = %v, want Unauthenticated", err)
	}
}

// withQSAM adds hand-made QSAM request metadata to ctx.
func withQSAM(ctx context.Context, sid [handshake.SIDSize]byte, seq uint64, tag []byte) context.Context {
	var sb [8]byte
	binary.BigEndian.PutUint64(sb[:], seq)
	return metadata.AppendToOutgoingContext(ctx,
		interceptor.MDSID, string(sid[:]), interceptor.MDSeq, string(sb[:]), interceptor.MDTag, string(tag))
}

// rawCall sends Check with hand-made QSAM metadata.
func rawCall(ctx context.Context, cc grpc.ClientConnInterface, sid [handshake.SIDSize]byte, seq uint64, tag []byte) error {
	return check(withQSAM(ctx, sid, seq, tag), cc)
}

const checkMethod = "/grpc.health.v1.Health/Check"

func TestServerChecks(t *testing.T) {
	s := newSetup(t, handshake.ServerConfig{})
	ctx := ctxT(t)
	c := s.env.NewClient(s.a, handshake.ClientConfig{})
	cc := s.env.DialRaw(s.server.Addr, c) // no interceptors: metadata set by hand
	sess, err := c.Session(ctx, cc)
	if err != nil {
		t.Fatal(err)
	}
	sid := sess.SID()

	tagFor := func(seq uint64, method string) []byte { return tagWith(sess, seq, method) }

	expect := func(name string, err error, ok bool) {
		t.Helper()
		if ok && err != nil {
			t.Errorf("%s: unexpected error %v", name, err)
		}
		if !ok && status.Code(err) != codes.Unauthenticated {
			t.Errorf("%s: err = %v, want Unauthenticated", name, err)
		}
	}

	expect("valid seq 5", rawCall(ctx, cc, sid, 5, tagFor(5, checkMethod)), true)
	expect("replay seq 5", rawCall(ctx, cc, sid, 5, tagFor(5, checkMethod)), false)
	expect("out of order seq 3", rawCall(ctx, cc, sid, 3, tagFor(3, checkMethod)), true)
	expect("seq 0", rawCall(ctx, cc, sid, 0, tagFor(0, checkMethod)), false)
	expect("tag for another method", rawCall(ctx, cc, sid, 6, tagFor(6, "/other.v1.Svc/Do")), false)
	bad := tagFor(7, checkMethod)
	bad[0] ^= 1
	expect("flipped tag bit", rawCall(ctx, cc, sid, 7, bad), false)
	expect("seq 7 still fresh after forged attempt", rawCall(ctx, cc, sid, 7, tagFor(7, checkMethod)), true)
	expect("unknown sid", rawCall(ctx, cc, [handshake.SIDSize]byte{1}, 8, tagFor(8, checkMethod)), false)
	expect("seq 2000", rawCall(ctx, cc, sid, 2000, tagFor(2000, checkMethod)), true)
	expect("seq 900 below window", rawCall(ctx, cc, sid, 900, tagFor(900, checkMethod)), false)
	expect("seq 977 inside window", rawCall(ctx, cc, sid, 977, tagFor(977, checkMethod)), true)

	// The sid belongs to this TLS connection only (Section 5.3, check 1).
	cc2 := s.env.DialRaw(s.server.Addr, c)
	expect("sid on another TLS connection", rawCall(ctx, cc2, sid, 3000, tagFor(3000, checkMethod)), false)
}

func TestUntrustedClientCredential(t *testing.T) {
	s := newSetup(t, handshake.ServerConfig{})
	rogue, err := credential.NewCA("qsam-test-issuer") // same name, other key
	if err != nil {
		t.Fatal(err)
	}
	a := s.env.Identity(rogue, qsamtest.ClientID)
	c := s.env.NewClient(a, handshake.ClientConfig{})
	err = check(ctxT(t), s.env.Dial(s.server.Addr, c))
	if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("err = %v, want Unauthenticated", err)
	}
	if c.Handshakes() != 0 {
		t.Error("handshake completed with an untrusted credential")
	}
}

func TestExpiredClientCredential(t *testing.T) {
	s := newSetup(t, handshake.ServerConfig{})
	// The client's own clock is wrong; the server's is right.
	a := s.env.IdentityValid(s.env.Issuer, qsamtest.ClientID, s.env.Start.Add(-2*time.Hour), s.env.Start.Add(-61*time.Second))
	c := s.env.NewClient(a, handshake.ClientConfig{})
	err := check(ctxT(t), s.env.Dial(s.server.Addr, c))
	if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("err = %v, want Unauthenticated", err)
	}
}

// TestImpostorServerFailsKeyConfirmation: a server with a valid credential
// for a different service answers while the client expects B's credential
// (from its registry). It cannot decapsulate ct_B, so conf_B fails.
func TestImpostorServerFailsKeyConfirmation(t *testing.T) {
	env := qsamtest.New(t)
	a := env.Identity(env.Issuer, qsamtest.ClientID)
	realB := env.Identity(env.Issuer, qsamtest.ServerID)
	impostor := env.StartServer(env.Identity(env.Issuer, "impostor.prod"), handshake.ServerConfig{})
	c := env.NewClient(a, handshake.ClientConfig{Registry: mapRegistry{qsamtest.ServerID: realB.Credential}})
	err := check(ctxT(t), env.Dial(impostor.Addr, c))
	if status.Code(err) != codes.Unauthenticated || c.Handshakes() != 0 {
		t.Fatalf("err = %v, handshakes = %d; want Unauthenticated and no session", err, c.Handshakes())
	}
}

// TestWrongServerIDFromFetch: the fetched credential names another service.
func TestWrongServerIDFromFetch(t *testing.T) {
	env := qsamtest.New(t)
	a := env.Identity(env.Issuer, qsamtest.ClientID)
	other := env.StartServer(env.Identity(env.Issuer, "impostor.prod"), handshake.ServerConfig{})
	c := env.NewClient(a, handshake.ClientConfig{})
	if err := check(ctxT(t), env.Dial(other.Addr, c)); err == nil {
		t.Fatal("client accepted a credential for the wrong service")
	}
	if c.Handshakes() != 0 {
		t.Error("handshake ran with the wrong server credential")
	}
}

// TestRekeyAfterMaxCallsWithGrace drives the client session API by hand
// over a plain connection (as the interceptor does), so it can also send
// RPCs under the old sid on the same TLS connection after a rekey.
func TestRekeyAfterMaxCallsWithGrace(t *testing.T) {
	s := newSetup(t, handshake.ServerConfig{})
	ctx := ctxT(t)
	c := s.env.NewClient(s.a, handshake.ClientConfig{MaxCalls: 3})
	cc := s.env.DialRaw(s.server.Addr, c)
	call := func() (*handshake.ClientSession, error) {
		sess, err := c.Session(ctx, cc)
		if err != nil {
			return nil, err
		}
		seq, tag := sess.Next(checkMethod, nil)
		return sess, rawCall(ctx, cc, sess.SID(), seq, tag[:])
	}

	var sids [][handshake.SIDSize]byte
	var old *handshake.ClientSession
	for i := 0; i < 4; i++ { // seq 1..3 on the first sid, then a rekey
		sess, err := call()
		if err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
		if i == 0 {
			old = sess
		}
		sids = append(sids, sess.SID())
	}
	if c.Handshakes() != 2 {
		t.Fatalf("handshakes = %d, want 2", c.Handshakes())
	}
	if sids[2] != old.SID() || sids[3] == old.SID() {
		t.Fatal("rekey did not happen after N_max = 3 calls")
	}

	// The old sid is accepted during the 5 s grace period, then rejected.
	if err := rawCall(ctx, cc, old.SID(), 100, tagWith(old, 100, checkMethod)); err != nil {
		t.Errorf("old sid inside grace period: %v", err)
	}
	s.env.Clock.Advance(handshake.DefaultRekeyGrace)
	if err := rawCall(ctx, cc, old.SID(), 101, tagWith(old, 101, checkMethod)); status.Code(err) != codes.Unauthenticated {
		t.Errorf("old sid after grace period: err = %v, want Unauthenticated", err)
	}
	if _, err := call(); err != nil {
		t.Errorf("current sid after grace period: %v", err)
	}
}

func TestRekeyAfterMaxAge(t *testing.T) {
	s := newSetup(t, handshake.ServerConfig{})
	ctx := ctxT(t)
	c := s.env.NewClient(s.a, handshake.ClientConfig{})
	cc := s.env.Dial(s.server.Addr, c)
	if err := check(ctx, cc); err != nil {
		t.Fatal(err)
	}
	s.env.Clock.Advance(handshake.DefaultMaxAge - time.Second)
	if err := check(ctx, cc); err != nil || c.Handshakes() != 1 {
		t.Fatalf("before T_max: err=%v handshakes=%d", err, c.Handshakes())
	}
	s.env.Clock.Advance(time.Second)
	if err := check(ctx, cc); err != nil || c.Handshakes() != 2 {
		t.Fatalf("at T_max: err=%v handshakes=%d, want a rekey", err, c.Handshakes())
	}
}

func TestRekeyNearCredentialExpiry(t *testing.T) {
	env := qsamtest.New(t)
	// B's credential expires 10 minutes from now.
	b := env.IdentityValid(env.Issuer, qsamtest.ServerID, env.Start.Add(-time.Hour), env.Start.Add(10*time.Minute))
	srv := env.StartServer(b, handshake.ServerConfig{})
	c := env.NewClient(env.Identity(env.Issuer, qsamtest.ClientID), handshake.ClientConfig{})
	cc := env.Dial(srv.Addr, c)
	ctx := ctxT(t)
	if err := check(ctx, cc); err != nil {
		t.Fatal(err)
	}
	env.Clock.Advance(5*time.Minute - time.Second) // 5 min + 1 s before not_after
	if err := check(ctx, cc); err != nil || c.Handshakes() != 1 {
		t.Fatalf("outside margin: err=%v handshakes=%d", err, c.Handshakes())
	}
	env.Clock.Advance(time.Second) // exactly 5 min before not_after
	if err := check(ctx, cc); err != nil || c.Handshakes() != 2 {
		t.Fatalf("inside margin: err=%v handshakes=%d, want one rekey", err, c.Handshakes())
	}
	env.Clock.Advance(time.Minute)
	if err := check(ctx, cc); err != nil || c.Handshakes() != 2 {
		t.Fatalf("later inside margin: err=%v handshakes=%d, want no further rekey", err, c.Handshakes())
	}
}

// TestNewTLSConnectionGetsNewSession forces grpc-go to replace the TLS
// connection repeatedly (server MaxConnectionAge) and checks that every
// call still succeeds, with a new handshake per connection.
func TestNewTLSConnectionGetsNewSession(t *testing.T) {
	s := newSetup(t, handshake.ServerConfig{}, grpc.KeepaliveParams(keepalive.ServerParameters{
		MaxConnectionAge: 150 * time.Millisecond, MaxConnectionAgeGrace: 50 * time.Millisecond,
	}))
	c := s.env.NewClient(s.a, handshake.ClientConfig{})
	cc := s.env.Dial(s.server.Addr, c)
	ctx := ctxT(t)
	deadline := time.Now().Add(10 * time.Second)
	calls := 0
	for c.Handshakes() < 4 {
		if time.Now().After(deadline) {
			t.Fatalf("only %d handshakes after %d calls", c.Handshakes(), calls)
		}
		if err := check(ctx, cc); err != nil {
			t.Fatalf("call %d (handshakes so far %d): %v", calls, c.Handshakes(), err)
		}
		calls++
		time.Sleep(10 * time.Millisecond)
	}
	t.Logf("%d calls over %d TLS connections, all succeeded", calls, c.Handshakes())
}

// TestStaleSessionRetried creates the case the client retry exists for:
// the client's session belongs to an open TLS connection, but the RPC goes
// out on another one. The server rejects the unknown sid before any
// handler runs, and the client re-handshakes on the new connection and
// retries once.
func TestStaleSessionRetried(t *testing.T) {
	s := newSetup(t, handshake.ServerConfig{})
	ctx := ctxT(t)
	c := s.env.NewClient(s.a, handshake.ClientConfig{})
	first := s.env.DialRaw(s.server.Addr, c)
	if _, err := c.Session(ctx, first); err != nil { // session on the first connection
		t.Fatal(err)
	}
	second := s.env.Dial(s.server.Addr, c) // same client, another TLS connection
	if err := check(ctx, second); err != nil {
		t.Fatalf("call on the second connection: %v", err)
	}
	if c.Handshakes() != 2 {
		t.Errorf("handshakes = %d, want 2 (one re-handshake for the retry)", c.Handshakes())
	}
	if n := len(s.server.Peers()); n != 1 {
		t.Errorf("handler ran %d times, want 1", n)
	}
}

func TestServerCredentialCache(t *testing.T) {
	for _, disabled := range []bool{false, true} {
		t.Run(fmt.Sprintf("disabled=%v", disabled), func(t *testing.T) {
			s := newSetup(t, handshake.ServerConfig{DisableCredentialCache: disabled})
			ctx := ctxT(t)
			// Three clients with the same identity: three handshakes, but
			// with the cache only the first verifies the signature.
			for i := 0; i < 3; i++ {
				c := s.env.NewClient(s.a, handshake.ClientConfig{})
				if err := check(ctx, s.env.Dial(s.server.Addr, c)); err != nil {
					t.Fatal(err)
				}
			}
			hits, misses := s.server.QSAM.CredentialCacheStats()
			want := [2]uint64{2, 1}
			if disabled {
				want = [2]uint64{0, 0}
			}
			if [2]uint64{hits, misses} != want {
				t.Errorf("hits=%d misses=%d, want %v", hits, misses, want)
			}
		})
	}
}

func TestServerConfigErrors(t *testing.T) {
	env := qsamtest.New(t)
	a := env.Identity(env.Issuer, qsamtest.ClientID)
	b := env.Identity(env.Issuer, qsamtest.ServerID)
	mismatched := handshake.Identity{Credential: a.Credential, DecapsulationKey: b.DecapsulationKey}
	if _, err := handshake.NewServer(handshake.ServerConfig{Identity: mismatched}); err == nil {
		t.Error("server accepted a credential that does not match its key")
	}
	if _, err := handshake.NewClient(handshake.ClientConfig{Identity: a}); err == nil {
		t.Error("client accepted an empty ServerID")
	}
}

// tagWith computes a tag with the session's keys without advancing its
// counter; tests use it to build hand-made RPC metadata.
func tagWith(s *handshake.ClientSession, seq uint64, method string) []byte {
	t := s.Tag(seq, method, nil)
	return t[:]
}

// noRekey is a client configuration that never rekeys on its own, to
// test the limits the server enforces regardless of the client.
var noRekey = handshake.ClientConfig{MaxAge: 1000 * time.Hour, MaxCalls: 1 << 40, ExpiryMargin: time.Nanosecond}

func TestServerEnforcesMaxSessionAge(t *testing.T) {
	s := newSetup(t, handshake.ServerConfig{MaxSessionAge: time.Hour})
	ctx := ctxT(t)
	c := s.env.NewClient(s.a, noRekey)
	cc := s.env.Dial(s.server.Addr, c)
	if err := check(ctx, cc); err != nil {
		t.Fatal(err)
	}
	s.env.Clock.Advance(time.Hour - time.Second)
	if err := check(ctx, cc); err != nil {
		t.Fatalf("before the server's limit: %v", err)
	}
	s.env.Clock.Advance(time.Second)
	if err := check(ctx, cc); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("at the server's limit: err = %v, want Unauthenticated", err)
	}
	if c.Handshakes() != 1 {
		t.Fatalf("handshakes = %d, want 1 (the client must not have rekeyed)", c.Handshakes())
	}
}

func TestServerDefaultLimitsAboveClientDefaults(t *testing.T) {
	if handshake.DefaultServerMaxSessionAge <= handshake.DefaultMaxAge {
		t.Error("server age limit must exceed the client's rekey age")
	}
	if handshake.DefaultServerMaxCalls <= handshake.DefaultMaxCalls {
		t.Error("server call limit must exceed the client's rekey count")
	}
	// A default client rekeys before a default server rejects anything.
	s := newSetup(t, handshake.ServerConfig{})
	ctx := ctxT(t)
	c := s.env.NewClient(s.a, handshake.ClientConfig{})
	cc := s.env.Dial(s.server.Addr, c)
	for i := 0; i < 3; i++ {
		if err := check(ctx, cc); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
		s.env.Clock.Advance(handshake.DefaultMaxAge)
	}
	if c.Handshakes() != 3 {
		t.Fatalf("handshakes = %d, want 3", c.Handshakes())
	}
}

func TestServerEnforcesClientCredentialExpiry(t *testing.T) {
	env := qsamtest.New(t)
	// A's credential expires 30 minutes from now.
	a := env.IdentityValid(env.Issuer, qsamtest.ClientID, env.Start.Add(-time.Hour), env.Start.Add(30*time.Minute))
	srv := env.StartServer(env.Identity(env.Issuer, qsamtest.ServerID), handshake.ServerConfig{})
	ctx := ctxT(t)
	c := env.NewClient(a, noRekey)
	cc := env.Dial(srv.Addr, c)
	if err := check(ctx, cc); err != nil {
		t.Fatal(err)
	}
	env.Clock.Advance(30*time.Minute + credential.ClockSkew)
	if err := check(ctx, cc); err != nil {
		t.Fatalf("at not_after + skew: %v", err)
	}
	env.Clock.Advance(time.Second)
	if err := check(ctx, cc); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("after not_after + skew: err = %v, want Unauthenticated", err)
	}
}

func TestServerEnforcesMaxSessionCalls(t *testing.T) {
	s := newSetup(t, handshake.ServerConfig{MaxSessionCalls: 3})
	ctx := ctxT(t)
	c := s.env.NewClient(s.a, noRekey)
	cc := s.env.Dial(s.server.Addr, c)
	for i := 0; i < 3; i++ {
		if err := check(ctx, cc); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	if err := check(ctx, cc); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("call 4: err = %v, want Unauthenticated", err)
	}
}

func TestServerLimitsCanBeDisabled(t *testing.T) {
	s := newSetup(t, handshake.ServerConfig{MaxSessionAge: -1, MaxSessionCalls: -1})
	ctx := ctxT(t)
	c := s.env.NewClient(s.a, noRekey)
	cc := s.env.Dial(s.server.Addr, c)
	if err := check(ctx, cc); err != nil {
		t.Fatal(err)
	}
	s.env.Clock.Advance(10 * time.Hour)
	if err := check(ctx, cc); err != nil {
		t.Fatalf("limits disabled: %v", err)
	}
}
