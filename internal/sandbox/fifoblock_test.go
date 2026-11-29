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
// thread still waiting.
func TestFifoBlockedOpenSignals(t *testing.T) {
	root, exe := guestRoot(t, "fifoblock")
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	var out bytes.Buffer
	code, err := Run(ctx, exe, Config{Args: []string{exe}, RootFS: HostRoot(root), Stdout: &out, Stderr: &out})
	if err != nil || code != 0 || !strings.Contains(out.String(), "FIFOBLOCK-OK") {
		t.Fatalf("code=%d err=%v out=%q", code, err, out.String())
	}
}
