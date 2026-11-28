package sandbox

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// imageMemfds counts the supervisor's open prepared-image memfds.
func imageMemfds(t *testing.T) int {
	t.Helper()
	es, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range es {
		if l, _ := os.Readlink(filepath.Join("/proc/self/fd", e.Name())); strings.HasPrefix(l, "/memfd:laboon-image") {
			n++
		}
	}
	return n
}

// TestImageMemfdClosed checks a program loaded twice in a run, which maps from
// a memfd the second time, leaves no memfd open once the run is over.
func TestImageMemfdClosed(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "tmp"), 0o777); err != nil {
		t.Fatal(err)
	}
	withBusybox(t, root)
	before := imageMemfds(t)
	var o bytes.Buffer
	code, err := Run(context.Background(), "/bin/busybox", Config{
		Args:   []string{"sh", "-c", "/bin/busybox echo one; /bin/busybox echo two"},
		Stdout: &o, Stderr: &o, RootFS: HostRoot(root),
	})
	if err != nil || code != 0 || o.String() != "one\ntwo\n" {
		t.Fatalf("code=%d err=%v out=%q", code, err, o.String())
	}
	if n := imageMemfds(t) - before; n != 0 {
		t.Fatalf("%d image memfds still open after the run", n)
	}
}
