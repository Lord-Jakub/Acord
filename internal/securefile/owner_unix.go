//go:build unix

package securefile

import (
	"os"
	"syscall"
)

// OwnedByProcess reports whether the current effective user owns the file.
func OwnedByProcess(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && st.Uid == uint32(os.Geteuid())
}
