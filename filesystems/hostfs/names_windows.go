package hostfs

// namesExact reports whether each directory below dir has one path only. It
// never does on Windows: NTFS reaches a directory by its 8.3 short name too,
// in a case-sensitive directory as well, and by default regardless of case.
func namesExact(string) bool { return false }
