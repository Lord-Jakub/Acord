//go:build unix

package securefile

import (
	"fmt"
	"io"
	"os"
	"syscall"
)

// ReadRegularNoFollow opens a bounded regular file without following a final
// symlink, closing the check/open race for sensitive local files.
func ReadRegularNoFollow(path string, max int64) ([]byte, os.FileInfo, error) {
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, nil, err
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, nil, fmt.Errorf("inspect file: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("file is not regular")
	}
	if info.Size() > max {
		return nil, nil, fmt.Errorf("file exceeds %d bytes", max)
	}
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, nil, err
	}
	if int64(len(b)) > max {
		return nil, nil, fmt.Errorf("file exceeds %d bytes", max)
	}
	return b, info, nil
}
