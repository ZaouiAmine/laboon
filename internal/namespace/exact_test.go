package namespace

import (
	"errors"
	"io/fs"
	"testing"

	. "github.com/samyfodil/laboon/core"
	"github.com/samyfodil/laboon/filesystems/memfs"
)

// ResolveExact takes a path Walk.Path made symlink-free and refuses to follow
// a symlink swapped onto it since: the walk must end on the path it was given.
func TestResolveExact(t *testing.T) {
	fsys := memfs.NewMemFS()
	root := fsys.Root()
	etc, _ := fsys.Create(root, "etc", CreateSpec{Kind: Dir, Mode: 0o755})
	writeMem(t, fsys, etc, "shadow", "ROOTONLY")
	tmp, _ := fsys.Create(root, "tmp", CreateSpec{Kind: Dir, Mode: 0o777})
	if _, err := fsys.Create(tmp, "d", CreateSpec{Kind: Symlink, Target: "/etc"}); err != nil {
		t.Fatal(err)
	}
	ns := NewNamespace(fsys)
	cases := []struct {
		p      string
		follow bool
		want   error
	}{
		{"/", false, nil},
		{"/etc/shadow", false, nil},
		{"/tmp/d", false, nil}, // the final link itself, not followed
		{"/tmp/d", true, ErrStale},
		{"/tmp/d/shadow", false, ErrStale},
		{"/tmp/d/missing", false, fs.ErrNotExist},
		{"/tmp/none", false, fs.ErrNotExist},
	}
	for _, c := range cases {
		_, err := ns.ResolveExact(c.p, c.follow)
		if (c.want == nil) != (err == nil) || c.want != nil && !errors.Is(err, c.want) {
			t.Errorf("ResolveExact(%q, %v) = %v, want %v", c.p, c.follow, err, c.want)
		}
	}
	// A plain Resolve still follows the link.
	if loc, err := ns.Resolve("/tmp/d/shadow", false); err != nil || loc.Path != "/etc/shadow" {
		t.Errorf("Resolve = %q, %v", loc.Path, err)
	}
}
