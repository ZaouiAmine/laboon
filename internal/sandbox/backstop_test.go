package sandbox

import (
	"bytes"
	"context"
	"errors"
	"runtime"
	"sync"
	"testing"
)

// TestNoRewriteEntrySyscall runs, with rewriting disabled, a program whose
// first syscall comes before it sets any register the call does not name. On
// arm64 macOS a missed svc whose x16 is 0 would run Darwin's indirect call
// named by x0, exit(7) here, so the stub enters the program with x16 holding a
// call the Seatbelt profile kills.
func TestNoRewriteEntrySyscall(t *testing.T) {
	var out bytes.Buffer
	code, err := Run(context.Background(), guestPath(t, "rawentry"), Config{
		Args:      []string{"rawentry"},
		Stdout:    &out,
		Stderr:    &out,
		NoRewrite: true,
	})
	switch runtime.GOOS {
	case "windows", "darwin":
		if !errors.Is(err, ErrKilled) {
			t.Fatalf("code=%d err=%v out=%q, want ErrKilled", code, err, out.String())
		}
	default:
		if err != nil || code != 1 {
			t.Fatalf("code=%d err=%v out=%q, want exit 1", code, err, out.String())
		}
	}
}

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
	code, err := Run(ctx, guestPath(t, "readywait"), Config{Args: []string{"readywait"}, Stdout: w, Stderr: w})
	if errors.Is(err, ErrKilled) || (err == nil && code == 0) {
		t.Fatalf("code=%d err=%v, want the cancelled run's failure, not ErrKilled", code, err)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.buf.String() != "ready\n" {
		t.Fatalf("output %q, want ready", w.buf.String())
	}
}
