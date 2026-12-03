package replay

import (
	"math/rand/v2"
	"testing"
)

func TestBasics(t *testing.T) {
	var w Window
	steps := []struct {
		seq  uint64
		want bool
	}{
		{0, false}, // seq starts at 1
		{1, true},
		{1, false}, // replay
		{3, true},
		{2, true}, // out of order, inside window
		{2, false},
		{3, false},
		{1027, true}, // window is now [4, 1027]
		{4, true},
		{3, false}, // below the window
		{4, false},
		{1 << 40, true}, // big jump clears the window
		{1027, false},
		{1<<40 - 1023, true},
		{1<<40 - 1024, false},
	}
	for i, s := range steps {
		if got := w.Accept(s.seq); got != s.want {
			t.Fatalf("step %d: Accept(%d) = %v, want %v", i, s.seq, got, s.want)
		}
	}
}

// TestAgainstModel compares the bitmap with a simple set-based model on
// random sequences, including shifts that cross 64-bit word boundaries.
func TestAgainstModel(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for trial := 0; trial < 200; trial++ {
		var w Window
		seen := map[uint64]bool{}
		var max uint64
		for i := 0; i < 2000; i++ {
			var seq uint64
			switch r.IntN(4) {
			case 0:
				seq = max + 1 + uint64(r.IntN(130))
			case 1:
				seq = max + uint64(r.IntN(3))
			default:
				seq = max - uint64(r.IntN(1100))
				if seq > max { // wrapped below zero
					seq = uint64(r.IntN(3))
				}
			}
			want := seq != 0 && !seen[seq] && (seq > max || max-seq < Size)
			if got := w.Accept(seq); got != want {
				t.Fatalf("trial %d step %d: Accept(%d) with max %d = %v, want %v", trial, i, seq, max, got, want)
			}
			if want {
				seen[seq] = true
				if seq > max {
					max = seq
				}
			}
		}
	}
}
