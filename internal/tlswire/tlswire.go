// Package tlswire inspects a recorded TLS 1.3 handshake independently of
// crypto/tls's API. It reads the plaintext ClientHello and ServerHello,
// decrypts the encrypted handshake flight with secrets from an NSS key log
// (as Wireshark does), and reports what was actually sent on the wire:
// the key exchange group, the key share sizes, and the SignatureScheme and
// signature length in each CertificateVerify.
//
// It exists to give test evidence that a configuration really negotiates
// X25519MLKEM768 and ML-DSA-65, since crypto/tls does not expose the
// negotiated signature scheme. It is for tests and diagnostics only.
package tlswire

import (
	"bufio"
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"net"
	"strings"
	"sync"
)

// Recorder wraps a client-side net.Conn and records the bytes in each
// direction.
type Recorder struct {
	net.Conn
	mu     sync.Mutex
	toPeer bytes.Buffer // client -> server
	toUs   bytes.Buffer // server -> client
}

// Record wraps c.
func Record(c net.Conn) *Recorder { return &Recorder{Conn: c} }

func (r *Recorder) Read(p []byte) (int, error) {
	n, err := r.Conn.Read(p)
	r.mu.Lock()
	r.toUs.Write(p[:n])
	r.mu.Unlock()
	return n, err
}

func (r *Recorder) Write(p []byte) (int, error) {
	n, err := r.Conn.Write(p)
	r.mu.Lock()
	r.toPeer.Write(p[:n])
	r.mu.Unlock()
	return n, err
}

// Bytes returns copies of the client->server and server->client streams.
func (r *Recorder) Bytes() (clientToServer, serverToClient []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return bytes.Clone(r.toPeer.Bytes()), bytes.Clone(r.toUs.Bytes())
}

// KeyLog collects an NSS key log; use it as tls.Config.KeyLogWriter on the
// client.
type KeyLog struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (k *KeyLog) Write(p []byte) (int, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.buf.Write(p)
}

func (k *KeyLog) secret(label string) ([]byte, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	sc := bufio.NewScanner(bytes.NewReader(k.buf.Bytes()))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 3 && f[0] == label {
			return hex.DecodeString(f[2])
		}
	}
	return nil, fmt.Errorf("tlswire: %s not in key log", label)
}

// CertVerify describes one CertificateVerify message.
type CertVerify struct {
	Scheme       tls.SignatureScheme
	SignatureLen int
}

// Handshake is what was observed on the wire.
type Handshake struct {
	CipherSuite       uint16
	HelloRetryRequest bool

	ClientSupportedGroups []tls.CurveID
	ClientKeyShares       map[tls.CurveID]int // group -> key share length
	ClientSigAlgs         []tls.SignatureScheme

	ServerGroup        tls.CurveID
	ServerKeyShareLen  int
	ServerLeaf         *x509.Certificate
	ServerCertVerify   *CertVerify
	CertificateRequest bool
	CertRequestSigAlgs []tls.SignatureScheme
	ClientLeaf         *x509.Certificate // nil if the client sent no certificate
	ClientCertVerify   *CertVerify       // nil if the client did not sign
	ServerFinishedSeen bool
	ClientFinishedSeen bool
}

// Handshake message types (RFC 8446, Section 4).
const (
	typeClientHello         = 1
	typeServerHello         = 2
	typeEncryptedExtensions = 8
	typeCertificate         = 11
	typeCertificateRequest  = 13
	typeCertificateVerify   = 15
	typeFinished            = 20
)

// Extension types.
const (
	extSupportedGroups = 10
	extSigAlgs         = 13
	extKeyShare        = 51
)

// helloRetryRandom is the special ServerHello.random that marks a
// HelloRetryRequest (RFC 8446, Section 4.1.3).
var helloRetryRandom = []byte{
	0xcf, 0x21, 0xad, 0x74, 0xe5, 0x9a, 0x61, 0x11, 0xbe, 0x1d, 0x8c, 0x02, 0x1e, 0x65, 0xb8, 0x91,
	0xc2, 0xa2, 0x11, 0x16, 0x7a, 0xbb, 0x8c, 0x5e, 0x07, 0x9e, 0x09, 0xe2, 0xc8, 0xa8, 0x33, 0x9c,
}

// Analyze parses a recorded handshake. keyLog must contain the client's
// CLIENT_ and SERVER_HANDSHAKE_TRAFFIC_SECRET lines.
func Analyze(clientToServer, serverToClient []byte, keyLog *KeyLog) (*Handshake, error) {
	h := &Handshake{ClientKeyShares: map[tls.CurveID]int{}}

	// Server -> client: plaintext ServerHello, then the encrypted flight.
	sPlain, sEnc, err := splitRecords(serverToClient)
	if err != nil {
		return nil, err
	}
	for _, m := range sPlain {
		if m.typ == typeServerHello {
			if err := h.parseServerHello(m.body); err != nil {
				return nil, err
			}
		}
	}
	if h.CipherSuite == 0 {
		return nil, errors.New("tlswire: no ServerHello")
	}

	// Client -> server: plaintext ClientHello, then the encrypted flight.
	cPlain, cEnc, err := splitRecords(clientToServer)
	if err != nil {
		return nil, err
	}
	for _, m := range cPlain {
		if m.typ == typeClientHello {
			if err := h.parseClientHello(m.body); err != nil {
				return nil, err
			}
		}
	}

	sSecret, err := keyLog.secret("SERVER_HANDSHAKE_TRAFFIC_SECRET")
	if err != nil {
		return nil, err
	}
	cSecret, err := keyLog.secret("CLIENT_HANDSHAKE_TRAFFIC_SECRET")
	if err != nil {
		return nil, err
	}
	sMsgs, err := decryptFlight(h.CipherSuite, sSecret, sEnc)
	if err != nil {
		return nil, fmt.Errorf("server flight: %w", err)
	}
	cMsgs, err := decryptFlight(h.CipherSuite, cSecret, cEnc)
	if err != nil {
		return nil, fmt.Errorf("client flight: %w", err)
	}

	for _, m := range sMsgs {
		switch m.typ {
		case typeCertificateRequest:
			h.CertificateRequest = true
			if h.CertRequestSigAlgs, err = parseCertRequest(m.body); err != nil {
				return nil, err
			}
		case typeCertificate:
			if h.ServerLeaf, err = parseLeaf(m.body); err != nil {
				return nil, err
			}
		case typeCertificateVerify:
			if h.ServerCertVerify, err = parseCertVerify(m.body); err != nil {
				return nil, err
			}
		case typeFinished:
			h.ServerFinishedSeen = true
		}
	}
	for _, m := range cMsgs {
		switch m.typ {
		case typeCertificate:
			if h.ClientLeaf, err = parseLeaf(m.body); err != nil {
				return nil, err
			}
		case typeCertificateVerify:
			if h.ClientCertVerify, err = parseCertVerify(m.body); err != nil {
				return nil, err
			}
		case typeFinished:
			h.ClientFinishedSeen = true
		}
	}
	return h, nil
}

type message struct {
	typ  byte
	body []byte
}

// splitRecords separates plaintext handshake messages from the encrypted
// records that follow (TLS 1.3 wraps them as application_data).
func splitRecords(stream []byte) (plain []message, enc [][]byte, err error) {
	var plainBuf []byte
	for len(stream) > 0 {
		if len(stream) < 5 {
			return nil, nil, errors.New("tlswire: truncated record header")
		}
		typ := stream[0]
		n := int(binary.BigEndian.Uint16(stream[3:5]))
		if len(stream) < 5+n {
			return nil, nil, errors.New("tlswire: truncated record")
		}
		rec := stream[:5+n]
		stream = stream[5+n:]
		switch typ {
		case 22: // handshake, plaintext
			plainBuf = append(plainBuf, rec[5:]...)
		case 23: // application_data: encrypted handshake or later traffic
			enc = append(enc, rec)
		case 20: // change_cipher_spec (compatibility mode), ignore
		default:
			return nil, nil, fmt.Errorf("tlswire: unexpected record type %d", typ)
		}
	}
	plain, err = splitMessages(plainBuf)
	return plain, enc, err
}

func splitMessages(b []byte) ([]message, error) {
	var out []message
	for len(b) > 0 {
		if len(b) < 4 {
			return nil, errors.New("tlswire: truncated handshake header")
		}
		n := int(b[1])<<16 | int(b[2])<<8 | int(b[3])
		if len(b) < 4+n {
			return nil, errors.New("tlswire: truncated handshake message")
		}
		out = append(out, message{typ: b[0], body: b[4 : 4+n]})
		b = b[4+n:]
	}
	return out, nil
}

// decryptFlight decrypts records with the given handshake traffic secret
// until it has seen Finished. Later records use other keys and are skipped.
func decryptFlight(suite uint16, secret []byte, records [][]byte) ([]message, error) {
	var newHash func() hash.Hash
	var keyLen int
	switch suite {
	case tls.TLS_AES_128_GCM_SHA256:
		newHash, keyLen = sha256.New, 16
	case tls.TLS_AES_256_GCM_SHA384:
		newHash, keyLen = sha512.New384, 32
	default:
		return nil, fmt.Errorf("tlswire: cipher suite %s not supported", tls.CipherSuiteName(suite))
	}
	key, err := expandLabel(newHash, secret, "key", keyLen)
	if err != nil {
		return nil, err
	}
	iv, err := expandLabel(newHash, secret, "iv", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	var hs []byte
	for seq, rec := range records {
		nonce := bytes.Clone(iv)
		var s [8]byte
		binary.BigEndian.PutUint64(s[:], uint64(seq))
		for i := range s {
			nonce[4+i] ^= s[i]
		}
		pt, err := aead.Open(nil, nonce, rec[5:], rec[:5])
		if err != nil {
			return nil, fmt.Errorf("record %d: %w", seq, err)
		}
		// TLSInnerPlaintext: content || type || zero padding.
		i := len(pt) - 1
		for i >= 0 && pt[i] == 0 {
			i--
		}
		if i < 0 {
			return nil, errors.New("tlswire: empty inner plaintext")
		}
		if pt[i] != 22 {
			return nil, fmt.Errorf("tlswire: inner type %d before Finished", pt[i])
		}
		hs = append(hs, pt[:i]...)
		msgs, err := splitMessages(hs)
		if err == nil && len(msgs) > 0 && msgs[len(msgs)-1].typ == typeFinished {
			return msgs, nil
		}
	}
	return nil, errors.New("tlswire: Finished not found")
}

// expandLabel is HKDF-Expand-Label from RFC 8446, Section 7.1, with an
// empty context.
func expandLabel(h func() hash.Hash, secret []byte, label string, n int) ([]byte, error) {
	full := "tls13 " + label
	info := []byte{byte(n >> 8), byte(n), byte(len(full))}
	info = append(info, full...)
	info = append(info, 0)
	return hkdf.Expand(h, secret, string(info), n)
}

func (h *Handshake) parseClientHello(b []byte) error {
	r := &rd{b: b}
	r.skip(2 + 32)
	r.vec(1) // session_id
	r.vec(2) // cipher_suites
	r.vec(1) // compression
	for e := &(rd{b: r.vec(2)}); !e.done(); {
		typ, data := e.u16(), e.vec(2)
		d := &rd{b: data}
		switch typ {
		case extSupportedGroups:
			for l := &(rd{b: d.vec(2)}); !l.done(); {
				h.ClientSupportedGroups = append(h.ClientSupportedGroups, tls.CurveID(l.u16()))
			}
		case extKeyShare:
			for l := &(rd{b: d.vec(2)}); !l.done(); {
				g := tls.CurveID(l.u16())
				h.ClientKeyShares[g] = len(l.vec(2))
			}
		case extSigAlgs:
			h.ClientSigAlgs = parseSchemes(d)
		}
		if e.err {
			break
		}
	}
	if r.err {
		return errors.New("tlswire: malformed ClientHello")
	}
	return nil
}

func (h *Handshake) parseServerHello(b []byte) error {
	r := &rd{b: b}
	r.skip(2)
	random := r.take(32)
	r.vec(1)
	suite := r.u16()
	r.skip(1)
	if bytes.Equal(random, helloRetryRandom) {
		h.HelloRetryRequest = true
		return nil // the real ServerHello follows
	}
	h.CipherSuite = suite
	for e := &(rd{b: r.vec(2)}); !e.done(); {
		typ, data := e.u16(), e.vec(2)
		if typ == extKeyShare {
			d := &rd{b: data}
			h.ServerGroup = tls.CurveID(d.u16())
			h.ServerKeyShareLen = len(d.vec(2))
		}
		if e.err {
			break
		}
	}
	if r.err {
		return errors.New("tlswire: malformed ServerHello")
	}
	return nil
}

func parseCertRequest(b []byte) ([]tls.SignatureScheme, error) {
	r := &rd{b: b}
	r.vec(1) // certificate_request_context
	var algs []tls.SignatureScheme
	for e := &(rd{b: r.vec(2)}); !e.done(); {
		typ, data := e.u16(), e.vec(2)
		if typ == extSigAlgs {
			algs = parseSchemes(&rd{b: data})
		}
		if e.err {
			break
		}
	}
	if r.err {
		return nil, errors.New("tlswire: malformed CertificateRequest")
	}
	return algs, nil
}

// parseLeaf returns the first certificate of a Certificate message, or nil
// for an empty list.
func parseLeaf(b []byte) (*x509.Certificate, error) {
	r := &rd{b: b}
	r.vec(1) // certificate_request_context
	list := &rd{b: r.vec(3)}
	if r.err {
		return nil, errors.New("tlswire: malformed Certificate")
	}
	if list.done() {
		return nil, nil
	}
	der := list.vec(3)
	if list.err {
		return nil, errors.New("tlswire: malformed Certificate entry")
	}
	return x509.ParseCertificate(der)
}

func parseCertVerify(b []byte) (*CertVerify, error) {
	r := &rd{b: b}
	cv := &CertVerify{Scheme: tls.SignatureScheme(r.u16())}
	cv.SignatureLen = len(r.vec(2))
	if r.err || !r.done() {
		return nil, errors.New("tlswire: malformed CertificateVerify")
	}
	return cv, nil
}

func parseSchemes(d *rd) []tls.SignatureScheme {
	var out []tls.SignatureScheme
	for l := &(rd{b: d.vec(2)}); !l.done(); {
		out = append(out, tls.SignatureScheme(l.u16()))
	}
	return out
}

// rd is a bounds-checked reader; after an error, reads return zero values
// and done() reports true.
type rd struct {
	b   []byte
	err bool
}

func (r *rd) done() bool { return r.err || len(r.b) == 0 }

func (r *rd) take(n int) []byte {
	if r.err || n > len(r.b) {
		r.err = true
		return nil
	}
	out := r.b[:n]
	r.b = r.b[n:]
	return out
}

func (r *rd) skip(n int) { r.take(n) }

func (r *rd) u16() uint16 {
	b := r.take(2)
	if b == nil {
		return 0
	}
	return binary.BigEndian.Uint16(b)
}

func (r *rd) vec(lenBytes int) []byte {
	b := r.take(lenBytes)
	if b == nil {
		return nil
	}
	n := 0
	for _, x := range b {
		n = n<<8 | int(x)
	}
	return r.take(n)
}
