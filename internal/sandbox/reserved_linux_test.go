package sandbox

import (
	"cmp"
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
)

// A run set stays sorted and disjoint whatever order ranges are added in,
// overlapping, touching or nested, and covers exactly what was added.
func TestRunSet(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	for range 200 {
		var s runSet
		var in [64]bool
		for range rng.IntN(20) {
			lo := rng.Uint64N(64)
			hi := lo + rng.Uint64N(8)
			s.add(lo, hi)
			for a := lo; a < hi && a < 64; a++ {
				in[a] = true
			}
		}
		for k := 1; k < len(s); k++ {
			if s[k-1].hi >= s[k].lo {
				t.Fatalf("not sorted and merged: %v", s)
			}
		}
		for a := range uint64(64) {
			for n := uint64(1); a+n <= 64; n++ {
				want := slices.Contains(in[a:a+n], true)
				if got := s.overlaps(a, a+n); got != want {
					t.Fatalf("%v: overlaps(%d, %d) = %v, want %v", s, a, a+n, got, want)
				}
			}
		}
	}
}

// Placement finds the gap Linux would, top-down and bottom-up, among guest
// mappings, reserved and foreign ranges that overlap and nest each other.
func TestPlaceAmongReserved(t *testing.T) {
	ps := uint64(pageSize)
	lo, hi := uint64(0x10000000), 0x10000000+4096*ps
	rng := rand.New(rand.NewPCG(3, 4))
	for round := range 300 {
		m := newMemProc(1)
		var all []run
		for i := range rng.IntN(40) {
			a := lo + rng.Uint64N(4096)*ps
			b := a + (1+rng.Uint64N(64))*ps
			switch rng.IntN(5) {
			case 0:
				m.reserved.add(a, b)
			case 1:
				m.vm.addForeign(a, b)
			case 2:
				// A thread's own stack may end mid-page; it blocks the whole page.
				if m.ownStack == nil {
					m.ownStack = map[int]run{}
				}
				m.ownStack[i] = run{lo: a, hi: b - 1 - rng.Uint64N(ps-1)}
			case 3:
				if m.stackLo != 0 {
					continue
				}
				m.stackLo = b
				a = b - min(b, stackGuardGap())
			default:
				m.vm.add(a, b, false)
			}
			all = append(all, run{lo: a, hi: b})
		}
		slices.SortFunc(all, func(x, y run) int { return cmp.Compare(x.lo, y.lo) })
		var gaps []run
		at := uint64(lo)
		for _, r := range all {
			if r.lo > at {
				gaps = append(gaps, run{lo: at, hi: r.lo})
			}
			at = max(at, r.hi)
		}
		if at < hi {
			gaps = append(gaps, run{lo: at, hi: hi})
		}
		n := (1 + rng.Uint64N(128)) * ps
		obs := m.obstacles()
		wantDown, okDown := uint64(0), false
		for _, g := range slices.Backward(gaps) {
			if g.hi-g.lo >= n {
				wantDown, okDown = g.hi-n, true
				break
			}
		}
		if got, ok := m.topDown(obs, n, lo, hi); ok != okDown || ok && got != wantDown {
			t.Fatalf("round %d: topDown(%#x) = %#x, %v, want %#x, %v among %v", round, n, got, ok, wantDown, okDown, all)
		}
		wantUp, okUp := uint64(0), false
		for _, g := range gaps {
			if g.hi-g.lo >= n {
				wantUp, okUp = g.lo, true
				break
			}
		}
		if got, ok := m.bottomUp(obs, n, lo, hi); ok != okUp || ok && got != wantUp {
			t.Fatalf("round %d: bottomUp(%#x) = %#x, %v, want %#x, %v among %v", round, n, got, ok, wantUp, okUp, all)
		}
	}
}

// BenchmarkPlaceReserved: placing a mapping and checking it against the
// reserved ranges costs the same however many trampoline chunks a process
// has reserved away from where it places (sparse), and grows with the chunks
// it must step past when they fill the space below the mmap base, each gap
// too small for the mapping (dense).
func BenchmarkPlaceReserved(b *testing.B) {
	const base = 0x7f0000000000
	for _, dense := range []bool{false, true} {
		for _, n := range []int{0, 1000, 10000, 100000} {
			name := fmt.Sprintf("sparse/%d", n)
			if dense {
				name = fmt.Sprintf("dense/%d", n)
			}
			b.Run(name, func(b *testing.B) {
				benchPlace(b, base, n, dense)
			})
		}
	}
}

func benchPlace(b *testing.B, base uint64, n int, dense bool) {
	g := &dguest{mp: newMemProc(1)}
	g.mp.lay = mmapLayout{base: base, legacyBase: 0x10000000, norand: true}
	for i := range uint64(n) {
		at := 0x100000000000 + i<<20
		if dense {
			at = base - (i+1)*(chunkSize+pageSize)
		}
		g.reserve(at, chunkSize)
	}
	b.ReportAllocs()
	for b.Loop() {
		a, ok := g.mp.place(0, 1<<20, 0, true)
		if !ok || g.isReserved(a, 1<<20) {
			b.Fatal("no room")
		}
	}
}
