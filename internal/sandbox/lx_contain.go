//go:build darwin || linux || windows

package sandbox

import (
	"fmt"
	"io"
	"runtime/debug"
)

// handlerPanic is the error a run ends with when serving one of its guest's
// calls panicked: the run is torn down and the embedding program goes on.
// Its message leaves out the stack, which names the supervisor's source paths
// and heap addresses: a service hands the error to whoever ran the guest.
type handlerPanic struct {
	Value any
	Stack []byte
}

func (p *handlerPanic) Error() string {
	return fmt.Sprintf("sandbox: a syscall handler panicked: %v", p.Value)
}

// contain, deferred by a serve loop, turns a panic in it into the run's
// failure: the run's first panic is kept for Run to return, the call's err is
// set to it, and every stub of the run is killed so the other serve loops end.
// The kill runs apart from the panicking goroutine, which may have unwound
// holding a lock the kill takes. The stack goes to trace, the run's
// Config.Trace, when it has one.
func (fs *dfs) contain(err *error, trace io.Writer) {
	v := recover()
	if v == nil {
		return
	}
	p := &handlerPanic{Value: v, Stack: debug.Stack()}
	if trace != nil {
		fmt.Fprintf(trace, "%s\n%s", p.Error(), p.Stack)
	}
	fs.fault.CompareAndSwap(nil, p)
	*err = p
	if fs.abort != nil {
		fs.abort()
	}
	go fs.killAll()
}

// faulted is the run's first handler panic, nil if none.
func (fs *dfs) faulted() error {
	if p := fs.fault.Load(); p != nil {
		return p
	}
	return nil
}
