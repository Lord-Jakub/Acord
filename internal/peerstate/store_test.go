package peerstate

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Lord-Jakub/Acord/internal/serverdescriptor"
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

func TestOpenV2MigratesV1AndBindingCommitPreservesV2Shape(t *testing.T) {
	path := filepath.Join(t.TempDir(), "peers.json")
	if err := os.WriteFile(path, []byte(`{"format_version":1,"bindings":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := OpenV2(path)
	if err != nil {
		t.Fatal(err)
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(contents), `"format_version": 2`) || !strings.Contains(string(contents), `"descriptor_highwater": []`) || !strings.Contains(string(contents), `"descriptors": []`) {
		t.Fatalf("migration did not write v2 state: %s", contents)
	}
	serverID := "acord:srv1:" + strings.Repeat("a", 52)
	if ok, err := s.Commit(serverID, "libp2p", 1, []byte("binding")); err != nil || !ok {
		t.Fatalf("binding commit: %v %v", ok, err)
	}
	contents, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(contents), `"format_version": 2`) || !strings.Contains(string(contents), `"descriptor_highwater": []`) || !strings.Contains(string(contents), `"descriptors": []`) {
		t.Fatalf("v2 binding update lost format fields: %s", contents)
	}
	if _, err := Open(path); err == nil {
		t.Fatal("legacy peer-state reader accepted v2")
	}
	if _, err := OpenV2(path); err != nil {
		t.Fatalf("reopen migrated v2: %v", err)
	}
}

func TestOpenV2RejectsCorruptV1WithoutReplacingIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "peers.json")
	original := []byte(`{"format_version":1,"bindings":[{"server_id":"bad","transport_id":"libp2p","sequence":1,"binding_digest":"bad"}]}`)
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenV2(path); err == nil {
		t.Fatal("accepted corrupt v1 state")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(original) {
		t.Fatal("corrupt state was modified during failed migration")
	}
}

func TestOpenV2InitializesNewStateAsV2(t *testing.T) {
	path := filepath.Join(t.TempDir(), "peers.json")
	if _, err := OpenV2(path); err != nil {
		t.Fatal(err)
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(contents), `"format_version": 2`) || !strings.Contains(string(contents), `"descriptor_highwater": []`) {
		t.Fatalf("new config v4 state is not v2: %s", contents)
	}
}

func TestDescriptorCommitPersistsRollbackProtection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "peers.json")
	s, err := OpenV2(path)
	if err != nil {
		t.Fatal(err)
	}
	fixtureData, err := os.ReadFile("../../docs/protocols/test-vectors/milestone-4-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Descriptor struct {
			Payload   string `json:"payload_cbor_hex"`
			Signature string `json:"signature_hex"`
		} `json:"server_descriptor"`
	}
	if err := json.Unmarshal(fixtureData, &fixture); err != nil {
		t.Fatal(err)
	}
	payload, _ := hex.DecodeString(fixture.Descriptor.Payload)
	signature, _ := hex.DecodeString(fixture.Descriptor.Signature)
	if ok, err := s.CommitDescriptor(payload, signature, 1700000001); err != nil || !ok {
		t.Fatalf("descriptor commit: %v %v", ok, err)
	}
	if ok, err := s.CommitDescriptor(payload, signature, 1700000002); err != nil || !ok {
		t.Fatalf("idempotent descriptor replay: %v %v", ok, err)
	}
	key := mustDecodeHex(t, "664430e745edd4ce0d3b37a8d255a60c1e21e23f4ff84f89a5f758d992f655ac")
	equivocation, err := serverdescriptor.Create(key, 1, 1700000000, 1700001000, []string{"/ip4/127.0.0.1/tcp/4002/p2p/12D3KooWK99VoVxNE7XzyBwXEzW7xhK7Gpv85r9F3V3fyKSUKPH5"}, []string{"acord/federation/1"})
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := s.CommitDescriptor(equivocation.Payload, equivocation.Signature, 1700000002); err != nil || ok {
		t.Fatalf("accepted equal-sequence descriptor equivocation: %v %v", ok, err)
	}
	reopened, err := OpenV2(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.CachedDescriptors(); len(got) != 1 || got[0].CachedAt != 1700000002 {
		t.Fatalf("cached descriptors = %+v", got)
	}
	older, err := serverdescriptor.Create(key, 1, 1700000001, 1700001000, []string{"/ip4/127.0.0.1/tcp/4001/p2p/12D3KooWK99VoVxNE7XzyBwXEzW7xhK7Gpv85r9F3V3fyKSUKPH5"}, []string{"acord/federation/1"})
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := reopened.CommitDescriptor(older.Payload, older.Signature, 1700000002); err != nil || ok {
		t.Fatalf("accepted descriptor rollback: %v %v", ok, err)
	}
}

func mustDecodeHex(t *testing.T, value string) []byte {
	t.Helper()
	decoded, err := hex.DecodeString(value)
	if err != nil {
		t.Fatal(err)
	}
	return decoded
}
