// argouts: a call's results reach guest memory as Linux writes them.
//
//   many    a read spread over more iovecs than a call's results can wait in
//           the stub for (pipe, regular file, stream and datagram sockets).
//   fault   a datagram received into iovecs one of which is unmapped, its
//           message header and iovec array read whole: EFAULT, wherever in
//           the list the bad one is.
//   traced  a datagram received into many iovecs while a tracer attaches to
//           the receiving thread, blocked in the call.
//   exec    (only when named) the first calls of a position-dependent program
//           (argexec_nopie.c) that a position-independent one execs into, its
//           path at an address the new program then reuses.
#define _GNU_SOURCE
#include <errno.h>
#include <fcntl.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>
#include <sys/ptrace.h>
#include <sys/socket.h>
#include <sys/uio.h>
#include <sys/wait.h>
#include <unistd.h>

static int fails;
#define CHECK(c, ...) do { if (!(c)) { fails++; printf("FAIL %d: ", __LINE__); printf(__VA_ARGS__); printf("\n"); } } while (0)

enum { NV = 40, PIECE = 3, TOTAL = NV * PIECE };

static char src[TOTAL], dst[NV][16];
static struct iovec iv[NV];

static void reset(void) {
	memset(dst, 0, sizeof dst);
	for (int i = 0; i < NV; i++)
		iv[i] = (struct iovec){dst[i] + (i & 7), PIECE};
}

static int scattered(void) {
	for (int i = 0; i < NV; i++)
		if (memcmp(dst[i] + (i & 7), src + i * PIECE, PIECE) != 0)
			return 0;
	return 1;
}

static ssize_t recvv(int s, struct iovec *v, int n) {
	struct msghdr m = {.msg_iov = v, .msg_iovlen = n};
	return recvmsg(s, &m, 0);
}

static void t_many(void) {
	int p[2];
	CHECK(pipe(p) == 0, "pipe");
	reset();
	CHECK(write(p[1], src, TOTAL) == TOTAL && readv(p[0], iv, NV) == TOTAL && scattered(), "pipe readv");
	close(p[0]);
	close(p[1]);

	char tmpl[] = "/tmp/argoutsXXXXXX";
	int f = mkstemp(tmpl);
	CHECK(f >= 0 && unlink(tmpl) == 0 && write(f, src, TOTAL) == TOTAL, "temp file");
	reset();
	CHECK(preadv(f, iv, NV, 0) == TOTAL && scattered(), "file preadv");
	reset();
	CHECK(lseek(f, 0, SEEK_SET) == 0 && readv(f, iv, NV) == TOTAL && scattered(), "file readv");
	close(f);

	for (int type = SOCK_STREAM;; type = SOCK_DGRAM) {
		int s[2];
		CHECK(socketpair(AF_UNIX, type, 0, s) == 0, "socketpair %d", type);
		reset();
		CHECK(send(s[0], src, TOTAL, 0) == TOTAL && recvv(s[1], iv, NV) == TOTAL && scattered(), "recvmsg type %d", type);
		close(s[0]);
		close(s[1]);
		if (type == SOCK_DGRAM)
			break;
	}
}

static void t_fault(void) {
	long pg = sysconf(_SC_PAGESIZE);
	char *hole = mmap(0, pg, PROT_NONE, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
	int s[2];
	CHECK(hole != MAP_FAILED && socketpair(AF_UNIX, SOCK_DGRAM, 0, s) == 0, "setup");
	int bad[] = {0, 5, 15, 16, 20, NV - 1};
	for (unsigned i = 0; i < sizeof bad / sizeof bad[0]; i++) {
		reset();
		iv[bad[i]].iov_base = hole;
		CHECK(send(s[0], src, TOTAL, 0) == TOTAL, "send");
		errno = 0;
		ssize_t n = recvv(s[1], iv, NV);
		CHECK(n == -1 && errno == EFAULT, "iovec %d unmapped: %zd errno %d", bad[i], n, errno);
		reset();
		CHECK(send(s[0], src, TOTAL, 0) == TOTAL && recvv(s[1], iv, NV) == TOTAL && scattered(), "the next datagram after iovec %d", bad[i]);
	}
	close(s[0]);
	close(s[1]);
	munmap(hole, pg);
}

static void t_traced(void) {
	int s[2], ready[2];
	CHECK(socketpair(AF_UNIX, SOCK_DGRAM, 0, s) == 0 && pipe(ready) == 0, "setup");
	fflush(stdout);
	pid_t c = fork();
	if (c == 0) {
		fails = 0;
		reset();
		CHECK(write(ready[1], "r", 1) == 1, "ready");
		CHECK(recvv(s[1], iv, NV) == TOTAL && scattered(), "recvmsg as the tracer attached");
		fflush(stdout);
		_exit(fails != 0);
	}
	char b;
	CHECK(read(ready[0], &b, 1) == 1, "wait for the child");
	CHECK(ptrace(PTRACE_SEIZE, c, 0, 0) == 0, "seize: %s", strerror(errno));
	CHECK(send(s[0], src, TOTAL, 0) == TOTAL, "send");
	int st;
	CHECK(waitpid(c, &st, 0) == c && WIFEXITED(st) && WEXITSTATUS(st) == 0, "child %#x", st);
}

// t_exec puts the program's path in a mapping at a fixed address and execs
// it from there, naming the address for it to map again.
static void t_exec(const char *prog) {
	char *at = MAP_FAILED;
	for (unsigned long a = 0x300000000; a < 0x800000000 && at == MAP_FAILED; a += 0x100000000)
		at = mmap((void *)a, 0x10000, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS | MAP_FIXED_NOREPLACE, -1, 0);
	CHECK(at != MAP_FAILED, "no fixed mapping: errno %d", errno);
	if (at == MAP_FAILED)
		return;
	strcpy(at, prog);
	char hex[32];
	snprintf(hex, sizeof hex, "%lx", (unsigned long)at);
	char *argv[] = {"argexec", hex, prog, 0};
	fflush(stdout);
	execve(at, argv, (char *[]){0});
	CHECK(0, "execve %s: errno %d", prog, errno);
}

int main(int argc, char **argv) {
	for (int i = 0; i < TOTAL; i++)
		src[i] = 'A' + i % 53;
	if (argc > 2 && strcmp(argv[1], "exec") == 0) {
		t_exec(argv[2]);
		printf("argouts fails=%d\n", fails);
		return 1;
	}
	t_many();
	t_fault();
	t_traced();
	printf("argouts fails=%d\n", fails);
	return fails != 0;
}
