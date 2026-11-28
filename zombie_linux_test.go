package laboon

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestRunLeavesNoHostZombie: once Run returns, every host process the run
// made is reaped, however its guest left its children.
func TestRunLeavesNoHostZombie(t *testing.T) {
	for name, src := range map[string]string{
		"running-child":  "#include <unistd.h>\nint main(void) { if (fork() == 0) { sleep(600); _exit(5); } return 4; }\n",
		"unreaped-child": "#include <unistd.h>\nint main(void) { if (fork() == 0) _exit(5); sleep(1); return 4; }\n",
		"daemon": `#include <unistd.h>
#include <sys/wait.h>
int main(void) {
	pid_t p = fork();
	if (p == 0) { setsid(); if (fork() == 0) { sleep(600); _exit(0); } _exit(0); }
	waitpid(p, 0, 0);
	return 4;
}
`,
	} {
		t.Run(name, func(t *testing.T) {
			c := filepath.Join(t.TempDir(), "g.c")
			if err := os.WriteFile(c, []byte(src), 0o644); err != nil {
				t.Fatal(err)
			}
			prog := buildGuest(t, "g", c)
			before := hostChildren(t)
			for range 10 {
				if code, err := Run(context.Background(), prog); code != 4 || err != nil {
					t.Fatalf("code = %d, err = %v", code, err)
				}
			}
			if kids := hostChildren(t); len(kids) > len(before) {
				t.Fatalf("%d host processes left after 10 runs: %v", len(kids)-len(before), kids)
			}
		})
	}
}

// hostChildren lists the host processes whose parent is this one.
func hostChildren(t *testing.T) []string {
	ents, err := os.ReadDir("/proc")
	if err != nil {
		t.Fatal(err)
	}
	var kids []string
	for _, e := range ents {
		b, err := os.ReadFile("/proc/" + e.Name() + "/stat")
		if err != nil {
			continue
		}
		f := strings.Fields(string(b[bytes.LastIndexByte(b, ')')+1:])) // state ppid ...
		if len(f) > 1 && f[1] == strconv.Itoa(os.Getpid()) {
			kids = append(kids, e.Name()+" "+f[0])
		}
	}
	return kids
}
