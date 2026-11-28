//go:build linux

package sandbox

import (
	"bytes"
	"context"
	"fmt"
	"testing"
	"time"
)

// TestMunmapOwnStackCounted checks that a range a thread unmaps while its sp
// points into it, whose host unmap waits for the thread's exit, still counts
// against the memory cap: the guest picks its sp, so it must not free memory
// it keeps.
func TestMunmapOwnStackCounted(t *testing.T) {
	root, exe := guestRoot(t, "munmapown")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	var out bytes.Buffer
	code, err := Run(ctx, exe, Config{RootFS: HostRoot(root), Args: []string{exe}, Stdout: &out, Stderr: &out, MaxBytes: 64 << 20})
	var n int
	if _, serr := fmt.Sscanf(out.String(), "regions %d", &n); err != nil || code != 0 || serr != nil {
		t.Fatalf("code=%d err=%v out=%q", code, err, out.String())
	}
	if n*16 > 64 {
		t.Fatalf("the guest kept %d MiB mapped under a 64 MiB cap", n*16)
	}
}
