// A network namespace's state goes with its last process: children that each
// fill a namespace of their own with addresses, many times over what a run's
// netlink models may hold at once, all succeed.
#define _GNU_SOURCE
#include <linux/netlink.h>
#include <linux/rtnetlink.h>
#include <sched.h>
#include <stdio.h>
#include <string.h>
#include <sys/socket.h>
#include <sys/wait.h>
#include <unistd.h>

enum { per = 1800, sends = 5, children = 150 };

struct req {
	struct nlmsghdr h;
	struct ifaddrmsg a;
	struct rtattr r;
	unsigned char ip[4];
};

static struct req buf[per];

static int fill(int round) {
	int s = socket(AF_NETLINK, SOCK_RAW, NETLINK_ROUTE);
	if (s < 0) {
		perror("netlink");
		return 1;
	}
	for (int k = 0; k < sends; k++) {
		for (int i = 0; i < per; i++) {
			struct req *q = &buf[i];
			memset(q, 0, sizeof *q);
			q->h.nlmsg_len = sizeof *q;
			q->h.nlmsg_type = RTM_NEWADDR;
			q->h.nlmsg_flags = NLM_F_REQUEST | NLM_F_CREATE;
			q->h.nlmsg_seq = i + 1;
			q->a.ifa_family = AF_INET;
			q->a.ifa_prefixlen = 32;
			q->a.ifa_index = 1;
			q->r.rta_len = 8;
			q->r.rta_type = IFA_LOCAL;
			int n = k * per + i;
			q->ip[0] = 10, q->ip[1] = n >> 16, q->ip[2] = n >> 8, q->ip[3] = n;
		}
		if (send(s, buf, sizeof buf, 0) != (ssize_t)sizeof buf) {
			perror("send");
			return 1;
		}
	}
	// Only a failure is answered, and the namespace then holds every address.
	struct {
		struct nlmsghdr h;
		struct ifaddrmsg a;
	} dump = {{sizeof dump, RTM_GETADDR, NLM_F_REQUEST | NLM_F_DUMP, 1, 0}, {AF_INET}};
	if (send(s, &dump, sizeof dump, 0) != sizeof dump) {
		perror("dump");
		return 1;
	}
	static char r[65536];
	int addrs = 0;
	for (;;) {
		ssize_t got = recv(s, r, sizeof r, 0);
		if (got <= 0) {
			perror("recv");
			return 1;
		}
		for (struct nlmsghdr *h = (struct nlmsghdr *)r; NLMSG_OK(h, got); h = NLMSG_NEXT(h, got)) {
			if (h->nlmsg_type == NLMSG_ERROR) {
				printf("round %d: errno %d\n", round, -((struct nlmsgerr *)NLMSG_DATA(h))->error);
				return 1;
			}
			if (h->nlmsg_type == RTM_NEWADDR)
				addrs++;
			if (h->nlmsg_type == NLMSG_DONE) {
				if (addrs != per * sends) {
					printf("round %d: %d addresses in the namespace, want %d\n", round, addrs, per * sends);
					return 1;
				}
				return 0;
			}
		}
	}
}

int main(void) {
	for (int c = 0; c < children; c++) {
		pid_t p = fork();
		if (p == 0) {
			if (unshare(CLONE_NEWNET)) {
				perror("unshare");
				_exit(1);
			}
			int rc = fill(c);
			fflush(stdout);
			_exit(rc);
		}
		int st;
		if (waitpid(p, &st, 0) != p || !WIFEXITED(st) || WEXITSTATUS(st)) {
			printf("child %d failed\n", c);
			return 1;
		}
	}
	printf("NETNSGC-OK\n");
	return 0;
}
