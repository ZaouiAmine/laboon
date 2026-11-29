package hostfs

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/samyfodil/laboon/core"
	"github.com/samyfodil/laboon/internal/namespace"
)

func TestHostLinkRoundTrip(t *testing.T) {
	for _, tgt := range []string{"/etc/passwd", "../lib/x.so", "busybox", `a\b`, "c:d", "dot./x", "/", "", "a//b"} {
		if got := GuestLink(HostLink(tgt)); got != tgt {
			t.Errorf("GuestLink(HostLink(%q)) = %q", tgt, got)
		}
	}
}

// TestDirFSSymlinkTarget proves a symlink made through the host-directory
// backends reads back the Linux target it was given, on every host.
func TestDirFSSymlinkTarget(t *testing.T) {
	dir := t.TempDir()
	linkTargets(t, NewDiskFS(t.TempDir()))
	linkTargets(t, NewDirFS(dir))
	l, err := LayerFromDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if a, ok := l.Stat("abs"); !ok || a.Kind != core.Symlink || a.Target != "/etc/passwd" || a.Mode != 0o777 {
		t.Errorf("layer abs = %v %q %o, %v; want symlink /etc/passwd 0777", a.Kind, a.Target, a.Mode, ok)
	}
}

func linkTargets(t *testing.T, fs core.FileSystem) {
	ns := namespace.NewNamespace(fs)
	for name, tgt := range map[string]string{"abs": "/etc/passwd", "rel": "../lib/ld.so", "bs": `x\y`} {
		loc, err := ns.Resolve("/", true)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := loc.FS.Create(loc.Node, name, core.CreateSpec{Kind: core.Symlink, Target: tgt}); err != nil {
			t.Fatalf("symlink %s: %v", name, err)
		}
		l, err := ns.Resolve("/"+name, false)
		if err != nil {
			t.Fatal(err)
		}
		got, err := l.Node.Readlink()
		if err != nil || got != tgt {
			t.Errorf("readlink %s = %q, %v; want %q", name, got, err, tgt)
		}
		a, err := l.Node.Stat()
		if err != nil || a.Kind != core.Symlink || a.Target != tgt {
			t.Errorf("stat %s = %v %q, %v; want symlink %q", name, a.Kind, a.Target, err, tgt)
		}
	}
}

// TestCopyTreeNTFSRoot proves a root laid out for NTFS (a placeholder symlink
// typed in <root>.lcmeta) keeps its symlinks and modes when copied and when
// read as a layer.
func TestCopyTreeNTFSRoot(t *testing.T) {
	base := t.TempDir()
	src := filepath.Join(base, "rootfs")
	if err := os.MkdirAll(filepath.Join(src, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "bin", "busybox"), []byte("\x7fELF"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "bin", "sh"), []byte("/bin/busybox"), 0o600); err != nil {
		t.Fatal(err)
	}
	meta := "40755 bin\n100750,0,42 bin/busybox\n120777 bin/sh\n"
	if err := os.WriteFile(src+MetaSuffix, []byte(meta), 0o600); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(base, "copy")
	if err := CopyTree(src, dst); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{src, dst} {
		l, err := LayerFromDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		a, ok := l.Stat("bin/sh")
		if !ok || a.Kind != core.Symlink || a.Target != "/bin/busybox" {
			t.Errorf("%s: bin/sh = %v %q, %v; want symlink /bin/busybox", dir, a.Kind, a.Target, ok)
		}
		a, ok = l.Stat("bin/busybox")
		if !ok || a.Kind != core.Reg || a.Mode != 0o750 || a.Gid != 42 {
			t.Errorf("%s: bin/busybox = %v %o gid %d, %v; want regular 0750 gid 42", dir, a.Kind, a.Mode, a.Gid, ok)
		}
	}
}
