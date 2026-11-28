package sandbox

import (
	"encoding/binary"
	"testing"
)

// A second control message whose cmsg_len is near 2^63 overflowed off+clen past
// the bounds check, and the slice after it panicked the handler, failing the run.
func TestCmsgLenOverflow(t *testing.T) {
	ctl := make([]byte, 32)
	binary.LittleEndian.PutUint64(ctl, 16)
	binary.LittleEndian.PutUint64(ctl[16:], 1<<63-16)
	for name, fn := range map[string]func(){
		"parseGuestCred": func() { parseGuestCred(ctl) },
		"control":        func() { cmsgControl(ctl) },
	} {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("%s panics: %v", name, r)
				}
			}()
			fn()
		}()
	}
}
