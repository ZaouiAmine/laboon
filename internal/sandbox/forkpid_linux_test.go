package sandbox

import (
	"bytes"
	"context"
	"os/exec"
	"strconv"
	"syscall"
	"testing"
	"time"
)

// A guest that rewrites its forked children's check-in on the shared channel
// page cannot point the supervisor at a host process outside the run.
func TestForkPidForged(t *testing.T) {
	victim := exec.Command("sleep", "300")
	if err := victim.Start(); err != nil {
		t.Fatal(err)
	}
	defer victim.Process.Kill()
	exe := guestPath(t, "forkpid")
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	var out bytes.Buffer
	code, err := Run(ctx, exe, Config{
		Args:   []string{exe, strconv.Itoa(victim.Process.Pid)},
		Stdout: &out, Stderr: &out,
	})
	if victim.Process.Signal(syscall.Signal(0)) != nil {
		t.Errorf("the supervisor signalled host pid %d, which the guest named as its child", victim.Process.Pid)
	}
	if err != nil || code != 0 {
		t.Fatalf("code=%d err=%v out=%q", code, err, out.String())
	}
}
