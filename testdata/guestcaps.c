// Supervisor state a guest can grow is capped as Linux caps it: POSIX timers
// by RLIMIT_SIGPENDING (EAGAIN past it), inotify instances by
// max_user_instances (EMFILE).
#define _GNU_SOURCE
#include <errno.h>
#include <signal.h>
#include <stdio.h>
#include <sys/inotify.h>
#include <sys/resource.h>
#include <time.h>
#include <unistd.h>

int main(void) {
	int bad = 0;
	struct rlimit rl = {100, 100};
	if (setrlimit(RLIMIT_SIGPENDING, &rl)) {
		perror("setrlimit");
		return 1;
	}
	int n = 0;
	timer_t t;
	while (n < 1000 && timer_create(CLOCK_MONOTONIC, 0, &t) == 0)
		n++;
	if (n != 100 || errno != EAGAIN) {
		printf("timers: %d created, errno %d; want 100 then EAGAIN\n", n, errno);
		bad = 1;
	}
	FILE *f = fopen("/proc/sys/fs/inotify/max_user_instances", "r");
	int max = 0;
	if (!f || fscanf(f, "%d", &max) != 1) {
		printf("max_user_instances unreadable\n");
		return 1;
	}
	n = 0;
	while (n < 1000 && inotify_init1(IN_CLOEXEC) >= 0)
		n++;
	if (n != max || errno != EMFILE) {
		printf("inotify: %d instances, errno %d; want %d then EMFILE\n", n, errno, max);
		bad = 1;
	}
	if (!bad)
		printf("GUESTCAPS-OK\n");
	return bad;
}
