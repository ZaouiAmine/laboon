package build

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	v1 "github.com/google/go-containerregistry/pkg/v1"
)

// ADD of a context symlink and a URL of the same base name: the download
// replaces the symlink the first source left in the layer, and never writes
// to where it points, outside the build.
func TestAddURLOverSymlink(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "FETCHED") }))
	defer srv.Close()
	top := t.TempDir()
	victim := filepath.Join(top, "victim")
	os.WriteFile(victim, []byte("ORIGINAL"), 0o644)
	ctx := filepath.Join(top, "ctx")
	os.Mkdir(ctx, 0o755)
	os.Symlink(victim, filepath.Join(ctx, "lnk"))
	root := filepath.Join(top, "root")
	os.Mkdir(root, 0o755)
	b := &builder{opt: Options{Context: ctx, Net: true}, work: top, root: root, cfg: &v1.Config{}}
	if _, err := b.copy(Instruction{Cmd: "ADD", Args: []string{"lnk", srv.URL + "/lnk", "/d/"}}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(victim); string(got) != "ORIGINAL" {
		t.Fatalf("ADD wrote the URL through the symlink, outside the build: %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(root, "d", "lnk")); string(got) != "FETCHED" {
		t.Fatalf("root/d/lnk = %q, want the download", got)
	}
}
