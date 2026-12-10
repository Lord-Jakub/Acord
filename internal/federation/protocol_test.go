package federation

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"net"
	"testing"
	"time"

	"github.com/Lord-Jakub/Acord/internal/peerstate"
	"github.com/Lord-Jakub/Acord/internal/serverdescriptor"
)

type testState struct{ entries []peerstate.CachedDescriptor }

func (s *testState) CommitDescriptor([]byte, []byte, uint64) (bool, error) { return true, nil }
func (s *testState) CachedDescriptors() []peerstate.CachedDescriptor {
	return append([]peerstate.CachedDescriptor(nil), s.entries...)
}

func TestPeerListExchangeReturnsOnlyActiveAuthenticatedDescriptors(t *testing.T) {
	now := uint64(time.Now().Unix())
	third := descriptorForTest(t, 31, now)
	other := descriptorForTest(t, 32, now)
	state := &testState{entries: []peerstate.CachedDescriptor{cacheForTest(third, now), cacheForTest(other, now)}}
	local := descriptorForTest(t, 30, now)
	h := NewHandler(state, func() (serverdescriptor.Descriptor, bool) { return local, true }, func() []string { return []string{third.ServerID} }, true)
	response := exchangeForTest(t, h, "acord:srv1:requesting", "peer.list", []any{uint64(32)})
	entries, ok := response.([]any)
	if !ok || len(entries) != 1 {
		t.Fatalf("peer list = %#v", response)
	}
	pair, ok := entries[0].([]any)
	if !ok || len(pair) != 2 {
		t.Fatalf("peer entry = %#v", entries[0])
	}
	got, err := serverdescriptor.Verify(pair[0].([]byte), pair[1].([]byte), now)
	if err != nil || got.ServerID != third.ServerID {
		t.Fatalf("returned invalid descriptor: %v", err)
	}
}

func TestPeerListDisabledReturnsEmptyAndRateLimitIsSevenPerHour(t *testing.T) {
	now := uint64(time.Now().Unix())
	local := descriptorForTest(t, 40, now)
	h := NewHandler(&testState{}, func() (serverdescriptor.Descriptor, bool) { return local, true }, func() []string { return nil }, false)
	response := exchangeForTest(t, h, "peer", "peer.list", []any{uint64(1)})
	if list, ok := response.([]any); !ok || len(list) != 0 {
		t.Fatalf("disabled peer list = %#v", response)
	}
	base := time.Now()
	for i := 0; i < 7; i++ {
		if allowed, _ := h.allowPeerList("peer", base.Add(time.Duration(i)*time.Minute)); !allowed {
			t.Fatalf("request %d was rate limited", i+1)
		}
	}
	if allowed, _ := h.allowPeerList("peer", base.Add(8*time.Minute)); allowed {
		t.Fatal("allowed eighth peer.list in one hour")
	}
	if allowed, _ := h.allowPeerList("peer", base.Add(61*time.Minute)); !allowed {
		t.Fatal("did not expire rolling-hour request")
	}
}

func TestFramesRejectOversizeAndTruncatedInput(t *testing.T) {
	var header [4]byte
	binary.BigEndian.PutUint32(header[:], MaxFrameBytes+1)
	if _, err := ReadFrame(bytes.NewReader(header[:])); err == nil {
		t.Fatal("accepted oversized frame")
	}
	binary.BigEndian.PutUint32(header[:], 3)
	if _, err := ReadFrame(bytes.NewReader(append(header[:], 1, 2))); err == nil {
		t.Fatal("accepted truncated frame")
	}
}

func exchangeForTest(t *testing.T, h *Handler, remote, operation string, payload any) any {
	t.Helper()
	a, b := net.Pipe()
	go func() { _ = h.Handle(a, remote) }()
	response, err := Request(b, operation, payload)
	if err != nil {
		t.Fatal(err)
	}
	return response
}
func descriptorForTest(t *testing.T, seedByte byte, now uint64) serverdescriptor.Descriptor {
	t.Helper()
	seed := make([]byte, 32)
	for i := range seed {
		seed[i] = seedByte
	}
	d, err := serverdescriptor.Create(seed, now, now, now+3600, []string{"/ip4/127.0.0.1/tcp/4001/p2p/12D3KooWK99VoVxNE7XzyBwXEzW7xhK7Gpv85r9F3V3fyKSUKPH5"}, []string{"acord/federation/1"})
	if err != nil {
		t.Fatal(err)
	}
	return d
}
func cacheForTest(d serverdescriptor.Descriptor, now uint64) peerstate.CachedDescriptor {
	return peerstate.CachedDescriptor{ServerID: d.ServerID, PayloadCBOR: base64.RawURLEncoding.EncodeToString(d.Payload), Signature: base64.RawURLEncoding.EncodeToString(d.Signature), CachedAt: now}
}
