//go:build !unix

package securefile

import "os"

// Non-Unix ownership checks require platform-specific ACL support.
func OwnedByProcess(os.FileInfo) bool { return false }
