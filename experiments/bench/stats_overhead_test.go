package bench

import (
	"context"
	"os"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/stats"
)

type noopStats struct{}

func (noopStats) TagConn(ctx context.Context, _ *stats.ConnTagInfo) context.Context { return ctx }
func (noopStats) HandleConn(context.Context, stats.ConnStats)                       {}
func (noopStats) TagRPC(ctx context.Context, _ *stats.RPCTagInfo) context.Context   { return ctx }
func (noopStats) HandleRPC(context.Context, stats.RPCStats)                         {}

// TestStatsHandlerOverhead is a diagnostic, not a correctness test. It
// compares B1, B1 with no-op gRPC stats handlers on both sides, and QSAM,
// alternating over five rounds, to attribute QSAM's per-RPC overhead. It
// supports the README's note on why QSAM does not use a stats handler.
// It takes about a minute:
//
//	QSAM_DIAG=1 go test -run TestStatsHandlerOverhead -v ./experiments/bench
func TestStatsHandlerOverhead(t *testing.T) {
	if os.Getenv("QSAM_DIAG") == "" {
		t.Skip("diagnostic; set QSAM_DIAG=1 to run")
	}
	f, err := NewFixture()
	if err != nil {
		t.Fatal(err)
	}
	all := f.Systems([]QSAMVariant{{Name: "QSAM"}})
	b1, q := all[1], all[3]
	b1s := System{
		Name: "B1+stats",
		ServerOptions: func() ([]grpc.ServerOption, func(*grpc.Server), error) {
			o, r, err := b1.ServerOptions()
			return append(o, grpc.StatsHandler(noopStats{})), r, err
		},
		DialOptions: func() ([]grpc.DialOption, error) {
			o, err := b1.DialOptions()
			return append(o, grpc.WithStatsHandler(noopStats{})), err
		},
	}
	systems := []System{b1, b1s, q}
	servers := map[string]*Server{}
	for _, s := range systems {
		srv, err := Start(s)
		if err != nil {
			t.Fatal(err)
		}
		defer srv.Stop()
		servers[s.Name] = srv
	}
	p50 := map[string][]float64{}
	cpu := map[string][]float64{}
	for round := 0; round < 5; round++ {
		for _, s := range systems {
			r, err := RPC(s, servers[s.Name].Addr, 0, 2000, 20000, 32, 2*time.Second, nil)
			if err != nil {
				t.Fatal(err)
			}
			p50[s.Name] = append(p50[s.Name], float64(Percentile(r.Latencies, 50))/1e3)
			cpu[s.Name] = append(cpu[s.Name], float64(r.CPUPerCall.Process.Nanoseconds())/1e3)
		}
	}
	for _, s := range systems {
		t.Logf("%-9s p50 us per round %5.1f   cpu us/call per round %5.1f", s.Name, p50[s.Name], cpu[s.Name])
	}
}
