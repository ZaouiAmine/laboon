//go:build unix

package oci

import (
	"archive/tar"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// ReadTar makes a layer's symlinks after its other entries, so neither a
// later entry of a symlink's name nor an entry under a symlinked directory
// may reach through the symlink to a file outside the layer directory.
func TestReadTarStaysInLayer(t *testing.T) {
	for _, c := range []struct {
		name string
		hdrs func(victim string) []tar.Header
	}{
		{"symlink then file", func(string) []tar.Header {
			return []tar.Header{
				{Name: "d", Typeflag: tar.TypeSymlink, Linkname: "../victim/file"},
				{Name: "d", Typeflag: tar.TypeReg, Mode: 0o777},
			}
		}},
		{"symlink then fifo", func(string) []tar.Header {
			return []tar.Header{
				{Name: "d", Typeflag: tar.TypeSymlink, Linkname: "../victim/file"},
				{Name: "d", Typeflag: tar.TypeFifo, Mode: 0o777},
			}
		}},
		{"symlink then device", func(string) []tar.Header {
			return []tar.Header{
				{Name: "d", Typeflag: tar.TypeSymlink, Linkname: "../victim/created"},
				{Name: "d", Typeflag: tar.TypeChar, Devmajor: 1, Devminor: 3, Mode: 0o666},
			}
		}},
		{"symlink under symlinked dir", func(string) []tar.Header {
			return []tar.Header{
				{Name: "a", Typeflag: tar.TypeSymlink, Linkname: "../victim"},
				{Name: "a/file", Typeflag: tar.TypeSymlink, Linkname: "planted"},
			}
		}},
		{"symlink under absolute symlinked dir", func(victim string) []tar.Header {
			return []tar.Header{
				{Name: "a", Typeflag: tar.TypeSymlink, Linkname: victim},
				{Name: "a/file", Typeflag: tar.TypeSymlink, Linkname: "planted"},
			}
		}},
		{"fifo under symlinked dir", func(string) []tar.Header {
			return []tar.Header{
				{Name: "a", Typeflag: tar.TypeSymlink, Linkname: "../victim"},
				{Name: "a/file", Typeflag: tar.TypeFifo, Mode: 0o777},
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			top := t.TempDir()
			victim := filepath.Join(top, "victim")
			os.Mkdir(victim, 0o755)
			os.WriteFile(filepath.Join(victim, "file"), []byte("HOST DATA"), 0o600)
			before := snapshot(t, victim)
			var buf bytes.Buffer
			tw := tar.NewWriter(&buf)
			for _, h := range c.hdrs(victim) {
				if err := tw.WriteHeader(&h); err != nil {
					t.Fatal(err)
				}
			}
			tw.Close()
			ReadTar(&buf, filepath.Join(top, "layer"))
			if after := snapshot(t, victim); after != before {
				t.Fatalf("a file outside the layer changed:\nbefore %s\nafter  %s", before, after)
			}
		})
	}
}

// A later entry replaces an earlier one of the same name, as it does when the
// layer is unpacked: the symlink it replaced is gone.
func TestReadTarLaterEntryWins(t *testing.T) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	tw.WriteHeader(&tar.Header{Name: "d", Typeflag: tar.TypeSymlink, Linkname: "elsewhere"})
	tw.WriteHeader(&tar.Header{Name: "d", Typeflag: tar.TypeReg, Mode: 0o640, Size: 2})
	tw.Write([]byte("hi"))
	tw.Close()
	dir := t.TempDir()
	l, err := ReadTar(&buf, dir)
	if err != nil {
		t.Fatal(err)
	}
	a, ok := l.Stat("d")
	if b, _ := os.ReadFile(filepath.Join(dir, "d")); !ok || a.Target != "" || a.Mode != 0o640 || string(b) != "hi" {
		t.Fatalf("d = %+v %q, want the regular file 0640 \"hi\"", a, b)
	}
}

// snapshot lists dir's entries with their mode and content or target.
func snapshot(t *testing.T, dir string) string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var s string
	for _, e := range ents {
		p := filepath.Join(dir, e.Name())
		fi, _ := os.Lstat(p)
		b, _ := os.ReadFile(p)
		if fi.Mode()&os.ModeSymlink != 0 {
			l, _ := os.Readlink(p)
			b = []byte("-> " + l)
		}
		s += fmt.Sprintf("%s %v %q; ", e.Name(), fi.Mode(), b)
	}
	return s
}
