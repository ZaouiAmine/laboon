// Unmaps 16 MiB regions with its stack pointer inside each, as a thread
// unmapping its own stack does, then lives on. Under a 64 MiB cap the run
// must still be held to 64 MiB: it prints how many regions are still mapped.
#include <stdio.h>
#include <string.h>
#include <sys/mman.h>
#include <sys/syscall.h>

static long munmap_on(char *addr, size_t len) {
	char *sp = addr + len - 4096;
	register long nr __asm__(
#if defined(__x86_64__)
		"rax"
#else
		"x8"
#endif
	) = SYS_munmap;
#if defined(__x86_64__)
	__asm__ volatile("mov %%rsp, %%r12\n\tmov %[sp], %%rsp\n\tsyscall\n\tmov %%r12, %%rsp"
		: "+r"(nr) : "D"(addr), "S"(len), [sp] "r"(sp) : "rcx", "r11", "r12", "memory");
#else
	register char *x0 __asm__("x0") = addr;
	register size_t x1 __asm__("x1") = len;
	__asm__ volatile("mov x19, sp\n\tmov sp, %[sp]\n\tsvc 0\n\tmov sp, x19\n\tmov %0, x0"
		: "=r"(nr) : "r"(x0), "r"(x1), "r"(nr), [sp] "r"(sp) : "x19", "memory");
#endif
	return nr;
}

int main(void) {
	size_t chunk = 16 << 20;
	char *got[16];
	int n = 0, live = 0;
	for (; n < 16; n++) {
		char *p = mmap(NULL, chunk, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
		if (p == MAP_FAILED) break;
		memset(p, 1, chunk);
		munmap_on(p, chunk);
		got[n] = p;
	}
	for (int i = 0; i < n; i++) {
		int dup = 0;
		for (int j = 0; j < i; j++)
			dup |= got[j] == got[i];
		live += !dup && msync(got[i], chunk, MS_ASYNC) == 0;
	}
	printf("regions %d\n", live);
	return 0;
}
