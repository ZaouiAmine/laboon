package hostfs

// namesExact reports whether each directory below dir has one path only. It
// never does on darwin: APFS and HFS+ match names regardless of Unicode
// normalization, even on a case-sensitive volume, and by default regardless of
// case.
func namesExact(string) bool { return false }
