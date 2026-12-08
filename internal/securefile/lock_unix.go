//go:build unix

package securefile

import (
	"fmt"
	"os"
	"syscall"
)

// Lock holds an advisory exclusive lock until Close. Lock files may remain
// after release; ownership is the OS lock, not the file's existence.
type Lock struct{ file *os.File }

// AcquireLock creates or opens a private lock file and acquires it exclusively.
func AcquireLock(path string) (*Lock, error) {
	fd, err := syscall.Open(path, syscall.O_CREAT|syscall.O_RDWR|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0600)
	if err != nil {
		return nil, fmt.Errorf("open lock file: %w", err)
	}
	f := os.NewFile(uintptr(fd), path)
	if err := f.Chmod(0600); err != nil {
		f.Close()
		return nil, fmt.Errorf("secure lock file: %w", err)
	}
	if err := syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, fmt.Errorf("lock is already held: %w", err)
	}
	return &Lock{file: f}, nil
}

// Close releases the operating-system lock and its file descriptor.
func (l *Lock) Close() error {
	if l == nil || l.file == nil {
		return nil
	}
	fd := int(l.file.Fd())
	err := syscall.Flock(fd, syscall.LOCK_UN)
	closeErr := l.file.Close()
	l.file = nil
	if err != nil {
		return err
	}
	return closeErr
}
