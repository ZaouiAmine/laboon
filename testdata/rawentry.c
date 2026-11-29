// The program's first syscall is exit_group(1), before any instruction that
// sets a register the call does not name. Run with its syscalls left raw, it
// meets the backstop with the registers it entered with: on arm64 macOS a
// Darwin call reads its number from x16, and from x0 (here 1, Darwin's exit,
// whose status x1 = 7 is) when x16 is 0. A syscall that returns faults.
// build: -static-pie -nostdlib -nostartfiles
#if defined(__aarch64__)
__asm__(".text\n.globl _start\n_start:\n"
	"\tmov x0, #1\n\tmov x1, #7\n\tmov x8, #94\n\tsvc #0\n"
	"\tmov x0, #0\n\tldr x0, [x0]\n");
#elif defined(__x86_64__)
__asm__(".text\n.globl _start\n_start:\n"
	"\tmov $1, %edi\n\tmov $7, %esi\n\tmov $231, %eax\n\tsyscall\n"
	"\txor %eax, %eax\n\tmov (%rax), %eax\n");
#endif
