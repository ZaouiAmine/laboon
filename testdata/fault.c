// Guest faults, and the x18/system-register paths of the Windows arm64 stub.
//   fault segv  load from address 0 (on arm64 with a junk x18 live): SIGSEGV
//   fault ill   an undefined instruction (udf #1, ud0): SIGILL
//   fault x18   arm64: a junk x18 survives a svc and a trapped mrs
//               midr_el1; prints the CTR_EL0 the guest reads
//   fault rosegv  a store below a stack pointer in a read-only page: SIGSEGV
//   fault roill   an undefined instruction with the stack pointer there: SIGILL
#include <stdio.h>
#include <string.h>
#include <sys/mman.h>

int main(int argc, char **argv) {
	const char *m = argc > 1 ? argv[1] : "";
	if (!strcmp(m, "rosegv") || !strcmp(m, "roill")) {
		char *ro = mmap(NULL, 4096, PROT_READ, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
		if (ro == MAP_FAILED)
			return 3;
		char *sp = ro + 2048;
		int ill = !strcmp(m, "roill");
#ifdef __aarch64__
		if (ill)
			__asm__ volatile("mov sp, %0\n .inst 0x00000001" ::"r"(sp) : "memory");
		__asm__ volatile("mov sp, %0\n str x30, [sp, #-16]!" ::"r"(sp) : "memory");
#else
		if (ill)
			__asm__ volatile("mov %0, %%rsp\n .byte 0x0f, 0xff, 0xc0" ::"r"(sp) : "memory");
		__asm__ volatile("mov %0, %%rsp\n push %%rax" ::"r"(sp) : "memory");
#endif
		return 4;
	}
#ifdef __aarch64__
	if (!strcmp(m, "segv"))
		__asm__ volatile("mov x18, %0\n ldr x0, [%1]" ::"r"(0xdeadbeef0badf00dUL), "r"(0UL) : "x18", "x0", "memory");
	if (!strcmp(m, "ill"))
		__asm__ volatile(".inst 0x00000001");
#else
	if (!strcmp(m, "segv"))
		return *(volatile int *)0;
	if (!strcmp(m, "ill"))
		__asm__ volatile(".byte 0x0f, 0xff, 0xc0"); // ud0 eax, eax
#endif
#ifdef __aarch64__
	if (!strcmp(m, "x18")) {
		unsigned long junk = 0x1122334455667788UL, a, b, midr, ctr;
		register unsigned long nr __asm__("x8") = 172; // getpid
		__asm__ volatile(
			"mov x18, %[j]\n"
			"svc #0\n"
			"mov %[a], x18\n"
			"mrs %[m], midr_el1\n"
			"mov %[b], x18\n"
			"mrs %[c], ctr_el0\n"
			"mov x18, xzr\n"
			: [a] "=&r"(a), [b] "=&r"(b), [m] "=&r"(midr), [c] "=&r"(ctr)
			: [j] "r"(junk), "r"(nr)
			: "x0", "x18", "memory");
		printf("%s %lx\n", a == junk && b == junk ? "x18 ok" : "x18 BAD", ctr);
		return 0;
	}
#endif
	return 2;
}
