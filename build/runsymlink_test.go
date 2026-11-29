//go:build linux || windows

package build

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/samyfodil/laboon/oci"
)

// TestRunKeepsSymlinks runs steps over a base image's symlinks, a copied one
// and one a RUN made, then carries them into a later stage and out of it with
// COPY --from: each stays the same link everywhere.
func TestRunKeepsSymlinks(t *testing.T) {
	if _, err := oci.Pull(context.Background(), "alpine:3.20", oci.Options{}); err != nil {
		t.Fatalf("base image: %v", err)
	}
	dir := t.TempDir()
	if err := os.Symlink("/etc/passwd", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	df := `FROM alpine:3.20 AS a
COPY link /link
RUN test -L /bin/sh && test "$(readlink /link)" = /etc/passwd && ln -s /etc/hosts /made
FROM a AS b
RUN test -L /bin/sh && test "$(readlink /link)" = /etc/passwd && test "$(readlink /made)" = /etc/hosts
FROM scratch
COPY --from=b /link /l
COPY --from=b /made /m
COPY --from=b /bin/sh /sh
`
	img := buildCtxImage(t, df, dir, "laboon-runlink:1")
	assertSymlink(t, img, "l", "/etc/passwd")
	assertSymlink(t, img, "m", "/etc/hosts")
	assertSymlink(t, img, "sh", "/bin/busybox")
}
