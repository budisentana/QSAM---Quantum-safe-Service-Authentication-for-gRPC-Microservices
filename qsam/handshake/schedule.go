package handshake

import (
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"hash"
)

// Sizes and labels from the protocol spec.
const (
	ExporterLabel = "EXPORTER-QSAM-v1" // Section 4.2
	ExporterSize  = 32
	NonceSize     = 32 // nonce_A, nonce_B
	SIDSize       = 16
	KeySize       = 32 // K_conf, K_c2s, K_s2c
	TagSize       = 32 // HMAC-SHA-256

	transcriptLabel = "QSAM-TH-v1"
	tagLabel        = "QSAM-RPC-v1"
)

// Keys is the output of the key schedule (Section 4.2).
type Keys struct {
	Conf [KeySize]byte
	C2S  [KeySize]byte
	S2C  [KeySize]byte
	SID  [SIDSize]byte
}

// Exporter returns x = Exp("EXPORTER-QSAM-v1", context = "", 32) for a live
// TLS 1.3 connection. It binds the channel keys to that connection.
func Exporter(cs *tls.ConnectionState) ([]byte, error) {
	if cs == nil || !cs.HandshakeComplete {
		return nil, errors.New("qsam: TLS handshake not complete")
	}
	if cs.Version != tls.VersionTLS13 {
		return nil, errors.New("qsam: TLS 1.3 required")
	}
	return cs.ExportKeyingMaterial(ExporterLabel, []byte{}, ExporterSize)
}

// TranscriptHash computes
//
//	th = H("QSAM-TH-v1" || lp(cred_A) || lp(cred_B)
//	       || lp(ct_B) || lp(ct_A) || nonce_A || nonce_B)
//
// where cred_A and cred_B are their wire encodings (tbs || lp(sig)).
// nonce_A and nonce_B must be NonceSize bytes; callers check this.
func TranscriptHash(credA, credB, ctB, ctA, nonceA, nonceB []byte) [sha256.Size]byte {
	h := sha256.New()
	h.Write([]byte(transcriptLabel))
	writeLP(h, credA)
	writeLP(h, credB)
	writeLP(h, ctB)
	writeLP(h, ctA)
	h.Write(nonceA)
	h.Write(nonceB)
	var th [sha256.Size]byte
	h.Sum(th[:0])
	return th
}

// DeriveKeys runs the key schedule:
//
//	prk    = HKDF.Extract(salt = x, ikm = ss_B || ss_A)
//	K_conf = HKDF.Expand(prk, "qsam conf" || th, 32)
//	K_c2s  = HKDF.Expand(prk, "qsam c2s"  || th, 32)
//	K_s2c  = HKDF.Expand(prk, "qsam s2c"  || th, 32)
//	sid    = HKDF.Expand(prk, "qsam sid"  || th, 16)
func DeriveKeys(x, ssB, ssA []byte, th [sha256.Size]byte) (Keys, error) {
	ikm := make([]byte, 0, len(ssB)+len(ssA))
	ikm = append(append(ikm, ssB...), ssA...)
	prk, err := hkdf.Extract(sha256.New, ikm, x)
	if err != nil {
		return Keys{}, err
	}
	var k Keys
	for _, out := range []struct {
		label string
		dst   []byte
	}{
		{"qsam conf", k.Conf[:]},
		{"qsam c2s", k.C2S[:]},
		{"qsam s2c", k.S2C[:]},
		{"qsam sid", k.SID[:]},
	} {
		b, err := hkdf.Expand(sha256.New, prk, out.label+string(th[:]), len(out.dst))
		if err != nil {
			return Keys{}, err
		}
		copy(out.dst, b)
	}
	return k, nil
}

// ConfB computes conf_B = HMAC(K_conf, "B" || th).
func ConfB(kConf [KeySize]byte, th [sha256.Size]byte) [TagSize]byte {
	m := hmac.New(sha256.New, kConf[:])
	m.Write([]byte("B"))
	m.Write(th[:])
	var out [TagSize]byte
	m.Sum(out[:0])
	return out
}

// Tag computes a per-RPC tag (Section 5.2):
//
//	tag = HMAC(key, "QSAM-RPC-v1" || sid || u64(seq) || lp(method) [|| bodyHash])
//
// key is K_c2s for requests and K_s2c for response tags. bodyHash is
// H(request_bytes) or H(response_bytes) in body-binding mode, and nil
// otherwise.
func Tag(key [KeySize]byte, sid [SIDSize]byte, seq uint64, method string, bodyHash []byte) [TagSize]byte {
	m := hmac.New(sha256.New, key[:])
	m.Write([]byte(tagLabel))
	m.Write(sid[:])
	var s [8]byte
	binary.BigEndian.PutUint64(s[:], seq)
	m.Write(s[:])
	writeLP(m, []byte(method))
	m.Write(bodyHash)
	var out [TagSize]byte
	m.Sum(out[:0])
	return out
}

func writeLP(h hash.Hash, b []byte) {
	var l [4]byte
	binary.BigEndian.PutUint32(l[:], uint32(len(b)))
	h.Write(l[:])
	h.Write(b)
}
