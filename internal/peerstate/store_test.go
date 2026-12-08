package peerstate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommitPersistsSortedHighWaterMarks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "peers.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	serverA := "acord:srv1:" + strings.Repeat("a", 52)
	serverB := "acord:srv1:" + strings.Repeat("b", 51) + "a"
	if ok, err := s.Commit(serverB, "libp2p", 10, []byte("b")); err != nil || !ok {
		t.Fatalf("first commit: %v %v", ok, err)
	}
	if ok, err := s.Commit(serverA, "libp2p", 9, []byte("a")); err != nil || !ok {
		t.Fatalf("second commit: %v %v", ok, err)
	}
	if ok, err := s.Commit(serverB, "libp2p", 10, []byte("different")); err != nil || ok {
		t.Fatalf("equivocation accepted: %v %v", ok, err)
	}
	if ok, err := s.Commit(serverB, "libp2p", 9, []byte("rollback")); err != nil || ok {
		t.Fatalf("rollback accepted: %v %v", ok, err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(reopened.records) != 2 {
		t.Fatalf("record count = %d", len(reopened.records))
	}
	first := reopened.records[serverA+"\x00libp2p"]
	if first.Sequence != 9 {
		t.Fatalf("sequence = %d", first.Sequence)
	}
	if len(b) == 0 {
		t.Fatal("state file is empty")
	}
}

func TestOpenRejectsDuplicateMembersAndUnsafeMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "peers.json")
	if err := os.WriteFile(path, []byte(`{"format_version":1,"format_version":1,"bindings":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path); err == nil {
		t.Fatal("duplicate JSON member accepted")
	}
	if err := os.WriteFile(path, []byte(`{"format_version":1,"bindings":[]}`), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path); err == nil {
		t.Fatal("group-readable peer state accepted")
	}
}
