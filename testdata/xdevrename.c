#define _GNU_SOURCE
#include <errno.h>
#include <fcntl.h>
#include <stdio.h>
#include <string.h>
#include <sys/syscall.h>
#include <unistd.h>

// A rename between two mounts fails with EXDEV and leaves both sides alone:
// from the root into the bind /rw, from /rw into the bind /d2, and an exchange
// between them.
static int bad;

static void want(const char *what, long r) {
	if (r >= 0 || errno != EXDEV) {
		printf("%s: got %ld (%s), want EXDEV\n", what, r, r < 0 ? strerror(errno) : "ok");
		bad = 1;
	}
}

static void exists(const char *p) {
	if (access(p, F_OK) != 0) {
		printf("%s is gone\n", p);
		bad = 1;
	}
}

int main(void) {
	int fd = open("/root-file", O_CREAT | O_WRONLY, 0644);
	if (fd < 0) { perror("create /root-file"); return 2; }
	close(fd);
	want("rename / -> /rw", rename("/root-file", "/rw/x"));
	want("rename /rw -> /d2", rename("/rw/a", "/d2/x"));
	want("rename /d2 -> /rw", syscall(SYS_renameat2, AT_FDCWD, "/d2/b", AT_FDCWD, "/rw/x", 0));
	want("exchange /rw <-> /d2", syscall(SYS_renameat2, AT_FDCWD, "/rw/a", AT_FDCWD, "/d2/b", 2 /* RENAME_EXCHANGE */));
	exists("/root-file");
	exists("/rw/a");
	exists("/d2/b");
	if (bad) return 1;
	printf("XDEV-OK\n");
	return 0;
}
