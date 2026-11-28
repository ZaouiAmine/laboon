package sandbox

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/samyfodil/laboon/filesystems/hostfs"
)

// A rename across mounts fails with EXDEV, as Linux's does, so mv falls back to
// copying: it neither takes the run down nor moves the file into the wrong host
// directory.
func TestRenameCrossMount(t *testing.T) {
	root, exe := guestRoot(t, "xdevrename")
	rw, d2 := t.TempDir(), t.TempDir()
	for _, f := range []string{filepath.Join(rw, "a"), filepath.Join(d2, "b")} {
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	var out bytes.Buffer
	code, err := Run(ctx, exe, Config{
		Args:   []string{exe},
		RootFS: HostRoot(root),
		Mounts: []Mount{{Guest: "/rw", FS: hostfs.Dir(rw)}, {Guest: "/d2", FS: hostfs.Dir(d2)}},
		Stdout: &out, Stderr: &out,
	})
	if err != nil || code != 0 || !strings.Contains(out.String(), "XDEV-OK") {
		t.Errorf("code=%d err=%v out=%q", code, err, out.String())
	}
	for dir, want := range map[string]string{rw: "a", d2: "b"} {
		ents, _ := os.ReadDir(dir)
		if len(ents) != 1 || ents[0].Name() != want {
			t.Errorf("host %s holds %v, want only %s", dir, ents, want)
		}
	}
}
