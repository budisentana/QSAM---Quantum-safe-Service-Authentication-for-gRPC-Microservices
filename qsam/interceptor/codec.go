package interceptor

import (
	"crypto/sha256"
	"sync"
	"sync/atomic"

	"google.golang.org/grpc/encoding"
	_ "google.golang.org/grpc/encoding/proto" // registers the "proto" codec
	"google.golang.org/grpc/mem"
)

// bodyCodec wraps the proto codec for body-binding mode (Section 5.2). It
// gives the interceptors H(bytes) of the exact bytes on the wire, without
// encoding any message twice:
//
//   - Outgoing: the interceptor encodes the message itself, hashes the
//     bytes and passes them on as *encoded; Marshal sends them unchanged.
//   - Incoming: Unmarshal hashes the received bytes and records the hash
//     under the message pointer; the interceptor (or stream wrapper) takes
//     it out again with take.
type bodyCodec struct {
	base       encoding.CodecV2
	hashOnRecv bool
	hashes     sync.Map // message pointer -> [32]byte
}

// pending counts recorded hashes not yet taken, across all codecs; tests
// use it to check that nothing is left behind.
var pending atomic.Int64

// encoded is a message already in wire form.
type encoded struct{ data []byte }

func newBodyCodec(hashOnRecv bool) *bodyCodec {
	return &bodyCodec{base: encoding.GetCodecV2("proto"), hashOnRecv: hashOnRecv}
}

func (c *bodyCodec) Name() string { return c.base.Name() }

func (c *bodyCodec) Marshal(v any) (mem.BufferSlice, error) {
	if e, ok := v.(*encoded); ok {
		return mem.BufferSlice{mem.SliceBuffer(e.data)}, nil
	}
	return c.base.Marshal(v)
}

func (c *bodyCodec) Unmarshal(data mem.BufferSlice, v any) error {
	if c.hashOnRecv {
		h := sha256.New()
		for _, b := range data {
			h.Write(b.ReadOnlyData())
		}
		var sum [sha256.Size]byte
		h.Sum(sum[:0])
		if _, loaded := c.hashes.Swap(v, sum); !loaded {
			pending.Add(1)
		}
	}
	return c.base.Unmarshal(data, v)
}

// take returns and forgets the hash recorded for message v.
func (c *bodyCodec) take(v any) ([]byte, bool) {
	if c == nil {
		return nil, false
	}
	h, ok := c.hashes.LoadAndDelete(v)
	if !ok {
		return nil, false
	}
	pending.Add(-1)
	sum := h.([sha256.Size]byte)
	return sum[:], true
}

// encode encodes v with the base codec and returns it as *encoded together
// with H(bytes).
func (c *bodyCodec) encode(v any) (*encoded, []byte, error) {
	bs, err := c.base.Marshal(v)
	if err != nil {
		return nil, nil, err
	}
	data := bs.Materialize()
	bs.Free()
	sum := sha256.Sum256(data)
	return &encoded{data: data}, sum[:], nil
}
