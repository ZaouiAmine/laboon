// args: the inputs a syscall's arguments point at, which the stub copies into
// its slot's argument area as the call enters, as Linux copies a syscall's
// input structures from user memory when it starts, and the results the
// supervisor leaves in the slot's window, which the stub copies out as the
// call returns, as copy_to_user would. The supervisor then moves them through
// shared memory instead of with a process_vm_readv or writev each
// (sandbox/args.go), and reads anything not copied from guest memory as
// before. The layout and the table are argtab.zig's. A copy that faults stops
// there, as copy_from_user does, and records what it got; a result that
// faults makes the call's result EFAULT.

const stub = @import("stub.zig");
const tab = @import("argtab.zig");
const arch = stub.arch;

pub const AREA_SIZE = tab.AREA_SIZE;

// The argument areas, indexed like the slots (window offset 0x130_).
pub inline fn areasAddr() u64 {
    return stub.winBase + 0x13000000000;
}

// The slots' windows follow the slots and their signal areas, as in the memfd.
fn windowOf(ch: *stub.Chan) [*]u8 {
    const slot = (@intFromPtr(ch) - stub.slotsAddr()) / stub.SLOT_SIZE;
    return @ptrFromInt(stub.slotsAddr() + stub.sig.AREA_LEN + slot * tab.WIN_BYTES);
}

fn areaOf(ch: *stub.Chan) [*]u8 {
    const slot = (@intFromPtr(ch) - stub.slotsAddr()) / stub.SLOT_SIZE;
    return @ptrFromInt(areasAddr() + slot * tab.AREA_SIZE);
}

const Mem = struct {
    pub fn copyIn(dst: [*]u8, src: u64, n: u64) u64 {
        return arch.copyUser(dst, src, n);
    }
    pub fn strIn(dst: [*]u8, src: u64, max: u64) u64 {
        return arch.strIn(dst, src, max);
    }
};

fn copyOut(dst: u64, src: u64, n: u64) bool {
    return arch.copyUser(@ptrFromInt(dst), src, n) == n;
}

// prefetch copies syscall n's inputs at args a into ch's argument area. A
// traced thread copies none: its tracer may change them at the entry stop.
pub fn prefetch(ch: *stub.Chan, n: u64, a: [6]u64) void {
    const area = areaOf(ch);
    const h: *tab.Hdr = @ptrCast(@alignCast(area));
    h.n = 0;
    h.nout = 0;
    h.flags = 0;
    if (ch.stdio & stub.STDIO_TRACED != 0) return;
    h.flags = tab.APPLY;
    tab.fill(Mem, area, n, a);
}

// apply copies the results the supervisor left for the call that just
// returned r to guest memory and returns the call's result: r, or EFAULT when
// a result's guest range faults.
pub fn apply(ch: *stub.Chan, r: u64) u64 {
    const h: *tab.Hdr = @ptrCast(@alignCast(areaOf(ch)));
    defer {
        h.nout = 0;
        h.flags = 0;
    }
    if (h.flags & tab.APPLY == 0) return r;
    return if (tab.copyOuts(h, windowOf(ch), copyOut)) r else EFAULT;
}

const EFAULT: u64 = @bitCast(@as(i64, -14));
