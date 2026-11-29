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

// A kept upper persists its devices into the layer's sidecar, so a build that
// captures the layer (and every later run over it) still sees the devices.
func TestPersistDevices(t *testing.T) {
	d, store, root := deviceDir(t)
	for _, dv := range testDevices {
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
	for _, dv := range testDevices {
		a, ok := l2.Stat("/" + dv.name)
		if !ok {
			t.Fatalf("%s missing from the layer", dv.name)
		}
		checkDevice(t, dv.name+" in layer", a, dv.spec)
	}
}
