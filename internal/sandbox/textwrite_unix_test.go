//go:build linux || darwin

package sandbox

import (
	"bytes"
	"context"
	"testing"
)

// TestOwnCall: code in writable and executable memory calls into its own
// page with its stack there, so the call's push is a store into the page
// that runs it. Windows delivers an exception on the faulting thread's own
// stack, which a page that runs is not writable for, so the guest cannot take
// a fault with its stack there.
func TestOwnCall(t *testing.T) {
	root, prog := guestRoot(t, "owncall")
	var o bytes.Buffer
	code, err := Run(context.Background(), prog, Config{RootFS: HostRoot(root), Args: []string{"owncall"}, Stdout: &o, Stderr: &o})
	if err != nil || code != 0 || o.String() != "own call ok\n" {
		t.Fatalf("code=%d err=%v\n%s", code, err, o.String())
	}
}
