// Package securefile contains the restrictive file operations used for
// keystores and rollback-protection state.
package securefile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// AtomicWrite replaces path through a synced temporary file in its directory.
// Existing symlinks and non-regular files are rejected.
func AtomicWrite(path string, data []byte, mode os.FileMode, mustNotExist bool) error {
	if st, err := os.Lstat(path); err == nil {
		if st.Mode()&os.ModeSymlink != 0 || !st.Mode().IsRegular() {
			return errors.New("destination is not a regular file")
		}
		if mustNotExist {
			return os.ErrExist
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect destination: %w", err)
	}
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".acord-write-*")
	if err != nil {
		return fmt.Errorf("create temporary file: %w", err)
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err := f.Chmod(mode); err != nil {
		f.Close()
		return fmt.Errorf("set file permissions: %w", err)
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return fmt.Errorf("write temporary file: %w", err)
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return fmt.Errorf("sync temporary file: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close temporary file: %w", err)
	}
	if mustNotExist {
		// A same-directory hard link gives create-only semantics atomically; a
		// preflight Lstat alone would allow a concurrent creator to be replaced.
		if err := os.Link(tmp, path); err != nil {
			if errors.Is(err, os.ErrExist) {
				return os.ErrExist
			}
			return fmt.Errorf("create destination atomically: %w", err)
		}
		if err := os.Remove(tmp); err != nil {
			return fmt.Errorf("remove temporary link: %w", err)
		}
	} else if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("replace destination: %w", err)
	}
	d, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("open containing directory: %w", err)
	}
	defer d.Close()
	if err := d.Sync(); err != nil {
		return fmt.Errorf("sync containing directory: %w", err)
	}
	return nil
}
