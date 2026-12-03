// Package micro holds micro-benchmarks of the primitives and of the
// cryptographic work QSAM and the baselines do per handshake and per RPC.
//
//	go test -run '^$' -bench . -benchtime 2s -count 5 ./experiments/micro
package micro
