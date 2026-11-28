// args: the macOS stub's side of the argument area (argtab.zig, shared with
// the Linux stub). As a call enters, the stub copies the inputs its arguments
// point at into the slot's area, and as it returns, it copies out the results
// the supervisor left in the slot's window, so a path or struct syscall costs
// one channel round trip instead of a peek or poke each (sandbox/args.go).
//
// The header is reset as each call ends, so a call posted without records
// (the stub's own requests, an HVF guest's) finds none.

const builtin = @import("builtin");
const tab = @import("argtab");
const sig = @import("sig.zig");

comptime {
    if (tab.arch != builtin.cpu.arch) @compileError("argtab is built for another architecture");
}

pub const AREA_SIZE = tab.AREA_SIZE;

const PAGE: u64 = 0x1000; // the guest's smallest page
const STR_STEP: u64 = 256;

// Mem copies with sig.copyGuest, which copies all n bytes or none.
const Mem = struct {
    pub fn copyIn(dst: [*]u8, src: u64, n: u64) u64 {
        return if (sig.copyGuest(@intFromPtr(dst), src, n)) n else 0;
    }

    // strIn copies in steps that never cross a page, so a string that ends
    // before an unmapped page is copied whole.
    pub fn strIn(dst: [*]u8, src: u64, max: u64) u64 {
        var got: u64 = 0;
        while (got < max) {
            const at = src + got;
            const n = @min(max - got, STR_STEP, PAGE - (at & (PAGE - 1)));
            if (!sig.copyGuest(@intFromPtr(dst + got), at, n)) return got;
            for (dst[got .. got + n], 0..) |c, i| {
                if (c == 0) return got + i + 1;
            }
            got += n;
        }
        return got;
    }
};

fn copyOut(dst: u64, src: u64, n: u64) bool {
    return sig.copyGuest(dst, src, n);
}

// prefetch copies syscall n's inputs at args a into area and reports whether
// the call's results may be left for apply. A traced thread copies none: its
// tracer may change them at the entry stop.
pub fn prefetch(area: [*]u8, traced: bool, n: u64, a: [6]u64) bool {
    const h: *tab.Hdr = @ptrCast(@alignCast(area));
    h.n = 0;
    h.nout = 0;
    h.flags = 0;
    if (traced) return false;
    h.flags = tab.APPLY;
    tab.fill(Mem, area, n, a);
    return true;
}

// apply copies the results the supervisor left in window w for the call that
// just returned r, when the call entered with them allowed, and returns the
// call's result: r, or EFAULT when a result's guest range faults. The header's
// flags cannot tell: the supervisor clears them as it takes the inputs.
pub fn apply(area: [*]u8, w: [*]const u8, r: u64, allowed: bool) u64 {
    defer drop(area);
    if (!allowed) return r;
    return if (flush(area, w)) r else EFAULT;
}

// flush copies the results left so far to guest memory and drops them: false
// when one faults.
pub fn flush(area: [*]u8, w: [*]const u8) bool {
    const h: *tab.Hdr = @ptrCast(@alignCast(area));
    defer h.nout = 0;
    return tab.copyOuts(h, w, copyOut);
}

// drop resets the header as a call ends, results left or not (a fork, clone,
// exec or thread end returns none).
pub fn drop(area: [*]u8) void {
    const h: *tab.Hdr = @ptrCast(@alignCast(area));
    h.n = 0;
    h.flags = 0;
    h.nout = 0;
}

const EFAULT: u64 = @bitCast(@as(i64, -14));
