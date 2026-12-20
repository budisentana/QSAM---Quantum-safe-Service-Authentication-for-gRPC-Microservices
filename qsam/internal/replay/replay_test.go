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

// model is the replay rule stated directly: accept a nonzero seq that has
// never been accepted and is not Size or more below the highest accepted.
// It remembers every accepted seq, so it also checks that no seq is ever
// accepted twice.
type model struct {
	seen map[uint64]bool
	max  uint64
}

func (m *model) accept(seq uint64) bool {
	ok := seq != 0 && !m.seen[seq] && (seq > m.max || m.max-seq < Size)
	if ok {
		m.seen[seq] = true
		if seq > m.max {
			m.max = seq
		}
	}
	return ok
}

// TestExhaustiveBoundaries runs every sequence of up to five arrivals over
// an alphabet of values at the window and word boundaries, relative to a
// base, and checks the bitmap against the model after every arrival.
func TestExhaustiveBoundaries(t *testing.T) {
	const base = 5000
	offsets := []int64{-1025, -1024, -1023, -65, -64, -63, -1, 0, 1, 2, 63, 64, 65, 1023, 1024, 1025, 2048}
	alphabet := make([]uint64, 0, len(offsets)+1)
	alphabet = append(alphabet, 0)
	for _, o := range offsets {
		alphabet = append(alphabet, uint64(base+o))
	}
	const maxLen = 5
	idx := make([]int, maxLen)
	checked := 0
	for n := 1; n <= maxLen; n++ {
		for i := range idx[:n] {
			idx[i] = 0
		}
		for {
			var w Window
			m := model{seen: map[uint64]bool{}}
			for i := 0; i < n; i++ {
				seq := alphabet[idx[i]]
				if got, want := w.Accept(seq), m.accept(seq); got != want {
					t.Fatalf("sequence %v: arrival %d (seq %d) got %v, want %v", idx[:n], i, seq, got, want)
				}
			}
			checked++
			k := n - 1
			for k >= 0 && idx[k] == len(alphabet)-1 {
				idx[k] = 0
				k--
			}
			if k < 0 {
				break
			}
			idx[k]++
		}
	}
	t.Logf("%d sequences checked", checked)
}

// TestLongRandomAgainstModel mixes small steps, duplicates, reordering
// inside the window, values just outside it, and large jumps, over long
// sequences, and requires the bitmap to agree with the model throughout.
func TestLongRandomAgainstModel(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	arrivals := 0
	for trial := 0; trial < 100; trial++ {
		var w Window
		m := model{seen: map[uint64]bool{}}
		for i := 0; i < 20000; i++ {
			var seq uint64
			switch r.IntN(8) {
			case 0:
				seq = m.max + 1
			case 1:
				seq = m.max + 1 + uint64(r.IntN(200))
			case 2:
				seq = m.max + []uint64{63, 64, 65, 1023, 1024, 1025, 4096}[r.IntN(7)]
			case 3:
				seq = m.max + 1 + uint64(r.Int64N(1<<40))
			case 4:
				seq = m.max - uint64(r.IntN(Size)) // inside the window
			case 5:
				seq = m.max - uint64(Size-2+r.IntN(5)) // around the lower edge
			default:
				seq = m.max - uint64(r.IntN(40)) // recent: duplicates likely
			}
			if seq > m.max+1<<41 { // wrapped below zero
				seq = uint64(r.IntN(3))
			}
			if got, want := w.Accept(seq), m.accept(seq); got != want {
				t.Fatalf("trial %d arrival %d: Accept(%d) with max %d = %v, want %v", trial, i, seq, m.max, got, want)
			}
			arrivals++
		}
	}
	t.Logf("%d arrivals checked", arrivals)
}
