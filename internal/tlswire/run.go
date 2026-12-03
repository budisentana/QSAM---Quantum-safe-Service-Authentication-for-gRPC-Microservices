package tlswire

import (
	"context"
	"crypto/tls"
	"net"
	"time"
)

// Result is the outcome of Run.
type Result struct {
	Server, Client       tls.ConnectionState
	ServerErr, ClientErr error
	Wire                 *Handshake
	WireErr              error
}

// Run performs one TLS handshake over loopback TCP with the given
// configurations, records the client's view of the wire and its key log,
// and analyzes the handshake. The server writes one byte after its
// handshake so that a rejected client certificate surfaces on the client.
func Run(serverCfg, clientCfg *tls.Config) (Result, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return Result{}, err
	}
	defer ln.Close()

	type srvOut struct {
		state tls.ConnectionState
		err   error
	}
	done := make(chan srvOut, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			done <- srvOut{err: err}
			return
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(10 * time.Second))
		tc := tls.Server(c, serverCfg)
		err = tc.HandshakeContext(context.Background())
		if err == nil {
			_, err = tc.Write([]byte{1})
		}
		done <- srvOut{tc.ConnectionState(), err}
	}()

	raw, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		return Result{}, err
	}
	defer raw.Close()
	_ = raw.SetDeadline(time.Now().Add(10 * time.Second))
	rec := Record(raw)
	keyLog := &KeyLog{}
	clientCfg = clientCfg.Clone()
	clientCfg.KeyLogWriter = keyLog
	tc := tls.Client(rec, clientCfg)

	var r Result
	r.ClientErr = tc.Handshake()
	if r.ClientErr == nil {
		// In TLS 1.3 a rejected client certificate surfaces on first read.
		_, r.ClientErr = tc.Read(make([]byte, 1))
	}
	r.Client = tc.ConnectionState()
	s := <-done
	r.Server, r.ServerErr = s.state, s.err

	c2s, s2c := rec.Bytes()
	r.Wire, r.WireErr = Analyze(c2s, s2c, keyLog)
	return r, nil
}
