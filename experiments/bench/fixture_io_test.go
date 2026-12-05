package bench

import (
	"context"
	"net"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// freePort returns a TCP port that was free a moment ago.
func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

// TestSplitRoles is the split setup in one process: a server built from a
// fixture, a client built from the same fixture saved and loaded again,
// talking through Serve's ports and control endpoint. Every system must
// complete setups and calls, and server CPU must be reported.
func TestSplitRoles(t *testing.T) {
	fx, err := NewFixture()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "fixture.json")
	if err := fx.Save(path); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadFixture(path)
	if err != nil {
		t.Fatal(err)
	}

	srvSystems := fx.Systems(DefaultVariants())
	cliSystems := loaded.Systems(DefaultVariants())
	ctl := freePort(t)
	base := freePort(t) // the following ports are assumed free too
	stop, err := Serve(srvSystems, "127.0.0.1", base, ctl, nil)
	if err != nil {
		t.Skipf("ports not free: %v", err)
	}
	defer stop()

	control := net.JoinHostPort("127.0.0.1", strconv.Itoa(ctl))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	info, err := FetchInfo(ctx, control)
	if err != nil {
		t.Fatal(err)
	}
	if len(info.Systems) != len(cliSystems) || info.Env["go_version"] == nil {
		t.Fatalf("info: %d systems, env %v", len(info.Systems), info.Env)
	}
	cpu := RemoteCPU(control)
	for i, s := range cliSystems {
		if info.Systems[i].Name != s.Name {
			t.Fatalf("system %d: server %s, client %s", i, info.Systems[i].Name, s.Name)
		}
		addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(info.Systems[i].Port))
		t.Run(s.Name, func(t *testing.T) {
			samples, c, err := Setup(s, addr, 3, 1, cpu)
			if err != nil {
				t.Fatal(err)
			}
			if len(samples) != 3 || c.Server <= 0 {
				t.Errorf("setup: %d samples, server CPU %v", len(samples), c.Server)
			}
			r, err := RPC(s, addr, 64, 5, 20, 4, 100*time.Millisecond, cpu)
			if err != nil {
				t.Fatal(err)
			}
			if r.ThroughputOK == 0 || r.CPUPerCall.Server <= 0 {
				t.Errorf("rpc: %d calls, server CPU %v", r.ThroughputOK, r.CPUPerCall.Server)
			}
		})
	}
}
