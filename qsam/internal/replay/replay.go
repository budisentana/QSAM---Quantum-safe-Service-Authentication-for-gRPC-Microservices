// Package replay implements the QSAM sliding replay window (protocol spec,
// Section 5.3): a bitmap of the last Size sequence numbers, as in IPsec
// (RFC 4303, Section 3.4.3). Concurrent RPCs on one HTTP/2 connection can
// arrive out of order, so any unseen seq inside the window is accepted.
package replay

// Size is the window size in sequence numbers.
const Size = 1024

const words = Size / 64

// Window is not safe for concurrent use; callers serialize access.
// The zero value is an empty window.
type Window struct {
	max  uint64        // highest sequence number accepted so far
	bits [words]uint64 // bit i set: seq (max - i) has been seen
}

// Accept reports whether seq is fresh, and if so records it. It rejects
// seq 0 (sequence numbers start at 1), repeats, and anything more than
// Size-1 below the highest accepted seq.
func (w *Window) Accept(seq uint64) bool {
	if seq == 0 {
		return false
	}
	if seq > w.max {
		w.shift(seq - w.max)
		w.max = seq
		w.bits[0] |= 1
		return true
	}
	d := w.max - seq
	if d >= Size {
		return false
	}
	word, bit := d/64, d%64
	if w.bits[word]&(1<<bit) != 0 {
		return false
	}
	w.bits[word] |= 1 << bit
	return true
}

// shift moves every recorded seq d positions toward older indices.
func (w *Window) shift(d uint64) {
	if d >= Size {
		w.bits = [words]uint64{}
		return
	}
	ws, bs := int(d/64), d%64
	for j := words - 1; j >= 0; j-- {
		var v uint64
		if src := j - ws; src >= 0 {
			v = w.bits[src] << bs
			if bs > 0 && src > 0 {
				v |= w.bits[src-1] >> (64 - bs)
			}
		}
		w.bits[j] = v
	}
}
