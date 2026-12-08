//go:build !unix

package securefile

import (
	"fmt"
	"io"
	"os"
)

// ReadRegularNoFollow is a bounded regular-file reader. Platforms without a
// no-follow open primitive receive a conservative Lstat/open consistency check.
func ReadRegularNoFollow(path string, max int64) ([]byte, os.FileInfo, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, nil, err
	}
	if !before.Mode().IsRegular() || before.Mode()&os.ModeSymlink != 0 {
		return nil, nil, fmt.Errorf("file is not regular")
	}
	if before.Size() > max {
		return nil, nil, fmt.Errorf("file exceeds %d bytes", max)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	after, err := f.Stat()
	if err != nil {
		return nil, nil, err
	}
	if !os.SameFile(before, after) || !after.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("file changed while opening")
	}
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, nil, err
	}
	if int64(len(b)) > max {
		return nil, nil, fmt.Errorf("file exceeds %d bytes", max)
	}
	return b, after, nil
}
