package handshake

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"encoding/binary"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/budisentana/qsam/qsam/credential"
	"github.com/budisentana/qsam/qsam/internal/replay"
	"github.com/budisentana/qsam/qsam/qsampb"
)

// Server defaults.
const (
	DefaultRekeyGrace         = 5 * time.Second // Section 6
	DefaultMaxSessionsPerConn = 8

	// DefaultServerMaxSessionAge and DefaultServerMaxCalls are the limits
	// the server enforces on each session (Section 6.1). They sit above
	// the client's rekey thresholds (DefaultMaxAge, DefaultMaxCalls), so a
	// client with default settings rekeys before reaching them; they bound
	// a client that does not rekey.
	DefaultServerMaxSessionAge = DefaultMaxAge + 10*time.Minute
	DefaultServerMaxCalls      = 2 * DefaultMaxCalls
)

// errAuth is the single error returned for any authentication failure, so
// the response does not reveal which check failed (Section 5.3).
var errAuth = status.Error(codes.Unauthenticated, "qsam: unauthenticated")

// ServerConfig configures the server (B) side.
type ServerConfig struct {
	Identity Identity
	// Trust holds the issuer keys accepted for client credentials.
	Trust credential.TrustStore
	// Now is the clock; nil means time.Now.
	Now func() time.Time
	// RekeyGrace is how long a replaced sid stays valid; 0 means 5 s.
	RekeyGrace time.Duration
	// MaxSessionsPerConn bounds session state per TLS connection; the
	// oldest session is dropped beyond it. 0 means 8.
	MaxSessionsPerConn int
	// Mode must match the clients'.
	Mode Mode
	// DisableCredentialCache turns off the cache of verified client
	// credentials (on by default). With the cache, a client that
	// reconnects or rekeys with the same credential skips the issuer
	// signature check; see credential.Cache.
	DisableCredentialCache bool
	// CredentialCacheSize bounds the cache; 0 means
	// credential.DefaultCacheSize.
	CredentialCacheSize int
	// MaxSessionAge is the longest the server accepts calls on one
	// session, counted from its handshake; 0 means
	// DefaultServerMaxSessionAge and a negative value disables the limit.
	// It must exceed the clients' MaxAge.
	MaxSessionAge time.Duration
	// MaxSessionCalls is the most calls the server accepts on one
	// session; 0 means DefaultServerMaxCalls and a negative value disables
	// the limit. It must exceed the clients' MaxCalls.
	MaxSessionCalls int64
}

// Server is the server (B) side of QSAM. Wrap the server's TLS credentials
// with Credentials, register the services with Register, and add the
// interceptors from package interceptor (interceptor.ServerOptions does
// the first and last).
type Server struct {
	id       Identity
	credEnc  []byte
	credPB   *qsampb.Credential
	trust    credential.TrustStore
	now      func() time.Time
	grace    time.Duration
	maxPerCn int
	mode     Mode
	cache    *credential.Cache // nil when disabled
	maxAge   time.Duration     // <= 0: no limit
	maxCalls uint64            // 0: no limit
}

// NewServer checks cfg and returns a Server.
func NewServer(cfg ServerConfig) (*Server, error) {
	if err := cfg.Identity.check(); err != nil {
		return nil, err
	}
	enc, err := cfg.Identity.Credential.Marshal()
	if err != nil {
		return nil, err
	}
	s := &Server{
		id:       cfg.Identity,
		credEnc:  enc,
		credPB:   credentialToProto(cfg.Identity.Credential),
		trust:    cfg.Trust,
		now:      nowFunc(cfg.Now),
		grace:    cfg.RekeyGrace,
		maxPerCn: cfg.MaxSessionsPerConn,
		mode:     cfg.Mode,
	}
	if s.grace == 0 {
		s.grace = DefaultRekeyGrace
	}
	if s.maxPerCn == 0 {
		s.maxPerCn = DefaultMaxSessionsPerConn
	}
	if !cfg.DisableCredentialCache {
		s.cache = credential.NewCache(cfg.CredentialCacheSize)
	}
	switch {
	case cfg.MaxSessionAge == 0:
		s.maxAge = DefaultServerMaxSessionAge
	case cfg.MaxSessionAge > 0:
		s.maxAge = cfg.MaxSessionAge
	}
	switch {
	case cfg.MaxSessionCalls == 0:
		s.maxCalls = DefaultServerMaxCalls
	case cfg.MaxSessionCalls > 0:
		s.maxCalls = uint64(cfg.MaxSessionCalls)
	}
	return s, nil
}

// Mode returns the configured per-RPC mode.
func (s *Server) Mode() Mode { return s.mode }

// CredentialCacheStats reports hits and misses of the verified-credential
// cache (zero when it is disabled).
func (s *Server) CredentialCacheStats() (hits, misses uint64) {
	if s.cache == nil {
		return 0, 0
	}
	return s.cache.Stats()
}

// Register registers the Handshake and Credentials services on gs.
func (s *Server) Register(gs grpc.ServiceRegistrar) {
	qsampb.RegisterHandshakeServer(gs, handshakeService{s: s})
	qsampb.RegisterCredentialsServer(gs, credentialsService{s: s})
}

// serverSession is B's state for one sid (Section 4.3).
type serverSession struct {
	sid      [SIDSize]byte
	peerID   string
	c2s, s2c [KeySize]byte
	created  time.Time
	// peerExpiry is the end of the client credential's validity window,
	// with clock skew: calls after it are rejected (Section 6.1).
	peerExpiry time.Time

	mu       sync.Mutex
	window   replay.Window
	calls    uint64
	retireAt time.Time // zero while current; set when replaced by a rekey
}

// connState holds the sessions of one TLS connection.
type connState struct {
	mu       sync.Mutex
	closed   bool
	sessions map[[SIDSize]byte]*serverSession
}

type handshakeService struct {
	qsampb.UnimplementedHandshakeServer
	s *Server
}

// Establish is B's side of Section 4.1.
func (h handshakeService) Establish(ctx context.Context, req *qsampb.EstablishRequest) (*qsampb.EstablishResponse, error) {
	s := h.s
	cs := connFromContext(ctx)
	if cs == nil {
		return nil, status.Error(codes.FailedPrecondition, "qsam: connection not set up with Server.Credentials")
	}
	st, _ := TLSState(ctx)
	x, err := Exporter(st)
	if err != nil {
		return nil, status.Error(codes.FailedPrecondition, err.Error())
	}
	now := s.now()

	credA, err := credentialFromProto(req.GetCredA())
	if err != nil {
		return nil, errAuth
	}
	credAEnc, err := credA.Marshal()
	if err != nil {
		return nil, errAuth
	}
	if s.cache != nil {
		err = s.cache.VerifyEncoded(credA, credAEnc, s.trust, now)
	} else {
		err = credA.Verify(s.trust, now)
	}
	if err != nil {
		return nil, errAuth
	}
	nonceA, ctB := req.GetNonceA(), req.GetCtB()
	if len(nonceA) != NonceSize {
		return nil, errAuth
	}
	ssB, err := s.id.DecapsulationKey.Decapsulate(ctB)
	if err != nil {
		return nil, errAuth
	}
	ekA, err := credA.EncapsulationKey()
	if err != nil {
		return nil, errAuth
	}
	ssA, ctA := ekA.Encapsulate()
	nonceB := make([]byte, NonceSize)
	rand.Read(nonceB)

	th := TranscriptHash(credAEnc, s.credEnc, ctB, ctA, nonceA, nonceB)
	keys, err := DeriveKeys(x, ssB, ssA, th)
	if err != nil {
		return nil, status.Error(codes.Internal, "qsam: key schedule failed")
	}
	conf := ConfB(keys.Conf, th)

	if err := s.addSession(cs, &serverSession{
		sid: keys.SID, peerID: credA.ServiceID, c2s: keys.C2S, s2c: keys.S2C, created: now,
		peerExpiry: time.Unix(int64(credA.NotAfter), 0).Add(credential.ClockSkew),
	}, now); err != nil {
		return nil, err
	}
	return &qsampb.EstablishResponse{CtA: ctA, NonceB: nonceB, Sid: keys.SID[:], ConfB: conf[:]}, nil
}

// addSession stores ss on the connection. Sessions it replaces stay valid
// for the grace period (Section 6).
func (s *Server) addSession(cs *connState, ss *serverSession, now time.Time) error {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if cs.closed {
		return status.Error(codes.Unavailable, "qsam: connection closed")
	}
	var oldest *serverSession
	for sid, old := range cs.sessions {
		old.mu.Lock()
		if old.retireAt.IsZero() {
			old.retireAt = now.Add(s.grace)
		}
		expired := !now.Before(old.retireAt)
		old.mu.Unlock()
		if expired {
			delete(cs.sessions, sid)
			continue
		}
		if oldest == nil || old.created.Before(oldest.created) {
			oldest = old
		}
	}
	if len(cs.sessions) >= s.maxPerCn && oldest != nil {
		delete(cs.sessions, oldest.sid)
	}
	cs.sessions[ss.sid] = ss
	return nil
}

// Caller is the result of a successful Authenticate.
type Caller struct {
	// ServiceID is the authenticated caller's service_id.
	ServiceID string
	s2c       [KeySize]byte
	sid       [SIDSize]byte
	seq       uint64
}

// ResponseTag computes the response tag for the authenticated request
// (Section 5.2, optional): the request tag's formula with K_s2c.
func (c *Caller) ResponseTag(method string, bodyHash []byte) [TagSize]byte {
	return Tag(c.s2c, c.sid, c.seq, method, bodyHash)
}

// Authenticate checks one RPC (Section 5.3): sid is known on this TLS
// connection, the tag matches, and seq is fresh. sid, seq and tag are the
// raw metadata values; bodyHash is H(request_bytes) in body-binding mode
// and nil otherwise.
func (s *Server) Authenticate(ctx context.Context, method string, sid, seq, tag, bodyHash []byte) (*Caller, bool) {
	cs := connFromContext(ctx)
	if cs == nil || len(sid) != SIDSize || len(seq) != 8 || len(tag) != TagSize {
		return nil, false
	}
	var id [SIDSize]byte
	copy(id[:], sid)
	now := s.now()

	cs.mu.Lock()
	ss := cs.sessions[id]
	cs.mu.Unlock()
	if ss == nil {
		return nil, false
	}
	n := binary.BigEndian.Uint64(seq)
	want := Tag(ss.c2s, id, n, method, bodyHash)
	if !hmac.Equal(want[:], tag) {
		return nil, false
	}

	ss.mu.Lock()
	defer ss.mu.Unlock()
	if !ss.retireAt.IsZero() && !now.Before(ss.retireAt) {
		return nil, false
	}
	// Server-enforced session limits (Section 6.1): the session's age, the
	// client credential's validity, and the number of calls. These do not
	// depend on the client rekeying.
	if (s.maxAge > 0 && now.Sub(ss.created) >= s.maxAge) || now.After(ss.peerExpiry) ||
		(s.maxCalls > 0 && ss.calls >= s.maxCalls) {
		return nil, false
	}
	// The replay check comes after the tag check, so forged tags cannot
	// move the window.
	if !ss.window.Accept(n) {
		return nil, false
	}
	ss.calls++
	return &Caller{ServiceID: ss.peerID, s2c: ss.s2c, sid: id, seq: n}, true
}

type credentialsService struct {
	qsampb.UnimplementedCredentialsServer
	s *Server
}

// Get returns B's own credential (Section 5.4).
func (c credentialsService) Get(context.Context, *qsampb.GetCredentialRequest) (*qsampb.Credential, error) {
	return c.s.credPB, nil
}
