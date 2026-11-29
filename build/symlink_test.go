package build

import (
	"archive/tar"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/tarball"
)

// TestCopyFromStageSymlink copies a symlink into a stage, then out of it with
// COPY --from: the stage's root holds it in the host's own form, and the copy
// must still be the same link.
func TestCopyFromStageSymlink(t *testing.T) {
	dir := t.TempDir()
	if err := os.Symlink("/etc/passwd", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	df := `FROM scratch AS a
COPY link /link
FROM scratch
COPY --from=a /link /l2
COPY --from=a / /all/
`
	img := buildCtxImage(t, df, dir, "laboon-fromlink:1")
	assertSymlink(t, img, "l2", "/etc/passwd")
	assertSymlink(t, img, "all/link", "/etc/passwd")
}

func buildCtxImage(t *testing.T, df, dir, tag string) v1.Image {
	t.Helper()
	out := filepath.Join(t.TempDir(), "image.tar")
	if _, err := Build(context.Background(), strings.NewReader(df), Options{
		Context: dir, Tag: tag, Output: out, Stdout: os.Stderr, Stderr: os.Stderr,
	}); err != nil {
		t.Fatal(err)
	}
	ref, err := name.NewTag(tag)
	if err != nil {
		t.Fatal(err)
	}
	img, err := tarball.ImageFromPath(out, &ref)
	if err != nil {
		t.Fatal(err)
	}
	return img
}

// assertSymlink checks that the last entry for p in img's layers is a symlink
// to want.
func assertSymlink(t *testing.T, img v1.Image, p, want string) {
	t.Helper()
	hdr := entries(t, img)[p]
	if hdr == nil {
		t.Fatalf("%s missing from the image", p)
	}
	if hdr.Typeflag != tar.TypeSymlink || hdr.Linkname != want {
		t.Fatalf("%s = type %q link %q; want symlink %q", p, hdr.Typeflag, hdr.Linkname, want)
	}
}

// entries is the last header for each path in img's layers.
func entries(t *testing.T, img v1.Image) map[string]*tar.Header {
	t.Helper()
	layers, err := img.Layers()
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]*tar.Header{}
	for _, l := range layers {
		rc, err := l.Uncompressed()
		if err != nil {
			t.Fatal(err)
		}
		tr := tar.NewReader(rc)
		for {
			h, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			m[strings.TrimSuffix(strings.TrimPrefix(h.Name, "./"), "/")] = h
		}
		rc.Close()
	}
	return m
}
