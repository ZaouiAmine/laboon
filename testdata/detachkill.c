// detachkill [hold]: a child whose other thread spins stops itself, is seized
// and detached, and is then killed: SIGKILL must end it. With "hold" it is
// left stopped and the parent waits for it for good, for the run to be
// cancelled.
#define _GNU_SOURCE
#include <errno.h>
#include <pthread.h>
#include <signal.h>
#include <stdio.h>
#include <string.h>
#include <sys/ptrace.h>
#include <sys/wait.h>
#include <unistd.h>

static void *spin(void *a) {
	(void)a;
	for (;;)
		;
	return 0;
}

int main(int argc, char **argv) {
	int hold = argc > 1 && strcmp(argv[1], "hold") == 0, fails = 0;
	pid_t c = fork();
	if (c == 0) {
		pthread_t t;
		pthread_create(&t, 0, spin, 0);
		raise(SIGSTOP);
		_exit(4);
	}
	int st;
	waitpid(c, &st, WUNTRACED);
	if (!WIFSTOPPED(st))
		fails++, printf("the child did not stop: %#x\n", st);
	if (ptrace(PTRACE_SEIZE, c, 0, 0) != 0)
		fails++, printf("seize: %s\n", strerror(errno));
	waitpid(c, &st, __WALL);
	if (ptrace(PTRACE_DETACH, c, 0, 0) != 0)
		fails++, printf("detach: %s\n", strerror(errno));
	if (hold) {
		printf("held\n");
		fflush(stdout);
	} else
		kill(c, SIGKILL);
	waitpid(c, &st, 0);
	if (!WIFSIGNALED(st) || WTERMSIG(st) != SIGKILL)
		fails++, printf("ended %#x\n", st);
	printf("detachkill fails=%d\n", fails);
	return fails != 0;
}
