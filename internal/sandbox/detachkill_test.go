package sandbox

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestPtraceDetachKill: SIGKILL ends a job-stopped, multi-threaded process
// that was seized and detached, and the run then ends.
func TestPtraceDetachKill(t *testing.T) {
	root, exe := guestRoot(t, "detachkill")
	type result struct {
		code int
		err  error
	}
	var out bytes.Buffer
	done := make(chan result, 1)
	go func() {
		code, err := Run(context.Background(), exe, Config{Args: []string{exe}, RootFS: HostRoot(root), Stdout: &out, Stderr: &out})
		done <- result{code, err}
	}()
	select {
	case r := <-done:
		if r.err != nil || r.code != 0 || !strings.Contains(out.String(), "detachkill fails=0") {
			t.Fatalf("code=%d err=%v out=%q", r.code, r.err, out.String())
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the run did not end after the SIGKILL")
	}
}

// heldWriter closes held at the first write that says "held".
type heldWriter struct {
	held chan struct{}
	once sync.Once
}

func (w *heldWriter) Write(b []byte) (int, error) {
	if bytes.Contains(b, []byte("held")) {
		w.once.Do(func() { close(w.held) })
	}
	return len(b), nil
}

// TestPtraceDetachCancel: cancelling the run of a guest that waits on such a
// detached, stopped child ends the run.
func TestPtraceDetachCancel(t *testing.T) {
	root, exe := guestRoot(t, "detachkill")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := &heldWriter{held: make(chan struct{})}
	done := make(chan error, 1)
	go func() {
		_, err := Run(ctx, exe, Config{Args: []string{exe, "hold"}, RootFS: HostRoot(root), Stdout: w, Stderr: w})
		done <- err
	}()
	select {
	case <-w.held:
	case err := <-done:
		t.Fatalf("the run ended before the child was held: %v", err)
	case <-time.After(30 * time.Second):
		t.Fatal("the child was never held")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("the run did not end after its context was cancelled")
	}
}
