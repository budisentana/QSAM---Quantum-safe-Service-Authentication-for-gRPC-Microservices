package credential

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite golden files in testdata/")

// fixedCredential has fixed field values so its tbs is a stable test vector.
// The ek is a byte pattern, not a valid ML-KEM key: tbs encoding does not
// depend on key validity.
func fixedCredential() *Credential {
	ek := make([]byte, EKSizeMLKEM768)
	for i := range ek {
		ek[i] = byte(i*7 + 3)
	}
	return &Credential{
		Version:   1,
		ServiceID: "orders.prod",
		KEMAlg:    KEMAlgMLKEM768,
		EK:        ek,
		NotBefore: 1767225600, // 2026-01-01T00:00:00Z
		NotAfter:  1798761600, // 2027-01-01T00:00:00Z
		IssuerID:  "qsam-test-ca",
		SigAlg:    SigAlgMLDSA65,
		Sig:       []byte("not part of tbs"),
	}
}

// TestTBSGolden pins the exact signed bytes. Any change to the encoding
// breaks signature compatibility with existing credentials and with other
// implementations, so it must be a deliberate spec change.
// Regenerate with: go test ./qsam/credential -run TestTBSGolden -update
func TestTBSGolden(t *testing.T) {
	tbs, err := fixedCredential().TBS()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join("testdata", "tbs_golden.hex")
	if *update {
		if err := os.WriteFile(path, []byte(hex.EncodeToString(tbs)+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden (run with -update to create): %v", err)
	}
	want, err := hex.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(tbs, want) {
		t.Fatalf("tbs differs from golden vector\n got %x\nwant %x", tbs, want)
	}
}

// TestTBSLayout rebuilds tbs field by field straight from Section 3.2.
func TestTBSLayout(t *testing.T) {
	c := fixedCredential()
	var w bytes.Buffer
	lp := func(x []byte) {
		_ = binary.Write(&w, binary.BigEndian, uint32(len(x)))
		w.Write(x)
	}
	w.WriteString("QSAM-CRED-v1")
	w.WriteByte(1)
	lp([]byte("orders.prod"))
	lp([]byte("ML-KEM-768"))
	lp(c.EK)
	_ = binary.Write(&w, binary.BigEndian, uint64(1767225600))
	_ = binary.Write(&w, binary.BigEndian, uint64(1798761600))
	lp([]byte("qsam-test-ca"))
	lp([]byte("ML-DSA-65"))

	got, err := c.TBS()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, w.Bytes()) {
		t.Fatalf("tbs layout mismatch\n got %x\nwant %x", got, w.Bytes())
	}
	if want := 12 + 1 + 4 + 11 + 4 + 10 + 4 + 1184 + 8 + 8 + 4 + 12 + 4 + 9; len(got) != want {
		t.Fatalf("tbs length = %d, want %d", len(got), want)
	}
}

func TestTBSDeterministic(t *testing.T) {
	a := fixedCredential()
	b := fixedCredential()
	b.Sig = []byte("a different signature")

	t1, _ := a.TBS()
	t2, _ := a.TBS()
	t3, _ := b.TBS()
	if !bytes.Equal(t1, t2) || !bytes.Equal(t1, t3) {
		t.Fatal("tbs is not reproducible, or depends on sig")
	}
}

func TestTBSSensitiveToEveryField(t *testing.T) {
	base, _ := fixedCredential().TBS()
	mods := map[string]func(*Credential){
		"version":    func(c *Credential) { c.Version = 2 },
		"service_id": func(c *Credential) { c.ServiceID = "orders.prod2" },
		"kem_alg":    func(c *Credential) { c.KEMAlg = "ML-KEM-1024" },
		"ek":         func(c *Credential) { c.EK[0] ^= 1 },
		"not_before": func(c *Credential) { c.NotBefore++ },
		"not_after":  func(c *Credential) { c.NotAfter++ },
		"issuer_id":  func(c *Credential) { c.IssuerID = "other" },
		"sig_alg":    func(c *Credential) { c.SigAlg = "ML-DSA-87" },
		// Moving a byte across a field boundary must change tbs (lp framing).
		"boundary": func(c *Credential) { c.ServiceID = "orders.pro"; c.KEMAlg = "dML-KEM-768" },
	}
	for name, mod := range mods {
		c := fixedCredential()
		mod(c)
		got, _ := c.TBS()
		if bytes.Equal(got, base) {
			t.Errorf("%s: tbs unchanged", name)
		}
	}
}

func TestMarshalRoundTrip(t *testing.T) {
	c := fixedCredential()
	enc, err := c.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	tbs, _ := c.TBS()
	if !bytes.HasPrefix(enc, tbs) {
		t.Fatal("encoding does not start with tbs")
	}
	got, err := Unmarshal(enc)
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != c.Version || got.ServiceID != c.ServiceID || got.KEMAlg != c.KEMAlg ||
		!bytes.Equal(got.EK, c.EK) || got.NotBefore != c.NotBefore || got.NotAfter != c.NotAfter ||
		got.IssuerID != c.IssuerID || got.SigAlg != c.SigAlg || !bytes.Equal(got.Sig, c.Sig) {
		t.Fatalf("round trip mismatch:\n got %+v\nwant %+v", got, c)
	}
	// Parsed slices must not alias the input buffer.
	enc[len(enc)-1] ^= 0xff
	if !bytes.Equal(got.Sig, c.Sig) {
		t.Fatal("Unmarshal result aliases input")
	}
}

func TestUnmarshalRejects(t *testing.T) {
	enc, _ := fixedCredential().Marshal()

	for n := 0; n < len(enc); n++ {
		if _, err := Unmarshal(enc[:n]); !errors.Is(err, ErrMalformed) {
			t.Fatalf("truncated to %d bytes: err = %v, want ErrMalformed", n, err)
		}
	}
	if _, err := Unmarshal(append(append([]byte{}, enc...), 0)); !errors.Is(err, ErrMalformed) {
		t.Errorf("trailing byte: err = %v", err)
	}
	bad := append([]byte{}, enc...)
	bad[0] = 'X'
	if _, err := Unmarshal(bad); !errors.Is(err, ErrMalformed) {
		t.Errorf("bad label: err = %v", err)
	}
	// service_id length field claims more bytes than remain.
	huge := append([]byte{}, enc...)
	binary.BigEndian.PutUint32(huge[13:17], 0xffffffff)
	if _, err := Unmarshal(huge); !errors.Is(err, ErrMalformed) {
		t.Errorf("oversized length: err = %v", err)
	}
}
