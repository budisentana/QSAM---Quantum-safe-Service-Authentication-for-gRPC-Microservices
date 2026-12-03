// Package interceptor provides the gRPC interceptors that attach and check
// the per-RPC QSAM tag (protocol spec, Section 5). Every RPC except the
// QSAM handshake and credential RPCs carries the metadata entries
// qsam-sid-bin, qsam-seq-bin and qsam-tag-bin.
//
// The optional modes of Section 5.2 follow handshake.Mode, which client
// and server must set alike:
//
//   - Body binding: unary request tags also cover H(request_bytes), the
//     exact bytes on the wire. Streams are tagged when they open, before
//     any message exists, so their tags never cover a body.
//   - Response tags: the server tags OK unary responses with K_s2c (and
//     H(response_bytes) under body binding) in the trailer qsam-rtag-bin,
//     and the client rejects a response without a valid tag. Error
//     responses and streams are not tagged.
//
// Install everything with ServerOptions and DialOptions. Under body
// binding the client interceptor hands later interceptors and the
// transport an already encoded request, so it should be the last client
// interceptor in the chain.
package interceptor

import (
	"context"
	"encoding/binary"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"

	"github.com/budisentana/qsam/qsam/handshake"
)

// Metadata keys. The first three are Section 5.1; MDRespTag carries the
// optional response tag.
const (
	MDSID     = "qsam-sid-bin"
	MDSeq     = "qsam-seq-bin"
	MDTag     = "qsam-tag-bin"
	MDRespTag = "qsam-rtag-bin"
)

var (
	errAuth     = status.Error(codes.Unauthenticated, "qsam: unauthenticated")
	errRespAuth = status.Error(codes.Unauthenticated, "qsam: response not authenticated")
)

type peerKey struct{}

// PeerServiceID returns the authenticated caller's service_id inside a
// server handler.
func PeerServiceID(ctx context.Context) (string, bool) {
	c, ok := ctx.Value(peerKey{}).(*handshake.Caller)
	if !ok {
		return "", false
	}
	return c.ServiceID, true
}

// ServerOptions returns everything a grpc.Server needs for QSAM: the
// server's TLS credentials wrapped by s, the interceptors and, under body
// binding, the codec. Also call s.Register on the server.
func ServerOptions(s *handshake.Server, tlsCreds credentials.TransportCredentials) []grpc.ServerOption {
	var codec *bodyCodec
	opts := []grpc.ServerOption{grpc.Creds(s.Credentials(tlsCreds))}
	if s.Mode().BodyBinding {
		codec = newBodyCodec(true)
		opts = append(opts, grpc.ForceServerCodecV2(codec))
	}
	return append(opts,
		grpc.ChainUnaryInterceptor(unaryServer(s, codec)),
		grpc.ChainStreamInterceptor(streamServer(s, codec)))
}

// DialOptions returns everything a grpc.ClientConn needs for QSAM: the
// client's TLS credentials wrapped by c, the interceptors and, under body
// binding, the codec. Use one handshake.Client per ClientConn.
func DialOptions(c *handshake.Client, tlsCreds credentials.TransportCredentials) []grpc.DialOption {
	var codec *bodyCodec
	opts := []grpc.DialOption{grpc.WithTransportCredentials(c.Credentials(tlsCreds))}
	if m := c.Mode(); m.BodyBinding {
		codec = newBodyCodec(m.ResponseTags) // response hashes only for response tags
		opts = append(opts, grpc.WithDefaultCallOptions(grpc.ForceCodecV2(codec)))
	}
	return append(opts,
		grpc.WithChainUnaryInterceptor(unaryClient(c, codec)),
		grpc.WithChainStreamInterceptor(streamClient(c, codec)))
}

// unaryClient tags every outgoing unary RPC.
//
// If grpc-go has moved the ClientConn to a new TLS connection before the
// client noticed, the RPC is sent with a sid the new connection does not
// know and the server rejects it before running any handler. In exactly
// that case (UNAUTHENTICATED, and grpc.Peer shows a different TLS
// connection than the session's) the interceptor drops the session, runs
// a new handshake and retries once.
func unaryClient(c *handshake.Client, codec *bodyCodec) grpc.UnaryClientInterceptor {
	mode := c.Mode()
	return func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn,
		invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		defer codec.take(reply) // drop any hash the codec recorded for the reply
		if handshake.IsExempt(method) {
			return invoker(ctx, method, req, reply, cc, opts...)
		}
		var bodyHash []byte
		if codec != nil {
			enc, h, err := codec.encode(req)
			if err != nil {
				return status.Error(codes.Internal, "qsam: encode request: "+err.Error())
			}
			req, bodyHash = enc, h
		}
		opts = opts[:len(opts):len(opts)]
		var trailer metadata.MD
		if mode.ResponseTags {
			opts = append(opts, grpc.Trailer(&trailer))
		}
		for attempt := 0; ; attempt++ {
			s, err := session(ctx, c, cc)
			if err != nil {
				return err
			}
			seq, tag := s.Next(method, bodyHash)
			var p peer.Peer
			err = invoker(tagContext(ctx, s.SID(), seq, tag), method, req, reply, cc, append(opts, grpc.Peer(&p))...)
			if err != nil {
				if attempt == 0 && status.Code(err) == codes.Unauthenticated && s.OnOtherConn(p.AuthInfo) {
					c.InvalidateIf(s)
					continue
				}
				return err
			}
			if mode.ResponseTags {
				var respHash []byte
				if codec != nil {
					h, ok := codec.take(reply)
					if !ok {
						return errRespAuth
					}
					respHash = h
				}
				rt := one(trailer, MDRespTag)
				if rt == nil || !s.VerifyResponse(seq, method, respHash, rt) {
					return errRespAuth
				}
			}
			return nil
		}
	}
}

// streamClient tags every outgoing stream once, when it opens.
func streamClient(c *handshake.Client, codec *bodyCodec) grpc.StreamClientInterceptor {
	return func(ctx context.Context, desc *grpc.StreamDesc, cc *grpc.ClientConn, method string,
		streamer grpc.Streamer, opts ...grpc.CallOption) (grpc.ClientStream, error) {
		if !handshake.IsExempt(method) {
			s, err := session(ctx, c, cc)
			if err != nil {
				return nil, err
			}
			seq, tag := s.Next(method, nil)
			ctx = tagContext(ctx, s.SID(), seq, tag)
		}
		cs, err := streamer(ctx, desc, cc, method, opts...)
		if err != nil || codec == nil {
			return cs, err
		}
		return &clientStream{ClientStream: cs, codec: codec}, nil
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

func tagContext(ctx context.Context, sid [handshake.SIDSize]byte, seq uint64, tag [handshake.TagSize]byte) context.Context {
	var seqb [8]byte
	binary.BigEndian.PutUint64(seqb[:], seq)
	return metadata.AppendToOutgoingContext(ctx,
		MDSID, string(sid[:]),
		MDSeq, string(seqb[:]),
		MDTag, string(tag[:]),
	)
}

// unaryServer checks the tag on every incoming unary RPC.
func unaryServer(s *handshake.Server, codec *bodyCodec) grpc.UnaryServerInterceptor {
	mode := s.Mode()
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		bodyHash, hashed := codec.take(req)
		if handshake.IsExempt(info.FullMethod) {
			return handler(ctx, req)
		}
		if codec != nil && !hashed {
			return nil, errAuth
		}
		caller, ok := authenticate(ctx, s, info.FullMethod, bodyHash)
		if !ok {
			return nil, errAuth
		}
		resp, err := handler(context.WithValue(ctx, peerKey{}, caller), req)
		if err != nil || !mode.ResponseTags {
			return resp, err
		}
		var respHash []byte
		if codec != nil {
			enc, h, err := codec.encode(resp)
			if err != nil {
				return nil, status.Error(codes.Internal, "qsam: encode response")
			}
			resp, respHash = enc, h
		}
		rt := caller.ResponseTag(info.FullMethod, respHash)
		if err := grpc.SetTrailer(ctx, metadata.Pairs(MDRespTag, string(rt[:]))); err != nil {
			return nil, status.Error(codes.Internal, "qsam: set response tag")
		}
		return resp, nil
	}
}

// streamServer checks the tag when each incoming stream opens.
func streamServer(s *handshake.Server, codec *bodyCodec) grpc.StreamServerInterceptor {
	return func(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
		if codec != nil {
			ss = &serverStream{ServerStream: ss, ctx: ss.Context(), codec: codec}
		}
		if handshake.IsExempt(info.FullMethod) {
			return handler(srv, ss)
		}
		caller, ok := authenticate(ss.Context(), s, info.FullMethod, nil)
		if !ok {
			return errAuth
		}
		return handler(srv, &serverStream{ServerStream: ss, ctx: context.WithValue(ss.Context(), peerKey{}, caller)})
	}
}

func authenticate(ctx context.Context, s *handshake.Server, method string, bodyHash []byte) (*handshake.Caller, bool) {
	// ValueFromIncomingContext reads one key without copying the whole
	// metadata map, unlike FromIncomingContext.
	sid := single(metadata.ValueFromIncomingContext(ctx, MDSID))
	seq := single(metadata.ValueFromIncomingContext(ctx, MDSeq))
	tag := single(metadata.ValueFromIncomingContext(ctx, MDTag))
	if sid == nil || seq == nil || tag == nil {
		return nil, false
	}
	return s.Authenticate(ctx, method, sid, seq, tag, bodyHash)
}

// one returns the single value of key, or nil if it is absent or repeated.
func one(md metadata.MD, key string) []byte { return single(md.Get(key)) }

func single(v []string) []byte {
	if len(v) != 1 {
		return nil
	}
	return []byte(v[0])
}

// serverStream overrides the context and, with a body codec, drops the
// hash the codec records for each received message.
type serverStream struct {
	grpc.ServerStream
	ctx   context.Context
	codec *bodyCodec
}

func (s *serverStream) Context() context.Context { return s.ctx }

func (s *serverStream) RecvMsg(m any) error {
	err := s.ServerStream.RecvMsg(m)
	s.codec.take(m)
	return err
}

// clientStream drops the hash the codec records for each received message.
type clientStream struct {
	grpc.ClientStream
	codec *bodyCodec
}

func (s *clientStream) RecvMsg(m any) error {
	err := s.ClientStream.RecvMsg(m)
	s.codec.take(m)
	return err
}
