package hostfs

import "golang.org/x/sys/unix"

const fsCasefoldFl = 0x40000000

// namesExact reports whether each directory below dir has one path only, so a
// change to its names can be filed under that path. A casefolded directory
// (chattr +F, inherited by the directories made in it) breaks that.
func namesExact(dir string) bool {
	fd, err := unix.Open(dir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return false
	}
	defer unix.Close(fd)
	flags, err := unix.IoctlGetUint32(fd, unix.FS_IOC_GETFLAGS)
	if err != nil {
		// A filesystem without inode flags has no casefolding either.
		return err == unix.ENOTTY || err == unix.EOPNOTSUPP
	}
	return flags&fsCasefoldFl == 0
}
