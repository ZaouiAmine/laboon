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
	"github.com/samyfodil/laboon/oci"
)

// A char device mknod'd inside a tmpfs mount must report its real type and
// number (char 1:3) on both path-stat and fstat — a container runtime (crun's
// reopen-dev-null) compares /dev/null's rdev against the stdio fds, and a
// device that looked like a plain rdev-0 file made it clobber the stdout pipe.
func TestTmpfsDevRdev(t *testing.T) {
	root, exe := guestRoot(t, "tmpfsdev")
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	var out bytes.Buffer
	code, err := Run(ctx, exe, Config{Args: []string{exe}, RootFS: HostRoot(root), Stdout: &out, Stderr: &out})
	got := out.String()
	if err != nil || code != 0 ||
		!strings.Contains(got, "path-stat: ischr=1 rdev=1:3") ||
		!strings.Contains(got, "fstat: ischr=1 rdev=1:3") {
		t.Fatalf("code=%d err=%v out=%q", code, err, got)
	}
}

// A mknod'd device whose guest rdev differs from the host device laboon backs it
// with must fstat with its OWN rdev, not the backing device's: /dev/full (1:7)
// is served by the host /dev/zero (1:5), so a naive fstat of the open fd leaks
// 1:5. The dfile carries the vfs-node stat (vinfo) so fstat reports 1:7. The
// null case above can't catch this — the host /dev/null is also 1:3.
func TestTmpfsFullDevFstat(t *testing.T) {
	root, exe := guestRoot(t, "fulldev")
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	var out bytes.Buffer
	code, err := Run(ctx, exe, Config{Args: []string{exe}, RootFS: HostRoot(root), Stdout: &out, Stderr: &out})
	if err != nil || code != 0 || !strings.Contains(out.String(), "FULLDEV-OK") {
		t.Fatalf("code=%d err=%v out=%q", code, err, out.String())
	}
}

// Every stat form of a mknod'd char or block device reports the type and
// number the guest gave mknod, never a host device's: by name and by fd, after
// chmod, link and rename, in the root overlay, /tmp and a tmpfs.
func TestMknodRdev(t *testing.T) {
	root, exe := guestRoot(t, "mknodrdev")
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	var out bytes.Buffer
	code, err := Run(ctx, exe, Config{Args: []string{exe}, RootFS: HostRoot(root), Stdout: &out, Stderr: &out})
	if err != nil || code != 0 || !strings.Contains(out.String(), "MKNODRDEV-OK") {
		t.Fatalf("code=%d err=%v out=%s", code, err, out.String())
	}
}

// Devices a run mknods survive into an image layer (the kept upper serialized
// to an OCI tar and applied onto a lower) and keep their own numbers when a
// later run sees them through the overlay, by name and by fd, across the
// copy-up a chmod and a rename make.
func TestMknodRdevImage(t *testing.T) {
	dir := t.TempDir()
	lower, upper1, merged, upper2 := filepath.Join(dir, "lower"), filepath.Join(dir, "upper1"), filepath.Join(dir, "merged"), filepath.Join(dir, "upper2")
	for _, d := range []string{filepath.Join(lower, "tmp"), upper1, upper2} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	exe := "/" + filepath.Base(buildGuest(t, lower, "mknodrdev"))
	run := func(root, upper string, args ...string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		defer cancel()
		var out bytes.Buffer
		code, err := Run(ctx, exe, Config{Args: append([]string{exe}, args...), RootFS: HostRoot(root), Upper: upper, Stdout: &out, Stderr: &out})
		if err != nil || code != 0 || !strings.Contains(out.String(), "MKNODRDEV-OK") {
			t.Fatalf("%v: code=%d err=%v out=%s", args, code, err, out.String())
		}
	}
	run(lower, upper1, "image")
	l1, err := hostfs.LayerFromDir(upper1)
	if err != nil {
		t.Fatal(err)
	}
	var tarBuf bytes.Buffer
	if err := oci.WriteTar(l1.ChangeSet(), &tarBuf); err != nil {
		t.Fatal(err)
	}
	l2, err := oci.ReadTar(&tarBuf, filepath.Join(dir, "reload"))
	if err != nil {
		t.Fatal(err)
	}
	if err := copyDir(lower, merged); err != nil {
		t.Fatal(err)
	}
	if err := l2.ApplyTo(merged); err != nil {
		t.Fatal(err)
	}
	run(merged, upper2, "/img/full:c:1:7", "/img/loop3:b:7:3", "/img/fuse:c:10:229", "/img/fifo:p:0:0", "/img/reg:r:0:0")
}
