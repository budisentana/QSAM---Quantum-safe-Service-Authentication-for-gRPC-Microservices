package bench

import (
	"context"
	"fmt"
	"sync"
	"time"

	"google.golang.org/grpc"
	testpb "google.golang.org/grpc/interop/grpc_testing"
)

// StormConfig configures a reconnect-storm experiment (QSAM3).
type StormConfig struct {
	Pods       int           // pod connections, closed and reopened together
	Storms     int           // measured storms
	Warmup     int           // unmeasured storms before them
	Gap        time.Duration // quiet time before each storm; also the baseline window
	Timeout    time.Duration // per pod, from the storm's start
	Background int           // background clients, each on its own connection
}

// Pod outcomes.
const (
	PodOK      = "ok"      // ready within the timeout
	PodTimeout = "timeout" // not ready within the timeout, no RPC error seen
	PodFailed  = "failed"  // not ready within the timeout, after RPC errors
)

// PodResult is one pod's reconnection in one storm.
type PodResult struct {
	ReadyNanos int64 // storm start to first successful RPC; 0 unless Status is PodOK
	Status     string
	Errors     int // failed RPC attempts (each retried after 100 ms)
}

// LatencyStats summarizes the background RPCs started in one window.
type LatencyStats struct {
	N, Errors int
	P50, P99  int64 // nanoseconds, over successful calls
}

// StormResult is one measured storm.
type StormResult struct {
	Storm         int   // 1-based, warmup storms excluded
	AllReadyNanos int64 // storm start until every pod is ready or has given up
	Pods          []PodResult
	Baseline      LatencyStats // background calls started in the Gap before the storm
	During        LatencyStats // background calls started during the storm
	CPU           CPU          // total over the storm (not per pod); Process includes background clients
}

// bgCall is one background RPC.
type bgCall struct {
	start time.Time
	nanos int64
	ok    bool
}

// background runs n clients sending 0-byte unary RPCs back to back and
// keeps every call's start time and latency until trimmed.
type background struct {
	mu    sync.Mutex
	calls []bgCall
	stop  chan struct{}
	wg    sync.WaitGroup
	conns []*grpc.ClientConn
}

func startBackground(sys System, addr string, n int, timeout time.Duration) (*background, error) {
	b := &background{stop: make(chan struct{})}
	for i := 0; i < n; i++ {
		cc, client, err := dial(sys, addr, &counter{})
		if err != nil {
			b.close()
			return nil, err
		}
		b.conns = append(b.conns, cc)
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		_, err = client.UnaryCall(ctx, request(0), grpc.WaitForReady(true))
		cancel()
		if err != nil {
			b.close()
			return nil, fmt.Errorf("background client %d: %w", i, err)
		}
		b.wg.Add(1)
		go b.loop(client, timeout)
	}
	return b, nil
}

func (b *background) loop(client testpb.TestServiceClient, timeout time.Duration) {
	defer b.wg.Done()
	req := request(0)
	for {
		select {
		case <-b.stop:
			return
		default:
		}
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		t := time.Now()
		_, err := client.UnaryCall(ctx, req)
		d := time.Since(t)
		cancel()
		b.mu.Lock()
		b.calls = append(b.calls, bgCall{start: t, nanos: d.Nanoseconds(), ok: err == nil})
		b.mu.Unlock()
		if err != nil {
			select {
			case <-b.stop:
				return
			case <-time.After(10 * time.Millisecond):
			}
		}
	}
}

// window returns the stats of calls started in [from, to).
func (b *background) window(from, to time.Time) LatencyStats {
	b.mu.Lock()
	defer b.mu.Unlock()
	var lat []int64
	var s LatencyStats
	for _, c := range b.calls {
		if c.start.Before(from) || !c.start.Before(to) {
			continue
		}
		s.N++
		if c.ok {
			lat = append(lat, c.nanos)
		} else {
			s.Errors++
		}
	}
	s.P50, s.P99 = Percentile(lat, 50), Percentile(lat, 99)
	return s
}

// trim drops calls started before t.
func (b *background) trim(t time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	keep := b.calls[:0]
	for _, c := range b.calls {
		if !c.start.Before(t) {
			keep = append(keep, c)
		}
	}
	b.calls = keep
}

func (b *background) close() {
	close(b.stop)
	b.wg.Wait()
	for _, cc := range b.conns {
		cc.Close()
	}
}

// connectPod opens a new connection and calls until the first success
// or the deadline. Errors are retried after 100 ms on the same
// connection; WaitForReady lets gRPC's own reconnect backoff run.
func connectPod(sys System, addr string, t0, deadline time.Time) (*grpc.ClientConn, PodResult) {
	cc, client, err := dial(sys, addr, &counter{})
	if err != nil {
		return nil, PodResult{Status: PodFailed, Errors: 1}
	}
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	var r PodResult
	for {
		_, err := client.UnaryCall(ctx, request(0), grpc.WaitForReady(true))
		if err == nil {
			r.ReadyNanos = time.Since(t0).Nanoseconds()
			r.Status = PodOK
			return cc, r
		}
		if ctx.Err() != nil {
			cc.Close()
			r.Status = PodTimeout
			if r.Errors > 0 {
				r.Status = PodFailed
			}
			return nil, r
		}
		r.Errors++
		select {
		case <-ctx.Done():
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// Storm runs the reconnect-storm experiment for one system: cfg.Pods pod
// connections and cfg.Background background clients are opened; then,
// cfg.Warmup+cfg.Storms times, after cfg.Gap of quiet, all pod
// connections are closed at once and reopened concurrently, each pod
// being ready after its first successful RPC. Warmup storms are not
// returned. The storm starts when the closing starts.
func Storm(sys System, addr string, cfg StormConfig, serverCPU CPUFunc) ([]StormResult, error) {
	// Initial pod connections, a few at a time so they are not a storm.
	pods := make([]*grpc.ClientConn, cfg.Pods)
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	var firstErr error
	var mu sync.Mutex
	for i := range pods {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			t := time.Now()
			cc, r := connectPod(sys, addr, t, t.Add(cfg.Timeout))
			if r.Status != PodOK {
				mu.Lock()
				firstErr = fmt.Errorf("%s: initial connection of pod %d: %s", sys.Name, i, r.Status)
				mu.Unlock()
				return
			}
			pods[i] = cc
		}()
	}
	wg.Wait()
	closeAll := func() {
		var cw sync.WaitGroup
		for i, cc := range pods {
			if cc == nil {
				continue
			}
			cw.Add(1)
			go func() { defer cw.Done(); cc.Close() }()
			pods[i] = nil
		}
		cw.Wait()
	}
	defer closeAll()
	if firstErr != nil {
		return nil, firstErr
	}

	bg, err := startBackground(sys, addr, cfg.Background, cfg.Timeout)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", sys.Name, err)
	}
	defer bg.close()

	var out []StormResult
	for k := 0; k < cfg.Warmup+cfg.Storms; k++ {
		time.Sleep(cfg.Gap)
		cw, err := startCPU(serverCPU)
		if err != nil {
			return nil, err
		}
		t0 := time.Now()
		closeAll()
		deadline := t0.Add(cfg.Timeout)
		res := make([]PodResult, cfg.Pods)
		for i := range pods {
			wg.Add(1)
			go func() {
				defer wg.Done()
				pods[i], res[i] = connectPod(sys, addr, t0, deadline)
			}()
		}
		wg.Wait()
		end := time.Now()
		cpu, err := cw.per(1)
		if err != nil {
			return nil, err
		}
		if k >= cfg.Warmup {
			out = append(out, StormResult{
				Storm:         k - cfg.Warmup + 1,
				AllReadyNanos: end.Sub(t0).Nanoseconds(),
				Pods:          res,
				Baseline:      bg.window(t0.Add(-cfg.Gap), t0),
				During:        bg.window(t0, end),
				CPU:           cpu,
			})
		}
		bg.trim(end)
	}
	return out, nil
}
