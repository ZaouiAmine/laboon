package sandbox

import (
	"bytes"
	"errors"
	"strings"
	"sync"
	"testing"
)

// A panic in a serve loop becomes the run's error, and the run's stubs are
// killed so its other serve loops end.
func TestContainPanic(t *testing.T) {
	fs := &dfs{}
	fs.cond = sync.NewCond(&fs.mu)
	aborted := false
	fs.abort = func() { aborted = true }
	var trace bytes.Buffer
	err := func() (err error) {
		defer fs.contain(&err, &trace)
		panic("boom")
	}()
	var p *handlerPanic
	if !errors.As(err, &p) || p.Value != "boom" {
		t.Fatalf("err = %v", err)
	}
	if !aborted || fs.faulted() != err {
		t.Fatalf("aborted %v, faulted %v", aborted, fs.faulted())
	}
	// The error reaches whoever ran the guest; the stack, with the
	// supervisor's source paths and addresses, goes only to the trace.
	if msg := err.Error(); strings.Contains(msg, "contain_test.go") || strings.Contains(msg, "goroutine") {
		t.Fatalf("error carries the stack: %q", msg)
	}
	if !strings.Contains(trace.String(), "contain_test.go") {
		t.Fatalf("trace has no stack: %q", trace.String())
	}
}
