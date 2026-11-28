// Under a cap of 8 tasks: creates 3 threads, then forks children that exit at
// once and are left unreaped, until each fails. It reaps them and forks once
// more, which must succeed.
#include <errno.h>
#include <pthread.h>
#include <stdio.h>
#include <string.h>
#include <sys/wait.h>
#include <unistd.h>

static void *idle(void *a) {
	pause();
	return a;
}

int main(void) {
	int threads = 0, zombies = 0;
	pthread_t t;
	while (threads < 3 && pthread_create(&t, NULL, idle, NULL) == 0)
		threads++;
	int e;
	for (;;) {
		pid_t c = fork();
		if (c == 0)
			_exit(0);
		if (c < 0) {
			e = errno;
			break;
		}
		if (++zombies == 64)
			break;
	}
	usleep(100000);
	printf("threads %d zombies %d errno %s\n", threads, zombies, strerror(e));
	while (wait(NULL) > 0)
		;
	pid_t c = fork();
	if (c == 0)
		_exit(0);
	printf("after reaping: %s\n", c > 0 ? "fork ok" : strerror(errno));
	return 0;
}
