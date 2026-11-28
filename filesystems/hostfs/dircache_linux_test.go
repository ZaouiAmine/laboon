package hostfs

import (
	"os"
	"path/filepath"
	"testing"
)

func openFds(t *testing.T) int {
	t.Helper()
	es, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Fatal(err)
	}
	return len(es)
}

// TestCacheKeepsParentOpen checks calls in one upper directory share one open
// parent, and a full flush closes it.
func TestCacheKeepsParentOpen(t *testing.T) {
	c, upper := cacheSetup(t)
	n := openFds(t)
	for _, name := range []string{"a", "b", "c"} {
		if err := c.hMkdir(filepath.Join(upper, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if got := openFds(t) - n; got != 1 {
		t.Fatalf("%d directories held open after three creates in one, want 1", got)
	}
	c.Changed()
	if got := openFds(t) - n; got != 0 {
		t.Fatalf("%d directories held open after a full flush", got)
	}
}
