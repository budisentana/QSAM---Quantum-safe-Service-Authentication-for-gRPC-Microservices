// Command qsambench runs the QSAM experiments and writes the raw results
// and the run environment to a new directory under -out.
//
//	go run ./experiments/cmd/qsambench -out data
//
// Experiments (client and server in one process, loopback TCP):
//
//   - setup: a new TLS connection (plus the QSAM handshake, and the
//     credential fetch for QSAM-fetch) up to the first successful RPC;
//     latency, bytes each way, and process CPU per setup.
//   - rpc: on an established connection, sequential call latency, bytes
//     per call, and throughput and CPU per call with concurrent workers,
//     for each payload size.
//
// Systems are interleaved within each repetition.
package main

import (
	"compress/gzip"
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"strconv"
	"strings"
	"time"

	"github.com/budisentana/qsam/experiments/bench"
	"github.com/budisentana/qsam/qsam/handshake"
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
	)
	flag.Parse()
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

	fx, err := bench.NewFixture()
	if err != nil {
		log.Fatal(err)
	}
	all := fx.Systems([]bench.QSAMVariant{
		{Name: "QSAM"},
		{Name: "QSAM-fetch", Fetch: true},
		{Name: "QSAM-nocache", NoCache: true},
		{Name: "QSAM-body", Mode: handshake.Mode{BodyBinding: true}},
		{Name: "QSAM-resp", Mode: handshake.Mode{ResponseTags: true}},
		{Name: "QSAM-body-resp", Mode: handshake.Mode{BodyBinding: true, ResponseTags: true}},
		{Name: "QSAM-rekey1000", MaxCalls: 1000},
		{Name: "QSAM-rekey100", MaxCalls: 100},
	})
	var systems []bench.System
	for _, s := range all {
		if *only == "" || contains(*only, s.Name) {
			systems = append(systems, s)
		}
	}

	runID := time.Now().UTC().Format("20060102T150405Z")
	dir := filepath.Join(*out, runID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		log.Fatal(err)
	}
	writeEnv(dir, systems, os.Args[1:])
	log.Printf("run %s: %d systems, results in %s", runID, len(systems), dir)

	servers := map[string]*bench.Server{}
	for _, s := range systems {
		srv, err := bench.Start(s)
		if err != nil {
			log.Fatal(err)
		}
		defer srv.Stop()
		servers[s.Name] = srv
	}

	if !contains(*skip, "setup") {
		raw := newCSV(dir, "setup.csv", "system", "rep", "i", "nanos", "bytes_sent", "bytes_recv")
		cpu := newCSV(dir, "setup_cpu.csv", "system", "rep", "cpu_ns_per_setup")
		for rep := 1; rep <= *reps; rep++ {
			for _, s := range systems {
				samples, cpuPer, err := bench.Setup(s, servers[s.Name], *setupN, *setupW)
				if err != nil {
					log.Fatal(err)
				}
				lat := make([]int64, len(samples))
				for i, x := range samples {
					lat[i] = x.Nanos
					raw.row(s.Name, rep, i, x.Nanos, x.BytesSent, x.BytesRecv)
				}
				cpu.row(s.Name, rep, cpuPer.Nanoseconds())
				log.Printf("setup %-15s rep %d: p50 %8.3f ms  p99 %8.3f ms  bytes %d/%d  cpu %7.3f ms",
					s.Name, rep, ms(bench.Percentile(lat, 50)), ms(bench.Percentile(lat, 99)),
					samples[0].BytesSent, samples[0].BytesRecv, float64(cpuPer.Microseconds())/1000)
			}
		}
		raw.close()
		cpu.close()
	}

	if !contains(*skip, "rpc") {
		raw := newCSV(dir, "rpc_latency.csv.gz", "system", "payload", "rep", "i", "nanos")
		sum := newCSV(dir, "rpc_summary.csv", "system", "payload", "rep", "p50_ns", "p90_ns", "p99_ns", "mean_ns",
			"bytes_sent_per_call", "bytes_recv_per_call", "conc", "calls", "throughput_per_s", "cpu_ns_per_call")
		for rep := 1; rep <= *reps; rep++ {
			for _, p := range sizes {
				for _, s := range systems {
					r, err := bench.RPC(s, servers[s.Name], p, *rpcW, *rpcM, *conc, *dur)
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
						r.Concurrency, r.ThroughputOK, fmt.Sprintf("%.0f", r.Throughput), r.CPUPerCall.Nanoseconds())
					log.Printf("rpc %-15s %6d B rep %d: p50 %7.1f us  p99 %7.1f us  %7.0f B/call  %8.0f calls/s  cpu %6.1f us/call",
						s.Name, p, rep, us(p50), us(p99), r.BytesSent+r.BytesRecv, r.Throughput,
						float64(r.CPUPerCall.Nanoseconds())/1000)
				}
			}
		}
		raw.close()
		sum.close()
	}
	log.Printf("done: %s", dir)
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
func writeEnv(dir string, systems []bench.System, args []string) {
	read := func(path string) string {
		b, err := os.ReadFile(path)
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(b))
	}
	cpuModel := ""
	for _, line := range strings.Split(read("/proc/cpuinfo"), "\n") {
		if strings.HasPrefix(line, "model name") {
			_, cpuModel, _ = strings.Cut(line, ": ")
			break
		}
	}
	gitRev, _ := exec.Command("git", "rev-parse", "HEAD").Output()
	gitDirty, _ := exec.Command("git", "status", "--porcelain", "--untracked-files=no").Output()
	kernel, _ := exec.Command("uname", "-r").Output()
	descs := map[string]string{}
	for _, s := range systems {
		descs[s.Name] = s.Description
	}
	env := map[string]any{
		"started_utc":      time.Now().UTC().Format(time.RFC3339),
		"args":             args,
		"go_version":       runtime.Version(),
		"goos_goarch":      runtime.GOOS + "/" + runtime.GOARCH,
		"gomaxprocs":       runtime.GOMAXPROCS(0),
		"num_cpu":          runtime.NumCPU(),
		"cpu_model":        cpuModel,
		"cpu_governor":     read("/sys/devices/system/cpu/cpu0/cpufreq/scaling_governor"),
		"intel_no_turbo":   read("/sys/devices/system/cpu/intel_pstate/no_turbo"),
		"kernel":           strings.TrimSpace(string(kernel)),
		"loadavg_at_start": read("/proc/loadavg"),
		"git_commit":       strings.TrimSpace(string(gitRev)),
		"git_dirty":        len(strings.TrimSpace(string(gitDirty))) > 0,
		"setup":            "client and server in one process, loopback TCP",
		"systems":          descs,
	}
	b, _ := json.MarshalIndent(env, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "env.json"), append(b, '\n'), 0o644); err != nil {
		log.Fatal(err)
	}
}
