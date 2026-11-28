//go:build darwin || linux || windows

package hostfs

import (
	"path/filepath"
	"testing"

	"github.com/samyfodil/laboon/core"
)

// TestOwnedDirInexactVersionsWhole checks that an owned tree whose host
// reaches one directory by several paths gives every directory the tree's one
// version, which a change through any path moves; an exact one moves only the
// version of the directory it changed.
func TestOwnedDirInexactVersionsWhole(t *testing.T) {
	for _, exact := range []bool{true, false} {
		root, err := filepath.EvalSymlinks(t.TempDir()) // the host walk refuses symlinks, as macOS's /var
		if err != nil {
			t.Fatal(err)
		}
		d := newOwnedDir(root, exact)
		dir, err := d.Create(d.Root(), "dir", core.CreateSpec{Kind: core.Dir, Mode: 0o755})
		if err != nil {
			t.Fatal(err)
		}
		other, dirGen := d.DirGen("Dir"), d.DirGen("dir")
		if _, err := d.Create(dir, "f", core.CreateSpec{Kind: core.Reg, Mode: 0o644}); err != nil {
			t.Fatal(err)
		}
		if d.DirGen("dir") == dirGen {
			t.Fatalf("exact=%v: a create left its directory's version", exact)
		}
		if moved := d.DirGen("Dir") != other; moved == exact {
			t.Fatalf("exact=%v: another directory's version moved=%v", exact, moved)
		}
	}
}
