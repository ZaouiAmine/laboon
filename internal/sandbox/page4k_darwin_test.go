package sandbox

import (
	"bytes"
	"context"
	"debug/elf"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestPage4K runs a guest linked for 4 KiB pages (testdata/page4k.c). Its
// segments are not congruent modulo the arm64 host's 16 KiB page, so there it
// runs in the VM, whose pages are Linux's 4 KiB; an x86-64 host process has
// 4 KiB pages of its own. Either way the guest sees 4 KiB pages and their
// protection.
func TestPage4K(t *testing.T) {
	root, exe := guestRoot(t, "page4k+musl")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	var out bytes.Buffer
	code, err := Run(ctx, exe, Config{Args: []string{exe}, RootFS: HostRoot(root), Stdout: &out, Stderr: &out})
	if err != nil || code != 0 || !strings.Contains(out.String(), "pagesize=4096\n") || !strings.Contains(out.String(), "page4k fails=0") {
		t.Fatalf("code=%d err=%v out=%q", code, err, out.String())
	}
}

// TestImageRWX runs a program whose PT_LOAD segments are all
// read+write+execute, which Linux maps as asked: its code stores into its
// data, from threads and a fork child too. With RejectRWX it does not load.
func TestImageRWX(t *testing.T) {
	for _, name := range []string{"signals", "signals+musl"} {
		root, prog := guestRoot(t, name)
		rwxImage(t, filepath.Join(root, prog))
		for _, reject := range []bool{false, true} {
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			var o bytes.Buffer
			code, err := Run(ctx, prog, Config{Args: []string{"signals"}, RootFS: HostRoot(root), Stdout: &o, Stderr: &o, RejectRWX: reject})
			cancel()
			ran := err == nil && code == 0 && !strings.Contains(o.String(), "FAIL") && strings.Contains(o.String(), "done fails=0")
			if ran == reject {
				t.Errorf("%s reject=%v: code=%d err=%v\n%s", name, reject, code, err, o.String())
			}
		}
	}
}

// rwxImage makes every PT_LOAD of the ELF at path read+write+execute.
func rwxImage(t *testing.T, path string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	f, err := elf.NewFile(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	phoff := binary.LittleEndian.Uint64(b[0x20:])
	phentsize := uint64(binary.LittleEndian.Uint16(b[0x36:]))
	for i, p := range f.Progs {
		if p.Type == elf.PT_LOAD {
			binary.LittleEndian.PutUint32(b[phoff+uint64(i)*phentsize+4:], uint32(elf.PF_R|elf.PF_W|elf.PF_X))
		}
	}
	if err := os.WriteFile(path, b, 0o755); err != nil {
		t.Fatal(err)
	}
}
