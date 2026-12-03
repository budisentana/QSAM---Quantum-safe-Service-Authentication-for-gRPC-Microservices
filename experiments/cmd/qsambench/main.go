// Command qsambench runs the QSAM experiments and writes the raw results
// and the run environment to a new directory under -out.
//
// Roles:
//
//	qsambench -out data                                  # local: one process, loopback
//	qsambench -gen-fixture fx.json                       # write keys/certs/credentials
//	qsambench -role server -fixture fx.json -listen IP   # serve every system
//	qsambench -role client -fixture fx.json -server IP -out data
//
// In the split setup the server serves each system on its own port
// (-port-base, -port-base+1, ...) plus a small HTTP control endpoint
// (-control-port) that reports the systems, the server's environment and
// its CPU time, so the client can record server CPU per setup and per
// call. Both processes load the same fixture file. scripts/netbench/
// runs the two in separate network namespaces pinned to disjoint cores.
//
// Experiments:
//
//   - setup: a new TLS connection (plus the QSAM handshake, and the
//     credential fetch for QSAM-fetch) up to the first successful RPC;
//     latency, bytes each way, and CPU per setup.
//   - rpc: on an established connection, sequential call latency, bytes
//     per call, and throughput and CPU per call with concurrent workers,
//     for each payload size.
//
// Systems are interleaved within each repetition.
package main

import (
	"compress/gzip"
	"context"
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime/pprof"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/budisentana/qsam/experiments/bench"
)

func main() {
	var (
		out      = flag.String("out", "data", "parent directory for the run directory")
		reps     = flag.Int("reps", 3, "repetitions (systems interleaved within each)")
		setupN   = flag.Int("setup-n", 300, "measured connection setups per system and repetition")
		setupW   = flag.Int("setup-warmup", 30, "unmeasured warmup setups")
		rpcM     = flag.Int("rpc-m", 5000, "sequential calls per system, payload and repetition")
		rpcW     = flag.Int("rpc-warmup", 1000, "unmeasured warmup calls")
		conc     = flag.Int("conc", 32, "concurrent workers in the throughput phase")
		dur      = flag.Duration("dur", 5*time.Second, "throughput phase duration")
		payloads = flag.String("payloads", "0,1024,16384", "payload sizes in bytes (request and response)")
		only     = flag.String("systems", "", "comma-separated system names to run (default all)")
		skip     = flag.String("skip", "", "experiments to skip: setup, rpc")
		cpuProf  = flag.String("cpuprofile", "", "write a CPU profile of the whole run to this file")

		role     = flag.String("role", "local", "local (one process), server or client")
		fxPath   = flag.String("fixture", "", "fixture file (required for server and client)")
		genFx    = flag.String("gen-fixture", "", "write a new fixture to this file and exit")
		listen   = flag.String("listen", "127.0.0.1", "server: address to listen on")
		serverAt = flag.String("server", "127.0.0.1", "client: server address")
		portBase = flag.Int("port-base", 50100, "server: first system port")
		ctlPort  = flag.Int("control-port", 50099, "control endpoint port")
		label    = flag.String("label", "", "free-text label recorded in env.json (e.g. the netem condition)")
	)
	flag.Parse()
	if *genFx != "" {
		fx, err := bench.NewFixture()
		if err != nil {
			log.Fatal(err)
		}
		if err := fx.Save(*genFx); err != nil {
			log.Fatal(err)
		}
		log.Printf("fixture written to %s (valid 30 days)", *genFx)
		return
	}
	if *cpuProf != "" {
		f, err := os.Create(*cpuProf)
		if err != nil {
			log.Fatal(err)
		}
		if err := pprof.StartCPUProfile(f); err != nil {
			log.Fatal(err)
		}
		defer pprof.StopCPUProfile()
	}

	var sizes []int
	for _, s := range strings.Split(*payloads, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(s))
		if err != nil {
			log.Fatalf("bad payload %q", s)
		}
		sizes = append(sizes, n)
	}

	var fx *bench.Fixture
	var err error
	switch {
	case *fxPath != "":
		fx, err = bench.LoadFixture(*fxPath)
	case *role == "local":
		fx, err = bench.NewFixture()
	default:
		log.Fatalf("-role %s needs -fixture", *role)
	}
	if err != nil {
		log.Fatal(err)
	}
	all := fx.Systems(bench.DefaultVariants())

	if *role == "server" {
		stop, err := bench.Serve(all, *listen, *portBase, *ctlPort)
		if err != nil {
			log.Fatal(err)
		}
		log.Printf("serving %d systems on %s:%d-%d, control on :%d", len(all), *listen, *portBase,
			*portBase+len(all)-1, *ctlPort)
		ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		<-ctx.Done()
		cancel()
		stop()
		log.Print("stopped")
		return
	}

	var systems []bench.System
	for _, s := range all {
		if *only == "" || contains(*only, s.Name) {
			systems = append(systems, s)
		}
	}

	// addrs[name] is where each system's server listens; serverCPU is nil
	// when the server runs in this process.
	addrs := map[string]string{}
	var serverCPU bench.CPUFunc
	extra := map[string]any{"args": os.Args[1:], "label": *label, "role": *role}
	switch *role {
	case "local":
		extra["setup"] = "client and server in one process, loopback TCP"
		for _, s := range systems {
			srv, err := bench.Start(s)
			if err != nil {
				log.Fatal(err)
			}
			defer srv.Stop()
			addrs[s.Name] = srv.Addr
		}
	case "client":
		control := net.JoinHostPort(*serverAt, strconv.Itoa(*ctlPort))
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		info, err := bench.FetchInfo(ctx, control)
		cancel()
		if err != nil {
			log.Fatalf("server control endpoint %s: %v", control, err)
		}
		ports := map[string]int{}
		for _, si := range info.Systems {
			ports[si.Name] = si.Port
		}
		for _, s := range systems {
			p, ok := ports[s.Name]
			if !ok {
				log.Fatalf("server does not serve %s", s.Name)
			}
			addrs[s.Name] = net.JoinHostPort(*serverAt, strconv.Itoa(p))
		}
		serverCPU = bench.RemoteCPU(control)
		extra["setup"] = "client and server in separate processes; server at " + *serverAt
		extra["server_env"] = info.Env
	default:
		log.Fatalf("unknown -role %q", *role)
	}

	runID := time.Now().UTC().Format("20060102T150405Z")
	dir := filepath.Join(*out, runID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		log.Fatal(err)
	}
	writeEnv(dir, systems, extra)
	log.Printf("run %s: %d systems, results in %s", runID, len(systems), dir)

	if !contains(*skip, "setup") {
		raw := newCSV(dir, "setup.csv", "system", "rep", "i", "nanos", "bytes_sent", "bytes_recv")
		cpu := newCSV(dir, "setup_cpu.csv", "system", "rep", "cpu_ns_per_setup", "server_cpu_ns_per_setup")
		for rep := 1; rep <= *reps; rep++ {
			for _, s := range systems {
				samples, cpuPer, err := bench.Setup(s, addrs[s.Name], *setupN, *setupW, serverCPU)
				if err != nil {
					log.Fatal(err)
				}
				lat := make([]int64, len(samples))
				for i, x := range samples {
					lat[i] = x.Nanos
					raw.row(s.Name, rep, i, x.Nanos, x.BytesSent, x.BytesRecv)
				}
				cpu.row(s.Name, rep, cpuPer.Process.Nanoseconds(), serverCol(serverCPU, cpuPer.Server))
				log.Printf("setup %-15s rep %d: p50 %8.3f ms  p99 %8.3f ms  bytes %d/%d  cpu %7.3f ms  server cpu %7.3f ms",
					s.Name, rep, ms(bench.Percentile(lat, 50)), ms(bench.Percentile(lat, 99)),
					samples[0].BytesSent, samples[0].BytesRecv, ms(cpuPer.Process.Nanoseconds()), ms(cpuPer.Server.Nanoseconds()))
			}
		}
		raw.close()
		cpu.close()
	}

	if !contains(*skip, "rpc") {
		raw := newCSV(dir, "rpc_latency.csv.gz", "system", "payload", "rep", "i", "nanos")
		sum := newCSV(dir, "rpc_summary.csv", "system", "payload", "rep", "p50_ns", "p90_ns", "p99_ns", "mean_ns",
			"bytes_sent_per_call", "bytes_recv_per_call", "conc", "calls", "throughput_per_s", "cpu_ns_per_call",
			"server_cpu_ns_per_call")
		for rep := 1; rep <= *reps; rep++ {
			for _, p := range sizes {
				for _, s := range systems {
					r, err := bench.RPC(s, addrs[s.Name], p, *rpcW, *rpcM, *conc, *dur, serverCPU)
					if err != nil {
						log.Fatal(err)
					}
					var total int64
					for i, x := range r.Latencies {
						raw.row(s.Name, p, rep, i, x)
						total += x
					}
					p50, p90, p99 := bench.Percentile(r.Latencies, 50), bench.Percentile(r.Latencies, 90), bench.Percentile(r.Latencies, 99)
					sum.row(s.Name, p, rep, p50, p90, p99, total/int64(len(r.Latencies)),
						fmt.Sprintf("%.1f", r.BytesSent), fmt.Sprintf("%.1f", r.BytesRecv),
						r.Concurrency, r.ThroughputOK, fmt.Sprintf("%.0f", r.Throughput), r.CPUPerCall.Process.Nanoseconds(),
						serverCol(serverCPU, r.CPUPerCall.Server))
					log.Printf("rpc %-15s %6d B rep %d: p50 %7.1f us  p99 %7.1f us  %7.0f B/call  %8.0f calls/s  cpu %6.1f us/call  server %6.1f",
						s.Name, p, rep, us(p50), us(p99), r.BytesSent+r.BytesRecv, r.Throughput,
						us(r.CPUPerCall.Process.Nanoseconds()), us(r.CPUPerCall.Server.Nanoseconds()))
				}
			}
		}
		raw.close()
		sum.close()
	}
	log.Printf("done: %s", dir)
}

// serverCol is the server CPU column: empty when the server shares this
// process (its CPU is then included in the process column).
func serverCol(serverCPU bench.CPUFunc, d time.Duration) string {
	if serverCPU == nil {
		return ""
	}
	return strconv.FormatInt(d.Nanoseconds(), 10)
}

func ms(ns int64) float64 { return float64(ns) / 1e6 }
func us(ns int64) float64 { return float64(ns) / 1e3 }

func contains(list, name string) bool {
	for _, x := range strings.Split(list, ",") {
		if strings.TrimSpace(x) == name {
			return true
		}
	}
	return false
}

type csvFile struct {
	f  *os.File
	gz *gzip.Writer // set for names ending in .gz
	w  *csv.Writer
}

func newCSV(dir, name string, header ...string) *csvFile {
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		log.Fatal(err)
	}
	c := &csvFile{f: f}
	if strings.HasSuffix(name, ".gz") {
		c.gz = gzip.NewWriter(f)
		c.w = csv.NewWriter(c.gz)
	} else {
		c.w = csv.NewWriter(f)
	}
	c.w.Write(header)
	return c
}

func (c *csvFile) row(vals ...any) {
	rec := make([]string, len(vals))
	for i, v := range vals {
		rec[i] = fmt.Sprint(v)
	}
	if err := c.w.Write(rec); err != nil {
		log.Fatal(err)
	}
}

func (c *csvFile) close() {
	c.w.Flush()
	if err := c.w.Error(); err != nil {
		log.Fatal(err)
	}
	if c.gz != nil {
		if err := c.gz.Close(); err != nil {
			log.Fatal(err)
		}
	}
	if err := c.f.Close(); err != nil {
		log.Fatal(err)
	}
}

// writeEnv records what the results depend on.
func writeEnv(dir string, systems []bench.System, extra map[string]any) {
	gitRev, _ := exec.Command("git", "rev-parse", "HEAD").Output()
	gitDirty, _ := exec.Command("git", "status", "--porcelain", "--untracked-files=no").Output()
	descs := map[string]string{}
	for _, s := range systems {
		descs[s.Name] = s.Description
	}
	extra["started_utc"] = time.Now().UTC().Format(time.RFC3339)
	extra["git_commit"] = strings.TrimSpace(string(gitRev))
	extra["git_dirty"] = len(strings.TrimSpace(string(gitDirty))) > 0
	extra["systems"] = descs
	b, _ := json.MarshalIndent(bench.Env(extra), "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "env.json"), append(b, '\n'), 0o644); err != nil {
		log.Fatal(err)
	}
}
