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
`apk info -vv` worked (libcrypto, libssl, libz loaded by ld-musl). `TestAlpine` and `TestShell` cover this in the darwin/amd64 suite, which was not
rerun for this change. `TestGuestABI/abicheck+x64` covers it in the
darwin/arm64 suite, which was rerun.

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
  non-PIE image base), not at 0. The interpreter loads at its randomized
  `lay.interp`, as before.

Within the guest everything is 4 KiB: AT_PAGESZ is 4096, and ld.so maps
4 KiB-aligned libraries itself, through the VM's mmap.

### arm64 non-PIE above 4 GiB, and RWX segments: MAP_JIT straddle pages

`loadElf` still loads a 4 KiB-linked image the native way when it is a
high-linked `ET_EXEC`, which does not go to HVF. It gives each 16 KiB page the
union of the protections of the segments over it. Where code and writable data
share a page, that union is RWX, which Darwin `mprotect` refuses, and the stub
used to `_exit(6)`. Such a page now goes through `jit.protect` and becomes a
MAP_JIT page, as a guest's own RWX mapping does. Each thread then switches
between seeing it writable and seeing it executable when it faults (`jit.flip`).
A segment that is itself RWX now loads too.

The cost is in the straddle page only: the guest can write to the code
there, and alternating between running code and storing data in that page
costs a fault on each switch.

## Verification (M4, 2026-11-28)

- Probes, arm64, `-Wl,-z,max-page-size=4096`: static-PIE hello, threads,
  forker and signals (`fails=0`); a non-PIE hello; a dynamic PIE and a dynamic
  non-PIE `m5dyn` with a 4 KiB-linked `libm5.so` in the Alpine aarch64 root.
  All exit 0 and report `pagesize=4096`. Main's build kills static-PIE ones with
  `stub died: exit status 6`, and fails dynamic PIE ones in ld-musl.
- `TestPage4K` (`testdata/page4k.c`) checks the page size, mprotect of one
  4 KiB page inside a 16 KiB mapping (a store into it faults at that exact
  address, and its neighbours stay writable), threads and fork. On arm64 it runs
  in the VM. Its x86-64 build passes under the Rosetta supervisor and under the
  native arm64 supervisor.
- Full darwin/arm64 `sandbox.test`, run after each commit: 245/245 top-level
  tests pass, with nothing skipped.

## Still open

1. **A 16 KiB-congruent program that loads a 4 KiB-linked library.** The routing
   looks only at the main program. If its libraries (DT_NEEDED) or anything it
   dlopens are linked for 4 KiB, the process is already native at 16 KiB, and
   ld.so fails loudly, never silently. Next step: in `needsHvf`, walk the
   DT_NEEDED closure through the vfs, using the guest's ld.so search path, and
   send the process to HVF if any library needs 4 KiB. dlopen at run time cannot
   switch backend, so that case needs the in-stub emulation below.
2. **No ASLR for a PIE main program under HVF**: `PIE_BASE` is fixed. Draw it
   the way `drawLayout` draws `interp` (64 KiB steps, honouring
   `LAYOUT_NORAND`).
3. **HVF is slower per syscall** than the native stub (a VM exit per call). That
   only matters for 4 KiB-linked arm64 programs, which are rare: GNU ld, lld, Go
   and Zig all default to 64 KiB on aarch64.
4. **Linux hosts with 16 or 64 KiB kernels** (Asahi, RHEL arm64 64K) have the
   same problem for 4 KiB-linked arm64 guests. There is no HVF there. The
   options are the in-stub emulation below or a KVM backend.
5. **Guest mprotect on a native MAP_JIT straddle page** (high `ET_EXEC` only):
   `jit.protect` converts a page back only when `mem.isJit` knows it is JIT, and
   the loader's straddle pages are not in mem's region records. A later guest
   mprotect that covers one returns EACCES. Record them with `prot = 7` if this
   case shows up.

## In-stub emulation (designed, not built)

This is the general mechanism for a process that must stay in the native stub
while its guest page is 4 KiB on a 16 KiB host. It would be needed for open
items 1 (dlopen) and 4. Every guest-facing size uses `GUEST_PAGE` (4 KiB), and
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
  the page is MAP_JIT (`jit.zig`) and never ordinary RWX. Pages wholly inside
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
