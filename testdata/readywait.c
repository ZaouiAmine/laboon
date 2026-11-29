// Prints "ready" and waits for a signal, which a test that cancels the run
// never sends.
#include <unistd.h>

int main(void) {
	write(1, "ready\n", 6);
	for (;;)
		pause();
}
