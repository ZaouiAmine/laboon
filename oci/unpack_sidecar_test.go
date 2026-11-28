//go:build unix

package oci

import (
	"archive/tar"
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/samyfodil/laboon/core"
)

// An image layer may name the metadata sidecar itself, as a symlink out of
// the rootfs; Unpack's sidecar write replaces it and leaves the target alone.
func TestUnpackSidecarSymlink(t *testing.T) {
	top := t.TempDir()
	victim := filepath.Join(top, "victim")
	os.WriteFile(victim, []byte("ORIGINAL"), 0o644)
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	tw.WriteHeader(&tar.Header{Name: core.MetaFileName, Typeflag: tar.TypeSymlink, Linkname: victim})
	tw.WriteHeader(&tar.Header{Name: "f", Typeflag: tar.TypeReg, Mode: 0o644, Uid: 1000, Gid: 1000})
	tw.Close()
	rootfs := filepath.Join(top, "rootfs")
	os.Mkdir(rootfs, 0o755)
	if err := Unpack(&buf, rootfs, 1<<20); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(victim); string(b) != "ORIGINAL" {
		t.Fatalf("Unpack wrote its sidecar through the image's symlink, outside the rootfs: %q", b)
	}
}
