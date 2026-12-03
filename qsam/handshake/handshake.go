// Package handshake implements QSAM channel setup (protocol spec,
// Section 4): the qsam.v1.Handshake/Establish RPC, the
// qsam.v1.Credentials/Get RPC (Section 5.4), the key schedule, per-
// connection server session state (Section 4.3) and client-side rekeying
// (Section 6).
//
// Package interceptor attaches and checks the per-RPC tags that use the
// keys established here.
package handshake

import (
	"bytes"
	"crypto/mlkem"
	"errors"
	"fmt"
	"time"

	"github.com/budisentana/qsam/qsam/credential"
	"github.com/budisentana/qsam/qsam/qsampb"
)

// Identity is a service's own QSAM credential and the matching ML-KEM
// decapsulation key.
type Identity struct {
	Credential       *credential.Credential
	DecapsulationKey *mlkem.DecapsulationKey768
}

func (id Identity) check() error {
	if id.Credential == nil || id.DecapsulationKey == nil {
		return errors.New("qsam: identity needs a credential and a decapsulation key")
	}
	if !bytes.Equal(id.Credential.EK, id.DecapsulationKey.EncapsulationKey().Bytes()) {
		return errors.New("qsam: credential ek does not match the decapsulation key")
	}
	return nil
}

// Mode selects the optional per-RPC modes of Section 5.2. Both sides must
// use the same mode; it is configuration, not negotiated.
type Mode struct {
	// BodyBinding appends H(request_bytes) to the request tag, and
	// H(response_bytes) to the response tag when ResponseTags is also set.
	BodyBinding bool
	// ResponseTags makes the server tag OK unary responses with K_s2c.
	ResponseTags bool
}

// Methods that are exempt from tag checks (Section 7).
var exempt = map[string]bool{
	qsampb.Handshake_Establish_FullMethodName: true,
	qsampb.Credentials_Get_FullMethodName:     true,
}

// IsExempt reports whether method is a QSAM handshake or credential RPC,
// which carry no tag.
func IsExempt(method string) bool { return exempt[method] }

func nowFunc(f func() time.Time) func() time.Time {
	if f == nil {
		return time.Now
	}
	return f
}

func credentialToProto(c *credential.Credential) *qsampb.Credential {
	return &qsampb.Credential{
		Version:   uint32(c.Version),
		ServiceId: c.ServiceID,
		KemAlg:    c.KEMAlg,
		Ek:        c.EK,
		NotBefore: c.NotBefore,
		NotAfter:  c.NotAfter,
		IssuerId:  c.IssuerID,
		SigAlg:    c.SigAlg,
		Sig:       c.Sig,
	}
}

func credentialFromProto(p *qsampb.Credential) (*credential.Credential, error) {
	if p == nil {
		return nil, errors.New("qsam: missing credential")
	}
	if p.GetVersion() > 0xff {
		return nil, fmt.Errorf("qsam: credential version %d out of range", p.GetVersion())
	}
	return &credential.Credential{
		Version:   uint8(p.GetVersion()),
		ServiceID: p.GetServiceId(),
		KEMAlg:    p.GetKemAlg(),
		EK:        p.GetEk(),
		NotBefore: p.GetNotBefore(),
		NotAfter:  p.GetNotAfter(),
		IssuerID:  p.GetIssuerId(),
		SigAlg:    p.GetSigAlg(),
		Sig:       p.GetSig(),
	}, nil
}
