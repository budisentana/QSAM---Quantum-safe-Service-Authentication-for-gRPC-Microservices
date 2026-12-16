package bearer

import (
	"context"
	"strings"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const mdKey = "authorization"

var errAuth = status.Error(codes.Unauthenticated, "bearer: unauthenticated")

type claimsKey struct{}

// ClaimsFromContext returns the validated claims inside a server handler.
func ClaimsFromContext(ctx context.Context) (*Claims, bool) {
	c, ok := ctx.Value(claimsKey{}).(*Claims)
	return c, ok
}

// DialOptions attach a token from src to every outgoing RPC.
func DialOptions(src Source) []grpc.DialOption {
	attach := func(ctx context.Context) (context.Context, error) {
		t, err := src.Token()
		if err != nil {
			return nil, status.Error(codes.Unauthenticated, "bearer: no token: "+err.Error())
		}
		return metadata.AppendToOutgoingContext(ctx, mdKey, "Bearer "+t), nil
	}
	return []grpc.DialOption{
		grpc.WithChainUnaryInterceptor(func(ctx context.Context, method string, req, reply any,
			cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
			ctx, err := attach(ctx)
			if err != nil {
				return err
			}
			return invoker(ctx, method, req, reply, cc, opts...)
		}),
		grpc.WithChainStreamInterceptor(func(ctx context.Context, desc *grpc.StreamDesc, cc *grpc.ClientConn,
			method string, streamer grpc.Streamer, opts ...grpc.CallOption) (grpc.ClientStream, error) {
			ctx, err := attach(ctx)
			if err != nil {
				return nil, err
			}
			return streamer(ctx, desc, cc, method, opts...)
		}),
	}
}

// ServerOptions validate the token on every incoming RPC with v (a
// *Validator, or a *CachingValidator for baseline B3).
func ServerOptions(v TokenValidator) []grpc.ServerOption {
	check := func(ctx context.Context) (context.Context, bool) {
		md, _ := metadata.FromIncomingContext(ctx)
		vals := md.Get(mdKey)
		if len(vals) != 1 {
			return ctx, false
		}
		tok, ok := strings.CutPrefix(vals[0], "Bearer ")
		if !ok {
			return ctx, false
		}
		c, err := v.Validate(tok)
		if err != nil {
			return ctx, false
		}
		return context.WithValue(ctx, claimsKey{}, c), true
	}
	return []grpc.ServerOption{
		grpc.ChainUnaryInterceptor(func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, h grpc.UnaryHandler) (any, error) {
			ctx, ok := check(ctx)
			if !ok {
				return nil, errAuth
			}
			return h(ctx, req)
		}),
		grpc.ChainStreamInterceptor(func(srv any, ss grpc.ServerStream, _ *grpc.StreamServerInfo, h grpc.StreamHandler) error {
			ctx, ok := check(ss.Context())
			if !ok {
				return errAuth
			}
			return h(srv, &stream{ServerStream: ss, ctx: ctx})
		}),
	}
}

type stream struct {
	grpc.ServerStream
	ctx context.Context
}

func (s *stream) Context() context.Context { return s.ctx }
