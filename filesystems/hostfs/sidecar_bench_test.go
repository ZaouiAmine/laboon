package hostfs

import (
	"fmt"
	"path/filepath"
	"testing"
)

// BenchmarkRootfsSidecar is what each build RUN pays to load a copied root's
// sidecar: 2000 files over 40 directories, with modes, owners and symlinks.
func BenchmarkRootfsSidecar(b *testing.B) {
	base := b.TempDir()
	src := filepath.Join(base, "root")
	l, err := NewLayer(src)
	if err != nil {
		b.Fatal(err)
	}
	must := func(err error) {
		b.Helper()
		if err != nil {
			b.Fatal(err)
		}
	}
	for d := range 40 {
		dir := fmt.Sprintf("/usr/d%d", d)
		must(l.Mkdir(dir, 0o755))
		for i := range 50 {
			p := fmt.Sprintf("%s/f%d", dir, i)
			if i%4 == 0 {
				must(l.Symlink(p, "../../bin/busybox", 0o777))
				continue
			}
			must(l.Put(p, 0o640, nil))
			must(l.SetOwner(p, 0, uint32(i)))
		}
	}
	must(l.SaveMeta())
	cp := filepath.Join(base, "copy")
	must(CopyTree(src, cp))
	for b.Loop() {
		RootfsDir(cp)
	}
}
