# 4 KiB guest pages on 16 KiB hosts

Linux x86-64 always uses 4 KiB pages. Linux arm64 programs are usually linked
for 64 KiB pages (`max-page-size`), but some are linked for 4 KiB. An Apple
Silicon Mac uses 16 KiB pages. This note describes how laboon closes that gap
on macOS, what it verified, and what is still open.

## Where each guest runs

| guest | how it is linked | backend | AT_PAGESZ |
|---|---|---|---|
| x86-64, any | 4 KiB | native stub, under Rosetta | 4096 |
| arm64 PIE | 16/64 KiB (the usual case) | native stub | 16384 |
| arm64 PIE | 4 KiB (segments not congruent mod 16 KiB) | HVF VM | 4096 |
| arm64 non-PIE `ET_EXEC` below 4 GiB | any | HVF VM | 4096 |
| arm64 non-PIE `ET_EXEC` above 4 GiB | any | native stub | 16384 |

### x86-64: no emulation needed

XNU gives each task's VM map its own page size, and Rosetta tasks get 4 KiB:
`getpagesize()` is 4096, and `mmap`, `MAP_FIXED` and `mprotect` work at 4 KiB.
The x86-64 stub is itself a Rosetta process, so `tstate.page` is 0x1000 for it,
and every mmap, mprotect, munmap and mremap the guest makes at 4 KiB maps 1:1
onto Darwin. File mappings at 4 KiB offsets, permissions that change every
4 KiB, and glibc's and musl's loaders laying out 4 KiB-aligned libraries all
work as on Linux. The supervisor reports the guest's own page size
(`guestPageSize`), not the host's.

This holds whichever supervisor runs: the Rosetta x86-64 one, or the native
arm64 one, which runs only the x86-64 stub under Rosetta.

Checked on the M4 on 2026-11-28, on this branch, with both supervisors, using
the Alpine 3.20 x86_64 minirootfs (dynamic musl):
`busybox sh -c 'getconf PAGESIZE'` printed `4096`, and `apk --version` and
`apk info -vv` worked (libcrypto, libssl, libz loaded by ld-musl).
`TestX64Dynamic` runs that root's dynamic busybox (`getconf PAGESIZE` must
print 4096) and `apk --version` in both darwin suites, so the native arm64
supervisor's x86-64 dynamic path has a regression test; `TestAlpine` covers the
rest of Alpine in the darwin/amd64 suite.

An earlier note, `darwin-x64-dynamic-pagesize`, said dynamic x86-64 guests were
blocked by the page-size mismatch. That came from the stub's own 16 KiB checks.
It was fixed in 830bd82, which sets `tstate.page` from the VM-map page size, and
in the darwin-x64-4kpage work that followed.

### arm64 linked for 4 KiB: run in the VM

An arm64 guest whose `p_vaddr` and `p_offset` differ by an amount that is not a
multiple of 16 KiB cannot be loaded the native way:

- The native stub cannot map such a segment file-backed. It can copy it in
  (`loadElf` does this), but a 16 KiB page then holds the end of `.text` and the
  start of `.data`, which needs read+write+execute.
- With AT_PAGESZ=16384, ld.so cannot map the program's libraries. musl's
  `mmap(MAP_FIXED, off & -16K)` fails with EINVAL (`Error loading shared
  library: Invalid argument`). glibc fails its congruence check (`ELF load
  command address/offset not page-aligned`).
- Telling the guest AT_PAGESZ=4096 would make the native stub emulate every
  mmap and mprotect of the process at 4 KiB on 16 KiB pages (see "In-stub
  emulation" below).

The HVF backend (`hvf_stub.zig`, `vmm.zig`) already runs Linux arm64 code in a
VM whose stage-1 page tables are 4 KiB, with exact Linux semantics for mmap,
mprotect, file mappings at 4 KiB offsets, brk, fork, threads and signals. It is
what runs non-PIE low-linked guests, including Go's toolchain. So:

- `needsHvf` (run_darwin.go) also returns true for an arm64 `ET_DYN` with any
  PT_LOAD where `(p_vaddr - p_offset) % 16 KiB != 0`. Execve uses the same
  check (`exec_darwin.go`), so an exec into such a program respawns into the
  HVF stub. An exec out of one respawns into the native stub.
- The HVF stub loads a PIE main program at `PIE_BASE` (16 MiB, lld's arm64
  non-PIE image base) plus a random slide of up to 256 MiB in 64 KiB steps
  (`lay.pie_slide`, none under ADDR_NO_RANDOMIZE), not at 0. The slide shrinks
  to what leaves the image and a full break gap below the stack, so a large
  image loads whatever is drawn. The interpreter loads at its randomized
  `lay.interp`, as before.
- The main program must end below the stack (`lay.stack_top - STACK_LEN`), which
  the page tables (`L3_BASE`) and the vectors follow.
  `loadGuestAt` refuses one that does not, and a segment that runs past its
  file, and the stub exits 1. Before, it copied such an image over the page
  tables.

Within the guest everything is 4 KiB: AT_PAGESZ is 4096, and ld.so maps
4 KiB-aligned libraries itself, through the VM's mmap.

### arm64 non-PIE above 4 GiB, and RWX segments: emulated straddle pages

`loadElf` still loads a 4 KiB-linked image the native way when it is a
high-linked `ET_EXEC`, which does not go to HVF. It gives each 16 KiB page the
union of the protections of the segments over it. Where code and writable data
share a page, that union is RWX, which Darwin `mprotect` refuses, and the stub
used to `_exit(6)`. A segment that is itself RWX gives the same union.

Such a page is now handed to `wx.protect` with the guest protection RWX,
emulated, as `mprotect` hands over RWX memory the guest asks for. The host maps
it read+write without execute. Its first instruction fetch makes it executable
(and read-only); a store into it from another page makes it writable again. Each
page alternates on its own, so code on one RWX page storing into data on
another runs at full speed once both have settled. A store a page's own code
makes into it cannot alternate so: the page stops running, its svcs put back,
and the store runs out of line (`wx.ownStore`, `ool.zig`); the next fetch has
the page rewritten from its new bytes, so a syscall the code wrote there is
served as the guest's. A near call on x86-64 whose stack is in its own page
runs as its push (`ool.runCall`). Only a store exclusive, whose loop would lose
its monitor to every stop of the page, and a store that cannot run out of line
make the page a MAP_JIT page (`wx.selfWrite`), with the traps it has.

An earlier version mapped every such page MAP_JIT at load time. A MAP_JIT
region is writable or executable per thread, for all its pages at once, so every
store from image code into image data went out of line. A store exclusive whose
window has a branch in it, such as musl's `__tl_lock` (`ldaxr`, `cbz` forward,
`stlxr`), cannot run out of line, and the guest got SIGSEGV at its first
`pthread_create`.

The loader cannot ask the supervisor whether the run allows RWX memory (it
serves no guest syscall, so `hostCall` has no frame). The supervisor puts the
answer in the channel's layout word (`layoutRejectRWX`, set for the first
program in `run_darwin.go` and for every exec in `execLayout`). With
`WithRejectRWX`, an image with an RWX page exits 6 as before, and `mem.zig`'s
`rwxAllowed` takes the same answer without a call. On x86-64 (Rosetta), where
Darwin grants RWX, such a page is still mapped RWX directly.

Limits:

- A straddle page whose own code runs a store exclusive into it is a MAP_JIT
  page, so a store exclusive in it with a branch in its window still faults
  (the limit above, now only for such pages), and what is written there from
  then on runs unrewritten. The same holds for any guest JIT.
- Every store a page's own code makes into it stops the page and refaults its
  next fetch, which rewrites the page through the supervisor when it holds an
  svc: code that keeps data in its own executable page runs several times
  slower than with MAP_JIT, as on Windows.
- With `WithRejectRWX` a high `ET_EXEC` linked for 4 KiB does not load, though
  it asked for no RWX segment: its straddle page has no W^X form.

A fork child of a high-linked arm64 `ET_EXEC` used to die with SIGSEGV at its
first syscall, at any page size and on main too. A fork copies the guest window
(1 TiB up), the mappings `mem.zig` records, and the program's image as
`procinfo` names it, which stops at the end of the segments. A PIE's islands
after its image lie in the guest window; a program linked below it, at
0x7000000000 say, had its islands left behind. `mem.noteImage` now keeps the
stub's own loads, each image with its islands, and the fork copies them and
hands the list on. `TestPage4KHigh` (`page4khi`: page4k as a static non-PIE at
0x7000000000, arm64 only, since x86-64's small code model cannot be linked
there) runs it natively: the straddle page, threads storing into it, a fork.

## Verification (M4, 2026-11-28)

- Probes, arm64, `-Wl,-z,max-page-size=4096`: static-PIE hello, threads,
  forker and signals (`fails=0`); a non-PIE hello; a dynamic PIE and a dynamic
  non-PIE `m5dyn` with a 4 KiB-linked `libm5.so` in the Alpine aarch64 root.
  All exit 0 and report `pagesize=4096`. Main's build kills static-PIE ones with
  `stub died: exit status 6`, and fails dynamic PIE ones in ld-musl.
- `TestPage4K` (`testdata/page4k.c`, static PIE) checks the page size,
  mprotect of one 4 KiB page inside a 16 KiB mapping (a store into it faults at
  that exact address, and its neighbours stay writable), threads and fork. On
  arm64 it runs in the VM; in the darwin/amd64 suite its x86-64 build runs
  natively at 4 KiB. There is no `page4k+x64`: under the native arm64
  supervisor x86-64 is covered by `TestX64Dynamic` and `abicheck+x64`.
- `TestPage4KDynamic` runs `page4kdyn`, page4k as a dynamic PIE linked for
  4 KiB pages against `libm5k.so` (libm5 linked for 4 KiB too), in Alpine: an
  Alpine shell execs into it (a respawn into the VM on arm64), ld-musl maps both
  at 4 KiB, it calls into the library, forks, runs threads, then execs
  `/bin/echo` (busybox, back in the native stub).
- `TestImageRWX` patches every PT_LOAD of `signals` and `signals+musl` to RWX
  and runs them natively (threads, forks, signals: `done fails=0`); with
  `RejectRWX` they must not load.
- `TestPage4KHigh`, above.
- Probes: a guest `mprotect` of one page of a loader RWX region to read-only
  faults a store at it, and back to read+write and RWX works (this used to be
  an open item before). A 4 KiB-linked static PIE with a 1.1 GB bss is refused
  (exit 1); with 900 MB it loads every time, slide and all; a small one's
  `main` moves between runs.
- `scripts/guests.sh` stages `page4kdyn`, `libm5k.so` and (arm64) `page4khi`
  with the musl part.
  The new tests fail as "not staged" until a gate's guest directory is
  restaged.
- Full darwin/arm64 `sandbox.test` on the final commit: 250/250 top-level tests
  pass, nothing skipped. Full darwin/amd64 (Rosetta) `sandbox.test`: everything
  passes but `TestOwnSyscall`, which fails the same way on main ("stub died:
  signal: bad system call": an x86-64 syscall the guest writes into its own
  RWX page reaches the backstop).

## Still open

1. **A 16 KiB-congruent program that loads a 4 KiB-linked library.** The routing
   looks only at the main program. If its libraries (DT_NEEDED) or anything it
   dlopens are linked for 4 KiB, the process is already native at 16 KiB, and
   ld.so fails loudly, never silently. Next step: in `needsHvf`, walk the
   DT_NEEDED closure through the vfs, using the guest's ld.so search path, and
   send the process to HVF if any library needs 4 KiB. dlopen at run time cannot
   switch backend, so that case needs the in-stub emulation below.
2. **HVF is slower per syscall** than the native stub (a VM exit per call). That
   only matters for 4 KiB-linked arm64 programs, which are rare: GNU ld, lld, Go
   and Zig all default to 64 KiB on aarch64.
3. **Linux hosts with 16 or 64 KiB kernels** (Asahi, RHEL arm64 64K) have the
   same problem for 4 KiB-linked arm64 guests. There is no HVF there. The
   options are the in-stub emulation below or a KVM backend.
## In-stub emulation (designed, not built)

This is the general mechanism for a process that must stay in the native stub
while its guest page is 4 KiB on a 16 KiB host. It would be needed for open
items 1 (dlopen) and 3. Every guest-facing size uses `GUEST_PAGE` (4 KiB), and
every Darwin call uses `PAGE` (16 KiB).

- **Intended-protection tracker.** A sorted list of `{lo, hi, prot, backing}`
  at 4 KiB granularity, holding what the guest asked for. It is updated by
  mmap, mprotect, munmap, mremap and brk. It is the source for `/proc/self/maps`
  and smaps, and for deciding faults. It is never derived from the live Darwin
  protection: that carries staging and neighbouring write access, and gave
  wrong RWX unions in the 2026-11-20 attempt.
- **Host protection of a 16 KiB page** is the union of the intents of its four
  4 KiB pages, with a fixed rule. Each part is `R`, `RW`, `RX` or none. The
  union is RWX only when one part is writable and another executable, and then
  the page is emulated RWX (`wx.protect`, as the loader's straddle pages are):
  never ordinary RWX, and MAP_JIT only once its own code stores into it, since
  a MAP_JIT page sends every store from code on any JIT page out of line. Pages
  wholly inside
  one region keep their exact protection. Inside a straddle page, a part the
  guest made stricter than the union is not enforced by hardware. To enforce it
  (for guard pages, say), keep the host page at the strictest part and emulate
  stores into the looser parts from the fault handler, as `jit.flip` and the
  out-of-line store runner (`ool.zig`) already do.
- **Anonymous mmap and munmap.** Reserve and release whole 16 KiB host pages. A
  partial munmap zeroes the 4 KiB parts and marks them free in the tracker.
  The host page is released when all four parts are free. `MAP_FIXED` over part
  of a host page zeroes that part in place, with no Darwin `MAP_FIXED`.
- **Private file mappings at 4 KiB offsets.** Map file-backed (Darwin
  `MAP_FIXED`, offset rounded down to 16 KiB) when `addr` and `offset` are
  congruent mod 16 KiB and the mapping covers whole host pages. Otherwise copy
  in: read through the vfs into a heap buffer, then memcpy into the reserved
  span. Never read straight into memory backed by the same file (the vnode-lock
  self-deadlock `loadElf` hit). Code pages copied in are rewritten like
  `mapFileAt`'s `.copy` regions.
- **Shared file mappings at 4 KiB offsets** cannot be copied in and stay
  coherent. Serve them only when they are congruent mod 16 KiB, and return
  EINVAL otherwise (a loud failure). Making them coherent would need the broker's
  freeze/cool machinery from `wx.zig`, extended to partial pages.
- **ld.so's segment layout.** glibc maps the library's whole span, then each
  segment with `MAP_FIXED` at 4 KiB-aligned addresses and offsets, then applies
  RELRO with mprotect at 4 KiB. musl does the same with `mmap_fixed`. With the
  rules above, the span reservation is one host mapping, each segment is copied
  in (offsets usually differ mod 16 KiB), and the protection of each host page
  is the union of its parts. Protections are applied per host page after each
  call, so the incremental mmap-then-protect order needs no deferral.
- **mremap** moves whole host pages when source, destination and length are
  congruent. Otherwise it copies into a fresh reservation, and the tracker moves
  the intents.
- **Fork** copies the tracker with the regions.

On darwin arm64 the HVF route covers the same programs with exact semantics and
no new state in the stub, so this was left for when one of those items needs it.
