package sandbox

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"
)

// TestPage4KHigh runs page4k linked as a static non-PIE far above 4 GiB, which
// the VM cannot hold, so it runs natively at 16 KiB pages: the page where its
// code ends and its data starts is emulated read+write+execute. Its threads
// store into that data, and its fork child copies the image with the islands
// after it.
func TestPage4KHigh(t *testing.T) {
	root, exe := guestRoot(t, "page4khi")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	var out bytes.Buffer
	code, err := Run(ctx, exe, Config{Args: []string{exe}, RootFS: HostRoot(root), Stdout: &out, Stderr: &out})
	if err != nil || code != 0 || !strings.Contains(out.String(), "pagesize=16384\n") || !strings.Contains(out.String(), "page4k fails=0") {
		t.Fatalf("code=%d err=%v out=%q", code, err, out.String())
	}
}
