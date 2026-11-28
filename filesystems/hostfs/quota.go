package hostfs

import (
	"path"
	"sync"
	"syscall"

	"github.com/samyfodil/laboon/core"
)

// nodeCost is what every object costs a Quota besides its bytes: an inode and
// its directory entry, so a tree of empty files is bounded too.
const nodeCost = 4096

// A Quota caps what the HostDirFS trees it is set on (SetQuota) hold
// together: each object they create costs nodeCost, and a regular file its
// size besides, a sparse one at its full size. A create or a write past it
// fails with ENOSPC, as on a full tmpfs; a write that only partly fits is
// short. An object counts until its last name is gone and no File holds it.
// Objects a tree had before the Quota was set count from their first write.
type Quota struct {
	max int64

	mu      sync.Mutex
	used    int64
	charged map[core.NodeID]int64 // what each object costs now
	open    map[core.NodeID]int   // Files holding it
	gone    map[core.NodeID]bool  // nameless but held: freed at its last Close
}

// NewQuota makes a Quota of max bytes.
func NewQuota(max int64) *Quota {
	return &Quota{max: max, charged: map[core.NodeID]int64{}, open: map[core.NodeID]int{}, gone: map[core.NodeID]bool{}}
}

// Used is what the trees hold now, in bytes.
func (q *Quota) Used() int64 {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.used
}

// SetQuota puts f under q; nil lifts it. Set it before f is in use.
func (f *HostDirFS) SetQuota(q *Quota) { f.quota = q }

// set records id's cost as c. q.mu held.
func (q *Quota) set(id core.NodeID, c int64) {
	q.used += c - q.charged[id]
	q.charged[id] = c
}

// free forgets id, or, while a File holds it, marks it to go at the last
// Close. q.mu held.
func (q *Quota) free(id core.NodeID) {
	if q.open[id] > 0 {
		q.gone[id] = true
		return
	}
	q.used -= q.charged[id]
	delete(q.charged, id)
}

// room is how many bytes id may grow by. q.mu held.
func (q *Quota) room(id core.NodeID, grow int64) int64 {
	if _, ok := q.charged[id]; !ok {
		grow += nodeCost
	}
	return q.max - q.used - grow
}

// create charges a new object before the host makes it.
func (q *Quota) create() error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.used+nodeCost > q.max {
		return syscall.ENOSPC
	}
	q.used += nodeCost
	return nil
}

// created moves the charge create took onto the object made, or gives it
// back if none was.
func (q *Quota) created(n core.Node, err error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.used -= nodeCost
	if err == nil {
		q.set(n.ID(), max(q.charged[n.ID()], nodeCost))
	}
}

// unlinking returns, for an object about to lose a name, its identity and
// whether that name is its last one.
func (f *HostDirFS) unlinking(dir core.Node, name string) (core.NodeID, bool) {
	n, err := f.node(path.Join(dir.(*HostNode).p, name))
	if err != nil {
		return core.NodeID{}, false
	}
	a, err := n.Stat()
	return n.ID(), err == nil && (a.Kind == core.Dir || a.Nlink <= 1)
}

// unlinked frees id if its last name went.
func (q *Quota) unlinked(id core.NodeID, last bool, err error) {
	if err != nil || !last {
		return
	}
	q.mu.Lock()
	q.free(id)
	q.mu.Unlock()
}

// opened counts a File on h's object, sizing it while at it (an O_TRUNC
// open shrinks it).
func (q *Quota) opened(h hostFile) {
	info, err := h.Stat()
	if err != nil {
		return
	}
	id := info.ID()
	q.mu.Lock()
	defer q.mu.Unlock()
	q.open[id]++
	if c, ok := q.charged[id]; ok && info.Mode().IsRegular() {
		q.set(id, min(c, nodeCost+info.Size()))
	}
}

func (q *Quota) closed(id core.NodeID) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.open[id]--; q.open[id] > 0 {
		return
	}
	delete(q.open, id)
	if q.gone[id] {
		delete(q.gone, id)
		q.free(id)
	}
}

// grow runs op, which takes the file h from its size to at most end bytes
// (n of them asked for), held to the room left: end is cut to fit and op
// gets the bytes it may take, ENOSPC if none. The object is charged its size
// after. The lock is held across op so concurrent writers cannot each take
// the same room.
func (q *Quota) grow(h hostFile, end func(size int64) (int64, int64), op func(n int64) error) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	info, err := h.Stat()
	if err != nil {
		return err
	}
	id := info.ID()
	to, n := end(info.Size())
	if over := -q.room(id, to-info.Size()); to > info.Size() && over > 0 {
		if n -= over; n <= 0 {
			return syscall.ENOSPC
		}
	}
	err = op(n)
	if after, serr := h.Stat(); serr == nil {
		q.set(id, nodeCost+after.Size())
	}
	return err
}

// The writes of a File in a tree under a Quota.

func (h hostFile) WriteAt(p []byte, off int64) (int, error) {
	if h.q == nil {
		return h.File.WriteAt(p, off)
	}
	var w int
	err := h.q.grow(h, func(size int64) (int64, int64) { return max(size, off+int64(len(p))), int64(len(p)) }, func(n int64) (err error) {
		w, err = h.File.WriteAt(p[:n], off)
		return err
	})
	return w, err
}

func (h hostFile) Truncate(size int64) error {
	if h.q == nil {
		return h.File.Truncate(size)
	}
	return h.q.grow(h, func(int64) (int64, int64) { return size, size }, func(n int64) error {
		if n < size {
			return syscall.ENOSPC
		}
		return h.File.Truncate(size)
	})
}

func (h hostFile) Close() error {
	if h.q != nil {
		if info, err := h.Stat(); err == nil {
			defer h.q.closed(info.ID())
		}
	}
	return h.File.Close()
}
