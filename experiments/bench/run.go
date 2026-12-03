package bench

import (
	"context"
	"fmt"
	"net"
	"sort"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"google.golang.org/grpc"
	testpb "google.golang.org/grpc/interop/grpc_testing"
)

// counter counts raw TCP bytes, including TLS records and HTTP/2 framing.
type counter struct{ sent, recv atomic.Int64 }

type countConn struct {
	net.Conn
	c *counter
}

func (c *countConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.c.recv.Add(int64(n))
	return n, err
}

func (c *countConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	c.c.sent.Add(int64(n))
	return n, err
}

func countingDialer(c *counter) grpc.DialOption {
	return grpc.WithContextDialer(func(ctx context.Context, addr string) (net.Conn, error) {
		conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", addr)
		if err != nil {
			return nil, err
		}
		return &countConn{Conn: conn, c: c}, nil
	})
}

// cpuTime returns the process's user + system CPU time.
func cpuTime() time.Duration {
	var ru syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &ru)
	return time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
}

// Server is a running server for one system.
type Server struct {
	Addr string
	gs   *grpc.Server
}

// Start starts a server for sys on a free loopback port.
func Start(sys System) (*Server, error) { return StartOn(sys, "127.0.0.1:0") }

// StartOn starts a server for sys listening on addr.
func StartOn(sys System, addr string) (*Server, error) {
	opts, register, err := sys.ServerOptions()
	if err != nil {
		return nil, err
	}
	gs := grpc.NewServer(opts...)
	register(gs)
	testpb.RegisterTestServiceServer(gs, testServer{})
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	go gs.Serve(ln)
	return &Server{Addr: ln.Addr().String(), gs: gs}, nil
}

// Stop stops the server.
func (s *Server) Stop() { s.gs.Stop() }

func request(payload int) *testpb.SimpleRequest {
	return &testpb.SimpleRequest{ResponseSize: int32(payload), Payload: &testpb.Payload{Body: make([]byte, payload)}}
}

func dial(sys System, addr string, c *counter) (*grpc.ClientConn, testpb.TestServiceClient, error) {
	opts, err := sys.DialOptions()
	if err != nil {
		return nil, nil, err
	}
	cc, err := grpc.NewClient(addr, append(opts, countingDialer(c))...)
	if err != nil {
		return nil, nil, err
	}
	return cc, testpb.NewTestServiceClient(cc), nil
}

// SetupSample is one connection setup: a new TLS connection, plus the
// QSAM handshake where applicable, up to the first successful RPC.
type SetupSample struct {
	Nanos     int64
	BytesSent int64 // client to server
	BytesRecv int64 // server to client
}

// CPU is CPU time per operation: this process, and the server process
// when it is separate (Server is zero when serverCPU is nil, in which case
// Process covers client and server together).
type CPU struct {
	Process time.Duration
	Server  time.Duration
}

// cpuWindow measures CPU over a phase of n operations.
type cpuWindow struct {
	proc0, srv0 time.Duration
	serverCPU   CPUFunc
}

func startCPU(serverCPU CPUFunc) (*cpuWindow, error) {
	w := &cpuWindow{serverCPU: serverCPU}
	if serverCPU != nil {
		v, err := serverCPU()
		if err != nil {
			return nil, err
		}
		w.srv0 = v
	}
	w.proc0 = cpuTime()
	return w, nil
}

func (w *cpuWindow) per(n int64) (CPU, error) {
	n = max(n, 1)
	c := CPU{Process: (cpuTime() - w.proc0) / time.Duration(n)}
	if w.serverCPU != nil {
		v, err := w.serverCPU()
		if err != nil {
			return CPU{}, err
		}
		c.Server = (v - w.srv0) / time.Duration(n)
	}
	return c, nil
}

// Setup measures n connection setups to addr after warmup unmeasured ones.
// It returns the samples and the CPU time per setup.
func Setup(sys System, addr string, n, warmup int, serverCPU CPUFunc) ([]SetupSample, CPU, error) {
	ctx := context.Background()
	one := func() (SetupSample, error) {
		var c counter
		cc, client, err := dial(sys, addr, &c)
		if err != nil {
			return SetupSample{}, err
		}
		defer cc.Close()
		start := time.Now()
		if _, err := client.UnaryCall(ctx, request(0)); err != nil {
			return SetupSample{}, err
		}
		d := time.Since(start)
		return SetupSample{Nanos: d.Nanoseconds(), BytesSent: c.sent.Load(), BytesRecv: c.recv.Load()}, nil
	}
	for i := 0; i < warmup; i++ {
		if _, err := one(); err != nil {
			return nil, CPU{}, fmt.Errorf("%s warmup: %w", sys.Name, err)
		}
	}
	out := make([]SetupSample, 0, n)
	w, err := startCPU(serverCPU)
	if err != nil {
		return nil, CPU{}, err
	}
	for i := 0; i < n; i++ {
		s, err := one()
		if err != nil {
			return nil, CPU{}, fmt.Errorf("%s setup %d: %w", sys.Name, i, err)
		}
		out = append(out, s)
	}
	cpu, err := w.per(int64(n))
	return out, cpu, err
}

// RPCResult is the per-RPC measurement on one established connection.
type RPCResult struct {
	Latencies    []int64 // sequential calls, nanoseconds
	BytesSent    float64 // per call, client to server
	BytesRecv    float64 // per call, server to client
	Concurrency  int
	Throughput   float64 // calls per second at Concurrency
	CPUPerCall   CPU     // CPU per call in the throughput phase
	ThroughputOK int64   // calls completed in the throughput phase
}

// RPC measures per-RPC cost on one connection: warmup calls, then m
// sequential calls (latency and bytes), then conc workers for dur
// (throughput and CPU per call).
func RPC(sys System, addr string, payload, warmup, m, conc int, dur time.Duration, serverCPU CPUFunc) (*RPCResult, error) {
	var c counter
	cc, client, err := dial(sys, addr, &c)
	if err != nil {
		return nil, err
	}
	defer cc.Close()
	ctx := context.Background()
	req := request(payload)
	for i := 0; i < warmup; i++ {
		if _, err := client.UnaryCall(ctx, req); err != nil {
			return nil, fmt.Errorf("%s warmup: %w", sys.Name, err)
		}
	}

	r := &RPCResult{Latencies: make([]int64, m), Concurrency: conc}
	s0, r0 := c.sent.Load(), c.recv.Load()
	for i := 0; i < m; i++ {
		start := time.Now()
		if _, err := client.UnaryCall(ctx, req); err != nil {
			return nil, fmt.Errorf("%s call %d: %w", sys.Name, i, err)
		}
		r.Latencies[i] = time.Since(start).Nanoseconds()
	}
	r.BytesSent = float64(c.sent.Load()-s0) / float64(m)
	r.BytesRecv = float64(c.recv.Load()-r0) / float64(m)

	var done atomic.Int64
	var firstErr atomic.Value
	stop := time.Now().Add(dur)
	var wg sync.WaitGroup
	cw, err := startCPU(serverCPU)
	if err != nil {
		return nil, err
	}
	t0 := time.Now()
	for w := 0; w < conc; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for time.Now().Before(stop) {
				if _, err := client.UnaryCall(ctx, req); err != nil {
					firstErr.CompareAndSwap(nil, err)
					return
				}
				done.Add(1)
			}
		}()
	}
	wg.Wait()
	elapsed := time.Since(t0)
	if e := firstErr.Load(); e != nil {
		return nil, fmt.Errorf("%s throughput: %w", sys.Name, e.(error))
	}
	r.ThroughputOK = done.Load()
	r.Throughput = float64(r.ThroughputOK) / elapsed.Seconds()
	if r.CPUPerCall, err = cw.per(r.ThroughputOK); err != nil {
		return nil, err
	}
	return r, nil
}

// Percentile returns the p-th percentile (0..100) of xs, nearest rank.
func Percentile(xs []int64, p float64) int64 {
	if len(xs) == 0 {
		return 0
	}
	s := append([]int64(nil), xs...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	k := int(p/100*float64(len(s))+0.5) - 1
	k = min(max(k, 0), len(s)-1)
	return s[k]
}
