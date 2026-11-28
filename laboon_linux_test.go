package laboon

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// buildGuest compiles a static guest from C source, or skips the test.
func buildGuest(t *testing.T, name, src string) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), name)
	if b, err := exec.Command("gcc", "-O2", "-static", "-o", out, src).CombinedOutput(); err != nil {
		t.Skipf("static gcc unavailable: %v\n%s", err, b)
	}
	return out
}

func TestRunGuest(t *testing.T) {
	prog := buildGuest(t, "hello", "testdata/hello.c")
	var out bytes.Buffer
	code, err := Run(context.Background(), prog, WithArgs("world"), WithStdout(&out))
	if err != nil || code != 7 {
		t.Fatalf("code = %d, err = %v, out = %q", code, err, out.String())
	}
	if !strings.Contains(out.String(), "hello from "+prog+" on Linux") || !strings.Contains(out.String(), "argv[1]=world") {
		t.Fatalf("out = %q", out.String())
	}
}

func TestRWXAllowedByDefault(t *testing.T) {
	prog := buildGuest(t, "rwx", "testdata/rwx.c")
	for _, tc := range []struct {
		opts []Option
		want string
	}{{nil, "allowed"}, {[]Option{WithRejectRWX()}, "denied"}} {
		var out bytes.Buffer
		if _, err := Run(context.Background(), prog, append(tc.opts, WithStdout(&out))...); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), tc.want) {
			t.Fatalf("%d options: got %q, want %q", len(tc.opts), out.String(), tc.want)
		}
	}
}

func TestStartKill(t *testing.T) {
	src := filepath.Join(t.TempDir(), "sleeper.c")
	if err := os.WriteFile(src, []byte("#include <unistd.h>\nint main(void) { sleep(60); return 0; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := Start(context.Background(), buildGuest(t, "sleeper", src))
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	start := time.Now()
	p.Kill()
	code, err := p.Wait()
	if time.Since(start) > 10*time.Second {
		t.Fatalf("Wait took %v after Kill", time.Since(start))
	}
	if err == nil && code == 0 {
		t.Fatal("a killed guest reported success")
	}
}

// waitsAfterKill starts n runs of the C guest src, at most 10 at once, kills
// run i after delay(i), and counts the runs whose Wait does not return.
func waitsAfterKill(t *testing.T, src string, n int, delay func(int) time.Duration, also func(*Process)) int {
	t.Setenv("TMPDIR", t.TempDir())
	c := filepath.Join(t.TempDir(), "g.c")
	if err := os.WriteFile(c, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	prog := buildGuest(t, "g", c)
	var hung atomic.Int32
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p, err := Start(context.Background(), prog)
			if err != nil {
				t.Error(err)
				return
			}
			time.Sleep(delay(i))
			if also != nil {
				go also(p)
			}
			p.Kill()
			done := make(chan struct{})
			go func() { p.Wait(); close(done) }()
			select {
			case <-done:
			case <-time.After(20 * time.Second):
				hung.Add(1)
			}
		}()
		if i%10 == 9 {
			wg.Wait()
		}
	}
	wg.Wait()
	if runs, _ := filepath.Glob(filepath.Join(os.Getenv("TMPDIR"), "lc-run-*")); len(runs) > 0 && hung.Load() == 0 {
		t.Errorf("run dirs left behind: %v", runs)
	}
	return int(hung.Load())
}

// TestKillAtStartHang: a Kill in a run's first milliseconds, before pid 1 is
// registered, still ends the run.
func TestKillAtStartHang(t *testing.T) {
	hung := waitsAfterKill(t, "#include <unistd.h>\nint main(void) { sleep(60); return 0; }\n", 300,
		func(i int) time.Duration { return time.Duration(i%20) * 250 * time.Microsecond }, nil)
	if hung > 0 {
		t.Fatalf("%d of 300 runs killed at start never returned from Wait", hung)
	}
}

// TestKillRaces: Kill, with a Signal at the same time, at any point of a
// forking, threaded guest's life ends the run.
func TestKillRaces(t *testing.T) {
	hung := waitsAfterKill(t, `#include <unistd.h>
#include <pthread.h>
static void *spin(void *a) { for (;;) usleep(100); }
int main(void) {
	pthread_t t;
	pthread_create(&t, 0, spin, 0);
	for (int i = 0; i < 4; i++) if (fork() == 0) for (;;) usleep(100);
	usleep(50000);
	return 0;
}
`, 200, func(i int) time.Duration { return time.Duration(i%40) * time.Millisecond },
		func(p *Process) { p.Signal(os.Interrupt) })
	if hung > 0 {
		t.Fatalf("%d of 200 killed runs never returned from Wait", hung)
	}
}
