package sandbox

const argOff = chanLen // the areas follow the windows in the shared region

// argsTaken resets the header of an area whose records the supervisor took.
// The macOS stub writes it only for the calls it copies inputs for and resets
// it as each returns, but the stub that wrote it may be gone instead (an exec
// into a fresh stub on the slot), and a call posted without records must find
// none.
func argsTaken(a []byte) { clear(a[:8]) }

// writeOuts has the stub copy the results left so far to guest memory, in
// order, and reports whether all of them landed.
func (g *dguest) writeOuts() bool { return g.ch.copyOp(repOuts, 0, 0) == nil }
