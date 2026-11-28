// build: -static -no-pie -fno-pie
// libc: musl
// argexec_nopie: run by argouts exec, position-dependent so that on macOS it
// runs under HVF. Its first calls to the supervisor name paths at the address
// argouts put its own path at (argv[1]): they get the new paths there, not
// what the exec's call left, and their results land.
#define _GNU_SOURCE
#include <errno.h>
#include <fcntl.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>
#include <sys/stat.h>
#include <unistd.h>

static int fails;
#define CHECK(c, ...) do { if (!(c)) { fails++; printf("FAIL %d: ", __LINE__); printf(__VA_ARGS__); printf("\n"); } } while (0)

int main(int argc, char **argv) {
	if (argc < 3)
		return 2;
	char *at = (char *)strtoul(argv[1], 0, 16);
	CHECK(mmap(at, 0x10000, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS | MAP_FIXED, -1, 0) == at, "map %p: errno %d", at, errno);
	strcpy(at, "/tmp");
	struct stat st = {0};
	int r = stat(at, &st);
	CHECK(r == 0 && S_ISDIR(st.st_mode), "stat /tmp: %d errno %d mode %o", r, errno, st.st_mode);
	strcpy(at, "/no-such-file");
	errno = 0;
	CHECK(open(at, O_RDONLY) == -1 && errno == ENOENT, "open /no-such-file: errno %d", errno);
	strcpy(at, argv[2]);
	CHECK(stat(at, &st) == 0 && S_ISREG(st.st_mode), "stat %s: errno %d", argv[2], errno);
	int p[2];
	char b[4] = {0};
	CHECK(pipe(p) == 0 && write(p[1], "abc", 3) == 3 && read(p[0], b, sizeof b) == 3 && strcmp(b, "abc") == 0, "pipe read: %s", b);
	printf("argexec fails=%d\n", fails);
	return fails != 0;
}
