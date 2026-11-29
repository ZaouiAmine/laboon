// Code that writes a syscall into the page it runs from, then runs it: a
// routine in an anonymous read-write-execute page stores the syscall
// instruction into a umask sequence further on in its own page and returns,
// and the program calls that sequence. The written syscall is the guest's,
// served as any other: it returns the mask the program set, which a host's
// call in its place would not.
#include <stdint.h>
#include <stdio.h>
#include <string.h>
#include <sys/mman.h>
#include <sys/stat.h>
#include <unistd.h>

#if defined(__x86_64__)
// movw $0x050f, 0x40(%rdi); ret
static const uint8_t store[] = {0x66, 0xc7, 0x47, 0x40, 0x0f, 0x05, 0xc3};
// at 0x36: mov $MASK, %edi; mov $95, %eax; (0x40: nop; nop, to become syscall); ret
static const uint8_t seq[] = {0xbf, 0123, 0, 0, 0, 0xb8, 95, 0, 0, 0, 0x90, 0x90, 0xc3};
#define SEQ 0x36
#elif defined(__aarch64__)
// movz w9, #1; movk w9, #0xd400, lsl #16; str w9, [x0, #0x40]; ret
static const uint32_t store[] = {0x52800029, 0x72ba8009, 0xb9004009, 0xd65f03c0};
// at 0x38: mov x0, #MASK; mov x8, #166; (0x40: nop, to become svc #0); ret
static const uint32_t seq[] = {0xd2800a60, 0xd28014c8, 0xd503201f, 0xd65f03c0};
#define SEQ 0x38
#endif
#define MASK 0123

int main(void) {
	umask(MASK);
	uint8_t *page = mmap(NULL, 4096, PROT_READ | PROT_WRITE | PROT_EXEC, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
	if (page == MAP_FAILED) {
		perror("mmap");
		return 1;
	}
	memcpy(page, store, sizeof(store));
	memcpy(page + SEQ, seq, sizeof(seq));
	__builtin___clear_cache((char *)page, (char *)page + 4096);
	for (int i = 0; i < 3; i++) {
		((void (*)(void *))page)(page);
		__builtin___clear_cache((char *)page, (char *)page + 4096);
		long got = ((long (*)(void))(page + SEQ))();
		if (got != MASK) {
			printf("written umask returned %#lo, not %#o\n", got, MASK);
			return 1;
		}
	}
	puts("own syscall ok");
	return 0;
}
