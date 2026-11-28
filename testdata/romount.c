#define _GNU_SOURCE
#include <errno.h>
#include <fcntl.h>
#include <sched.h>
#include <stdio.h>
#include <string.h>
#include <sys/mount.h>
#include <sys/stat.h>
#include <sys/syscall.h>
#include <sys/time.h>
#include <sys/xattr.h>
#include <unistd.h>

// Every change to /ro, a read-only host bind holding file f, directory d and
// empty directory e, must fail with EROFS, through a path, through a read-only
// descriptor, and through a guest bind of /ro or of a directory under it.
static int bad;

static void want(const char *what, int r, int err) {
	if (r >= 0 || errno != err) {
		printf("%s: got %d (%s), want %s\n", what, r, r < 0 ? strerror(errno) : "ok", strerror(err));
		bad = 1;
	}
}

static void file(const char *dir) {
	char f[64], g[64];
	snprintf(f, sizeof f, "%s/f", dir);
	snprintf(g, sizeof g, "%s/g", dir);
	struct timeval tv[2] = {{1, 0}, {1, 0}};
	want("open O_WRONLY", open(f, O_WRONLY), EROFS);
	want("open O_RDWR", open(f, O_RDWR), EROFS);
	want("open O_TRUNC", open(f, O_RDONLY | O_TRUNC), EROFS);
	want("open O_CREAT", open(g, O_WRONLY | O_CREAT, 0644), EROFS);
	want("truncate", truncate(f, 1), EROFS);
	want("chmod", chmod(f, 0777), EROFS);
	want("chown", chown(f, 1, 1), EROFS);
	want("utimes", utimes(f, tv), EROFS);
	want("utimensat now", utimensat(AT_FDCWD, f, NULL, 0), EROFS);
	int fd = open(f, O_RDONLY);
	if (fd < 0) {
		printf("open O_RDONLY: %s\n", strerror(errno));
		bad = 1;
		return;
	}
	want("fchmod", fchmod(fd, 0777), EROFS);
	want("fchown", fchown(fd, 1, 1), EROFS);
	want("futimens", futimens(fd, NULL), EROFS);
	if (ftruncate(fd, 1) == 0) {
		printf("ftruncate of a read-only fd succeeded\n");
		bad = 1;
	}
	close(fd);
}

static void names(const char *dir) {
	char p[64], q[64], d[64], e[64];
	snprintf(p, sizeof p, "%s/f", dir);
	snprintf(q, sizeof q, "%s/new", dir);
	snprintf(d, sizeof d, "%s/d", dir);
	snprintf(e, sizeof e, "%s/e", dir);
	want("mkdir", mkdir(q, 0755), EROFS);
	want("rmdir", rmdir(e), EROFS);
	want("unlink", unlink(p), EROFS);
	want("mknod fifo", mknod(q, S_IFIFO | 0644, 0), EROFS);
	want("symlink", symlink("f", q), EROFS);
	want("link", link(p, q), EROFS);
	want("rename", rename(p, q), EROFS);
	want("rename exchange", syscall(SYS_renameat2, AT_FDCWD, p, AT_FDCWD, d, 2 /* RENAME_EXCHANGE */), EROFS);
	if (setxattr(p, "user.x", "1", 1, 0) == 0 || removexattr(p, "user.x") == 0) {
		printf("an xattr change succeeded\n");
		bad = 1;
	}
}

int main(void) {
	file("/ro");
	names("/ro");
	unshare(CLONE_NEWUSER | CLONE_NEWNS);
	mkdir("/mnt/all", 0755);
	mkdir("/mnt/sub", 0755);
	if (mount("/ro", "/mnt/all", NULL, MS_BIND, NULL) != 0) { perror("bind /ro"); return 2; }
	if (mount("/ro/d", "/mnt/sub", NULL, MS_BIND, NULL) != 0) { perror("bind /ro/d"); return 2; }
	file("/mnt/all");
	names("/mnt/all");
	file("/mnt/sub");
	if (bad) return 1;
	printf("RO-OK\n");
	return 0;
}
