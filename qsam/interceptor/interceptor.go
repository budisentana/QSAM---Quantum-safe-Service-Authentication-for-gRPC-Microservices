// Package interceptor provides the gRPC interceptors that attach and check
// the per-RPC QSAM tag (protocol spec, Section 5). Every RPC except the
// QSAM handshake and credential RPCs carries the metadata entries
// qsam-sid-bin, qsam-seq-bin and qsam-tag-bin.
//
// This implements the default mode: no body binding and no response tags
// (Section 5.2); those optional modes are not implemented yet.
package interceptor

import (
	"context"
	"encoding/binary"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"

	"github.com/budisentana/qsam/qsam/handshake"
)

// Metadata keys (Section 5.1).
const (
	MDSID = "qsam-sid-bin"
	MDSeq = "qsam-seq-bin"
	MDTag = "qsam-tag-bin"
)

var errAuth = status.Error(codes.Unauthenticated, "qsam: unauthenticated")

type peerKey struct{}

// PeerServiceID returns the authenticated caller's service_id inside a
// server handler.
func PeerServiceID(ctx context.Context) (string, bool) {
	id, ok := ctx.Value(peerKey{}).(string)
	return id, ok
}

// ServerOptions returns everything a grpc.Server needs for QSAM: the
// connection tracker and the unary and stream interceptors. Also call
// s.Register on the server.
func ServerOptions(s *handshake.Server) []grpc.ServerOption {
	return []grpc.ServerOption{
		grpc.StatsHandler(s.StatsHandler()),
		grpc.ChainUnaryInterceptor(UnaryServerInterceptor(s)),
		grpc.ChainStreamInterceptor(StreamServerInterceptor(s)),
	}
}

// DialOptions returns everything a grpc.ClientConn needs for QSAM.
func DialOptions(c *handshake.Client) []grpc.DialOption {
	return []grpc.DialOption{
		grpc.WithStatsHandler(c.StatsHandler()),
		grpc.WithChainUnaryInterceptor(UnaryClientInterceptor(c)),
		grpc.WithChainStreamInterceptor(StreamClientInterceptor(c)),
	}
}

// UnaryClientInterceptor tags every outgoing unary RPC.
//
// If grpc-go has moved the ClientConn to a new TLS connection before the
// client noticed, the RPC is sent with a sid the new connection does not
// know and the server rejects it before running any handler. In exactly
// that case (UNAUTHENTICATED, and grpc.Peer shows a different local
// address than the session's connection) the interceptor drops the
// session, runs a new handshake and retries once.
func UnaryClientInterceptor(c *handshake.Client) grpc.UnaryClientInterceptor {
	return func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn,
		invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		if handshake.IsExempt(method) {
			return invoker(ctx, method, req, reply, cc, opts...)
		}
		for attempt := 0; ; attempt++ {
			s, err := session(ctx, c, cc)
			if err != nil {
				return err
			}
			var p peer.Peer
			err = invoker(tagContext(ctx, s, method), method, req, reply, cc,
				append(opts[:len(opts):len(opts)], grpc.Peer(&p))...)
			if err == nil || attempt > 0 || status.Code(err) != codes.Unauthenticated || !s.OnOtherConn(p.LocalAddr) {
				return err
			}
			c.InvalidateIf(s)
		}
	}
}

// StreamClientInterceptor tags every outgoing stream once, when it opens.
func StreamClientInterceptor(c *handshake.Client) grpc.StreamClientInterceptor {
	return func(ctx context.Context, desc *grpc.StreamDesc, cc *grpc.ClientConn, method string,
		streamer grpc.Streamer, opts ...grpc.CallOption) (grpc.ClientStream, error) {
		if handshake.IsExempt(method) {
			return streamer(ctx, desc, cc, method, opts...)
		}
		s, err := session(ctx, c, cc)
		if err != nil {
			return nil, err
		}
		return streamer(tagContext(ctx, s, method), desc, cc, method, opts...)
	}
}

// session returns the client's session, mapping handshake failures that are
// not already gRPC statuses to UNAUTHENTICATED.
func session(ctx context.Context, c *handshake.Client, cc *grpc.ClientConn) (*handshake.ClientSession, error) {
	s, err := c.Session(ctx, cc)
	if err != nil {
		if _, ok := status.FromError(err); ok {
			return nil, err
		}
		return nil, status.Error(codes.Unauthenticated, err.Error())
	}
	return s, nil
}

func tagContext(ctx context.Context, s *handshake.ClientSession, method string) context.Context {
	seq, tag := s.Next(method)
	sid := s.SID()
	var seqb [8]byte
	binary.BigEndian.PutUint64(seqb[:], seq)
	return metadata.AppendToOutgoingContext(ctx,
		MDSID, string(sid[:]),
		MDSeq, string(seqb[:]),
		MDTag, string(tag[:]),
	)
}

// UnaryServerInterceptor checks the tag on every incoming unary RPC.
func UnaryServerInterceptor(s *handshake.Server) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		if handshake.IsExempt(info.FullMethod) {
			return handler(ctx, req)
		}
		ctx, ok := authenticate(ctx, s, info.FullMethod)
		if !ok {
			return nil, errAuth
		}
		return handler(ctx, req)
	}
}

// StreamServerInterceptor checks the tag when each incoming stream opens.
func StreamServerInterceptor(s *handshake.Server) grpc.StreamServerInterceptor {
	return func(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
		if handshake.IsExempt(info.FullMethod) {
			return handler(srv, ss)
		}
		ctx, ok := authenticate(ss.Context(), s, info.FullMethod)
		if !ok {
			return errAuth
		}
		return handler(srv, &serverStream{ServerStream: ss, ctx: ctx})
	}
}

func authenticate(ctx context.Context, s *handshake.Server, method string) (context.Context, bool) {
	md, _ := metadata.FromIncomingContext(ctx)
	sid, seq, tag := one(md, MDSID), one(md, MDSeq), one(md, MDTag)
	if sid == nil || seq == nil || tag == nil {
		return ctx, false
	}
	id, ok := s.Authenticate(ctx, method, sid, seq, tag)
	if !ok {
		return ctx, false
	}
	return context.WithValue(ctx, peerKey{}, id), true
}

// one returns the single value of key, or nil if it is absent or repeated.
func one(md metadata.MD, key string) []byte {
	v := md.Get(key)
	if len(v) != 1 {
		return nil
	}
	return []byte(v[0])
}

type serverStream struct {
	grpc.ServerStream
	ctx context.Context
}

func (s *serverStream) Context() context.Context { return s.ctx }
