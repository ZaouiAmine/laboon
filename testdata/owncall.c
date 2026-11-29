// Code in an anonymous read-write-execute page calls a routine of its own
// page with its stack in that page too: the call stores its return address
// into the page that runs it, and returns there.
#include <stdint.h>
#include <stdio.h>
#include <string.h>
#include <sys/mman.h>

#if defined(__x86_64__)
// mov %rsp,%r11; lea 0xff0(%rdi),%rsp; call 1f; mov %r11,%rsp; ret;
// 1: mov $42,%eax; ret
static const uint8_t code[] = {0x49, 0x89, 0xe3, 0x48, 0x8d, 0xa7, 0xf0, 0x0f, 0, 0, 0xe8, 4, 0, 0, 0,
                               0x4c, 0x89, 0xdc, 0xc3, 0xb8, 42, 0, 0, 0, 0xc3};
#elif defined(__aarch64__)
// mov x9, sp; add x10, x0, #0xff0; mov sp, x10; str x30, [sp, #-16]!;
// bl 1f; ldr x30, [sp], #16; mov sp, x9; ret; 1: mov x0, #42; ret
static const uint32_t code[] = {0x910003e9, 0x913fc00a, 0x9100015f, 0xf81f0ffe, 0x94000004,
                                0xf84107fe, 0x9100013f, 0xd65f03c0, 0xd2800540, 0xd65f03c0};
#endif

int main(void) {
	// The page is the last of four: what is pushed below its stack lands in
	// the others.
	uint8_t *base = mmap(NULL, 4 * 4096, PROT_READ | PROT_WRITE | PROT_EXEC, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
	if (base == MAP_FAILED) {
		perror("mmap");
		return 1;
	}
	uint8_t *page = base + 3 * 4096;
	memcpy(page, code, sizeof(code));
	__builtin___clear_cache((char *)page, (char *)page + 4096);
	for (int i = 0; i < 3; i++) {
		long r = ((long (*)(void *))page)(page);
		if (r != 42) {
			printf("call from its own page returned %ld, not 42\n", r);
			return 1;
		}
	}
	puts("own call ok");
	return 0;
}
