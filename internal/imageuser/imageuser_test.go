package imageuser

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/samyfodil/laboon/internal/sandbox"
)

func TestResolve(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "etc"), 0o755); err != nil {
		t.Fatal(err)
	}
	passwd := "root:x:0:0:root:/root:/bin/sh\nchrome:x:1000:1000:chrome:/home/chrome:/sbin/nologin\n"
	group := "root:x:0:\nchrome:x:1000:\naudio:x:29:chrome\nvideo:x:28:chrome\n"
	os.WriteFile(filepath.Join(root, "etc/passwd"), []byte(passwd), 0o644)
	os.WriteFile(filepath.Join(root, "etc/group"), []byte(group), 0o644)

	cases := []struct {
		spec string
		want *sandbox.UserID
	}{
		{"", nil},     // root
		{"root", nil}, // resolves to 0:0 -> root
		{"chrome", &sandbox.UserID{Uid: 1000, Gid: 1000, Groups: []uint32{29, 28}}},
		{"1000", &sandbox.UserID{Uid: 1000, Gid: 1000}},                             // numeric, gid defaults to uid
		{"1000:2000", &sandbox.UserID{Uid: 1000, Gid: 2000}},                        // explicit numeric gid
		{"chrome:audio", &sandbox.UserID{Uid: 1000, Gid: 29, Groups: []uint32{28}}}, // group override; 29 no longer supplementary
	}
	for _, c := range cases {
		got, err := Resolve(root, c.spec)
		if err != nil {
			t.Errorf("Resolve(%q): %v", c.spec, err)
			continue
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("Resolve(%q) = %+v, want %+v", c.spec, got, c.want)
		}
	}

	if _, err := Resolve(root, "ghost"); err == nil {
		t.Errorf("Resolve(ghost): want error for unknown user")
	}
}

func TestHome(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "etc"), 0o755); err != nil {
		t.Fatal(err)
	}
	passwd := "root:x:0:0:root:/root:/bin/sh\napp:x:1000:1000::/home/app:/bin/sh\nshort:x:1001:1001\nemp:x:1002:1002:::/bin/sh\n"
	if err := os.WriteFile(filepath.Join(root, "etc/passwd"), []byte(passwd), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ spec, want string }{
		{"", "/root"},
		{"root", "/root"},
		{"0", "/root"},
		{"app", "/home/app"},
		{"app:audio", "/home/app"},
		{"1000", "/home/app"},
		{"1000:5", "/home/app"},
		{"1001", ""},  // an entry with no home field
		{"emp", ""},   // a named entry with an empty home field
		{"4242", "/"}, // a numeric uid with no entry
	} {
		got, err := Home(root, c.spec)
		if err != nil || got != c.want {
			t.Errorf("Home(%q) = %q, %v; want %q", c.spec, got, err, c.want)
		}
	}
	if _, err := Home(root, "ghost"); err == nil {
		t.Error("Home(ghost): want an error for an unknown user")
	}

	// With no passwd file at all, root and a uid both get /, as under docker.
	empty := t.TempDir()
	if got, err := Home(empty, ""); err != nil || got != "/" {
		t.Errorf("Home without passwd, root = %q, %v", got, err)
	}
	if got, err := Home(empty, "7"); err != nil || got != "/" {
		t.Errorf("Home without passwd, uid 7 = %q, %v", got, err)
	}
}

// TestPasswdConfined checks that a symlink planted at /etc/passwd resolves
// inside the image root, never to the host file it names.
func TestPasswdConfined(t *testing.T) {
	host := t.TempDir()
	if err := os.WriteFile(filepath.Join(host, "passwd"), []byte("root:x:0:0::/host-secret:/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "etc"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(host, "passwd"), filepath.Join(root, "etc/passwd")); err != nil {
		t.Fatal(err)
	}
	if got, err := Home(root, ""); err != nil || got != "/" {
		t.Errorf("Home through a planted host link = %q, %v; want /", got, err)
	}
}
