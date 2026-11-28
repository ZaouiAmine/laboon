//go:build linux

package sandbox

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"
)

// TestMaxTasks checks that Config.MaxTasks holds the run's threads and its
// unreaped processes together, as a pids cgroup does, and that a reaped
// process gives its place back.
func TestMaxTasks(t *testing.T) {
	root, exe := guestRoot(t, "taskcap")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	var out bytes.Buffer
	code, err := Run(ctx, exe, Config{RootFS: HostRoot(root), Args: []string{exe}, Stdout: &out, Stderr: &out, MaxTasks: 8})
	s := out.String()
	if err != nil || code != 0 {
		t.Fatalf("code=%d err=%v out=%q", code, err, s)
	}
	// The main thread, 3 threads and 4 unreaped children are 8 tasks.
	if !strings.Contains(s, "threads 3 zombies 4 errno Resource temporarily unavailable") {
		t.Errorf("want 4 forks to fit beside 4 threads under a cap of 8, got %q", s)
	}
	if !strings.Contains(s, "after reaping: fork ok") {
		t.Errorf("a fork after reaping should succeed: %q", s)
	}
}
