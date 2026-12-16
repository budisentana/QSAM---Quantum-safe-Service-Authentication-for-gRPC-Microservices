# QSAM Protocol Specification

**QSAM: Quantum-Safe Authentication for Microservices**
Version: 0.1 (draft for review). Status: Phase 0, not frozen.

QSAM authenticates gRPC services to each other with ML-KEM instead of
signatures. An issuer signs each service's ML-KEM key once, at enrolment.
Two services then set up a channel key with ML-KEM, and every RPC carries
only a short MAC tag. QSAM runs at the application layer over standard
TLS 1.3 and needs no change to TLS or to grpc-go.

---

## 1. Scope and assumptions

- **Transport.** Every QSAM channel runs over TLS 1.3 with server-only
  authentication and hybrid key exchange `X25519MLKEM768`. TLS gives
  confidentiality, integrity and forward secrecy; QSAM adds mutual
  service authentication.
- **Issuer.** Any issuer that signs a service's ML-KEM key with a
  signature scheme the peer can verify. The default is a plain
  ML-DSA-65 certificate authority (CA). QTIM (threshold ML-DSA) and
  X.509 certificates carrying an ML-KEM key are optional adapters.
  QSAM treats the issuer as a black box: `Verify(issuer_pk, tbs, sig)`.
- **Registry.** Services can look up each other's QSAM credentials
  before connecting (for example from a service registry or a mounted
  config file). If a credential is not known in advance, the client
  fetches it first (Section 5.4).
- **Out of scope.** Credential revocation and rotation across long-lived
  channels (Paper 3). Non-repudiation (Section 9).

## 2. Notation and primitives

| Symbol | Meaning |
| --- | --- |
| `KEM` | ML-KEM-768 (FIPS 203). `KeyGen() -> (ek, dk)`, `Encaps(ek) -> (ss, ct)`, `Decaps(dk, ct) -> ss` |
| `SIG` | Issuer signature, default ML-DSA-65 (FIPS 204) |
| `H` | SHA-256 |
| `HMAC` | HMAC-SHA-256, 32-byte output |
| `HKDF` | HKDF-SHA-256 (RFC 5869): `Extract(salt, ikm)`, `Expand(prk, info, len)` |
| `Exp` | TLS 1.3 exporter (RFC 8446, Section 7.5) |
| `||` | Byte concatenation |
| `lp(x)` | `x` prefixed with its length as a 4-byte big-endian integer |
| `u64(n)` | `n` as an 8-byte big-endian integer |

Sizes for ML-KEM-768: `ek` 1,184 B, `dk` 2,400 B, `ct` 1,088 B, `ss` 32 B.

## 3. Credentials

### 3.1 Contents

A QSAM credential binds a service identity to its long-term ML-KEM
encapsulation key.

| Field | Type | Notes |
| --- | --- | --- |
| `version` | uint8 | `1` |
| `service_id` | string | Unique service name, e.g. `orders.prod` |
| `kem_alg` | string | `ML-KEM-768` |
| `ek` | bytes | 1,184 B |
| `not_before` | uint64 | Unix seconds |
| `not_after` | uint64 | Unix seconds |
| `issuer_id` | string | Identifies the issuer key |
| `sig_alg` | string | `ML-DSA-65` by default |
| `sig` | bytes | Signature over `tbs` |

### 3.2 Signed bytes

The issuer signs a fixed binary encoding, not a protobuf message, so
signatures are reproducible across languages:

```
tbs = "QSAM-CRED-v1"
   || u8(version) || lp(service_id) || lp(kem_alg) || lp(ek)
   || u64(not_before) || u64(not_after) || lp(issuer_id) || lp(sig_alg)

sig = SIG.Sign(issuer_sk, tbs)
```

### 3.3 Verification

A peer accepts a credential only if all hold:

1. `version == 1` and `kem_alg` is supported.
2. `issuer_id` names a trusted issuer key.
3. `SIG.Verify(issuer_pk, tbs, sig)` succeeds.
4. `not_before <= now <= not_after` (allow 60 s clock skew).
5. `len(ek) == 1184`.

### 3.4 Enrolment

1. The service runs `KEM.KeyGen()` and keeps `dk` private.
2. It sends `service_id` and `ek` to the issuer over an authenticated
   enrolment channel (out of scope; for experiments, a local file).
3. The issuer returns the signed credential.
4. The credential is published to the registry.

## 4. Channel setup (handshake)

Service A (client) opens a TLS connection to service B (server), then
runs one QSAM handshake RPC on that connection. A already holds B's
verified credential `cred_B` from the registry.

### 4.1 Messages

```
A -> B : EstablishRequest {
           cred_A,
           ct_B,        // (ss_B, ct_B) = KEM.Encaps(cred_B.ek)
           nonce_A      // 32 random bytes
         }

B:       verify cred_A (Section 3.3)
         ss_B = KEM.Decaps(dk_B, ct_B)
         (ss_A, ct_A) = KEM.Encaps(cred_A.ek)
         nonce_B = 32 random bytes
         derive keys (Section 4.2)

B -> A : EstablishResponse {
           ct_A,
           nonce_B,
           sid,         // session id, 16 B
           conf_B       // HMAC(K_conf, "B" || th)
         }

A:       ss_A = KEM.Decaps(dk_A, ct_A)
         derive keys (Section 4.2), check sid and conf_B
```

The handshake costs one round trip on top of the TLS handshake. B is
authenticated to A by `conf_B`: only the holder of `dk_B` can recover
`ss_B`. A is authenticated to B by its first valid RPC tag: only the
holder of `dk_A` can recover `ss_A` (implicit authentication, as in
KEMTLS).

### 4.2 Key schedule

```
x   = Exp("EXPORTER-QSAM-v1", context = "", length = 32)
th  = H("QSAM-TH-v1" || lp(cred_A) || lp(cred_B)
        || lp(ct_B) || lp(ct_A) || nonce_A || nonce_B)

prk    = HKDF.Extract(salt = x, ikm = ss_B || ss_A)
K_conf = HKDF.Expand(prk, "qsam conf"  || th, 32)
K_c2s  = HKDF.Expand(prk, "qsam c2s"   || th, 32)
K_s2c  = HKDF.Expand(prk, "qsam s2c"   || th, 32)
sid    = HKDF.Expand(prk, "qsam sid"   || th, 16)
```

- `x` binds the keys to this TLS connection. A tag from one connection
  is never valid on another.
- Because `x` comes from TLS's ephemeral key exchange, a later leak of
  `dk_A` or `dk_B` does not reveal past channel keys (forward secrecy
  is inherited from TLS).
- `cred_A` and `cred_B` are encoded as their `tbs || lp(sig)`.

### 4.3 Server state

B keeps one entry per `sid`: `K_c2s`, `K_s2c`, the peer `service_id`,
the replay window (Section 5.3), `created_at` and a call counter.
Entries are removed when the TLS connection closes or on rekey.

## 5. Per-RPC authentication

### 5.1 Metadata

Every RPC from A to B carries three gRPC metadata entries:

| Key | Value | Size |
| --- | --- | --- |
| `qsam-sid-bin` | `sid` | 16 B (constant per channel, so HPACK can index it) |
| `qsam-seq-bin` | `u64(seq)` | 8 B |
| `qsam-tag-bin` | `tag` | 32 B |

The `-bin` suffix makes gRPC carry the values as binary (base64 on the
wire for HTTP/2).

### 5.2 Tag

```
tag = HMAC(K_c2s, "QSAM-RPC-v1" || sid || u64(seq) || lp(method))
```

- `method` is the full gRPC method name, e.g. `/orders.v1.Orders/Get`.
- `seq` starts at 1 and increases by 1 per RPC on that `sid`.
- **Body binding (optional mode `body`).** Append `H(request_bytes)` to
  the HMAC input. Off by default, because TLS already protects message
  integrity on the bound connection. Measured as an ablation.
- **Response tags (optional).** B can tag responses the same way with
  `K_s2c`. Off by default.

### 5.3 Verification and replay protection

B accepts an RPC only if:

1. `sid` is known and belongs to the TLS connection the RPC arrived on.
2. The tag matches (constant-time comparison).
3. `seq` has not been seen before. B keeps a sliding window of
   1,024 sequence numbers (as in IPsec), because concurrent RPCs on
   one HTTP/2 connection can arrive out of order. A `seq` below the
   window is rejected.

On failure B returns `UNAUTHENTICATED` and does not reveal which check
failed.

### 5.4 Unknown peer credential

If A has no credential for B, A first calls
`qsam.v1.Credentials/Get` on the same TLS connection to fetch `cred_B`,
verifies it, then runs the handshake. This adds one round trip and is
measured in QSAM1.

## 6. Rekeying

A runs a new handshake on the same TLS connection when any of these
holds:

- `seq` reaches `N_max` (default 2^20 calls);
- the channel is older than `T_max` (default 1 hour);
- either credential is within 5 minutes of `not_after`.

The new handshake produces a new `sid`. B accepts tags under the old
`sid` for a grace period of 5 s, then deletes it.

### 6.1 Limits enforced by the server

B does not rely on A to rekey. For each session it rejects a call,
with the same `UNAUTHENTICATED` error as any other failure, when:

- the session is older than the server's maximum session age (default
  `T_max` + 10 minutes);
- A's credential has expired: the current time is past `not_after` plus
  the clock skew of Section 3.3;
- the session has already accepted the server's maximum number of calls
  (default 2 x `N_max`).

The defaults sit above A's rekey thresholds, so a client with default
settings rekeys before reaching them. A client that does not rekey
loses its session at the server's limits instead of keeping it for as
long as the TLS connection stays open. Revocation of credentials before
`not_after` is not part of this specification.

## 7. Service definition (sketch)

```proto
syntax = "proto3";
package qsam.v1;

service Handshake {
  rpc Establish(EstablishRequest) returns (EstablishResponse);
}

service Credentials {
  rpc Get(GetCredentialRequest) returns (Credential);
}

message Credential {
  uint32 version     = 1;
  string service_id  = 2;
  string kem_alg     = 3;
  bytes  ek          = 4;
  uint64 not_before  = 5;
  uint64 not_after   = 6;
  string issuer_id   = 7;
  string sig_alg     = 8;
  bytes  sig         = 9;
}

message EstablishRequest {
  Credential cred_a  = 1;
  bytes      ct_b    = 2;
  bytes      nonce_a = 3;
}

message EstablishResponse {
  bytes ct_a    = 1;
  bytes nonce_b = 2;
  bytes sid     = 3;
  bytes conf_b  = 4;
}

message GetCredentialRequest {}
```

The handshake and credential RPCs are themselves exempt from tag
checks.

## 8. Parameters

| Parameter | Default | Varied in |
| --- | --- | --- |
| KEM | ML-KEM-768 | QSAM1, QSAM2 (768 / 1024) |
| Issuer signature | ML-DSA-65 | QSAM5 |
| Tag length | 32 B | fixed |
| Replay window | 1,024 | fixed |
| `N_max` | 2^20 calls | QSAM1, QSAM2 (rekey ablation) |
| `T_max` | 1 h | QSAM1, QSAM2 (rekey ablation) |
| Body binding | off | QSAM2 (ablation) |
| Response tags | off | QSAM2 (ablation) |

## 9. Security notes

- **Implicit client authentication.** B learns that A is genuine only
  when A's first tag verifies. B must not act on the handshake alone.
- **Key compromise impersonation.** If `dk_B` leaks, an attacker can
  impersonate B to others and may be able to impersonate others to B.
  To be analysed in the formal model; mitigations are open.
- **No non-repudiation.** A MAC proves the caller to B only, not to a
  third party. Settings that need audit evidence would need an
  occasional signed record. Not implemented and not measured.
- **Issuer trust.** A compromised issuer can enrol a fake service.
  Using a threshold issuer such as QTIM reduces this risk but is not
  required.
- **Exporter access.** The implementation must read the TLS exporter
  from the live connection on both sides. In Go this is
  `tls.ConnectionState.ExportKeyingMaterial`, reachable from gRPC via
  `credentials.TLSInfo`.

## 10. Baselines

| ID | Channel | Per-RPC credential |
| --- | --- | --- |
| B0 | TLS 1.3, ECDSA P-256 mTLS | ES256 JWT |
| B1 | TLS 1.3 hybrid key exchange, ML-DSA-65 mTLS | none (mTLS identity) |
| B2 | TLS 1.3 hybrid key exchange, ML-DSA-65 mTLS | ML-DSA-65 bearer token |
| B3 | as B2 | ML-DSA-65 bearer token; the server caches verified tokens, so a reused token's signature is checked once |
| QSAM | TLS 1.3 hybrid key exchange, server-only | QSAM handshake + 32 B tag |

## 11. Open questions for review

1. Is implicit client authentication (via the first tag) acceptable, or
   should A send an explicit `conf_A` (one extra message, no extra
   round trip if sent with the first RPC)?
2. Should the transcript include the TLS server certificate as well as
   the exporter?
3. How to state and limit key compromise impersonation.
4. Default for body binding: off (current) or on.
5. Whether to add an ephemeral KEM to the handshake, or rely on TLS for
   forward secrecy (current).
