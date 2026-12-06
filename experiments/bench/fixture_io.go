package bench

import (
	"crypto/ecdsa"
	"crypto/mldsa"
	"crypto/mlkem"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/budisentana/qsam/baselines/b0"
	"github.com/budisentana/qsam/baselines/bearer"
	"github.com/budisentana/qsam/internal/pqpki"
	"github.com/budisentana/qsam/qsam/credential"
	"github.com/budisentana/qsam/qsam/handshake"
)

// fixtureFile is the on-disk form of a Fixture, so that a client and a
// server in separate processes use the same keys, certificates and
// credentials. Byte fields are base64 in JSON. It contains private keys:
// it is test material, valid for 30 days.
type fixtureFile struct {
	Format  int    `json:"format"`
	Created string `json:"created"`

	PQCA        []byte `json:"pq_ca_cert"`
	PQServer    []byte `json:"pq_server_cert"`
	PQServerKey []byte `json:"pq_server_key_seed"`
	PQClient    []byte `json:"pq_client_cert"`
	PQClientKey []byte `json:"pq_client_key_seed"`

	ECCA        []byte `json:"ec_ca_cert"`
	ECServer    []byte `json:"ec_server_cert"`
	ECServerKey []byte `json:"ec_server_key_pkcs8"`
	ECClient    []byte `json:"ec_client_cert"`
	ECClientKey []byte `json:"ec_client_key_pkcs8"`

	IssuerID  string `json:"qsam_issuer_id"`
	IssuerPub []byte `json:"qsam_issuer_public_key"`
	CredA     []byte `json:"qsam_cred_a"`
	DKA       []byte `json:"qsam_dk_a_seed"`
	CredB     []byte `json:"qsam_cred_b"`
	DKB       []byte `json:"qsam_dk_b_seed"`

	TokenES256Key    []byte `json:"token_es256_key_pkcs8"`
	TokenMLDSA65Seed []byte `json:"token_mldsa65_seed"`

	// QSAM5 issuers. Their credentials carry the ML-KEM keys of
	// qsam_cred_a and qsam_cred_b (same seeds). Absent in fixtures
	// written before QSAM5; the QSAM5 systems are then left out.
	Issuers []issuerFile `json:"qsam5_issuers,omitempty"`
}

type issuerFile struct {
	SigAlg    string `json:"sig_alg"`
	IssuerID  string `json:"issuer_id"`
	PublicKey []byte `json:"public_key"`
	CredA     []byte `json:"cred_a"`
	CredB     []byte `json:"cred_b"`
}

// Save writes the fixture to path (mode 0600).
func (f *Fixture) Save(path string) error {
	pqKey := func(c tls.Certificate) ([]byte, error) {
		k, ok := c.PrivateKey.(*mldsa.PrivateKey)
		if !ok {
			return nil, errors.New("bench: not an ML-DSA key")
		}
		return k.Bytes(), nil
	}
	ff := fixtureFile{Format: 1, Created: time.Now().UTC().Format(time.RFC3339)}
	var err error
	ff.PQCA, ff.PQServer, ff.PQClient = f.pqCA.Cert.Raw, f.pqServer.Certificate[0], f.pqClient.Certificate[0]
	if ff.PQServerKey, err = pqKey(f.pqServer); err != nil {
		return err
	}
	if ff.PQClientKey, err = pqKey(f.pqClient); err != nil {
		return err
	}
	ff.ECCA, ff.ECServer, ff.ECClient = f.ecCA.Cert.Raw, f.ecServer.Certificate[0], f.ecClient.Certificate[0]
	if ff.ECServerKey, err = x509.MarshalPKCS8PrivateKey(f.ecServer.PrivateKey); err != nil {
		return err
	}
	if ff.ECClientKey, err = x509.MarshalPKCS8PrivateKey(f.ecClient.PrivateKey); err != nil {
		return err
	}
	for id, key := range f.trust {
		ff.IssuerID = id
		ff.IssuerPub = key.(*credential.MLDSA65Key).Bytes()
	}
	if ff.CredA, err = f.idA.Credential.Marshal(); err != nil {
		return err
	}
	if ff.CredB, err = f.idB.Credential.Marshal(); err != nil {
		return err
	}
	ff.DKA, ff.DKB = f.idA.DecapsulationKey.Bytes(), f.idB.DecapsulationKey.Bytes()
	for _, alg := range credential.SigAlgs {
		set := f.issuers[alg]
		if set == nil {
			continue
		}
		e := issuerFile{SigAlg: alg, IssuerID: set.idA.Credential.IssuerID, PublicKey: set.key.Bytes()}
		if e.CredA, err = set.idA.Credential.Marshal(); err != nil {
			return err
		}
		if e.CredB, err = set.idB.Credential.Marshal(); err != nil {
			return err
		}
		ff.Issuers = append(ff.Issuers, e)
	}
	es, ok := f.esSrc.Issuer.Signer.(bearer.ES256)
	if !ok {
		return errors.New("bench: unexpected ES256 signer")
	}
	if ff.TokenES256Key, err = x509.MarshalPKCS8PrivateKey(es.Key); err != nil {
		return err
	}
	ml, ok := f.mlSrc.Issuer.Signer.(bearer.MLDSA65)
	if !ok {
		return errors.New("bench: unexpected ML-DSA-65 signer")
	}
	ff.TokenMLDSA65Seed = ml.Key.Bytes()

	b, err := json.MarshalIndent(ff, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o600)
}

// LoadFixture reads a fixture written by Save.
func LoadFixture(path string) (*Fixture, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var ff fixtureFile
	if err := json.Unmarshal(raw, &ff); err != nil {
		return nil, err
	}
	if ff.Format != 1 {
		return nil, fmt.Errorf("bench: fixture format %d not supported", ff.Format)
	}
	f := &Fixture{}

	pqCA, err := x509.ParseCertificate(ff.PQCA)
	if err != nil {
		return nil, err
	}
	f.pqCA = &pqpki.CA{Cert: pqCA}
	if f.pqServer, err = pqCert(ff.PQServer, ff.PQServerKey); err != nil {
		return nil, err
	}
	if f.pqClient, err = pqCert(ff.PQClient, ff.PQClientKey); err != nil {
		return nil, err
	}
	ecCA, err := x509.ParseCertificate(ff.ECCA)
	if err != nil {
		return nil, err
	}
	f.ecCA = &b0.CA{Cert: ecCA}
	if f.ecServer, err = ecCert(ff.ECServer, ff.ECServerKey); err != nil {
		return nil, err
	}
	if f.ecClient, err = ecCert(ff.ECClient, ff.ECClientKey); err != nil {
		return nil, err
	}

	ik, err := credential.ParseMLDSA65Key(ff.IssuerPub)
	if err != nil {
		return nil, err
	}
	f.trust = credential.TrustStore{ff.IssuerID: ik}
	if f.idA, err = loadIdentity(ff.CredA, ff.DKA); err != nil {
		return nil, err
	}
	if f.idB, err = loadIdentity(ff.CredB, ff.DKB); err != nil {
		return nil, err
	}
	f.issuers = map[string]*issuerSet{}
	for _, e := range ff.Issuers {
		key, err := credential.ParseIssuerKey(e.SigAlg, e.PublicKey)
		if err != nil {
			return nil, fmt.Errorf("bench: QSAM5 issuer %s: %w", e.SigAlg, err)
		}
		set := &issuerSet{key: key, trust: credential.TrustStore{e.IssuerID: key}}
		if set.idA, err = loadIdentity(e.CredA, ff.DKA); err != nil {
			return nil, err
		}
		if set.idB, err = loadIdentity(e.CredB, ff.DKB); err != nil {
			return nil, err
		}
		f.issuers[e.SigAlg] = set
	}

	esAny, err := x509.ParsePKCS8PrivateKey(ff.TokenES256Key)
	if err != nil {
		return nil, err
	}
	esKey, ok := esAny.(*ecdsa.PrivateKey)
	if !ok {
		return nil, errors.New("bench: token key is not ECDSA")
	}
	mlKey, err := mldsa.NewPrivateKey(mldsa.MLDSA65(), ff.TokenMLDSA65Seed)
	if err != nil {
		return nil, err
	}
	err = f.setTokens(
		&bearer.Issuer{ID: tokenIss, Signer: bearer.ES256{Key: esKey}, Lifetime: time.Hour},
		bearer.ES256Verifier{Key: &esKey.PublicKey},
		&bearer.Issuer{ID: tokenIss, Signer: bearer.MLDSA65{Key: mlKey}, Lifetime: time.Hour},
		bearer.MLDSA65Verifier{Key: mlKey.PublicKey()})
	return f, err
}

func pqCert(der, seed []byte) (tls.Certificate, error) {
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return tls.Certificate{}, err
	}
	key, err := mldsa.NewPrivateKey(mldsa.MLDSA65(), seed)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf,
		SupportedSignatureAlgorithms: []tls.SignatureScheme{pqpki.Scheme}}, nil
}

func ecCert(der, pkcs8 []byte) (tls.Certificate, error) {
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return tls.Certificate{}, err
	}
	key, err := x509.ParsePKCS8PrivateKey(pkcs8)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf,
		SupportedSignatureAlgorithms: []tls.SignatureScheme{b0.Scheme}}, nil
}

func loadIdentity(credEnc, seed []byte) (handshake.Identity, error) {
	c, err := credential.Unmarshal(credEnc)
	if err != nil {
		return handshake.Identity{}, err
	}
	dk, err := mlkem.NewDecapsulationKey768(seed)
	if err != nil {
		return handshake.Identity{}, err
	}
	return handshake.Identity{Credential: c, DecapsulationKey: dk}, nil
}
