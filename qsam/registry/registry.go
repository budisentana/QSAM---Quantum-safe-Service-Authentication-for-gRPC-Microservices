// Package registry looks up peers' QSAM credentials before connecting
// (protocol spec, Sections 1 and 5.4). Sources can be a service registry,
// a mounted config file, or the peer's qsam.v1.Credentials/Get RPC.
//
// Phase 0: interface only.
package registry

import (
	"context"
	"errors"

	"github.com/budisentana/qsam/qsam/credential"
)

// ErrNotFound means the registry holds no credential for the service.
var ErrNotFound = errors.New("qsam/registry: credential not found")

// Registry returns the credential published for serviceID. Callers must
// still verify it with credential.Verify before use.
type Registry interface {
	Lookup(ctx context.Context, serviceID string) (*credential.Credential, error)
}
