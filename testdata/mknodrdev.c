#define _GNU_SOURCE
#include <errno.h>
#include <fcntl.h>
#include <stdio.h>
#include <string.h>
#include <sys/mount.h>
#include <sys/stat.h>
#include <sys/sysmacros.h>
#include <unistd.h>
// mknod char and block devices whose guest numbers differ from any host device
// laboon may back them with, then check that every stat form reports the guest's
// own type and major:minor: by name, by an O_PATH and a read fd, after rename,
// through a hard link, after a chmod, once unlinked and reopened through
// /proc/self/fd, and in the root overlay, /tmp and a tmpfs. An image's device
// opened before the copy-up a chmod makes follows it there.
// argv[1..] are extra paths of nodes already in the image, as "path:c|b|p:maj:min";
// "image" instead makes those devices under /img. Prints MKNODRDEV-OK.

static int bad;

static void want(const char *what, const char *p, unsigned mode, dev_t rdev, int blk, unsigned ma, unsigned mi) {
	int okType = blk == 3 ? S_ISREG(mode) : blk == 2 ? S_ISFIFO(mode) : blk ? S_ISBLK(mode) : S_ISCHR(mode);
	if (!okType || rdev != makedev(ma, mi)) {
		printf("BAD %s %s: mode=%o rdev=%u:%u want %s %u:%u\n", what, p, mode,
			major(rdev), minor(rdev), blk == 3 ? "reg" : blk == 2 ? "fifo" : blk ? "blk" : "chr", ma, mi);
		bad++;
	}
}

static void wantStat(const char *what, const char *p, const struct stat *st, int blk, unsigned ma, unsigned mi) {
	want(what, p, st->st_mode, st->st_rdev, blk, ma, mi);
}

static void wantStatx(const char *what, const char *p, const struct statx *sx, int blk, unsigned ma, unsigned mi) {
	if (!(sx->stx_mask & STATX_TYPE)) {
		printf("BAD %s %s: statx mask %x lacks STATX_TYPE\n", what, p, sx->stx_mask);
		bad++;
	}
	want(what, p, sx->stx_mode, makedev(sx->stx_rdev_major, sx->stx_rdev_minor), blk, ma, mi);
}

static void byName(const char *p, int blk, unsigned ma, unsigned mi) {
	struct stat st;
	struct statx sx;
	if (stat(p, &st) != 0) { printf("BAD stat %s: %s\n", p, strerror(errno)); bad++; } else wantStat("stat", p, &st, blk, ma, mi);
	if (lstat(p, &st) != 0) { printf("BAD lstat %s: %s\n", p, strerror(errno)); bad++; } else wantStat("lstat", p, &st, blk, ma, mi);
	if (fstatat(AT_FDCWD, p, &st, AT_SYMLINK_NOFOLLOW) != 0) { printf("BAD fstatat %s: %s\n", p, strerror(errno)); bad++; } else wantStat("fstatat", p, &st, blk, ma, mi);
	if (statx(AT_FDCWD, p, 0, STATX_BASIC_STATS, &sx) != 0) { printf("BAD statx %s: %s\n", p, strerror(errno)); bad++; } else wantStatx("statx", p, &sx, blk, ma, mi);
	char dir[256];
	strcpy(dir, p);
	char *slash = strrchr(dir, '/');
	*slash = 0;
	int dfd = open(*dir ? dir : "/", O_RDONLY | O_DIRECTORY);
	if (dfd < 0) { printf("BAD open dir %s: %s\n", dir, strerror(errno)); bad++; return; }
	if (fstatat(dfd, slash + 1, &st, 0) != 0) { printf("BAD fstatat(dirfd) %s: %s\n", p, strerror(errno)); bad++; } else wantStat("fstatat(dirfd)", p, &st, blk, ma, mi);
	if (statx(dfd, slash + 1, AT_SYMLINK_NOFOLLOW, STATX_BASIC_STATS, &sx) != 0) { printf("BAD statx(dirfd) %s: %s\n", p, strerror(errno)); bad++; } else wantStatx("statx(dirfd)", p, &sx, blk, ma, mi);
	close(dfd);
}

static void byFd(const char *what, int fd, const char *p, int blk, unsigned ma, unsigned mi) {
	struct stat st;
	struct statx sx;
	char w[64];
	snprintf(w, sizeof w, "fstat[%s]", what);
	if (fstat(fd, &st) != 0) { printf("BAD %s %s: %s\n", w, p, strerror(errno)); bad++; } else wantStat(w, p, &st, blk, ma, mi);
	snprintf(w, sizeof w, "fstatat-empty[%s]", what);
	if (fstatat(fd, "", &st, AT_EMPTY_PATH) != 0) { printf("BAD %s %s: %s\n", w, p, strerror(errno)); bad++; } else wantStat(w, p, &st, blk, ma, mi);
	snprintf(w, sizeof w, "statx-empty[%s]", what);
	if (statx(fd, "", AT_EMPTY_PATH, STATX_BASIC_STATS, &sx) != 0) { printf("BAD %s %s: %s\n", w, p, strerror(errno)); bad++; } else wantStatx(w, p, &sx, blk, ma, mi);
}

static void mk(const char *p, int blk, unsigned ma, unsigned mi);

// fdIno checks /proc/self/fdinfo's ino for fd is the inode its fstat reports.
static void fdIno(const char *what, int fd, const char *p) {
	char q[64], buf[512];
	snprintf(q, sizeof q, "/proc/self/fdinfo/%d", fd);
	int f = open(q, O_RDONLY);
	ssize_t n = f < 0 ? -1 : read(f, buf, sizeof buf - 1);
	if (f >= 0) close(f);
	struct stat st;
	char *s = n > 0 ? (buf[n] = 0, strstr(buf, "ino:")) : NULL;
	unsigned long ino = 0;
	if (!s || sscanf(s, "ino: %lu", &ino) != 1 || fstat(fd, &st) != 0 || ino != (unsigned long)st.st_ino) {
		printf("BAD fdinfo ino[%s] %s: %lu, fstat %lu\n", what, p, ino, s ? (unsigned long)st.st_ino : 0UL);
		bad++;
	}
}

static void wantMode(const char *what, int fd, const char *p, unsigned mode, int uid, int gid) {
	struct stat a, b;
	if (stat(p, &a) != 0 || fstat(fd, &b) != 0 || (a.st_mode & 07777) != mode || (b.st_mode & 07777) != mode ||
		(uid >= 0 && (a.st_uid != (unsigned)uid || b.st_uid != (unsigned)uid || a.st_gid != (unsigned)gid || b.st_gid != (unsigned)gid))) {
		printf("BAD %s %s: stat mode=%o %u:%u fstat mode=%o %u:%u, want %o\n", what, p, a.st_mode & 07777, a.st_uid, a.st_gid,
			b.st_mode & 07777, b.st_uid, b.st_gid, mode);
		bad++;
	}
}

// unlinked checks a device whose name is gone: its fd, and a reopen of it
// through /proc/self/fd, keep the guest's mode and number, a change through the
// fd applies, and a 1:7 keeps failing writes as /dev/full does.
static void unlinked(const char *d) {
	char p[256];
	snprintf(p, sizeof p, "%s/gone", d);
	mk(p, 0, 1, 7);
	int fd = open(p, O_RDWR);
	if (fd < 0) { printf("BAD open %s: %s\n", p, strerror(errno)); bad++; return; }
	if (unlink(p) != 0) { printf("BAD unlink %s: %s\n", p, strerror(errno)); bad++; }
	byFd("unlinked", fd, p, 0, 1, 7);
	fdIno("unlinked", fd, p);
	struct stat st;
	if (fstat(fd, &st) != 0 || (st.st_mode & 07777) != 0640) { printf("BAD unlinked %s: mode %o\n", p, st.st_mode & 07777); bad++; }
	char pfd[64];
	snprintf(pfd, sizeof pfd, "/proc/self/fd/%d", fd);
	int ro = open(pfd, O_RDWR);
	if (ro < 0) { printf("BAD reopen unlinked %s: %s\n", p, strerror(errno)); bad++; close(fd); return; }
	byFd("reopen-unlinked", ro, p, 0, 1, 7);
	if (fstat(ro, &st) != 0 || (st.st_mode & 07777) != 0640) { printf("BAD reopen unlinked %s: mode %o\n", p, st.st_mode & 07777); bad++; }
	char z = 1;
	if (write(ro, &z, 1) != -1 || errno != ENOSPC) { printf("BAD reopen unlinked %s: write to 1:7 did not fail ENOSPC\n", p); bad++; }
	if (fchmod(fd, 0600) != 0) { printf("BAD fchmod unlinked %s: %s\n", p, strerror(errno)); bad++; }
	else if (fstat(fd, &st) != 0 || (st.st_mode & 07777) != 0600) { printf("BAD fstat unlinked %s after fchmod: mode %o\n", p, st.st_mode & 07777); bad++; }
	if (fchown(fd, 5, 6) != 0) { printf("BAD fchown unlinked %s: %s\n", p, strerror(errno)); bad++; }
	else if (fstat(fd, &st) != 0 || st.st_uid != 5 || st.st_gid != 6) { printf("BAD fstat unlinked %s after fchown: %u:%u\n", p, st.st_uid, st.st_gid); bad++; }
	close(ro);
	close(fd);
}

static void mk(const char *p, int blk, unsigned ma, unsigned mi) {
	if (mknod(p, (blk ? S_IFBLK : S_IFCHR) | 0640, makedev(ma, mi)) != 0) {
		printf("BAD mknod %s: %s\n", p, strerror(errno));
		bad++;
		return;
	}
	struct stat st;
	if (stat(p, &st) != 0 || (st.st_mode & 07777) != 0640) {
		printf("BAD mknod %s: mode %o, want 0640\n", p, st.st_mode & 07777);
		bad++;
	}
}

static void dir(const char *d) {
	char c[256], b[256], u[256], c2[256], b2[256], u2[256], cl[256];
	snprintf(c, sizeof c, "%s/full", d);
	snprintf(b, sizeof b, "%s/loop3", d);
	snprintf(u, sizeof u, "%s/fuse", d);
	snprintf(c2, sizeof c2, "%s/full.moved", d);
	snprintf(b2, sizeof b2, "%s/loop3.moved", d);
	snprintf(u2, sizeof u2, "%s/fuse.moved", d);
	snprintf(cl, sizeof cl, "%s/full.link", d);

	// 1:7 is backed by the host's /dev/zero (1:5); 10:229 and 7:3 by nothing.
	mk(c, 0, 1, 7);
	mk(b, 1, 7, 3);
	mk(u, 0, 10, 229);
	byName(c, 0, 1, 7);
	byName(b, 1, 7, 3);
	byName(u, 0, 10, 229);

	int pc = open(c, O_PATH), pb = open(b, O_PATH), pu = open(u, O_PATH);
	if (pc < 0 || pb < 0 || pu < 0) { printf("BAD open O_PATH in %s: %s\n", d, strerror(errno)); bad++; return; }
	byFd("opath", pc, c, 0, 1, 7);
	byFd("opath", pb, b, 1, 7, 3);
	byFd("opath", pu, u, 0, 10, 229);

	int rc = open(c, O_RDONLY);
	if (rc < 0) { printf("BAD open %s: %s\n", c, strerror(errno)); bad++; return; }
	byFd("read", rc, c, 0, 1, 7);
	struct stat ia, ib;
	if (stat(c, &ia) != 0 || fstat(rc, &ib) != 0 || ia.st_dev != ib.st_dev || ia.st_ino != ib.st_ino) {
		printf("BAD identity %s: stat %lu:%lu fstat %lu:%lu\n", c, (unsigned long)ia.st_dev, (unsigned long)ia.st_ino, (unsigned long)ib.st_dev, (unsigned long)ib.st_ino);
		bad++;
	}
	char z = 1;
	if (read(rc, &z, 1) != 1 || z != 0) { printf("BAD read %s\n", c); bad++; }

	if (chmod(c, 0600) != 0 || chmod(b, 0600) != 0) { printf("BAD chmod in %s: %s\n", d, strerror(errno)); bad++; }
	byName(c, 0, 1, 7);
	byName(b, 1, 7, 3);
	byFd("read+chmod", rc, c, 0, 1, 7);
	struct stat os_;
	if (fstat(rc, &os_) != 0 || (os_.st_mode & 07777) != 0600) { printf("BAD fstat %s after chmod: mode %o\n", c, os_.st_mode & 07777); bad++; }
	if (chown(c, 7, 8) != 0) { printf("BAD chown %s: %s\n", c, strerror(errno)); bad++; }
	else if (fstat(rc, &os_) != 0 || os_.st_uid != 7 || os_.st_gid != 8) { printf("BAD fstat %s after chown: %u:%u\n", c, os_.st_uid, os_.st_gid); bad++; }
	if (fchown(rc, 9, 10) != 0) { printf("BAD fchown %s: %s\n", c, strerror(errno)); bad++; }
	else if (stat(c, &os_) != 0 || os_.st_uid != 9 || os_.st_gid != 10) { printf("BAD stat %s after fchown: %u:%u\n", c, os_.st_uid, os_.st_gid); bad++; }
	char pfd[64];
	snprintf(pfd, sizeof pfd, "/proc/self/fd/%d", rc);
	struct statx psx;
	if (stat(pfd, &os_) != 0) { printf("BAD stat %s: %s\n", pfd, strerror(errno)); bad++; } else wantStat("stat", pfd, &os_, 0, 1, 7);
	if (statx(AT_FDCWD, pfd, 0, STATX_BASIC_STATS, &psx) != 0) { printf("BAD statx %s: %s\n", pfd, strerror(errno)); bad++; } else wantStatx("statx", pfd, &psx, 0, 1, 7);
	int ro = open(pfd, O_RDONLY);
	if (ro < 0) { printf("BAD reopen %s: %s\n", pfd, strerror(errno)); bad++; } else { byFd("reopen", ro, c, 0, 1, 7); close(ro); }

	if (link(c, cl) != 0) { printf("BAD link %s: %s\n", cl, strerror(errno)); bad++; } else byName(cl, 0, 1, 7);

	if (rename(c, c2) != 0 || rename(b, b2) != 0 || rename(u, u2) != 0) { printf("BAD rename in %s: %s\n", d, strerror(errno)); bad++; return; }
	byName(c2, 0, 1, 7);
	byName(b2, 1, 7, 3);
	byName(u2, 0, 10, 229);
	byFd("opath+rename", pc, c2, 0, 1, 7);
	byFd("opath+rename", pb, b2, 1, 7, 3);
	byFd("opath+rename", pu, u2, 0, 10, 229);
	byFd("read+rename", rc, c2, 0, 1, 7);
	if (fchmod(rc, 0604) != 0) { printf("BAD fchmod %s: %s\n", c2, strerror(errno)); bad++; }
	else if (stat(c2, &os_) != 0 || (os_.st_mode & 07777) != 0604 || fstat(rc, &os_) != 0 || (os_.st_mode & 07777) != 0604) { printf("BAD mode %s after fchmod: %o\n", c2, os_.st_mode & 07777); bad++; }
	int rc2 = open(c2, O_WRONLY);
	if (rc2 < 0) { printf("BAD open %s: %s\n", c2, strerror(errno)); bad++; } else { byFd("write+rename", rc2, c2, 0, 1, 7); close(rc2); }
	close(pc); close(pb); close(pu); close(rc);
	unlinked(d);
}

int main(int argc, char **argv) {
	if (argc > 1 && strcmp(argv[1], "image") == 0) {
		// Make the devices a later run finds in its image layer.
		mkdir("/img", 0755);
		mk("/img/full", 0, 1, 7);
		mk("/img/loop3", 1, 7, 3);
		mk("/img/fuse", 0, 10, 229);
		if (mkfifo("/img/fifo", 0640) != 0) { printf("BAD mkfifo: %s\n", strerror(errno)); bad++; }
		int rf = open("/img/reg", O_CREAT | O_WRONLY, 0640);
		if (rf < 0 || write(rf, "x", 1) != 1) { printf("BAD create /img/reg: %s\n", strerror(errno)); bad++; }
		close(rf);
		if (bad) return 3;
		printf("MKNODRDEV-OK\n");
		return 0;
	}
	mkdir("/d", 0755);
	dir("/d");
	dir("/tmp");
	mkdir("/t", 0755);
	if (mount("none", "/t", "tmpfs", 0, NULL) != 0) { perror("mount"); return 1; }
	dir("/t");
	for (int i = 1; i < argc; i++) {
		char p[256], k;
		unsigned ma, mi;
		if (sscanf(argv[i], "%255[^:]:%c:%u:%u", p, &k, &ma, &mi) != 4) { printf("BAD arg %s\n", argv[i]); return 2; }
		int blk = k == 'r' ? 3 : k == 'p' ? 2 : k == 'b';
		byName(p, blk, ma, mi);
		struct stat st;
		if (stat(p, &st) == 0 && (st.st_mode & 07777) != 0640) { printf("BAD image %s: mode %o, want 0640\n", p, st.st_mode & 07777); bad++; }
		int fd = open(p, O_PATH);
		if (fd < 0) { printf("BAD open O_PATH %s: %s\n", p, strerror(errno)); bad++; continue; }
		byFd("image", fd, p, blk, ma, mi);
		// A device opened in the lower layer before the copy-up a chmod makes.
		int early = blk == 0 || blk == 1 ? open(p, O_RDONLY) : -1;
		if (chmod(p, 0604) != 0) { printf("BAD chmod %s: %s\n", p, strerror(errno)); bad++; }
		byName(p, blk, ma, mi);
		byFd("image+chmod", fd, p, blk, ma, mi);
		if (early >= 0) {
			wantMode("early fd after chmod", early, p, 0604, -1, -1);
			if (chown(p, 3, 4) != 0) { printf("BAD chown %s: %s\n", p, strerror(errno)); bad++; }
			wantMode("early fd after chown", early, p, 0604, 3, 4);
			if (fchmod(early, 0600) != 0) { printf("BAD fchmod early %s: %s\n", p, strerror(errno)); bad++; }
			wantMode("early fd after fchmod", early, p, 0600, 3, 4);
			byFd("image+early", early, p, blk, ma, mi);
			fdIno("image+early", early, p);
			close(early);
		}
		int rd = blk == 2 ? -1 : open(p, O_RDONLY);
		if (rd >= 0) {
			struct stat a, b;
			if (stat(p, &a) != 0 || fstat(rd, &b) != 0 || a.st_dev != b.st_dev || a.st_ino != b.st_ino) {
				printf("BAD identity %s: stat %lu:%lu fstat %lu:%lu\n", p, (unsigned long)a.st_dev, (unsigned long)a.st_ino, (unsigned long)b.st_dev, (unsigned long)b.st_ino);
				bad++;
			}
			byFd("image+chmod+read", rd, p, blk, ma, mi);
			fdIno("image+chmod+read", rd, p);
			close(rd);
		}
		char q[300];
		snprintf(q, sizeof q, "%s.moved", p);
		if (rename(p, q) != 0) { printf("BAD rename %s: %s\n", p, strerror(errno)); bad++; } else byName(q, blk, ma, mi);
		byFd("image+rename", fd, q, blk, ma, mi);
		close(fd);
	}
	if (bad) {
		printf("%d failures\n", bad);
		return 3;
	}
	printf("MKNODRDEV-OK\n");
	return 0;
}
