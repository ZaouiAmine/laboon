package sandbox

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"
)

// A thread blocked opening a FIFO with no peer still takes signals: the open
// fails EINTR without SA_RESTART, restarts with it, and the run exits with the
// thread still waiting. An open that blocks the supervisor also blocks the
// run's teardown, so the wait for Run outlives its context.
func TestFifoBlockedOpenSignals(t *testing.T) {
	root, exe := guestRoot(t, "fifoblock")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	var out bytes.Buffer
	done := make(chan struct{})
	var code int
	var err error
	go func() {
		code, err = Run(ctx, exe, Config{Args: []string{exe}, RootFS: HostRoot(root), Stdout: &out, Stderr: &out})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(90 * time.Second):
		t.Fatal("Run did not return after its context ended: the blocked FIFO open holds the supervisor")
	}
	if err != nil || code != 0 || !strings.Contains(out.String(), "FIFOBLOCK-OK") {
		t.Fatalf("code=%d err=%v out=%q", code, err, out.String())
	}
}
