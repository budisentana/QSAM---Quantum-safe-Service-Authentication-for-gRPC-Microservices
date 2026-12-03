package handshake

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"sync"

	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/peer"
)

// QSAM binds sessions to TLS connections (Section 5.3, check 1) by wrapping
// the TLS transport credentials. Each connection's handshake returns an
// AuthInfo carrying a per-connection object, which gRPC hands to every RPC
// on that connection through peer.FromContext; closing the connection
// removes its sessions. This costs nothing per RPC, unlike a gRPC stats
// handler, which gRPC calls on every RPC event.

// AuthInfo is the credentials.AuthInfo of a connection set up with
// Server.Credentials or Client.Credentials. It embeds the TLS information;
// use TLSState to read the connection state of an RPC.
type AuthInfo struct {
	credentials.TLSInfo
	server *connState  // set on the server side
	client *clientConn // set on the client side
}

// TLSState returns the TLS connection state of the RPC in ctx, for
// QSAM-wrapped and plain TLS connections.
func TLSState(ctx context.Context) (*tls.ConnectionState, bool) {
	p, ok := peer.FromContext(ctx)
	if !ok {
		return nil, false
	}
	switch ai := p.AuthInfo.(type) {
	case AuthInfo:
		return &ai.State, true
	case credentials.TLSInfo:
		return &ai.State, true
	}
	return nil, false
}

var errNotTLS = errors.New("qsam: transport credentials must be TLS")

// trackedConn runs onClose once when the connection is closed.
type trackedConn struct {
	net.Conn
	once    sync.Once
	onClose func()
}

func (c *trackedConn) Close() error {
	c.once.Do(c.onClose)
	return c.Conn.Close()
}

// Credentials wraps the server's TLS transport credentials so that QSAM
// sessions are bound to, and removed with, their TLS connection. Use the
// result with grpc.Creds.
func (s *Server) Credentials(tlsCreds credentials.TransportCredentials) credentials.TransportCredentials {
	return serverCreds{tlsCreds}
}

type serverCreds struct {
	credentials.TransportCredentials
}

func (c serverCreds) ServerHandshake(raw net.Conn) (net.Conn, credentials.AuthInfo, error) {
	conn, ai, err := c.TransportCredentials.ServerHandshake(raw)
	if err != nil {
		return nil, nil, err
	}
	ti, ok := ai.(credentials.TLSInfo)
	if !ok {
		conn.Close()
		return nil, nil, errNotTLS
	}
	cs := &connState{sessions: map[[SIDSize]byte]*serverSession{}}
	return &trackedConn{Conn: conn, onClose: cs.close}, AuthInfo{TLSInfo: ti, server: cs}, nil
}

func (c serverCreds) Clone() credentials.TransportCredentials {
	return serverCreds{c.TransportCredentials.Clone()}
}

func (cs *connState) close() {
	cs.mu.Lock()
	cs.closed = true
	cs.sessions = nil
	cs.mu.Unlock()
}

func connFromContext(ctx context.Context) *connState {
	p, ok := peer.FromContext(ctx)
	if !ok {
		return nil
	}
	ai, ok := p.AuthInfo.(AuthInfo)
	if !ok {
		return nil
	}
	return ai.server
}

// clientConn identifies one client-side TLS connection.
type clientConn struct{ _ byte } // non-zero size, so each pointer is distinct

// Credentials wraps the client's TLS transport credentials so that the
// session is tied to its TLS connection and dropped when it closes. Use
// the result with grpc.WithTransportCredentials.
func (c *Client) Credentials(tlsCreds credentials.TransportCredentials) credentials.TransportCredentials {
	return clientCreds{TransportCredentials: tlsCreds, c: c}
}

type clientCreds struct {
	credentials.TransportCredentials
	c *Client
}

func (cc clientCreds) ClientHandshake(ctx context.Context, authority string, raw net.Conn) (net.Conn, credentials.AuthInfo, error) {
	conn, ai, err := cc.TransportCredentials.ClientHandshake(ctx, authority, raw)
	if err != nil {
		return nil, nil, err
	}
	ti, ok := ai.(credentials.TLSInfo)
	if !ok {
		conn.Close()
		return nil, nil, errNotTLS
	}
	ref := &clientConn{}
	return &trackedConn{Conn: conn, onClose: func() { cc.c.connClosed(ref) }}, AuthInfo{TLSInfo: ti, client: ref}, nil
}

func (cc clientCreds) Clone() credentials.TransportCredentials {
	return clientCreds{TransportCredentials: cc.TransportCredentials.Clone(), c: cc.c}
}

// connClosed drops the session if it was established on ref.
func (c *Client) connClosed(ref *clientConn) {
	c.mu.Lock()
	if c.sess != nil && c.sess.conn == ref {
		c.sess = nil
	}
	c.mu.Unlock()
}
