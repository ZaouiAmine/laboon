package sandbox

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"testing"
)

type cancelOnWrite struct {
	cancel context.CancelFunc
	mu     sync.Mutex
	buf    bytes.Buffer
}

func (w *cancelOnWrite) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.cancel()
	return w.buf.Write(p)
}

// TestRunCancelledNotBackstop cancels a run once its program is waiting: the
// supervisor's own kill of the stub is not the syscall backstop's (ErrKilled).
func TestRunCancelledNotBackstop(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := &cancelOnWrite{cancel: cancel}
	code, err := Run(ctx, guestPath(t, "readywait"), Config{Stdout: w, Stderr: w})
	if errors.Is(err, ErrKilled) || (err == nil && code == 0) {
		t.Fatalf("code=%d err=%v, want the cancelled run's failure, not ErrKilled", code, err)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.buf.String() != "ready\n" {
		t.Fatalf("output %q, want ready", w.buf.String())
	}
}
