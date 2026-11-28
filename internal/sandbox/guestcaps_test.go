package sandbox

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"
)

// POSIX timers and inotify instances stop at the limits Linux sets them.
func TestGuestCaps(t *testing.T) {
	root, exe := guestRoot(t, "guestcaps")
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	var out bytes.Buffer
	code, err := Run(ctx, exe, Config{Args: []string{exe}, RootFS: HostRoot(root), Stdout: &out, Stderr: &out})
	if err != nil || code != 0 || !strings.Contains(out.String(), "GUESTCAPS-OK") {
		t.Fatalf("code=%d err=%v out=%q", code, err, out.String())
	}
}
