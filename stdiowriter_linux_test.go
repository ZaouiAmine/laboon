package laboon

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type failingWriter struct{}

func (failingWriter) Write(p []byte) (int, error) { return 0, errors.New("sink closed") }

// TestStdoutWriterError: a Writer that fails makes the guest's writes fail
// with EPIPE, as a pipe whose reader is gone does, instead of blocking them.
func TestStdoutWriterError(t *testing.T) {
	src := filepath.Join(t.TempDir(), "w.c")
	if err := os.WriteFile(src, []byte(`#include <errno.h>
#include <signal.h>
#include <unistd.h>
int main(void) {
	char b[4096] = {0};
	signal(SIGPIPE, SIG_IGN);
	for (int i = 0; i < 1000; i++)
		if (write(1, b, sizeof b) < 0) return errno == EPIPE ? 4 : 5;
	return 6;
}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	code, err := Run(ctx, buildGuest(t, "w", src), WithStdout(failingWriter{}))
	if ctx.Err() != nil {
		t.Fatal("the guest's writes blocked on a failing Writer")
	}
	if code != 4 || err != nil {
		t.Fatalf("code = %d, err = %v", code, err)
	}
}

type blockingWriter chan struct{}

func (w blockingWriter) Write(p []byte) (int, error) { <-w; return len(p), nil }

// TestBlockedWriterCancel: a Writer that never returns does not keep Run from
// returning once ctx is done.
func TestBlockedWriterCancel(t *testing.T) {
	src := filepath.Join(t.TempDir(), "x.c")
	if err := os.WriteFile(src, []byte("#include <unistd.h>\nint main(void) { write(1, \"x\", 1); return 0; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	prog := buildGuest(t, "x", src)
	w := make(blockingWriter)
	defer close(w)
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	ran := make(chan struct{})
	go func() { Run(ctx, prog, WithStdout(w)); close(ran) }()
	select {
	case <-ran:
	case <-time.After(20 * time.Second):
		t.Fatal("Run did not return after ctx was done: it waits on a blocked Writer")
	}
}
