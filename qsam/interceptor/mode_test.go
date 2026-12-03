package interceptor_test

import (
	"context"
	"crypto/sha256"
	"fmt"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/budisentana/qsam/qsam/handshake"
	"github.com/budisentana/qsam/qsam/interceptor"
)

var allModes = []handshake.Mode{
	{},
	{BodyBinding: true},
	{ResponseTags: true},
	{BodyBinding: true, ResponseTags: true},
}

func modeName(m handshake.Mode) string {
	return fmt.Sprintf("body=%v,resp=%v", m.BodyBinding, m.ResponseTags)
}

func TestModesEndToEnd(t *testing.T) {
	for _, m := range allModes {
		t.Run(modeName(m), func(t *testing.T) {
			s := newSetup(t, handshake.ServerConfig{Mode: m})
			s.server.Health.SetServingStatus("orders", healthpb.HealthCheckResponse_SERVING)
			c := s.env.NewClient(s.a, handshake.ClientConfig{Mode: m})
			cc := s.env.Dial(s.server.Addr, c)
			ctx := ctxT(t)
			hc := healthpb.NewHealthClient(cc)
			for i := 0; i < 5; i++ {
				resp, err := hc.Check(ctx, &healthpb.HealthCheckRequest{Service: "orders"})
				if err != nil {
					t.Fatalf("call %d: %v", i, err)
				}
				if resp.GetStatus() != healthpb.HealthCheckResponse_SERVING {
					t.Fatalf("response decoded wrongly: %v", resp)
				}
			}
			st, err := hc.Watch(ctx, &healthpb.HealthCheckRequest{Service: "orders"})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := st.Recv(); err != nil {
				t.Fatalf("stream: %v", err)
			}
			// An application error passes through untouched.
			if _, err := hc.Check(ctx, &healthpb.HealthCheckRequest{Service: "unknown"}); status.Code(err) != codes.NotFound {
				t.Errorf("unknown service: err = %v, want NotFound", err)
			}
			if c.Handshakes() != 1 || len(s.server.Peers()) != 7 {
				t.Errorf("handshakes=%d peers=%d", c.Handshakes(), len(s.server.Peers()))
			}
			if n := interceptor.PendingHashes(); n != 0 {
				t.Errorf("%d body hashes left behind", n)
			}
		})
	}
}

func TestModeMismatch(t *testing.T) {
	cases := []struct {
		server, client handshake.Mode
		want           codes.Code
	}{
		{handshake.Mode{}, handshake.Mode{BodyBinding: true}, codes.Unauthenticated},
		{handshake.Mode{BodyBinding: true}, handshake.Mode{}, codes.Unauthenticated},
		{handshake.Mode{}, handshake.Mode{ResponseTags: true}, codes.Unauthenticated},
		// A client that does not check response tags ignores them.
		{handshake.Mode{ResponseTags: true}, handshake.Mode{}, codes.OK},
	}
	for _, tc := range cases {
		t.Run("server "+modeName(tc.server)+" client "+modeName(tc.client), func(t *testing.T) {
			s := newSetup(t, handshake.ServerConfig{Mode: tc.server})
			c := s.env.NewClient(s.a, handshake.ClientConfig{Mode: tc.client})
			if err := check(ctxT(t), s.env.Dial(s.server.Addr, c)); status.Code(err) != tc.want {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

// TestBodyIsBound sends hand-made tags over a plain connection to a
// body-binding server: a tag over one request body is refused for another.
func TestBodyIsBound(t *testing.T) {
	s := newSetup(t, handshake.ServerConfig{Mode: handshake.Mode{BodyBinding: true}})
	for _, svc := range []string{"orders", "orderz"} {
		s.server.Health.SetServingStatus(svc, healthpb.HealthCheckResponse_SERVING)
	}
	ctx := ctxT(t)
	c := s.env.NewClient(s.a, handshake.ClientConfig{Mode: handshake.Mode{BodyBinding: true}})
	cc := s.env.DialRaw(s.server.Addr, c)
	sess, err := c.Session(ctx, cc)
	if err != nil {
		t.Fatal(err)
	}
	send := func(svc string, seq uint64, bodyHash []byte) error {
		tag := sess.Tag(seq, checkMethod, bodyHash)
		_, err := healthpb.NewHealthClient(cc).Check(withQSAM(ctx, sess.SID(), seq, tag[:]),
			&healthpb.HealthCheckRequest{Service: svc})
		return err
	}
	body, _ := proto.Marshal(&healthpb.HealthCheckRequest{Service: "orders"})
	h := sha256.Sum256(body)

	if err := send("orders", 1, h[:]); err != nil {
		t.Fatalf("tag over the sent body: %v", err)
	}
	if err := send("orderz", 2, h[:]); status.Code(err) != codes.Unauthenticated {
		t.Errorf("tag over another body: err = %v, want Unauthenticated", err)
	}
	if err := send("orders", 3, nil); status.Code(err) != codes.Unauthenticated {
		t.Errorf("tag without body hash: err = %v, want Unauthenticated", err)
	}
}

// TestForgedResponseTagRejected: a second qsam-rtag-bin value in the
// trailer (here set by an application interceptor) makes the client
// reject the response.
func TestForgedResponseTagRejected(t *testing.T) {
	m := handshake.Mode{ResponseTags: true}
	s := newSetup(t, handshake.ServerConfig{Mode: m}, grpc.ChainUnaryInterceptor(
		func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, h grpc.UnaryHandler) (any, error) {
			grpc.SetTrailer(ctx, map[string][]string{interceptor.MDRespTag: {string(make([]byte, 32))}})
			return h(ctx, req)
		}))
	c := s.env.NewClient(s.a, handshake.ClientConfig{Mode: m})
	err := check(ctxT(t), s.env.Dial(s.server.Addr, c))
	if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("err = %v, want Unauthenticated", err)
	}
}
