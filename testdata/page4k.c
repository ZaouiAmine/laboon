// build: -static-pie -Wl,-z,max-page-size=4096
// libc: musl
// page4k is linked for 4 KiB pages, so its code and writable data share a
// 16 KiB page. It checks Linux's 4 KiB page semantics: the reported page size,
// mprotect of one 4 KiB page inside a larger mapping (a store into it faults,
// a store into its neighbour does not), and a thread and a fork child running
// the same image. With arguments it then execs them, out of the 4 KiB
// program. Built with M5 it calls into libm5, a library linked for 4 KiB
// pages too.
#include <pthread.h>
#include <setjmp.h>
#include <signal.h>
#include <stdio.h>
#include <sys/mman.h>
#include <sys/wait.h>
#include <unistd.h>

#ifdef M5
int m5_add(int, int);
#endif

#ifdef HI
// Linked as a static non-PIE far above 4 GiB, crt1's reference to _DYNAMIC
// (unused in a static program) needs a nearby definition.
__attribute__((visibility("hidden"))) char _DYNAMIC[1];
#endif

static volatile int counter;
static sigjmp_buf jb;
static volatile void *faulted;

static void onsegv(int sig, siginfo_t *si, void *uc) {
	(void)sig;
	(void)uc;
	faulted = si->si_addr;
	siglongjmp(jb, 1);
}

static void *bump(void *arg) {
	for (int i = 0; i < 1000; i++)
		__atomic_fetch_add(&counter, 1, __ATOMIC_RELAXED);
	return arg;
}

int main(int argc, char **argv) {
	long ps = sysconf(_SC_PAGESIZE);
	printf("pagesize=%ld\n", ps);
	int fails = 0;

	char *m = mmap(0, 4 * ps, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
	if (m == MAP_FAILED || mprotect(m + ps, ps, PROT_READ) != 0) {
		printf("mprotect one page failed\n");
		fails++;
	} else {
		struct sigaction sa = {0};
		sa.sa_sigaction = onsegv;
		sa.sa_flags = SA_SIGINFO;
		sigaction(SIGSEGV, &sa, 0);
		m[0] = 1;
		m[2 * ps] = 1;
		if (sigsetjmp(jb, 1) == 0) {
			m[ps] = 1;
			printf("store into the read-only page did not fault\n");
			fails++;
		} else if (faulted != m + ps) {
			printf("fault at %p, want %p\n", (void *)faulted, (void *)(m + ps));
			fails++;
		}
		signal(SIGSEGV, SIG_DFL);
	}

	pthread_t th[4];
	for (int i = 0; i < 4; i++)
		pthread_create(&th[i], 0, bump, 0);
	for (int i = 0; i < 4; i++)
		pthread_join(th[i], 0);
	if (counter != 4000) {
		printf("counter=%d\n", counter);
		fails++;
	}

#ifdef M5
	if (m5_add(2, 3) != 5) {
		printf("m5_add\n");
		fails++;
	}
#endif

	pid_t pid = fork();
	if (pid == 0) {
		counter++;
		_exit(counter == 4001 ? 7 : 1);
	}
	int st = 0;
	if (pid < 0 || waitpid(pid, &st, 0) != pid || !WIFEXITED(st) || WEXITSTATUS(st) != 7) {
		printf("fork child status %d\n", st);
		fails++;
	}
	printf("page4k fails=%d\n", fails);
	fflush(stdout);
	if (fails == 0 && argc > 1) {
		execv(argv[1], argv + 1);
		printf("execv %s failed\n", argv[1]);
		return 1;
	}
	return fails != 0;
}
