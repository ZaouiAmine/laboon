//go:build unix

package oci

import (
	"archive/tar"
	"bytes"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func tarOf(hs ...tar.Header) []byte {
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	for _, h := range hs {
		h.Format = tar.FormatPAX
		if h.Typeflag == tar.TypeReg {
			h.Size = 1
		}
		tw.WriteHeader(&h)
		if h.Typeflag == tar.TypeReg {
			tw.Write([]byte("x"))
		}
	}
	tw.Close()
	return b.Bytes()
}

// confined reports whether a layer cannot name anything above the directory
// that holds its extraction directory, even if extraction were broken: no
// absolute name or link target, and one ".." at most in the whole archive.
// What it can reach is then the fuzzer's own directory, where it looks.
func confined(data []byte) bool {
	ups := 0
	tr := tar.NewReader(bytes.NewReader(data))
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return true
		}
		if err != nil {
			return false
		}
		for _, p := range []string{h.Name, h.Linkname} {
			if path.IsAbs(p) || strings.ContainsRune(p, '\\') {
				return false
			}
			for _, c := range strings.Split(p, "/") {
				if c == ".." {
					ups++
				}
			}
		}
		if ups > 1 {
			return false
		}
	}
}

// An image layer (from a registry, untrusted) extracts only inside its
// directory: neither Unpack nor ReadTar creates, changes or links anything
// next to it.
func FuzzLayerTar(f *testing.F) {
	f.Add(tarOf(tar.Header{Name: "../escape", Typeflag: tar.TypeReg, Mode: 0o644}))
	f.Add(tarOf(
		tar.Header{Name: "a", Typeflag: tar.TypeSymlink, Linkname: ".."},
		tar.Header{Name: "a/escape", Typeflag: tar.TypeReg, Mode: 0o644},
	))
	f.Add(tarOf(
		tar.Header{Name: "s", Typeflag: tar.TypeSymlink, Linkname: "x"},
		tar.Header{Name: "h", Typeflag: tar.TypeLink, Linkname: "../canary"},
		tar.Header{Name: "./.wh..wh..opq", Typeflag: tar.TypeReg},
	))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 1<<16 || !confined(data) {
			return
		}
		top := t.TempDir()
		canary := filepath.Join(top, "canary")
		os.WriteFile(canary, []byte("CANARY"), 0o644)
		before, _ := os.Stat(canary)
		dir := filepath.Join(top, "u")
		os.Mkdir(dir, 0o755)
		Unpack(bytes.NewReader(data), dir, 1<<20)
		ReadTar(bytes.NewReader(data), filepath.Join(top, "l"))
		ents, _ := os.ReadDir(top)
		for _, e := range ents {
			switch e.Name() {
			case "canary", "u", "l":
			default:
				t.Fatalf("extraction created %q next to its directory", e.Name())
			}
		}
		after, err := os.Stat(canary)
		if b, _ := os.ReadFile(canary); err != nil || string(b) != "CANARY" || after.Mode() != before.Mode() || !os.SameFile(before, after) {
			t.Fatalf("extraction changed the file next to its directory")
		}
		if st, ok := after.Sys().(*syscall.Stat_t); ok && st.Nlink != 1 {
			t.Fatalf("extraction hard-linked the file next to its directory")
		}
	})
}
