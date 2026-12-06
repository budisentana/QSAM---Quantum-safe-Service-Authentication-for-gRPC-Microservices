package bench

import (
	"bytes"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/budisentana/qsam/qsam/credential"
)

// TestQSAM5SameCodePath checks that the QSAM5 systems differ only in the
// issuer: each variant is QSAM-nocache with Issuer set, the credentials
// carry the same service_id, kem_alg and ek (only issuer_id, sig_alg and
// sig change), the same handshake completes with every issuer, and a
// client that trusts one issuer is rejected by a server enrolled with
// another (so the issuer under test is really the one used).
func TestQSAM5SameCodePath(t *testing.T) {
	fx, err := NewFixture()
	if err != nil {
		t.Fatal(err)
	}
	var ref QSAMVariant
	var issuerVariants []QSAMVariant
	for _, v := range DefaultVariants() {
		switch {
		case v.Name == "QSAM-nocache":
			ref = v
		case v.Issuer != "":
			issuerVariants = append(issuerVariants, v)
		}
	}
	if len(issuerVariants) != len(credential.SigAlgs) {
		t.Fatalf("%d QSAM5 variants, want one per issuer (%d)", len(issuerVariants), len(credential.SigAlgs))
	}

	systems := map[string]System{}
	for _, s := range fx.Systems(issuerVariants) {
		systems[s.Name] = s
	}
	for _, v := range issuerVariants {
		t.Run(v.Issuer, func(t *testing.T) {
			same := v
			same.Name, same.Issuer = ref.Name, ""
			if same != ref {
				t.Fatalf("%s differs from %s in more than the issuer: %+v", v.Name, ref.Name, v)
			}
			set := fx.issuers[v.Issuer]
			for _, p := range [][2]*credential.Credential{{set.idA.Credential, fx.idA.Credential}, {set.idB.Credential, fx.idB.Credential}} {
				c, d := p[0], p[1]
				if c.SigAlg != v.Issuer || c.ServiceID != d.ServiceID || c.KEMAlg != d.KEMAlg || !bytes.Equal(c.EK, d.EK) {
					t.Fatalf("credential %s: sig_alg %s, or fields other than the issuer's differ", c.ServiceID, c.SigAlg)
				}
			}
			srv, err := Start(systems[v.Name])
			if err != nil {
				t.Fatal(err)
			}
			defer srv.Stop()
			if _, _, err := Setup(systems[v.Name], srv.Addr, 2, 0, nil); err != nil {
				t.Fatal(err)
			}
			// Client of another issuer against this server: must fail.
			other := issuerVariants[0]
			if other.Issuer == v.Issuer {
				other = issuerVariants[1]
			}
			if _, _, err := Setup(systems[other.Name], srv.Addr, 1, 0, nil); err == nil {
				t.Fatalf("client trusting %s accepted by a server enrolled with %s", other.Issuer, v.Issuer)
			}
		})
	}
}

// TestHandshakeIssuerAgnostic checks that the QSAM handshake and
// interceptor packages name no issuer algorithm: they import no signature
// package and use no credential.SigAlg* constant, so they run the same
// code whatever the issuer.
func TestHandshakeIssuerAgnostic(t *testing.T) {
	banned := []string{"crypto/mldsa", "crypto/ed25519", "crypto/ecdsa", "crypto/rsa"}
	for _, dir := range []string{"../../qsam/handshake", "../../qsam/interceptor"} {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil || len(files) == 0 {
			t.Fatalf("%s: no Go files (%v)", dir, err)
		}
		for _, path := range files {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			f, err := parser.ParseFile(token.NewFileSet(), path, src, parser.ImportsOnly)
			if err != nil {
				t.Fatal(err)
			}
			for _, imp := range f.Imports {
				p, _ := strconv.Unquote(imp.Path.Value)
				for _, b := range banned {
					if p == b {
						t.Errorf("%s imports %s", path, p)
					}
				}
			}
			if bytes.Contains(src, []byte("credential.SigAlg")) {
				t.Errorf("%s refers to a credential.SigAlg constant", path)
			}
		}
	}
}
