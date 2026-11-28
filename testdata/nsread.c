#include <stdio.h>
#include <fcntl.h>
#include <unistd.h>
#include <errno.h>
#include <string.h>
#include <sys/stat.h>
// read and pread on an open /proc/self/ns/* handle fail with EINVAL, as on
// Linux; the handle still stats as the namespace.
int main(void) {
	const char *ns[] = {"cgroup", "ipc", "mnt", "net", "pid", "pid_for_children",
		"time", "time_for_children", "user", "uts"};
	char p[64], b[16];
	for (unsigned i = 0; i < sizeof ns / sizeof *ns; i++) {
		snprintf(p, sizeof p, "/proc/self/ns/%s", ns[i]);
		int fd = open(p, O_RDONLY);
		if (fd < 0) { printf("%s: open: %s\n", ns[i], strerror(errno)); return 1; }
		errno = 0;
		ssize_t r = read(fd, b, sizeof b);
		if (r != -1 || errno != EINVAL) { printf("%s: read=%zd %s\n", ns[i], r, strerror(errno)); return 2; }
		errno = 0;
		r = pread(fd, b, sizeof b, 0);
		if (r != -1 || errno != EINVAL) { printf("%s: pread=%zd %s\n", ns[i], r, strerror(errno)); return 3; }
		struct stat st;
		if (fstat(fd, &st) != 0) { printf("%s: fstat: %s\n", ns[i], strerror(errno)); return 4; }
		close(fd);
	}
	puts("NSREAD-OK");
	return 0;
}
