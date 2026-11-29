package sandbox

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"
)

// A path-mutating syscall acts inside the chroot its path resolved under:
// swapping a path component for a symlink to the namespace root while a mkdir
// (mutateIn) or chmod (mutateAt) runs does not create or modify a file outside
// the jail. The guest watches the namespace root through a pre-chroot dirfd and
// reports an escape; a bounded re-walk refuses the swapped-in link.
func TestMutateSwapRace(t *testing.T) {
	for _, mode := range []string{"mkdir", "chmod", "stat"} {
		t.Run(mode, func(t *testing.T) {
			root, exe := guestRoot(t, "mutaterace")
			ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
			defer cancel()
			var out bytes.Buffer
			code, err := Run(ctx, exe, Config{Args: []string{exe, mode}, RootFS: HostRoot(root), Stdout: &out, Stderr: &out})
			if err != nil || code != 0 || !strings.Contains(out.String(), "MUTRACE-OK") {
				t.Fatalf("code=%d err=%v out=%q", code, err, out.String())
			}
		})
	}
}
