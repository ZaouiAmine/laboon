package laboon

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"golang.org/x/sys/unix"
)

// TestStubExecFdClobber: the stub starts whatever fds the caller holds. A
// file passed below its slot in the stub (stderr on fd 1) is moved in the
// child to one past the highest fd passed, which with the caller's fds 3-9
// taken all but a few can be the very fd the stub is exec'd from.
func TestStubExecFdClobber(t *testing.T) {
	src := filepath.Join(t.TempDir(), "true.c")
	if err := os.WriteFile(src, []byte("int main(void) { return 3; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	prog := buildGuest(t, "true", src)
	low, err := unix.Open(os.DevNull, unix.O_RDONLY|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	null, err := unix.FcntlInt(uintptr(low), unix.F_DUPFD_CLOEXEC, 100) // out of the way of fds 3-9
	unix.Close(low)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(null)
	for holes := 1; holes <= 7; holes++ {
		var held []int
		for fd := 3; fd < 10; fd++ {
			if _, err := unix.FcntlInt(uintptr(fd), unix.F_GETFD, 0); err != nil {
				if err := unix.Dup3(null, fd, unix.O_CLOEXEC); err != nil {
					t.Fatal(err)
				}
				held = append(held, fd)
			}
		}
		if holes > len(held) {
			break
		}
		for _, fd := range held[len(held)-holes:] {
			unix.Close(fd)
		}
		held = held[:len(held)-holes]
		code, err := Run(context.Background(), prog, WithStdin(os.Stdin), WithStdout(os.Stdout), WithStderr(os.Stdout))
		for _, fd := range held {
			unix.Close(fd)
		}
		if code != 3 || err != nil {
			t.Fatalf("with fds 3-9 held but the top %d: code = %d, err = %v", holes, code, err)
		}
	}
}

// TestStubExecFdClobberConcurrent: the same move with runs started together,
// where another run closing its files leaves free fds below this run's stub
// fd for the files it opens after it.
func TestStubExecFdClobberConcurrent(t *testing.T) {
	src := filepath.Join(t.TempDir(), "true.c")
	if err := os.WriteFile(src, []byte("int main(void) { return 3; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	prog := buildGuest(t, "true", src)
	const workers, runs = 8, 40
	errs := make(chan error, workers*runs)
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range runs {
				code, err := Run(context.Background(), prog, WithStdin(os.Stdin), WithStdout(os.Stdout), WithStderr(os.Stdout))
				if code != 3 || err != nil {
					errs <- fmt.Errorf("code = %d, err = %v", code, err)
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	n := 0
	for err := range errs {
		if n++; n <= 3 {
			t.Error(err)
		}
	}
	if n > 0 {
		t.Fatalf("%d of %d runs failed", n, workers*runs)
	}
}
