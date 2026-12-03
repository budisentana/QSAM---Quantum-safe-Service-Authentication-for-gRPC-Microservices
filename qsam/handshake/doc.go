// Package handshake will implement the QSAM channel setup (protocol spec,
// Section 4): the Establish RPC, in which the client encapsulates to the
// server's certified ML-KEM key and the server encapsulates back to the
// client's, and the key schedule that binds K_c2s, K_s2c and sid to the
// TLS 1.3 exporter and the handshake transcript.
//
// Phase 0: package placeholder only.
package handshake
