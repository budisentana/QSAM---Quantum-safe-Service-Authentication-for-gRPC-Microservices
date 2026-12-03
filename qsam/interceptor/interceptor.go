// Package interceptor will provide the gRPC client and server interceptors
// that attach and check the per-RPC QSAM tag (protocol spec, Section 5):
// metadata qsam-sid-bin, qsam-seq-bin and qsam-tag-bin, and a 1,024-entry
// sliding replay window on the server.
//
// Phase 0: signatures only. Every call fails with codes.Unimplemented.
package interceptor

import (
	"context"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

var errNotImplemented = status.Error(codes.Unimplemented, "qsam: interceptor not implemented")

// UnaryClientInterceptor will tag every outgoing unary RPC.
func UnaryClientInterceptor() grpc.UnaryClientInterceptor {
	return func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn,
		invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		return errNotImplemented
	}
}

// UnaryServerInterceptor will verify the tag on every incoming unary RPC.
func UnaryServerInterceptor() grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo,
		handler grpc.UnaryHandler) (any, error) {
		return nil, errNotImplemented
	}
}
