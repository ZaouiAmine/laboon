package sandbox

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"
)

// Namespaces that end give back what their netlink models held.
func TestNetnsGC(t *testing.T) {
	root, exe := guestRoot(t, "netnsgc")
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Second)
	defer cancel()
	var out bytes.Buffer
	code, err := Run(ctx, exe, Config{Args: []string{exe}, RootFS: HostRoot(root), Stdout: &out, Stderr: &out})
	if err != nil || code != 0 || !strings.Contains(out.String(), "NETNSGC-OK") {
		t.Fatalf("code=%d err=%v out=%q", code, err, out.String())
	}
}
