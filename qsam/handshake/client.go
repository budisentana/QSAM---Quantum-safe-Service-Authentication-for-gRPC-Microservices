package handshake

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/stats"

	"github.com/budisentana/qsam/qsam/credential"
	"github.com/budisentana/qsam/qsam/qsampb"
	"github.com/budisentana/qsam/qsam/registry"
)

// Client rekey defaults (Section 6).
const (
	DefaultMaxCalls     = 1 << 20
	DefaultMaxAge       = time.Hour
	DefaultExpiryMargin = 5 * time.Minute
)

// ClientConfig configures the client (A) side.
type ClientConfig struct {
	Identity Identity
	// Trust holds the issuer keys accepted for server credentials.
	Trust credential.TrustStore
	// ServerID is the service_id B's credential must carry.
	ServerID string
	// Registry is consulted first for B's credential. If it is nil or has
	// no entry, the client calls qsam.v1.Credentials/Get (Section 5.4).
	Registry registry.Registry
	// Now is the clock; nil means time.Now.
	Now func() time.Time
	// Mode must match the server's.
	Mode Mode
	// Rekey thresholds; zero values mean the defaults (2^20 calls, 1 h,
	// 5 min before either credential's not_after).
	MaxCalls     uint64
	MaxAge       time.Duration
	ExpiryMargin time.Duration
}

// Client is the client (A) side of QSAM for one grpc.ClientConn, which is
// assumed to use a single TLS connection at a time (grpc-go's default
// pick_first policy). Install StatsHandler on that ClientConn.
type Client struct {
	cfg     ClientConfig
	credEnc []byte
	credPB  *qsampb.Credential
	now     func() time.Time

	mu       sync.Mutex
	sess     *ClientSession
	credB    *credential.Credential
	credBEnc []byte
	// Fetches and handshakes counted for tests and experiments.
	handshakes atomic.Uint64
	fetches    atomic.Uint64
}

// ClientSession holds A's keys for one sid.
type ClientSession struct {
	sid       [SIDSize]byte
	c2s, s2c  [KeySize]byte
	created   time.Time
	notAfter  uint64 // earliest not_after of cred_A and cred_B
	localAddr string
	seq       atomic.Uint64
}

// SID returns the session id.
func (s *ClientSession) SID() [SIDSize]byte { return s.sid }

// OnOtherConn reports whether local, the local address an RPC was sent
// from, belongs to a different TLS connection than the one s was
// established on.
func (s *ClientSession) OnOtherConn(local net.Addr) bool {
	return s.localAddr != "" && local != nil && local.String() != s.localAddr
}

// Tag computes the request tag for seq and method without using the
// counter. bodyHash is nil unless body binding is on.
func (s *ClientSession) Tag(seq uint64, method string, bodyHash []byte) [TagSize]byte {
	return Tag(s.c2s, s.sid, seq, method, bodyHash)
}

// Next allocates the next sequence number and computes its request tag.
func (s *ClientSession) Next(method string, bodyHash []byte) (seq uint64, tag [TagSize]byte) {
	seq = s.seq.Add(1)
	return seq, Tag(s.c2s, s.sid, seq, method, bodyHash)
}

// VerifyResponse checks a response tag made with K_s2c for the request
// with sequence number seq.
func (s *ClientSession) VerifyResponse(seq uint64, method string, bodyHash, tag []byte) bool {
	want := Tag(s.s2c, s.sid, seq, method, bodyHash)
	return hmac.Equal(want[:], tag)
}

// NewClient checks cfg and returns a Client.
func NewClient(cfg ClientConfig) (*Client, error) {
	if err := cfg.Identity.check(); err != nil {
		return nil, err
	}
	if cfg.ServerID == "" {
		return nil, errors.New("qsam: ClientConfig.ServerID is required")
	}
	if cfg.MaxCalls == 0 {
		cfg.MaxCalls = DefaultMaxCalls
	}
	if cfg.MaxAge == 0 {
		cfg.MaxAge = DefaultMaxAge
	}
	if cfg.ExpiryMargin == 0 {
		cfg.ExpiryMargin = DefaultExpiryMargin
	}
	enc, err := cfg.Identity.Credential.Marshal()
	if err != nil {
		return nil, err
	}
	return &Client{
		cfg:     cfg,
		credEnc: enc,
		credPB:  credentialToProto(cfg.Identity.Credential),
		now:     nowFunc(cfg.Now),
	}, nil
}

// Mode returns the configured per-RPC mode.
func (c *Client) Mode() Mode { return c.cfg.Mode }

// Handshakes reports how many handshakes completed; Fetches how many
// times B's credential was fetched with Credentials/Get.
func (c *Client) Handshakes() uint64 { return c.handshakes.Load() }
func (c *Client) Fetches() uint64    { return c.fetches.Load() }

// Session returns the current session, running a handshake on cc first if
// there is none or a rekey is due.
func (c *Client) Session(ctx context.Context, cc grpc.ClientConnInterface) (*ClientSession, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if s := c.sess; s != nil && !c.rekeyDue(s, now) {
		return s, nil
	}
	s, err := c.establish(ctx, cc, now)
	if err != nil {
		return nil, err
	}
	c.sess = s
	return s, nil
}

// Invalidate drops the current session; the next RPC runs a handshake.
func (c *Client) Invalidate() {
	c.mu.Lock()
	c.sess = nil
	c.mu.Unlock()
}

// InvalidateIf drops s if it is still the current session.
func (c *Client) InvalidateIf(s *ClientSession) {
	c.mu.Lock()
	if c.sess == s {
		c.sess = nil
	}
	c.mu.Unlock()
}

func (c *Client) rekeyDue(s *ClientSession, now time.Time) bool {
	if s.seq.Load() >= c.cfg.MaxCalls || now.Sub(s.created) >= c.cfg.MaxAge {
		return true
	}
	// Rekey once when a credential comes within the margin of not_after.
	// A session created inside the margin is not rekeyed again for this
	// reason; credential rotation is out of scope (Section 1).
	margin := uint64(c.cfg.ExpiryMargin / time.Second)
	if s.notAfter < margin {
		return false
	}
	edge := time.Unix(int64(s.notAfter-margin), 0)
	return !now.Before(edge) && s.created.Before(edge)
}

// serverCredential returns B's verified credential, from the cache, the
// registry or Credentials/Get on cc.
func (c *Client) serverCredential(ctx context.Context, cc grpc.ClientConnInterface, now time.Time) (*credential.Credential, []byte, error) {
	if c.credB != nil && c.credB.Verify(c.cfg.Trust, now) == nil {
		return c.credB, c.credBEnc, nil
	}
	var cred *credential.Credential
	if c.cfg.Registry != nil {
		got, err := c.cfg.Registry.Lookup(ctx, c.cfg.ServerID)
		switch {
		case err == nil:
			cred = got
		case !errors.Is(err, registry.ErrNotFound):
			return nil, nil, fmt.Errorf("qsam: registry lookup: %w", err)
		}
	}
	if cred == nil {
		pb := new(qsampb.Credential)
		if err := cc.Invoke(ctx, qsampb.Credentials_Get_FullMethodName, &qsampb.GetCredentialRequest{}, pb); err != nil {
			return nil, nil, fmt.Errorf("qsam: fetch server credential: %w", err)
		}
		c.fetches.Add(1)
		var err error
		if cred, err = credentialFromProto(pb); err != nil {
			return nil, nil, err
		}
	}
	if err := cred.Verify(c.cfg.Trust, now); err != nil {
		return nil, nil, fmt.Errorf("qsam: server credential: %w", err)
	}
	if cred.ServiceID != c.cfg.ServerID {
		return nil, nil, fmt.Errorf("qsam: server credential is for %q, want %q", cred.ServiceID, c.cfg.ServerID)
	}
	enc, err := cred.Marshal()
	if err != nil {
		return nil, nil, err
	}
	c.credB, c.credBEnc = cred, enc
	return cred, enc, nil
}

// establish is A's side of Section 4.1.
func (c *Client) establish(ctx context.Context, cc grpc.ClientConnInterface, now time.Time) (*ClientSession, error) {
	credB, credBEnc, err := c.serverCredential(ctx, cc, now)
	if err != nil {
		return nil, err
	}
	ekB, err := credB.EncapsulationKey()
	if err != nil {
		return nil, err
	}
	ssB, ctB := ekB.Encapsulate()
	nonceA := make([]byte, NonceSize)
	rand.Read(nonceA)

	var p peer.Peer
	resp, err := qsampb.NewHandshakeClient(cc).Establish(ctx, &qsampb.EstablishRequest{
		CredA: c.credPB, CtB: ctB, NonceA: nonceA,
	}, grpc.Peer(&p))
	if err != nil {
		return nil, fmt.Errorf("qsam: handshake: %w", err)
	}
	ti, ok := p.AuthInfo.(credentials.TLSInfo)
	if !ok {
		return nil, errors.New("qsam: handshake did not run over TLS")
	}
	x, err := Exporter(&ti.State)
	if err != nil {
		return nil, err
	}

	ctA, nonceB := resp.GetCtA(), resp.GetNonceB()
	if len(nonceB) != NonceSize || len(resp.GetSid()) != SIDSize || len(resp.GetConfB()) != TagSize {
		return nil, errors.New("qsam: malformed handshake response")
	}
	ssA, err := c.cfg.Identity.DecapsulationKey.Decapsulate(ctA)
	if err != nil {
		return nil, errors.New("qsam: malformed handshake response")
	}
	th := TranscriptHash(c.credEnc, credBEnc, ctB, ctA, nonceA, nonceB)
	keys, err := DeriveKeys(x, ssB, ssA, th)
	if err != nil {
		return nil, err
	}
	conf := ConfB(keys.Conf, th)
	if !hmac.Equal(keys.SID[:], resp.GetSid()) || !hmac.Equal(conf[:], resp.GetConfB()) {
		return nil, errors.New("qsam: server failed key confirmation")
	}

	s := &ClientSession{
		sid: keys.SID, c2s: keys.C2S, s2c: keys.S2C, created: now,
		notAfter: min(c.cfg.Identity.Credential.NotAfter, credB.NotAfter),
	}
	if p.LocalAddr != nil {
		s.localAddr = p.LocalAddr.String()
	}
	c.handshakes.Add(1)
	return s, nil
}

// StatsHandler drops the session when its TLS connection closes, so the
// next RPC runs a new handshake on the new connection. Install it with
// grpc.WithStatsHandler.
func (c *Client) StatsHandler() stats.Handler { return clientTracker{c} }

type clientTracker struct{ c *Client }

type clientConnKey struct{}

func (t clientTracker) TagConn(ctx context.Context, info *stats.ConnTagInfo) context.Context {
	return context.WithValue(ctx, clientConnKey{}, addrString(info.LocalAddr))
}

func (t clientTracker) HandleConn(ctx context.Context, st stats.ConnStats) {
	if _, ok := st.(*stats.ConnEnd); !ok {
		return
	}
	local, _ := ctx.Value(clientConnKey{}).(string)
	t.c.mu.Lock()
	if s := t.c.sess; s != nil && (s.localAddr == "" || s.localAddr == local) {
		t.c.sess = nil
	}
	t.c.mu.Unlock()
}

func (clientTracker) TagRPC(ctx context.Context, _ *stats.RPCTagInfo) context.Context { return ctx }
func (clientTracker) HandleRPC(context.Context, stats.RPCStats)                       {}

func addrString(a net.Addr) string {
	if a == nil {
		return ""
	}
	return a.String()
}
