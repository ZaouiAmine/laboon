#define _GNU_SOURCE
#include <errno.h>
#include <fcntl.h>
#include <pthread.h>
#include <sched.h>
#include <signal.h>
#include <stdatomic.h>
#include <stdio.h>
#include <string.h>
#include <sys/stat.h>
#include <unistd.h>

// A blocking FIFO open with no peer must stay reachable by signals, as on
// Linux: a handler runs while the open waits, the open fails EINTR without
// SA_RESTART and restarts with it, and the process can still exit while a
// thread waits in one. CoreCLR's runtime suspension tkills every thread and
// waits for each handler's ack while its debugger thread sits in exactly such
// an open, so a wait that defers signals gridlocks it.

static atomic_int acks, done, intr;
static int res, err;

static void onsig(int s) { (void)s; atomic_fetch_add(&acks, 1); }

static void handler(int flags) {
	struct sigaction sa;
	memset(&sa, 0, sizeof sa);
	sa.sa_handler = onsig;
	sa.sa_flags = flags;
	sigaction(SIGUSR1, &sa, 0);
}

struct op { const char *path; int flags; };

static void *opener(void *p) {
	struct op *o = p;
	res = open(o->path, o->flags);
	err = errno;
	atomic_store(&done, 1);
	return 0;
}

// kick signals t, waiting for each handler to run before the next, until t
// reports done or n signals have been handled.
static void kick(pthread_t t, int n) {
	for (int i = 0; i < n && !atomic_load(&done); i++) {
		int a = atomic_load(&acks);
		if (pthread_kill(t, SIGUSR1) != 0) return;
		while (atomic_load(&acks) == a && !atomic_load(&done)) sched_yield();
	}
}

static int interrupted(const char *path, int flags) {
	struct op o = { path, flags };
	pthread_t t;
	atomic_store(&done, 0);
	handler(0);
	pthread_create(&t, 0, opener, &o);
	kick(t, 1 << 30);
	pthread_join(t, 0);
	if (res != -1 || err != EINTR) {
		printf("open(%s, %#x) = %d errno=%d, want EINTR\n", path, flags, res, err);
		return 0;
	}
	return 1;
}

static int restarted(const char *path) {
	struct op o = { path, O_RDONLY };
	pthread_t t;
	atomic_store(&done, 0);
	handler(SA_RESTART);
	pthread_create(&t, 0, opener, &o);
	kick(t, 3);
	int w = open(path, O_WRONLY);
	if (w < 0) { perror("open writer"); return 0; }
	pthread_join(t, 0);
	if (res < 0) { printf("restarted reader open = %d errno=%d\n", res, err); return 0; }
	if (write(w, "ping", 4) != 4) { perror("write"); return 0; }
	close(w);
	char b[8];
	ssize_t n = read(res, b, sizeof b);
	ssize_t eof = read(res, b + 4, sizeof b - 4);
	close(res);
	if (n != 4 || memcmp(b, "ping", 4) != 0 || eof != 0) {
		printf("read %zd then %zd, want 4 then 0\n", n, eof);
		return 0;
	}
	return 1;
}

static void *stuck(void *p) {
	for (;;) {
		int fd = open(p, O_WRONLY);
		if (fd >= 0) { printf("stuck writer opened\n"); _exit(1); }
		atomic_fetch_add(&intr, 1);
	}
}

int main(int argc, char **argv) {
	const char *dir = argc > 1 ? argv[1] : "/tmp";
	char a[256], b[256];
	snprintf(a, sizeof a, "%s/fifoblock-a", dir);
	snprintf(b, sizeof b, "%s/fifoblock-b", dir);
	if (mkfifo(a, 0600) != 0 || mkfifo(b, 0600) != 0) { perror("mkfifo"); return 2; }
	if (!interrupted(a, O_RDONLY) || !interrupted(a, O_WRONLY) || !restarted(a)) return 1;

	// Leave a thread blocked in an open, proven by its second interruption,
	// and exit under it.
	handler(0);
	pthread_t t;
	pthread_create(&t, 0, stuck, b);
	while (atomic_load(&intr) < 2) {
		int a0 = atomic_load(&acks);
		pthread_kill(t, SIGUSR1);
		while (atomic_load(&acks) == a0) sched_yield();
	}
	printf("FIFOBLOCK-OK\n");
	fflush(stdout);
	return 0;
}
