package hostfs

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/samyfodil/laboon/core"
)

// TestApplyToHardlink checks ApplyTo recreates a layer's hardlink as a hardlink
// in the materialized root, not two independent copies — so a build step that
// folds the layer in, and the next step reading it, see one shared inode.
func TestApplyToHardlink(t *testing.T) {
	l, err := NewLayer(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Put("a", 0o644, []byte("shared")); err != nil {
		t.Fatal(err)
	}
	if err := l.Hardlink("b", "a"); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := l.ApplyTo(root); err != nil {
		t.Fatal(err)
	}
	fa, err := os.Stat(filepath.Join(root, "a"))
	if err != nil {
		t.Fatal(err)
	}
	fb, err := os.Stat(filepath.Join(root, "b"))
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(fa, fb) {
		t.Fatal("ApplyTo materialized the hardlink as two independent files")
	}
}

// A layer whose directory replaces a symlink an earlier step left in root (a
// RUN that does rm /esc && mkdir /esc over ln -s /somewhere /esc) makes the
// directory in root: nothing is written through the symlink to where it
// points, outside root. The layer's entries that sort before its opaque
// marker, .bashrc for one, are the ones that used to land there.
func TestApplyToReplacesSymlink(t *testing.T) {
	for name, target := range map[string]string{"absolute": "", "relative": "../victim"} {
		t.Run(name, func(t *testing.T) {
			top := t.TempDir()
			victim := filepath.Join(top, "victim")
			os.Mkdir(victim, 0o755)
			os.WriteFile(filepath.Join(victim, ".bashrc"), []byte("ORIGINAL"), 0o644)
			root := filepath.Join(top, "root")
			os.Mkdir(root, 0o755)
			if target == "" {
				target = victim
			}
			os.Symlink(target, filepath.Join(root, "esc"))
			l, err := NewLayer(filepath.Join(top, "layer"))
			if err != nil {
				t.Fatal(err)
			}
			l.Put("esc/.bashrc", 0o644, []byte("PLANTED"))
			l.Put("esc/sub/x", 0o644, []byte("PLANTED"))
			l.SetOpaque("esc")
			if err := l.ApplyTo(root); err != nil {
				t.Fatal(err)
			}
			if b, _ := os.ReadFile(filepath.Join(victim, ".bashrc")); string(b) != "ORIGINAL" {
				t.Errorf("ApplyTo wrote %q through the symlink, outside root", b)
			}
			if ents, _ := os.ReadDir(victim); len(ents) != 1 {
				t.Errorf("ApplyTo created files outside root: %v", ents)
			}
			fi, err := os.Lstat(filepath.Join(root, "esc"))
			if b, _ := os.ReadFile(filepath.Join(root, "esc", "sub", "x")); err != nil || !fi.IsDir() || string(b) != "PLANTED" {
				t.Errorf("root/esc is not the layer's directory: %v %v %q", fi, err, b)
			}
		})
	}
}

// A directory whose sidecar name is a symlink, as an image can leave it, keeps
// the sidecar write inside: the symlink is replaced, its target untouched.
func TestSidecarSymlinkNotFollowed(t *testing.T) {
	m := map[string]*core.Override{"f": {HasOwner: true, Uid: 1000, Gid: 1000}}
	for name, save := range map[string]func(dir string) error{
		"SaveOverrides": func(dir string) error { return SaveOverrides(dir, m) },
		"Layer.SaveMeta": func(dir string) error {
			l, err := LayerFromDir(dir)
			if err != nil {
				return err
			}
			l.SetOwner("f", 1000, 1000)
			return l.SaveMeta()
		},
		"DiskFS.Save": func(dir string) error {
			d := NewDiskFS(dir)
			d.over["f"] = m["f"]
			return d.Save()
		},
	} {
		t.Run(name, func(t *testing.T) {
			top := t.TempDir()
			victim := filepath.Join(top, "victim")
			os.WriteFile(victim, []byte("ORIGINAL"), 0o644)
			dir := filepath.Join(top, "root")
			os.Mkdir(dir, 0o755)
			os.Symlink(victim, filepath.Join(dir, core.MetaFileName))
			if err := save(dir); err != nil {
				t.Fatal(err)
			}
			if b, _ := os.ReadFile(victim); string(b) != "ORIGINAL" {
				t.Errorf("the sidecar was written through its symlink, outside the dir: %q", b)
			}
			if fi, err := os.Lstat(filepath.Join(dir, core.MetaFileName)); err != nil || !fi.Mode().IsRegular() {
				t.Errorf("sidecar is not a regular file: %v %v", fi, err)
			}
		})
	}
}
