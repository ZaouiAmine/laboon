package sandbox

const argOff = hopEnd // the areas follow the hop pages in the memfd

// argsTaken leaves the header to the stub, which resets it as each call enters
// and returns.
func argsTaken([]byte) {}

// writeOuts writes the results left so far to guest memory, in order, and
// reports whether all of them landed.
func (g *dguest) writeOuts() bool {
	ok := true
	w := g.window()
	for _, r := range g.args.outs[:g.args.nout] {
		if g.writeMem(r.addr, w[r.off:r.off+r.len]) != nil {
			ok = false
		}
	}
	return ok
}

// argMem is n bytes of guest memory at addr, for argCheck.
func (g *dguest) argMem(addr uint64, n int) ([]byte, error) { return g.readMem(addr, n) }
