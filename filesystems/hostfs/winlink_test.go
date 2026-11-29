package hostfs

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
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

// TestApplyToSymlinkRootfs proves a host symlink a layer holds (as COPY makes
// one) lands in a root in the root's own form and reads back as the same link
// through RootfsDir, there and in a copy of that root.
func TestApplyToSymlinkRootfs(t *testing.T) {
	up := t.TempDir()
	ns := namespace.NewNamespace(NewDirFS(up))
	loc, err := ns.Resolve("/", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := loc.FS.Create(loc.Node, "link", core.CreateSpec{Kind: core.Symlink, Target: "/etc/passwd"}); err != nil {
		t.Fatal(err)
	}
	l, err := LayerFromDir(up)
	if err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	root := filepath.Join(base, "root")
	if err := l.ApplyTo(root); err != nil {
		t.Fatal(err)
	}
	cp := filepath.Join(base, "copy")
	if err := CopyTree(root, cp); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{root, cp} {
		loc, err := namespace.NewNamespace(RootfsDir(dir)).Resolve("/link", false)
		if err != nil {
			t.Fatal(err)
		}
		a, err := loc.Node.Stat()
		if err != nil || a.Kind != core.Symlink || a.Target != "/etc/passwd" {
			t.Errorf("%s: link = %v %q, %v; want symlink /etc/passwd", dir, a.Kind, a.Target, err)
		}
		if got, err := loc.Node.Readlink(); err != nil || got != "/etc/passwd" {
			t.Errorf("%s: readlink = %q, %v; want /etc/passwd", dir, got, err)
		}
	}
}

// TestRootfsSidecarCopy proves a copied root's sidecar types every file it
// names, in nested directories and under names the host escapes, both from a
// root's own sidecar and from the <root>.lcmeta an unpacked image carries.
func TestRootfsSidecarCopy(t *testing.T) {
	base := t.TempDir()
	src := filepath.Join(base, "root")
	l, err := NewLayer(src)
	if err != nil {
		t.Fatal(err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	// A layer path names the host file, so a name the host escapes is given
	// escaped.
	esc := "/etc/" + filepath.Base(HostPath(string(filepath.Separator), "a:b."))
	must(l.Mkdir("/usr/lib/deep", 0o750))
	must(l.SetMode("/usr/lib/deep", 0o750))
	must(l.Put("/usr/lib/deep/su", 0o4755, []byte("x")))
	must(l.SetOwner("/usr/lib/deep/su", 0, 42))
	must(l.Put(esc, 0o600, nil))
	must(l.SetOwner(esc, 7, 8))
	must(l.Put("/bin/busybox", 0o755, []byte("x")))
	must(l.Symlink("/bin/sh", "busybox", 0o777))
	must(l.Symlink("/usr/lib/deep/abs", "/etc/a:b.", 0o777))
	must(l.Special("/dev/null", core.Chardev, 1<<8|3, 0o666))
	must(l.SaveMeta())
	must(os.MkdirAll(filepath.Join(src, "img"), 0o755))
	must(os.WriteFile(filepath.Join(src, "img", "f"), nil, 0o644))
	must(os.WriteFile(src+MetaSuffix, []byte("40711,3,4 img\n100640,5,6 img/f\n"), 0o644))
	cp := filepath.Join(base, "copy")
	must(CopyTree(src, cp))

	ns := namespace.NewNamespace(RootfsDir(cp))
	for _, w := range []struct {
		p        string
		kind     core.Kind
		mode     uint32
		uid, gid uint32
		target   string
		rdev     uint64
	}{
		{p: "/usr/lib/deep", kind: core.Dir, mode: 0o750},
		{p: "/usr/lib/deep/su", kind: core.Reg, mode: 0o4755, gid: 42},
		{p: "/etc/a:b.", kind: core.Reg, mode: 0o600, uid: 7, gid: 8},
		{p: "/bin/sh", kind: core.Symlink, mode: 0o777, target: "busybox"},
		{p: "/usr/lib/deep/abs", kind: core.Symlink, mode: 0o777, target: "/etc/a:b."},
		{p: "/dev/null", kind: core.Chardev, mode: 0o666, rdev: 1<<8 | 3},
		{p: "/img", kind: core.Dir, mode: 0o711, uid: 3, gid: 4},
		{p: "/img/f", kind: core.Reg, mode: 0o640, uid: 5, gid: 6},
	} {
		loc, err := ns.Resolve(w.p, false)
		if err != nil {
			t.Errorf("%s: %v", w.p, err)
			continue
		}
		a, err := loc.Node.Stat()
		if err != nil {
			t.Errorf("%s: %v", w.p, err)
			continue
		}
		if a.Kind != w.kind || a.Mode != w.mode || a.Uid != w.uid || a.Gid != w.gid || a.Target != w.target || a.Rdev != w.rdev {
			t.Errorf("%s = kind %v mode %o owner %d:%d target %q rdev %#x; want kind %v mode %o owner %d:%d target %q rdev %#x",
				w.p, a.Kind, a.Mode, a.Uid, a.Gid, a.Target, a.Rdev, w.kind, w.mode, w.uid, w.gid, w.target, w.rdev)
		}
	}
}

// TestSidecarIDs proves the identities LoadSidecar resolves a tree's names to
// are the ones the backend's nodes report.
func TestSidecarIDs(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"a/b", "c"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"a/x", "a/b/y", "c/z", "top"} {
		if err := os.WriteFile(filepath.Join(root, f), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	f := Dir(root).(*HostDirFS)
	id := f.sidecarIDs()
	for _, p := range []string{"", "a", "a/b", "a/x", "a/b/y", "c", "c/z", "top"} {
		n, err := f.node(p)
		if err != nil {
			t.Fatal(err)
		}
		got, ok := id(p)
		if !ok || got != n.ID() {
			t.Errorf("%q: id %v, %v; node %v", p, got, ok, n.ID())
		}
	}
	if _, ok := id("a/missing"); ok {
		t.Error("a/missing: found")
	}
	l, ok := f.h.(idLister)
	if ok != (runtime.GOOS == "windows") {
		t.Fatalf("host backend lists ids: %v", ok)
	}
	if ok {
		listed := l.hIDs()
		for _, p := range []string{"a", "a/b", "a/x", "a/b/y", "c", "c/z", "top"} {
			n, err := f.node(p)
			if err != nil {
				t.Fatal(err)
			}
			if got, ok := listed(f.hp(p)); !ok || got != n.ID() {
				t.Errorf("%q: listed %v, %v; node %v", p, got, ok, n.ID())
			}
		}
	}

	// A lister's answer is taken as given, and a name it does not answer for,
	// or the root, is looked up.
	marked := core.NodeID{Dev: 1<<63 | 1, Ino: 1<<63 | 2}
	fake := &fakeLister{HostFS: f.h, ids: map[string]core.NodeID{f.hp("a/x"): marked}}
	g := NewHostDirFS(f.root, fake)
	g.SetConfine(true)
	id = g.sidecarIDs()
	if got, ok := id("/a/./x"); !ok || got != marked {
		t.Errorf("a/x: id %v, %v; want the listed %v", got, ok, marked)
	}
	for _, p := range []string{"", "a", "a/b/y", "top"} {
		n, err := g.node(p)
		if err != nil {
			t.Fatal(err)
		}
		if got, ok := id(p); !ok || got != n.ID() {
			t.Errorf("%q: id %v, %v; node %v", p, got, ok, n.ID())
		}
	}
	if _, ok := id("a/missing"); ok {
		t.Error("a/missing: found")
	}
	if want := []string{f.hp("a/x"), f.hp("a"), f.hp("a/b/y"), f.hp("top"), f.hp("a/missing")}; !slices.Equal(fake.asked, want) {
		t.Errorf("lister asked %q, want %q", fake.asked, want)
	}
}

type fakeLister struct {
	HostFS
	ids   map[string]core.NodeID
	asked []string
}

func (l *fakeLister) hIDs() func(hp string) (core.NodeID, bool) {
	return func(hp string) (core.NodeID, bool) {
		l.asked = append(l.asked, hp)
		id, ok := l.ids[hp]
		return id, ok
	}
}
