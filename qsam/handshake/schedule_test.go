package handshake

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"
)

var update = flag.Bool("update", false, "rewrite golden files in testdata/")

// vector is a language-neutral test vector for Sections 4.2 and 5.2. All
// byte values are hex. The inputs are fixed byte patterns, not real
// credentials or KEM outputs: the schedule does not depend on validity.
type vector struct {
	Exporter  string `json:"exporter"`
	SSB       string `json:"ss_b"`
	SSA       string `json:"ss_a"`
	CredA     string `json:"cred_a"`
	CredB     string `json:"cred_b"`
	CtB       string `json:"ct_b"`
	CtA       string `json:"ct_a"`
	NonceA    string `json:"nonce_a"`
	NonceB    string `json:"nonce_b"`
	RPCMethod string `json:"rpc_method"`
	RPCSeq    uint64 `json:"rpc_seq"`
	ReqBody   string `json:"request_bytes"`
	RespBody  string `json:"response_bytes"`

	TH    string `json:"th"`
	KConf string `json:"k_conf"`
	KC2S  string `json:"k_c2s"`
	KS2C  string `json:"k_s2c"`
	SID   string `json:"sid"`
	ConfB string `json:"conf_b"`
	Tag   string `json:"tag"`
	// Optional modes (Section 5.2).
	TagBody     string `json:"tag_body"`      // K_c2s, with H(request_bytes)
	RespTag     string `json:"resp_tag"`      // K_s2c
	RespTagBody string `json:"resp_tag_body"` // K_s2c, with H(response_bytes)
}

func pattern(seed byte, n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = seed + byte(i*13)
	}
	return b
}

func computeVector(t *testing.T) vector {
	x, ssB, ssA := pattern(1, 32), pattern(2, 32), pattern(3, 32)
	credA, credB := pattern(4, 4600), pattern(5, 4610)
	ctB, ctA := pattern(6, 1088), pattern(7, 1088)
	nA, nB := pattern(8, 32), pattern(9, 32)
	method, seq := "/orders.v1.Orders/Get", uint64(1)
	reqBody, respBody := []byte("\x0a\x05order"), []byte("\x0a\x02ok\x10\x01")
	reqHash, respHash := sha256.Sum256(reqBody), sha256.Sum256(respBody)

	th := TranscriptHash(credA, credB, ctB, ctA, nA, nB)
	k, err := DeriveKeys(x, ssB, ssA, th)
	if err != nil {
		t.Fatal(err)
	}
	conf := ConfB(k.Conf, th)
	tag := Tag(k.C2S, k.SID, seq, method, nil)
	tagBody := Tag(k.C2S, k.SID, seq, method, reqHash[:])
	respTag := Tag(k.S2C, k.SID, seq, method, nil)
	respTagBody := Tag(k.S2C, k.SID, seq, method, respHash[:])
	h := hex.EncodeToString
	return vector{
		Exporter: h(x), SSB: h(ssB), SSA: h(ssA), CredA: h(credA), CredB: h(credB),
		CtB: h(ctB), CtA: h(ctA), NonceA: h(nA), NonceB: h(nB), RPCMethod: method, RPCSeq: seq,
		ReqBody: h(reqBody), RespBody: h(respBody),
		TH: h(th[:]), KConf: h(k.Conf[:]), KC2S: h(k.C2S[:]), KS2C: h(k.S2C[:]), SID: h(k.SID[:]),
		ConfB: h(conf[:]), Tag: h(tag[:]),
		TagBody: h(tagBody[:]), RespTag: h(respTag[:]), RespTagBody: h(respTagBody[:]),
	}
}

// TestKeyScheduleVector pins the key schedule, conf_B and the RPC tag.
// Regenerate with: go test ./qsam/handshake -run TestKeyScheduleVector -update
// scripts/crosscheck_vectors.py checks the same file independently.
func TestKeyScheduleVector(t *testing.T) {
	got := computeVector(t)
	path := filepath.Join("testdata", "key_schedule_v1.json")
	if *update {
		b, _ := json.MarshalIndent(got, "", "  ")
		if err := os.WriteFile(path, append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read vector (run with -update to create): %v", err)
	}
	var want vector
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("key schedule differs from %s\n got %+v\nwant %+v", path, got, want)
	}
}

func TestKeySchedulePropertiesAndBinding(t *testing.T) {
	x, ssB, ssA := pattern(1, 32), pattern(2, 32), pattern(3, 32)
	th := sha256.Sum256([]byte("th"))
	k, err := DeriveKeys(x, ssB, ssA, th)
	if err != nil {
		t.Fatal(err)
	}
	if k.Conf == k.C2S || k.C2S == k.S2C || k.Conf == k.S2C {
		t.Fatal("derived keys are not distinct")
	}
	// Each input changes every output: exporter (TLS binding), both shared
	// secrets, and the transcript.
	for name, k2 := range map[string]func() (Keys, error){
		"exporter": func() (Keys, error) { return DeriveKeys(pattern(10, 32), ssB, ssA, th) },
		"ss_b":     func() (Keys, error) { return DeriveKeys(x, pattern(10, 32), ssA, th) },
		"ss_a":     func() (Keys, error) { return DeriveKeys(x, ssB, pattern(10, 32), th) },
		"th":       func() (Keys, error) { return DeriveKeys(x, ssB, ssA, sha256.Sum256([]byte("other"))) },
		"swap":     func() (Keys, error) { return DeriveKeys(x, ssA, ssB, th) },
	} {
		o, err := k2()
		if err != nil {
			t.Fatal(err)
		}
		if o.Conf == k.Conf || o.C2S == k.C2S || o.S2C == k.S2C || o.SID == k.SID {
			t.Errorf("%s: some output unchanged", name)
		}
	}
	// The tag covers sid, seq and method.
	base := Tag(k.C2S, k.SID, 1, "/a/B", nil)
	body := sha256.Sum256([]byte("body"))
	if Tag(k.C2S, k.SID, 2, "/a/B", nil) == base || Tag(k.C2S, k.SID, 1, "/a/C", nil) == base ||
		Tag(k.C2S, [SIDSize]byte{}, 1, "/a/B", nil) == base || Tag(k.S2C, k.SID, 1, "/a/B", nil) == base ||
		Tag(k.C2S, k.SID, 1, "/a/B", body[:]) == base {
		t.Error("tag does not depend on every input")
	}
}
