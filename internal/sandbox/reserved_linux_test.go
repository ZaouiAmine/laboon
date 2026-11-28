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
		for range rng.IntN(40) {
			a := lo + rng.Uint64N(4096)*ps
			b := a + (1+rng.Uint64N(64))*ps
			all = append(all, run{lo: a, hi: b})
			switch rng.IntN(3) {
			case 0:
				m.reserved.add(a, b)
			case 1:
				m.vm.addForeign(a, b)
			default:
				m.vm.add(a, b, false)
			}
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
// has reserved.
func BenchmarkPlaceReserved(b *testing.B) {
	for _, n := range []int{0, 1000, 10000, 100000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			g := &dguest{mp: newMemProc(1)}
			g.mp.lay = mmapLayout{base: 0x7f0000000000, legacyBase: 0x10000000, norand: true}
			for i := range uint64(n) {
				g.reserve(0x100000000000+i<<20, chunkSize)
			}
			b.ReportAllocs()
			for b.Loop() {
				a, ok := g.mp.place(0, 1<<20, 0, true)
				if !ok || g.isReserved(a, 1<<20) {
					b.Fatal("no room")
				}
			}
		})
	}
}
