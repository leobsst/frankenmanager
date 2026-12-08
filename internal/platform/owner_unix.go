//go:build !windows

package platform

import (
	"io/fs"
	"syscall"
)

// OwnerUID returns the user ID owning the file of info, false when the
// system does not tell.
func OwnerUID(info fs.FileInfo) (int, bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return int(st.Uid), true
}
