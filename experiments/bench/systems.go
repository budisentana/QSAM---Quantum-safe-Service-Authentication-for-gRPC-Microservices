// Package bench runs the QSAM experiments: connection setup and per-RPC
// cost for QSAM and the baselines B0, B1 and B2 (protocol spec,
// Section 10), with client and server in one process over loopback TCP.
package bench

import (
	"context"
	"crypto/mlkem"
	"crypto/tls"
	"fmt"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	testpb "google.golang.org/grpc/interop/grpc_testing"

	"github.com/budisentana/qsam/baselines/b0"
	"github.com/budisentana/qsam/baselines/b1"
	"github.com/budisentana/qsam/baselines/b2"
	"github.com/budisentana/qsam/baselines/bearer"
	"github.com/budisentana/qsam/internal/pqpki"
	"github.com/budisentana/qsam/qsam/credential"
	"github.com/budisentana/qsam/qsam/handshake"
	"github.com/budisentana/qsam/qsam/interceptor"
)

const (
	clientID   = "orders.prod"
	serverID   = "payments.prod"
	serverName = "payments.test"
	tokenIss   = "token-issuer"
)

// Fixture holds all keys, certificates, credentials and token issuers.
// It is built once, before any measurement.
type Fixture struct {
	pqCA               *pqpki.CA
	pqServer, pqClient tls.Certificate
	ecCA               *b0.CA
	ecServer, ecClient tls.Certificate

	trust  credential.TrustStore
	idA    handshake.Identity
	idB    handshake.Identity
	esVal  *bearer.Validator
	mlVal  *bearer.Validator
	esSrc  *bearer.CachedSource
	mlSrc  *bearer.CachedSource
	issuer *credential.CA

	// issuers holds, per issuer signature algorithm (QSAM5), a trust store
	// and identities for A and B with the same ML-KEM keys as idA and idB:
	// only the issuer's signature on the credentials differs.
	issuers map[string]*issuerSet
}

type issuerSet struct {
	key      credential.PublicIssuerKey
	trust    credential.TrustStore
	idA, idB handshake.Identity
}

// fixtureValidity is how long fixture certificates and credentials stay
// valid, so one fixture file can serve a series of runs.
const fixtureValidity = 30 * 24 * time.Hour

// NewFixture creates the fixture.
func NewFixture() (*Fixture, error) {
	f := &Fixture{}
	var err error
	valid := fixtureValidity
	if f.pqCA, err = pqpki.NewCA("bench-pq-ca", valid); err != nil {
		return nil, err
	}
	if f.pqServer, err = f.pqCA.IssueServer("server", []string{serverName}, valid); err != nil {
		return nil, err
	}
	if f.pqClient, err = f.pqCA.IssueClient("client", valid); err != nil {
		return nil, err
	}
	if f.ecCA, err = b0.NewCA("bench-ec-ca", valid); err != nil {
		return nil, err
	}
	if f.ecServer, err = f.ecCA.IssueServer("server", []string{serverName}, valid); err != nil {
		return nil, err
	}
	if f.ecClient, err = f.ecCA.IssueClient("client", valid); err != nil {
		return nil, err
	}

	if f.issuer, err = credential.NewCA("bench-issuer"); err != nil {
		return nil, err
	}
	f.trust = credential.TrustStore{f.issuer.IssuerID(): f.issuer.PublicKey()}
	if f.idA, err = f.identity(clientID); err != nil {
		return nil, err
	}
	if f.idB, err = f.identity(serverID); err != nil {
		return nil, err
	}
	if err := f.newIssuerSets(); err != nil {
		return nil, err
	}

	esIss, esVer, err := b0.NewTokenIssuer(tokenIss, time.Hour)
	if err != nil {
		return nil, err
	}
	mlIss, mlVer, err := b2.NewTokenIssuer(tokenIss, time.Hour)
	if err != nil {
		return nil, err
	}
	if err := f.setTokens(esIss, esVer, mlIss, mlVer); err != nil {
		return nil, err
	}
	return f, nil
}

func (f *Fixture) setTokens(esIss *bearer.Issuer, esVer bearer.Verifier, mlIss *bearer.Issuer, mlVer bearer.Verifier) error {
	f.esVal = &bearer.Validator{Issuer: tokenIss, Audience: serverID, Verifier: esVer}
	f.mlVal = &bearer.Validator{Issuer: tokenIss, Audience: serverID, Verifier: mlVer}
	f.esSrc = &bearer.CachedSource{Issuer: esIss, Subject: clientID, Audience: serverID, RefreshBefore: time.Minute}
	f.mlSrc = &bearer.CachedSource{Issuer: mlIss, Subject: clientID, Audience: serverID, RefreshBefore: time.Minute}
	// Mint the tokens now, so no measurement includes minting.
	if _, err := f.esSrc.Token(); err != nil {
		return err
	}
	_, err := f.mlSrc.Token()
	return err
}

func (f *Fixture) identity(id string) (handshake.Identity, error) {
	dk, err := mlkem.GenerateKey768()
	if err != nil {
		return handshake.Identity{}, err
	}
	now := time.Now()
	cred, err := f.issuer.Issue(id, dk.EncapsulationKey().Bytes(), now.Add(-time.Hour), now.Add(fixtureValidity))
	if err != nil {
		return handshake.Identity{}, err
	}
	return handshake.Identity{Credential: cred, DecapsulationKey: dk}, nil
}

// issuerID names the QSAM5 issuer for sigAlg, e.g. bench-issuer-ml-dsa-44.
func issuerID(sigAlg string) string { return "bench-issuer-" + strings.ToLower(sigAlg) }

// newIssuerSets enrols A and B, with their existing ML-KEM keys, with one
// fresh issuer per credential.SigAlgs entry.
func (f *Fixture) newIssuerSets() error {
	f.issuers = map[string]*issuerSet{}
	now := time.Now()
	for _, alg := range credential.SigAlgs {
		iss, err := credential.NewIssuer(alg, issuerID(alg), nil)
		if err != nil {
			return err
		}
		set := &issuerSet{key: iss.Key(), trust: credential.TrustStore{iss.IssuerID(): iss.Key()}}
		for _, p := range []struct {
			id  string
			src handshake.Identity
			dst *handshake.Identity
		}{{clientID, f.idA, &set.idA}, {serverID, f.idB, &set.idB}} {
			cred, err := credential.Issue(iss, p.id, p.src.Credential.EK, now.Add(-time.Hour), now.Add(fixtureValidity))
			if err != nil {
				return err
			}
			*p.dst = handshake.Identity{Credential: cred, DecapsulationKey: p.src.DecapsulationKey}
		}
		f.issuers[alg] = set
	}
	return nil
}

// System is one configuration under test.
type System struct {
	Name        string
	Description string
	// ServerOptions returns the server options (transport credentials and
	// interceptors); register is called on the new server.
	ServerOptions func() ([]grpc.ServerOption, func(*grpc.Server), error)
	// DialOptions returns the options for one new client connection.
	DialOptions func() ([]grpc.DialOption, error)
}

// QSAMVariant describes a QSAM configuration.
type QSAMVariant struct {
	Name     string
	Mode     handshake.Mode
	MaxCalls uint64 // 0: default N_max
	Fetch    bool   // no registry: fetch cred_B with Credentials/Get
	NoCache  bool   // server credential cache off
	// Issuer, if set, is the issuer signature algorithm of both
	// credentials and of the trust store (QSAM5); empty means the default
	// ML-DSA-65 issuer. Nothing else in the system changes with it.
	Issuer string
}

// Systems returns B0, B1, B2, B3 and the given QSAM variants.
func (f *Fixture) Systems(variants []QSAMVariant) []System {
	pqSrvTLS := func() grpc.ServerOption {
		return grpc.Creds(credentials.NewTLS(b1.ServerTLSConfig(f.pqServer, f.pqCA.Pool())))
	}
	pqCliTLS := func() grpc.DialOption {
		return grpc.WithTransportCredentials(credentials.NewTLS(b1.ClientTLSConfig(f.pqClient, f.pqCA.Pool(), serverName)))
	}
	none := func(*grpc.Server) {}
	sys := []System{
		{
			Name:        "B0",
			Description: "TLS 1.3 X25519, ECDSA P-256 mTLS, ES256 JWT",
			ServerOptions: func() ([]grpc.ServerOption, func(*grpc.Server), error) {
				return append([]grpc.ServerOption{grpc.Creds(credentials.NewTLS(b0.ServerTLSConfig(f.ecServer, f.ecCA.Pool())))},
					b0.ServerOptions(f.esVal)...), none, nil
			},
			DialOptions: func() ([]grpc.DialOption, error) {
				return append([]grpc.DialOption{grpc.WithTransportCredentials(credentials.NewTLS(
					b0.ClientTLSConfig(f.ecClient, f.ecCA.Pool(), serverName)))}, b0.DialOptions(f.esSrc)...), nil
			},
		},
		{
			Name:        "B1",
			Description: "TLS 1.3 X25519MLKEM768, ML-DSA-65 mTLS, no per-RPC credential",
			ServerOptions: func() ([]grpc.ServerOption, func(*grpc.Server), error) {
				return []grpc.ServerOption{pqSrvTLS()}, none, nil
			},
			DialOptions: func() ([]grpc.DialOption, error) { return []grpc.DialOption{pqCliTLS()}, nil },
		},
		{
			Name:        "B2",
			Description: "TLS 1.3 X25519MLKEM768, ML-DSA-65 mTLS, ML-DSA-65 JWT",
			ServerOptions: func() ([]grpc.ServerOption, func(*grpc.Server), error) {
				return append([]grpc.ServerOption{pqSrvTLS()}, b2.ServerOptions(f.mlVal)...), none, nil
			},
			DialOptions: func() ([]grpc.DialOption, error) {
				return append([]grpc.DialOption{pqCliTLS()}, b2.DialOptions(f.mlSrc)...), nil
			},
		},
		{
			// B3 (added for QSAM7): B2 with a server cache of verified
			// tokens, so the reused token's signature is checked once.
			Name:        "B3",
			Description: "TLS 1.3 X25519MLKEM768, ML-DSA-65 mTLS, ML-DSA-65 JWT, server caches verified tokens",
			ServerOptions: func() ([]grpc.ServerOption, func(*grpc.Server), error) {
				v := bearer.NewCachingValidator(f.mlVal, 0)
				return append([]grpc.ServerOption{pqSrvTLS()}, bearer.ServerOptions(v)...), none, nil
			},
			DialOptions: func() ([]grpc.DialOption, error) {
				return append([]grpc.DialOption{pqCliTLS()}, b2.DialOptions(f.mlSrc)...), nil
			},
		},
	}
	for _, v := range variants {
		if v.Issuer != "" && f.issuers[v.Issuer] == nil {
			continue // fixture written before QSAM5: no credentials for it
		}
		sys = append(sys, f.qsamSystem(v))
	}
	return sys
}

func (f *Fixture) qsamSystem(v QSAMVariant) System {
	desc := fmt.Sprintf("TLS 1.3 X25519MLKEM768 server-only (ML-DSA-65 cert), QSAM body=%v resp=%v", v.Mode.BodyBinding, v.Mode.ResponseTags)
	if v.MaxCalls != 0 {
		desc += fmt.Sprintf(" N_max=%d", v.MaxCalls)
	}
	if v.NoCache {
		desc += ", server credential cache off"
	}
	idA, idB, trust := f.idA, f.idB, f.trust
	if v.Issuer != "" {
		set := f.issuers[v.Issuer]
		idA, idB, trust = set.idA, set.idB, set.trust
		desc += ", issuer " + v.Issuer
	}
	if v.Fetch {
		desc += ", cred_B fetched"
	} else {
		desc += ", cred_B from registry"
	}
	return System{
		Name:        v.Name,
		Description: desc,
		ServerOptions: func() ([]grpc.ServerOption, func(*grpc.Server), error) {
			hs, err := handshake.NewServer(handshake.ServerConfig{Identity: idB, Trust: trust, Mode: v.Mode,
				DisableCredentialCache: v.NoCache})
			if err != nil {
				return nil, nil, err
			}
			opts := interceptor.ServerOptions(hs, credentials.NewTLS(pqpki.ServerOnlyServerConfig(f.pqServer)))
			return opts, func(gs *grpc.Server) { hs.Register(gs) }, nil
		},
		DialOptions: func() ([]grpc.DialOption, error) {
			cfg := handshake.ClientConfig{Identity: idA, Trust: trust, ServerID: serverID, Mode: v.Mode, MaxCalls: v.MaxCalls}
			if !v.Fetch {
				cfg.Registry = staticRegistry{idB.Credential}
			}
			c, err := handshake.NewClient(cfg)
			if err != nil {
				return nil, err
			}
			return interceptor.DialOptions(c, credentials.NewTLS(pqpki.ServerOnlyClientConfig(f.pqCA.Pool(), serverName))), nil
		},
	}
}

type staticRegistry struct{ cred *credential.Credential }

func (r staticRegistry) Lookup(context.Context, string) (*credential.Credential, error) {
	return r.cred, nil
}

// testServer implements UnaryCall: it returns ResponseSize zero bytes.
type testServer struct {
	testpb.UnimplementedTestServiceServer
}

func (testServer) UnaryCall(_ context.Context, req *testpb.SimpleRequest) (*testpb.SimpleResponse, error) {
	return &testpb.SimpleResponse{Payload: &testpb.Payload{Body: make([]byte, req.GetResponseSize())}}, nil
}
