package sandbox

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"
)

// TestPage4K runs a guest linked for 4 KiB pages (testdata/page4k.c). Its
// segments are not congruent modulo the arm64 host's 16 KiB page, so there it
// runs in the VM, whose pages are Linux's 4 KiB; an x86-64 host process has
// 4 KiB pages of its own. Either way the guest sees 4 KiB pages and their
// protection.
func TestPage4K(t *testing.T) {
	root, exe := guestRoot(t, "page4k+musl")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	var out bytes.Buffer
	code, err := Run(ctx, exe, Config{Args: []string{exe}, RootFS: HostRoot(root), Stdout: &out, Stderr: &out})
	if err != nil || code != 0 || !strings.Contains(out.String(), "pagesize=4096\n") || !strings.Contains(out.String(), "page4k fails=0") {
		t.Fatalf("code=%d err=%v out=%q", code, err, out.String())
	}
}
