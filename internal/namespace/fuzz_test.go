package namespace

import (
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	. "github.com/samyfodil/laboon/core"
	"github.com/samyfodil/laboon/filesystems/hostfs"
	"github.com/samyfodil/laboon/filesystems/memfs"
)

// Path resolution as a property check: a guest path, through a guest-chosen
// symlink, never reaches a file outside the namespace's root. The root is a
// confined host directory (hostfs.Dir, what WithMount uses) with a sibling
// directory holding a sentinel only an escape can read; a memfs is mounted
// inside. It only reads, and writes only its own temporary directory.
func FuzzResolveConfined(f *testing.F) {
	top := f.TempDir()
	root, outside := filepath.Join(top, "root"), filepath.Join(top, "outside")
	for _, d := range []string{root + "/a/b", root + "/mnt", outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			f.Fatal(err)
		}
	}
	os.WriteFile(outside+"/secret", []byte("OUTSIDE"), 0o644)
	os.WriteFile(root+"/a/inside", []byte("INSIDE"), 0o644)
	os.Symlink("../outside", root+"/a/up")   // host symlink climbing out
	os.Symlink(outside, root+"/abs")         // absolute host path
	os.Symlink("b/../../..", root+"/a/ladd") // ladder through a subdir

	for _, s := range [][2]string{
		{"/fz/secret", "../outside"}, {"/a/up/secret", ""}, {"/abs/secret", ""},
		{"/mnt/l/secret", ""}, {"/fz", "/../../outside/secret"}, {"/a/ladd/outside/secret", ""},
		{"/fz/../outside/secret", "a/b"}, {"/proc/../fz", "mnt/../../outside/secret"},
	} {
		f.Add(s[0], s[1], true)
	}
	f.Fuzz(func(t *testing.T, p, target string, follow bool) {
		if len(p) > 512 || len(target) > 256 || strings.ContainsRune(p+target, 0) || target == "" {
			return
		}
		link := root + "/fz"
		os.Remove(link)
		if err := os.Symlink(target, link); err != nil {
			return
		}
		mfs := memfs.NewMemFS()
		mfs.Create(mfs.Root(), "l", CreateSpec{Kind: Symlink, Target: target})
		ns := NewNamespace(hostfs.Dir(root))
		ns.MountShadow("/mnt", mfs)
		for range 2 { // the second walk may come from the resolve cache
			loc, err := ns.Resolve(p, follow)
			if err != nil {
				return
			}
			if loc.Path != "" && (loc.Path[0] != '/' || path.Clean(loc.Path) != loc.Path) {
				t.Fatalf("Resolve(%q) via fz->%q: path %q is not clean absolute", p, target, loc.Path)
			}
			if loc.Node.Kind() != Reg {
				continue
			}
			fh, err := loc.Node.Open(os.O_RDONLY)
			if err != nil {
				continue
			}
			b, _ := io.ReadAll(io.NewSectionReader(fh, 0, 64))
			fh.Close()
			if string(b) == "OUTSIDE" {
				t.Fatalf("ESCAPE: Resolve(%q, %v) via fz->%q read the file outside the root (loc.Path %q)", p, follow, target, loc.Path)
			}
		}
	})
}
