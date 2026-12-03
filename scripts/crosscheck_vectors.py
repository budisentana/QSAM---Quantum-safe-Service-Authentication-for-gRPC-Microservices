#!/usr/bin/env python3
"""Independent check of the QSAM test vectors (standard library only).

Recomputes, from the protocol spec alone:
  - the credential signed bytes (Section 3.2) of the fixed test credential,
    against qsam/credential/testdata/tbs_golden.hex;
  - th, the key schedule, conf_B (Section 4.2) and the RPC tags (Section 5.2:
    default, body binding, response tags), against
    qsam/handshake/testdata/key_schedule_v1.json.

Run from the repository root: python3 scripts/crosscheck_vectors.py
"""
import hashlib
import hmac
import json
import struct
import sys


def lp(b):
    return struct.pack(">I", len(b)) + b


def hkdf_extract(salt, ikm):
    return hmac.new(salt, ikm, hashlib.sha256).digest()


def hkdf_expand(prk, info, n):
    out, t, i = b"", b"", 1
    while len(out) < n:
        t = hmac.new(prk, t + info + bytes([i]), hashlib.sha256).digest()
        out += t
        i += 1
    return out[:n]


def check_tbs():
    ek = bytes((i * 7 + 3) & 0xFF for i in range(1184))
    tbs = (b"QSAM-CRED-v1" + bytes([1]) + lp(b"orders.prod") + lp(b"ML-KEM-768")
           + lp(ek) + struct.pack(">QQ", 1767225600, 1798761600)
           + lp(b"qsam-test-ca") + lp(b"ML-DSA-65"))
    with open("qsam/credential/testdata/tbs_golden.hex") as f:
        golden = bytes.fromhex(f.read().strip())
    return tbs == golden


def check_key_schedule():
    with open("qsam/handshake/testdata/key_schedule_v1.json") as f:
        v = json.load(f)
    b = {k: bytes.fromhex(x) for k, x in v.items() if k not in ("rpc_method", "rpc_seq")}

    def rpc_tag(key, body_hash=b""):
        return hmac.new(key, b"QSAM-RPC-v1" + sid + struct.pack(">Q", v["rpc_seq"])
                        + lp(v["rpc_method"].encode()) + body_hash, hashlib.sha256).digest()

    th = hashlib.sha256(b"QSAM-TH-v1" + lp(b["cred_a"]) + lp(b["cred_b"])
                        + lp(b["ct_b"]) + lp(b["ct_a"]) + b["nonce_a"] + b["nonce_b"]).digest()
    prk = hkdf_extract(b["exporter"], b["ss_b"] + b["ss_a"])
    k_conf = hkdf_expand(prk, b"qsam conf" + th, 32)
    k_c2s = hkdf_expand(prk, b"qsam c2s" + th, 32)
    k_s2c = hkdf_expand(prk, b"qsam s2c" + th, 32)
    sid = hkdf_expand(prk, b"qsam sid" + th, 16)
    conf_b = hmac.new(k_conf, b"B" + th, hashlib.sha256).digest()
    req_hash = hashlib.sha256(b["request_bytes"]).digest()
    resp_hash = hashlib.sha256(b["response_bytes"]).digest()
    got = {"th": th, "k_conf": k_conf, "k_c2s": k_c2s, "k_s2c": k_s2c,
           "sid": sid, "conf_b": conf_b, "tag": rpc_tag(k_c2s),
           "tag_body": rpc_tag(k_c2s, req_hash), "resp_tag": rpc_tag(k_s2c),
           "resp_tag_body": rpc_tag(k_s2c, resp_hash)}
    ok = True
    for name, value in got.items():
        if value != b[name]:
            print(f"  mismatch: {name}")
            ok = False
    return ok


results = {"credential tbs": check_tbs(), "key schedule": check_key_schedule()}
for name, ok in results.items():
    print(f"{name}: {'OK' if ok else 'MISMATCH'}")
sys.exit(0 if all(results.values()) else 1)
