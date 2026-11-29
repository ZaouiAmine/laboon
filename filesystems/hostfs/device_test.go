package hostfs

import (
	"path/filepath"
	"testing"

	"github.com/samyfodil/laboon/core"
)

var testDevices = []struct {
	name string
	spec core.CreateSpec
}{
	{"full", core.CreateSpec{Kind: core.Chardev, Mode: 0o640, Rdev: 1<<8 | 7}},
	{"loop3", core.CreateSpec{Kind: core.Blockdev, Mode: 0o604, Rdev: 7<<8 | 3}},
	{"fuse", core.CreateSpec{Kind: core.Chardev, Mode: 0o600, Rdev: 10<<8 | 229}},
}

func checkDevice(t *testing.T, what string, a core.Attr, s core.CreateSpec) {
	t.Helper()
	if a.Kind != s.Kind || a.Rdev != s.Rdev || a.Mode&0o7777 != s.Mode {
		t.Fatalf("%s: kind %v rdev %#x mode %o, want kind %v rdev %#x mode %o", what, a.Kind, a.Rdev, a.Mode, s.Kind, s.Rdev, s.Mode)
	}
}

func deviceDir(t *testing.T) (*HostDirFS, *core.MetaStore, string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := NewHostDirFS(root, NewRawHostFS(root))
	store := core.NewMetaStore()
	d.SetMeta(store)
	return d, store, root
}

// A device node made in a backend reports the kind, number and mode it was made
// with, by name and through a handle opened on it.
func TestDeviceCreateStat(t *testing.T) {
	d, _, _ := deviceDir(t)
	disk := NewDiskFS(t.TempDir())
	for _, fsys := range []core.FileSystem{d, disk} {
		for _, dv := range testDevices {
			n, err := fsys.Create(fsys.Root(), dv.name, dv.spec)
			if err != nil {
				t.Fatal(err)
			}
			a, err := n.Stat()
			if err != nil {
				t.Fatal(err)
			}
			checkDevice(t, dv.name, a, dv.spec)
			if fsys == core.FileSystem(disk) {
				continue
			}
			h, err := n.Open(0)
			if err != nil {
				t.Fatal(err)
			}
			info, err := h.Stat()
			h.Close()
			if err != nil {
				t.Fatal(err)
			}
			checkDevice(t, dv.name+" handle", info.Attr(), dv.spec)
		}
	}
}

// A device or file whose last name is removed while a handle holds it keeps its
// kind, number and mode for that handle, as an unlinked Linux inode does.
func TestUnlinkedKeepsAttrs(t *testing.T) {
	d, _, _ := deviceDir(t)
	nodes := append(testDevices[:1:1], testDevices[0])
	nodes[1].name, nodes[1].spec = "reg", core.CreateSpec{Kind: core.Reg, Mode: 0o640}
	for _, dv := range nodes {
		n, err := d.Create(d.Root(), dv.name, dv.spec)
		if err != nil {
			t.Fatal(err)
		}
		h, err := n.Open(0)
		if err != nil {
			t.Fatal(err)
		}
		defer h.Close()
		if err := d.Remove(d.Root(), dv.name, false); err != nil {
			t.Fatal(err)
		}
		info, err := h.Stat()
		if err != nil {
			t.Fatal(err)
		}
		checkDevice(t, dv.name+" unlinked", info.Attr(), dv.spec)
	}
}

// A kept upper persists its devices and fifos into the layer's sidecar, so a
// build that captures the layer, and the tree it is applied onto, still see
// them. A fifo the host made for real is neither opened nor copied (that blocks
// with no reader).
func TestPersistDevices(t *testing.T) {
	d, store, root := deviceDir(t)
	nodes := append(testDevices[:len(testDevices):len(testDevices)], testDevices[0])
	nodes[len(nodes)-1].name, nodes[len(nodes)-1].spec = "fifo", core.CreateSpec{Kind: core.Fifo, Mode: 0o640}
	for _, dv := range nodes {
		if _, err := d.Create(d.Root(), dv.name, dv.spec); err != nil {
			t.Fatal(err)
		}
	}
	l, err := NewLayer(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Persist(store); err != nil {
		t.Fatal(err)
	}
	if err := l.SaveMeta(); err != nil {
		t.Fatal(err)
	}
	l2, err := LayerFromDir(root)
	if err != nil {
		t.Fatal(err)
	}
	dst := t.TempDir()
	if err := l2.ApplyTo(dst); err != nil {
		t.Fatal(err)
	}
	l3, err := LayerFromDir(dst)
	if err != nil {
		t.Fatal(err)
	}
	for _, dv := range nodes {
		for _, l := range []*Layer{l2, l3} {
			a, ok := l.Stat("/" + dv.name)
			if !ok {
				t.Fatalf("%s missing from %s", dv.name, l.dir)
			}
			checkDevice(t, dv.name+" in "+l.dir, a, dv.spec)
		}
	}
}
