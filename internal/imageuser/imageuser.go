// Package imageuser resolves an image's USER against the passwd and group
// files of its root filesystem, as docker does for run and for a build's RUN.
package imageuser

import (
	"bufio"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/samyfodil/laboon/filesystems/hostfs"
	"github.com/samyfodil/laboon/internal/namespace"
	"github.com/samyfodil/laboon/internal/sandbox"
)

// Resolve turns an image's USER ("", a name, uid, uid:gid or name:group) into
// the credentials the first process runs as, reading /etc/passwd and
// /etc/group from the rootfs to resolve names and a user's supplementary
// groups, as docker run does. "" (or root) returns nil, which runs as root.
func Resolve(root, spec string) (*sandbox.UserID, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return nil, nil
	}
	db := open(root)
	userPart, groupPart, hasGroup := strings.Cut(spec, ":")

	u := &sandbox.UserID{}
	var name string
	gidKnown := false
	if n, err := strconv.ParseUint(userPart, 10, 32); err == nil {
		u.Uid = uint32(n)
	} else {
		pw, ok := db.passwd(func(e passwdEnt) bool { return e.name == userPart })
		if !ok {
			return nil, &userError{spec, "no such user " + userPart}
		}
		u.Uid, u.Gid, name, gidKnown = pw.uid, pw.gid, pw.name, true
	}

	if hasGroup {
		if n, err := strconv.ParseUint(groupPart, 10, 32); err == nil {
			u.Gid, gidKnown = uint32(n), true
		} else if gid, ok := db.groupGID(groupPart); ok {
			u.Gid, gidKnown = gid, true
		} else {
			return nil, &userError{spec, "no such group " + groupPart}
		}
	}
	if !gidKnown {
		// A numeric uid with no group runs with that gid, as docker does.
		u.Gid = u.Uid
	}
	if name != "" {
		u.Groups = db.supplementaryGroups(name, u.Gid)
	}
	if u.Uid == 0 && u.Gid == 0 && len(u.Groups) == 0 {
		return nil, nil // root, with full capabilities
	}
	return u, nil
}

// Home is the HOME docker's RUN gets when the environment sets none: the home
// field of the user's /etc/passwd entry (by name, or by uid for a numeric user
// or the default root user), even when that field is empty. A user with no
// entry gets "/", and a named user with no entry is an error, as it is for
// Resolve.
func Home(root, spec string) (string, error) {
	userPart, _, _ := strings.Cut(strings.TrimSpace(spec), ":")
	var match func(passwdEnt) bool
	uid, numErr := strconv.ParseUint(userPart, 10, 32)
	switch {
	case userPart == "":
		match = func(e passwdEnt) bool { return e.uid == 0 }
	case numErr == nil:
		match = func(e passwdEnt) bool { return e.name == userPart || uint64(e.uid) == uid }
	default:
		match = func(e passwdEnt) bool { return e.name == userPart }
	}
	if pw, ok := open(root).passwd(match); ok {
		return pw.home, nil
	}
	if userPart != "" && numErr != nil {
		return "", &userError{spec, "no such user " + userPart}
	}
	return "/", nil
}

type userError struct{ spec, why string }

func (e *userError) Error() string { return "user " + strconv.Quote(e.spec) + ": " + e.why }

type passwdEnt struct {
	name     string
	uid, gid uint32
	home     string
}

// db reads an image's passwd and group files through a Namespace confined to
// its root, so a symlink planted at /etc/passwd resolves inside the image and
// never reaches a host file.
type db struct{ ns *namespace.Namespace }

func open(root string) db { return db{namespace.NewNamespace(hostfs.NewDirFS(root))} }

// passwd finds the first /etc/passwd entry match accepts.
func (d db) passwd(match func(passwdEnt) bool) (passwdEnt, bool) {
	var ent passwdEnt
	found := false
	d.eachLine("/etc/passwd", func(f []string) bool {
		if len(f) < 4 {
			return true
		}
		uid, e1 := strconv.ParseUint(f[2], 10, 32)
		gid, e2 := strconv.ParseUint(f[3], 10, 32)
		if e1 != nil || e2 != nil {
			return true
		}
		e := passwdEnt{name: f[0], uid: uint32(uid), gid: uint32(gid)}
		if len(f) >= 6 {
			e.home = f[5]
		}
		if match(e) {
			ent, found = e, true
			return false
		}
		return true
	})
	return ent, found
}

// groupGID finds a group's gid in the rootfs /etc/group.
func (d db) groupGID(name string) (uint32, bool) {
	var gid uint32
	found := false
	d.eachLine("/etc/group", func(f []string) bool {
		if len(f) >= 3 && f[0] == name {
			if g, err := strconv.ParseUint(f[2], 10, 32); err == nil {
				gid, found = uint32(g), true
				return false
			}
		}
		return true
	})
	return gid, found
}

// supplementaryGroups collects the groups a user is a member of in /etc/group,
// excluding its primary gid.
func (d db) supplementaryGroups(name string, primary uint32) []uint32 {
	var groups []uint32
	d.eachLine("/etc/group", func(f []string) bool {
		if len(f) < 4 {
			return true
		}
		for _, m := range strings.Split(f[3], ",") {
			if m == name {
				if g, err := strconv.ParseUint(f[2], 10, 32); err == nil && uint32(g) != primary {
					groups = append(groups, uint32(g))
				}
				break
			}
		}
		return true
	})
	return groups
}

// eachLine calls fn with the colon-split fields of each line of a passwd/group
// file, stopping when fn returns false. A missing file is not an error: an
// image may name a numeric id with no such file.
func (d db) eachLine(p string, fn func(fields []string) bool) {
	loc, err := d.ns.Resolve(p, true)
	if err != nil {
		return
	}
	f, err := loc.Node.Open(os.O_RDONLY)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(io.NewSectionReader(f, 0, 1<<62))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if !fn(strings.Split(line, ":")) {
			return
		}
	}
}
