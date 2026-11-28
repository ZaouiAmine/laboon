//go:build linux

package sandbox

import (
	"bytes"
	"context"
	"regexp"
	"strings"
	"testing"
	"time"
)

// TestMaxDisk checks that Config.MaxDisk holds the run's writable storage:
// a write past it is ENOSPC, an unlinked file gives its room back once no
// descriptor holds it, empty files and sparse sizes count, and a tmpfs mount
// shares the cap with the upper layer.
func TestMaxDisk(t *testing.T) {
	root, exe := guestRoot(t, "diskcap")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	var out bytes.Buffer
	code, err := Run(ctx, exe, Config{RootFS: HostRoot(root), Args: []string{exe}, Stdout: &out, Stderr: &out, MaxDisk: 8 << 20})
	s := out.String()
	if err != nil || code != 0 {
		t.Fatalf("code=%d err=%v out=%q", code, err, s)
	}
	// The file gets the cap but what /tmp and the files themselves cost.
	if !regexp.MustCompile(`/tmp/a: 81[0-9]{2} KiB, then No space left on device`).MatchString(s) {
		t.Errorf("want /tmp/a to fill to just under 8 MiB, then ENOSPC:\n%s", s)
	}
	for _, want := range []string{
		"refill same",
		"with 4 MiB held unlinked: less",
		"after closing it: same",
		"then No space left on device\nftruncate 1 TiB: No space left on device",
		"tmpfs shares the cap: yes",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("want %q in:\n%s", want, s)
		}
	}
}
