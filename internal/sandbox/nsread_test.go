package sandbox

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

// read and pread on every /proc/self/ns/* handle fail with EINVAL, as on Linux,
// rather than reaching the generator a namespace link does not have.
func TestNsRead(t *testing.T) {
	root, exe := guestRoot(t, "nsread")
	var out bytes.Buffer
	code, err := Run(context.Background(), exe, Config{Args: []string{exe}, RootFS: HostRoot(root), Stdout: &out, Stderr: &out})
	if err != nil || code != 0 || !strings.Contains(out.String(), "NSREAD-OK") {
		t.Fatalf("code=%d err=%v out=%q", code, err, out.String())
	}
}
