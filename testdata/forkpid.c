// A forked child's host pid is the kernel's, not what the shared channel page
// says: a guest thread that overwrites the check-in on its children's slot
// pages must not make the supervisor signal another host process.
// build: -static-pie
#define _GNU_SOURCE
#include <pthread.h>
#include <signal.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <sys/wait.h>
#include <unistd.h>

#define SLOTS 0x6c1000000000ull
#define MSG_FORKED 4

static volatile int done;
static uint64_t victim;

static void *spray(void *arg) {
	(void)arg;
	while (!done)
		for (int i = 0; i < 64; i++) {
			volatile uint64_t *p = (volatile uint64_t *)(SLOTS + (uint64_t)i * 4096);
			if (p[2] == MSG_FORKED) // kind
				p[4] = victim;   // args[0]
		}
	return 0;
}

int main(int argc, char **argv) {
	if (argc < 2)
		return 2;
	victim = strtoull(argv[1], 0, 10);
	pthread_t t;
	pthread_create(&t, 0, spray, 0);
	for (int i = 0; i < 200; i++) {
		pid_t c = fork();
		if (c == 0) {
			pause();
			_exit(0);
		}
		if (c < 0) {
			perror("fork");
			return 1;
		}
		kill(c, SIGKILL);
		int st;
		if (waitpid(c, &st, 0) != c || !WIFSIGNALED(st) || WTERMSIG(st) != SIGKILL) {
			printf("child %d: waitpid status %#x\n", c, st);
			return 1;
		}
	}
	done = 1;
	pthread_join(t, 0);
	printf("FORKPID-DONE\n");
	return 0;
}
