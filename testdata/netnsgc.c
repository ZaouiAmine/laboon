// A network namespace's state goes with its last process: children that each
// fill a namespace of their own with addresses and firewall rules, together
// well over what a run's netlink models may hold at once, all succeed.
#define _GNU_SOURCE
#include <linux/netfilter.h>
#include <linux/netfilter/nfnetlink.h>
#include <linux/netfilter/nf_tables.h>
#include <linux/netlink.h>
#include <linux/rtnetlink.h>
#include <sched.h>
#include <stdio.h>
#include <string.h>
#include <sys/socket.h>
#include <sys/wait.h>
#include <unistd.h>

enum {
	addrs = 1800,
	rules = 140,      // each rule's expressions, as stored, cost their size
	exprBytes = 60000,
	children = 12,    // about 1.5 times the run's 64 MiB budget in all
};

struct addrReq {
	struct nlmsghdr h;
	struct ifaddrmsg a;
	struct rtattr r;
	unsigned char ip[4];
};

static struct addrReq abuf[addrs];
static char msg[exprBytes + 256];
static char r[65536];

// ok reads replies until the ack of seq, failing on any error before it.
static int ok(int s, unsigned seq, const char *what) {
	for (;;) {
		ssize_t got = recv(s, r, sizeof r, 0);
		if (got <= 0) {
			perror(what);
			return 0;
		}
		for (struct nlmsghdr *h = (struct nlmsghdr *)r; NLMSG_OK(h, got); h = NLMSG_NEXT(h, got)) {
			if (h->nlmsg_type != NLMSG_ERROR)
				continue;
			int e = ((struct nlmsgerr *)NLMSG_DATA(h))->error;
			if (e) {
				printf("%s: seq %u: errno %d\n", what, h->nlmsg_seq, -e);
				return 0;
			}
			if (h->nlmsg_seq == seq)
				return 1;
		}
	}
}

static int fillAddrs(int round) {
	int s = socket(AF_NETLINK, SOCK_RAW, NETLINK_ROUTE);
	if (s < 0) {
		perror("netlink route");
		return 1;
	}
	for (int i = 0; i < addrs; i++) {
		struct addrReq *q = &abuf[i];
		memset(q, 0, sizeof *q);
		q->h.nlmsg_len = sizeof *q;
		q->h.nlmsg_type = RTM_NEWADDR;
		q->h.nlmsg_flags = NLM_F_REQUEST | NLM_F_CREATE | (i == addrs - 1 ? NLM_F_ACK : 0);
		q->h.nlmsg_seq = i + 1;
		q->a.ifa_family = AF_INET;
		q->a.ifa_prefixlen = 32;
		q->a.ifa_index = 1;
		q->r.rta_len = 8;
		q->r.rta_type = IFA_LOCAL;
		q->ip[0] = 10, q->ip[1] = i >> 16, q->ip[2] = i >> 8, q->ip[3] = i;
	}
	if (send(s, abuf, sizeof abuf, 0) != (ssize_t)sizeof abuf) {
		perror("send addrs");
		return 1;
	}
	if (!ok(s, addrs, "addrs"))
		return 1;
	struct {
		struct nlmsghdr h;
		struct ifaddrmsg a;
	} dump = {{sizeof dump, RTM_GETADDR, NLM_F_REQUEST | NLM_F_DUMP, 1, 0}, {AF_INET}};
	if (send(s, &dump, sizeof dump, 0) != sizeof dump) {
		perror("dump");
		return 1;
	}
	int n = 0;
	for (;;) {
		ssize_t got = recv(s, r, sizeof r, 0);
		if (got <= 0) {
			perror("recv dump");
			return 1;
		}
		for (struct nlmsghdr *h = (struct nlmsghdr *)r; NLMSG_OK(h, got); h = NLMSG_NEXT(h, got)) {
			if (h->nlmsg_type == RTM_NEWADDR)
				n++;
			if (h->nlmsg_type == NLMSG_DONE) {
				close(s);
				if (n != addrs) {
					printf("round %d: %d addresses in the namespace, want %d\n", round, n, addrs);
					return 1;
				}
				return 0;
			}
		}
	}
}

// put appends attribute typ holding n bytes of v (zeros when v is NULL) at off.
static int put(int off, int typ, const void *v, int n) {
	struct nlattr *a = (struct nlattr *)(msg + off);
	a->nla_len = NLA_HDRLEN + n;
	a->nla_type = typ;
	if (v)
		memcpy(msg + off + NLA_HDRLEN, v, n);
	else
		memset(msg + off + NLA_HDRLEN, 0, n);
	return off + NLA_ALIGN(NLA_HDRLEN + n);
}

// nft sends one nftables message of type typ whose attributes put fills.
static int nft(int s, int typ, unsigned seq, int ack, int (*attrs)(int)) {
	struct nlmsghdr *h = (struct nlmsghdr *)msg;
	struct nfgenmsg *g = (struct nfgenmsg *)(msg + NLMSG_HDRLEN);
	memset(msg, 0, NLMSG_HDRLEN + sizeof *g);
	g->nfgen_family = NFPROTO_INET;
	g->version = NFNETLINK_V0;
	int len = attrs(NLMSG_HDRLEN + NLMSG_ALIGN(sizeof *g));
	h->nlmsg_len = len;
	h->nlmsg_type = NFNL_SUBSYS_NFTABLES << 8 | typ;
	h->nlmsg_flags = NLM_F_REQUEST | NLM_F_CREATE | (ack ? NLM_F_ACK : 0);
	h->nlmsg_seq = seq;
	if (send(s, msg, len, 0) != len) {
		perror("send nft");
		return 0;
	}
	return 1;
}

static int tableAttrs(int off) { return put(off, NFTA_TABLE_NAME, "t", 2); }
static int chainAttrs(int off) { return put(put(off, NFTA_CHAIN_TABLE, "t", 2), NFTA_CHAIN_NAME, "c", 2); }
static int ruleAttrs(int off) {
	off = put(put(off, NFTA_RULE_TABLE, "t", 2), NFTA_RULE_CHAIN, "c", 2);
	return put(off, NFTA_RULE_EXPRESSIONS, NULL, exprBytes);
}

static int fillRules(void) {
	int s = socket(AF_NETLINK, SOCK_RAW, NETLINK_NETFILTER);
	if (s < 0) {
		perror("netlink netfilter");
		return 1;
	}
	if (!nft(s, NFT_MSG_NEWTABLE, 1, 0, tableAttrs) || !nft(s, NFT_MSG_NEWCHAIN, 2, 0, chainAttrs))
		return 1;
	for (int i = 0; i < rules; i++)
		if (!nft(s, NFT_MSG_NEWRULE, 3 + i, i == rules - 1, ruleAttrs))
			return 1;
	int good = ok(s, 2 + rules, "rules");
	close(s);
	return !good;
}

int main(void) {
	for (int c = 0; c < children; c++) {
		pid_t p = fork();
		if (p == 0) {
			if (unshare(CLONE_NEWNET)) {
				perror("unshare");
				_exit(1);
			}
			int rc = fillAddrs(c) || fillRules();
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
