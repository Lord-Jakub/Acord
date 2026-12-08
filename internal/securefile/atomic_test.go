package securefile

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestAtomicCreateDoesNotReplaceAndUpdateReplaces(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state")
	if err := AtomicWrite(path, []byte("first"), 0600, true); err != nil {
		t.Fatal(err)
	}
	if err := AtomicWrite(path, []byte("second"), 0600, true); !errors.Is(err, os.ErrExist) {
		t.Fatalf("duplicate create error = %v", err)
	}
	b, err := os.ReadFile(path)
	if err != nil || string(b) != "first" {
		t.Fatalf("created content %q, %v", b, err)
	}
	if err := AtomicWrite(path, []byte("updated"), 0600, false); err != nil {
		t.Fatal(err)
	}
	b, err = os.ReadFile(path)
	if err != nil || string(b) != "updated" {
		t.Fatalf("updated content %q, %v", b, err)
	}
}
