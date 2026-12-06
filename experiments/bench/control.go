package bench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/budisentana/qsam/qsam/credential"
	"github.com/budisentana/qsam/qsam/handshake"
)

// DefaultVariants are the QSAM configurations every run includes. Server
// and client derive the same list, so system names agree.
func DefaultVariants() []QSAMVariant {
	return []QSAMVariant{
		{Name: "QSAM"},
		{Name: "QSAM-fetch", Fetch: true},
		{Name: "QSAM-nocache", NoCache: true},
		{Name: "QSAM-body", Mode: handshake.Mode{BodyBinding: true}},
		{Name: "QSAM-resp", Mode: handshake.Mode{ResponseTags: true}},
		{Name: "QSAM-body-resp", Mode: handshake.Mode{BodyBinding: true, ResponseTags: true}},
		{Name: "QSAM-rekey1000", MaxCalls: 1000},
		{Name: "QSAM-rekey100", MaxCalls: 100},
		// QSAM5: one issuer per signature algorithm, server credential
		// cache off so every setup verifies cred_A.
		{Name: "QSAM5-mldsa44", NoCache: true, Issuer: credential.SigAlgMLDSA44},
		{Name: "QSAM5-mldsa65", NoCache: true, Issuer: credential.SigAlgMLDSA65},
		{Name: "QSAM5-mldsa87", NoCache: true, Issuer: credential.SigAlgMLDSA87},
		{Name: "QSAM5-ed25519", NoCache: true, Issuer: credential.SigAlgEd25519},
	}
}

// SystemInfo describes one system served by a remote server.
type SystemInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Port        int    `json:"port"`
}

// ServerInfo is what a server's control endpoint reports.
type ServerInfo struct {
	Systems []SystemInfo   `json:"systems"`
	Env     map[string]any `json:"env"`
}

// CPUFunc returns a process's cumulative CPU time.
type CPUFunc func() (time.Duration, error)

// Serve starts every system on host:basePort, host:basePort+1, ... and a
// control endpoint on host:controlPort with /info (systems, ports and the
// server's environment, with env added) and /cpu (the server process's
// CPU time). It returns a function that stops everything.
func Serve(systems []System, host string, basePort, controlPort int, env map[string]any) (func(), error) {
	var stops []func()
	stopAll := func() {
		for _, s := range stops {
			s()
		}
	}
	info := ServerInfo{Env: Env(env)}
	for i, sys := range systems {
		port := basePort + i
		srv, err := StartOn(sys, net.JoinHostPort(host, strconv.Itoa(port)))
		if err != nil {
			stopAll()
			return nil, fmt.Errorf("%s: %w", sys.Name, err)
		}
		stops = append(stops, srv.Stop)
		info.Systems = append(info.Systems, SystemInfo{Name: sys.Name, Description: sys.Description, Port: port})
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/info", func(w http.ResponseWriter, _ *http.Request) {
		json.NewEncoder(w).Encode(info)
	})
	mux.HandleFunc("/cpu", func(w http.ResponseWriter, _ *http.Request) {
		json.NewEncoder(w).Encode(map[string]int64{"cpu_ns": cpuTime().Nanoseconds()})
	})
	ln, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(controlPort)))
	if err != nil {
		stopAll()
		return nil, err
	}
	hs := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go hs.Serve(ln)
	stops = append(stops, func() { hs.Close() })
	return stopAll, nil
}

var controlClient = &http.Client{Timeout: 30 * time.Second}

func getJSON(url string, v any) error {
	resp, err := controlClient.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", url, resp.Status)
	}
	return json.NewDecoder(resp.Body).Decode(v)
}

// FetchInfo reads a server's /info, retrying until ctx ends.
func FetchInfo(ctx context.Context, control string) (*ServerInfo, error) {
	for {
		var info ServerInfo
		err := getJSON("http://"+control+"/info", &info)
		if err == nil {
			return &info, nil
		}
		select {
		case <-ctx.Done():
			return nil, errors.Join(ctx.Err(), err)
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// RemoteCPU returns a CPUFunc that reads a server's /cpu.
func RemoteCPU(control string) CPUFunc {
	return func() (time.Duration, error) {
		var v struct {
			CPU int64 `json:"cpu_ns"`
		}
		if err := getJSON("http://"+control+"/cpu", &v); err != nil {
			return 0, err
		}
		return time.Duration(v.CPU), nil
	}
}

// Env records what results depend on, for env.json.
func Env(extra map[string]any) map[string]any {
	read := func(path string) string {
		b, err := os.ReadFile(path)
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(b))
	}
	field := func(path, key string) string {
		for _, line := range strings.Split(read(path), "\n") {
			if k, v, ok := strings.Cut(line, ":"); ok && strings.TrimSpace(k) == key {
				return strings.TrimSpace(v)
			}
		}
		return ""
	}
	host, _ := os.Hostname()
	// cgroup v2 path; cpu.max there is "max 100000" or "<quota> <period>"
	// (e.g. under systemd-run -p CPUQuota=50%: "50000 100000"). Empty
	// after `ip netns exec`, which mounts a fresh /sys without the cgroup
	// filesystem; the server then gets it with -cgroup-cpu-max.
	cgroup := strings.TrimPrefix(read("/proc/self/cgroup"), "0::")
	env := map[string]any{
		"go_version":       runtime.Version(),
		"goos_goarch":      runtime.GOOS + "/" + runtime.GOARCH,
		"gomaxprocs":       runtime.GOMAXPROCS(0),
		"num_cpu":          runtime.NumCPU(),
		"cpus_allowed":     field("/proc/self/status", "Cpus_allowed_list"),
		"cpu_model":        field("/proc/cpuinfo", "model name"),
		"cpu_governor":     read("/sys/devices/system/cpu/cpu0/cpufreq/scaling_governor"),
		"intel_no_turbo":   read("/sys/devices/system/cpu/intel_pstate/no_turbo"),
		"kernel":           read("/proc/sys/kernel/osrelease"),
		"hostname":         host,
		"net_namespace":    netns(),
		"cgroup":           cgroup,
		"cgroup_cpu_max":   read("/sys/fs/cgroup" + cgroup + "/cpu.max"),
		"loadavg_at_start": read("/proc/loadavg"),
		"pid":              os.Getpid(),
	}
	for k, v := range extra {
		env[k] = v
	}
	return env
}

// netns returns the process's network namespace identifier.
func netns() string {
	l, err := os.Readlink("/proc/self/ns/net")
	if err != nil {
		return ""
	}
	return l
}
