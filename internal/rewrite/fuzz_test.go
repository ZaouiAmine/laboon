package rewrite

import (
	"bytes"
	"testing"

	"golang.org/x/arch/x86/x86asm"
)

// stealOK reports whether run decodes, by the disassembler, into whole movable
// instructions that end exactly at its end.
func stealOK(run []byte) bool {
	for len(run) > 0 {
		in, err := x86asm.Decode(run, 64)
		if err != nil || in.Len == 0 || in.Len > len(run) || !movable(in) {
			return false
		}
		run = run[in.Len:]
	}
	return true
}

// The descent over arbitrary (guest) code: every site it reports is one the
// disassembler-driven descent reaches too, a site's stolen run is whole movable
// instructions, and rewriting changes only the bytes of the sites, their
// stolen runs and the caves they name. A false site corrupts the guest.
func FuzzX86Descent(f *testing.F) {
	f.Add([]byte{0xb8, 0x27, 0, 0, 0, 0x0f, 0x05, 0xc3}, uint16(0))
	f.Add([]byte{0x48, 0x89, 0xde, 0x0f, 0x05, 0x48, 0x3d, 0x01, 0xf0, 0xff, 0xff, 0xc3}, uint16(0))
	f.Add([]byte{0xeb, 0x02, 0x0f, 0x05, 0x89, 0xf8, 0x0f, 0x05, 0xc3, 0xcc, 0xcc, 0xcc, 0xcc, 0xcc}, uint16(2))
	f.Add([]byte{0x64, 0x48, 0x8b, 0x04, 0x25, 0, 0, 0, 0, 0x0f, 0x05, 0xc3}, uint16(0))
	f.Fuzz(func(t *testing.T, code []byte, entry uint16) {
		if len(code) == 0 || len(code) > 4096 {
			return
		}
		e := int(entry) % len(code)
		ref := map[uint32]bool{}
		for _, s := range descendWith(code, []int{e}, x86decodeOracle) {
			ref[s.Off] = true
		}
		for _, s := range descendWith(code, []int{e}, x86decode) {
			off := int(s.Off)
			if !ref[s.Off] {
				t.Fatalf("% x entry %d: site %d is not one the oracle descent reaches", code, e, off)
			}
			if int(s.Steal) > off || !stealOK(code[off-int(s.Steal):off]) {
				t.Fatalf("% x entry %d: site %d steals %d bytes that are not whole movable instructions", code, e, off, s.Steal)
			}
		}

		p := AnalyzeEntries(code, []int{e}, [][2]int{{0, len(code)}})
		patched := bytes.Clone(code)
		w := New(0x300000, 1<<16, 0x6f0000001234)
		w.Apply(p, patched, 0x401000)
		allowed := make([]bool, len(code))
		for _, s := range p.Sites {
			off := int(s.Off)
			n := max(InsnLen(code[off:]), 2) // a prefixed syscall is longer than 0f 05
			if off+n > len(code) {
				t.Fatalf("% x: plan site %d past the end", code, off)
			}
			for i := off - int(s.Steal); i < off+n; i++ {
				allowed[i] = true
			}
			if s.Cave != 0 {
				for i := max(0, off+int(s.Cave)); i < min(len(code), off+int(s.Cave)+5); i++ {
					allowed[i] = true
				}
			}
		}
		for i := range code {
			if patched[i] != code[i] && !allowed[i] {
				t.Fatalf("% x: rewrite changed byte %d outside every site", code, i)
			}
		}
	})
}
