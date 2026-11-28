package sandbox

// argSet is Linux's and macOS's (args.go): the Windows stub copies no syscall
// inputs ahead.
type argSet struct{}

func (g *dguest) argCopy(uint64, []byte) bool { return false }

func (g *dguest) argCStr(uint64) (string, bool) { return "", false }

func (g *dguest) deferOut(uint64, []byte) bool { return false }

func (g *dguest) flushOuts() {}

func clearArgs([]byte, int) {}
