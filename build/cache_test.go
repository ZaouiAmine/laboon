//go:build linux

package build

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/tarball"

	"github.com/samyfodil/laboon/oci"
)

// countCache wraps a real Cache and counts hits and puts, so a test can see
// whether a rebuild reused layers or re-ran steps. It wraps DirCache rather than
// holding layers directly, because a Cache must capture content durably (a
// freshly built layer is backed by a temp file the build deletes afterward).
type countCache struct {
	inner      Cache
	hits, puts int
}

func (c *countCache) Get(key string) (v1.Layer, bool) {
	l, ok := c.inner.Get(key)
	if ok {
		c.hits++
	}
	return l, ok
}

func (c *countCache) Put(key string, layer v1.Layer) error {
	c.puts++
	return c.inner.Put(key, layer)
}

// TestBuildCache checks the layer cache: a first build populates it, an identical
// rebuild reuses every step (all hits, no new runs) and yields the same image,
// and changing a step misses it and everything after it.
func TestBuildCache(t *testing.T) {
	ctx := context.Background()
	if _, err := oci.Pull(ctx, "alpine:3.20", oci.Options{}); err != nil {
		t.Skipf("base image unavailable: %v", err)
	}
	df := `FROM alpine:3.20
RUN echo one > /a
RUN echo two > /b
`
	dc, _ := NewDirCache(t.TempDir())
	c := &countCache{inner: dc}
	h1, err := Build(ctx, strings.NewReader(df), Options{Tag: "laboon-cache:1", Cache: c})
	if err != nil {
		t.Fatal(err)
	}
	if c.puts != 2 || c.hits != 0 {
		t.Fatalf("first build: puts=%d hits=%d, want 2 puts / 0 hits", c.puts, c.hits)
	}

	// Identical rebuild: both RUN steps are cache hits, no new runs, same image.
	c.hits, c.puts = 0, 0
	h2, err := Build(ctx, strings.NewReader(df), Options{Tag: "laboon-cache:1", Cache: c})
	if err != nil {
		t.Fatal(err)
	}
	if h2 != h1 {
		t.Errorf("cached rebuild digest %v != %v", h2, h1)
	}
	if c.hits != 2 || c.puts != 0 {
		t.Errorf("rebuild: hits=%d puts=%d, want 2 hits / 0 puts", c.hits, c.puts)
	}

	// Change the first RUN: it misses, and the second RUN misses too (its chain
	// key changed), so both re-run.
	c.hits, c.puts = 0, 0
	df2 := `FROM alpine:3.20
RUN echo ONE > /a
RUN echo two > /b
`
	if _, err := Build(ctx, strings.NewReader(df2), Options{Tag: "laboon-cache:1", Cache: c}); err != nil {
		t.Fatal(err)
	}
	if c.hits != 0 || c.puts != 2 {
		t.Errorf("changed-step rebuild: hits=%d puts=%d, want 0 hits / 2 puts (cascade)", c.hits, c.puts)
	}
}

// TestBuildCacheFormat seeds a cache the way a laboon from before cache
// formats keyed it (sha256 of prev, instruction and content), with the layer
// such a laboon wrote for "RUN id -u" before RUN honoured USER: a uid file
// written as root. The build must miss those entries, run its steps as the
// user and cache them under the current keys.
func TestBuildCacheFormat(t *testing.T) {
	ctx := context.Background()
	base, err := oci.Pull(ctx, "alpine:3.20", oci.Options{})
	if err != nil {
		t.Fatalf("base image: %v", err)
	}
	df := `FROM alpine:3.20
RUN adduser -D app
USER app
RUN id -u > /tmp/uid
`
	ins, err := Parse(strings.NewReader(df))
	if err != nil {
		t.Fatal(err)
	}
	dc, err := NewDirCache(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	stale := t.TempDir()
	if err := os.MkdirAll(filepath.Join(stale, "tmp"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stale, "tmp", "uid"), []byte("0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	layer, err := layerFromDir(stale, filepath.Join(t.TempDir(), "stale.tar"))
	if err != nil {
		t.Fatal(err)
	}
	key := base.Digest
	for _, in := range ins[1:] {
		h := sha256.New()
		fmt.Fprintf(h, "%s\x00%s\x00%s", key, canonicalInstr(in), "")
		key = hex.EncodeToString(h.Sum(nil))
		if producesLayer(in.Cmd) {
			if err := dc.Put(key, layer); err != nil {
				t.Fatal(err)
			}
		}
	}

	c := &countCache{inner: dc}
	for _, want := range []struct{ hits, puts int }{{0, 2}, {2, 0}} {
		c.hits, c.puts = 0, 0
		out := filepath.Join(t.TempDir(), "image.tar")
		if _, err := Build(ctx, strings.NewReader(df), Options{Tag: "laboon-cache:fmt", Output: out, Cache: c}); err != nil {
			t.Fatal(err)
		}
		if c.hits != want.hits || c.puts != want.puts {
			t.Errorf("hits=%d puts=%d, want %d hits / %d puts", c.hits, c.puts, want.hits, want.puts)
		}
		ref, err := name.NewTag("laboon-cache:fmt")
		if err != nil {
			t.Fatal(err)
		}
		img, err := tarball.ImageFromPath(out, &ref)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(fileBody(t, img, "tmp/uid")); got != "1000" {
			t.Errorf("tmp/uid = %q, want 1000 (RUN as app)", got)
		}
	}
}
