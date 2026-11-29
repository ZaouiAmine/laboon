//go:build !windows

package hostfs

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/samyfodil/laboon/core"
)

// TestApplyToRealFifo checks a real fifo in a layer directory with no record of
// it lands in root as a fifo, kept as one when hardlinked, and never as an
// empty regular file.
func TestApplyToRealFifo(t *testing.T) {
	src := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(src, "f"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(src, "f"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(src, "f"), filepath.Join(src, "g")); err != nil {
		t.Fatal(err)
	}
	l, err := LayerFromDir(src)
	if err != nil {
		t.Fatal(err)
	}
	dst := t.TempDir()
	if err := l.ApplyTo(dst); err != nil {
		t.Fatal(err)
	}
	l2, err := LayerFromDir(dst)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"f", "g"} {
		a, ok := l2.Stat("/" + name)
		if !ok {
			t.Fatalf("%s missing", name)
		}
		checkDevice(t, name, a, core.CreateSpec{Kind: core.Fifo, Mode: 0o640})
	}
	fa, err := os.Lstat(filepath.Join(dst, "f"))
	if err != nil {
		t.Fatal(err)
	}
	fb, err := os.Lstat(filepath.Join(dst, "g"))
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(fa, fb) {
		t.Fatal("ApplyTo split the fifo's hardlink")
	}
}
