package sandbox

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/samyfodil/laboon/filesystems/hostfs"
	"github.com/samyfodil/laboon/filesystems/readonly"
)

// A read-only host bind refuses every change with EROFS, whichever syscall
// makes it and through a guest re-bind too, and the host files stay as they
// were.
func TestReadOnlyMount(t *testing.T) {
	root, exe := guestRoot(t, "romount")
	host := t.TempDir()
	for _, d := range []string{"d", "e"} {
		if err := os.Mkdir(filepath.Join(host, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Unix(1700000000, 0)
	files := []string{filepath.Join(host, "f"), filepath.Join(host, "d", "f")}
	modes := map[string]os.FileMode{}
	for _, f := range files {
		if err := os.WriteFile(f, []byte("original"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(f, old, old); err != nil {
			t.Fatal(err)
		}
		fi, err := os.Stat(f)
		if err != nil {
			t.Fatal(err)
		}
		modes[f] = fi.Mode()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	var out bytes.Buffer
	code, err := Run(ctx, exe, Config{
		Args:   []string{exe},
		RootFS: HostRoot(root),
		Mounts: []Mount{{Guest: "/ro", FS: readonly.ReadOnly(hostfs.Dir(host))}},
		Stdout: &out, Stderr: &out,
	})
	if err != nil || code != 0 || !strings.Contains(out.String(), "RO-OK") {
		t.Errorf("code=%d err=%v out=%q", code, err, out.String())
	}
	for _, f := range files {
		fi, err := os.Stat(f)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(f)
		if string(b) != "original" || fi.Mode() != modes[f] || !fi.ModTime().Equal(old) {
			t.Errorf("host %s changed: %q mode %v mtime %v", f, b, fi.Mode(), fi.ModTime())
		}
	}
	ents, _ := os.ReadDir(host)
	if len(ents) != 3 {
		t.Errorf("host dir holds %d entries, want 3", len(ents))
	}
}
