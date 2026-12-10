package libp2p

import (
	"context"
	"encoding/hex"
	"path/filepath"
	"testing"
	"time"

	"github.com/Lord-Jakub/Acord/internal/federation"
	"github.com/Lord-Jakub/Acord/internal/peerproto"
	"github.com/Lord-Jakub/Acord/internal/peerstate"
	"github.com/Lord-Jakub/Acord/internal/serverdescriptor"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/core/protocol"
	ma "github.com/multiformats/go-multiaddr"
)

func TestTransportSeedMatchesProtocolFixture(t *testing.T) {
	seed := make([]byte, 32)
	for i := range seed {
		seed[i] = 1
	}
	text, err := PeerIDFromSeed(seed)
	if err != nil {
		t.Fatal(err)
	}
	_, raw, err := CanonicalPeerID(text)
	if err != nil {
		t.Fatal(err)
	}
	want, err := hex.DecodeString("0024080112208a88e3dd7409f195fd52db2d3cba5d72ca6709bf1d94121bf3748801b40f6f5c")
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != string(want) {
		t.Fatalf("Peer ID bytes = %x", raw)
	}
}

func TestTwoLocalNodesAuthenticateAndProbe(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	a := testNode(t, 1)
	defer a.node.Close()
	b := testNode(t, 2)
	defer b.node.Close()
	if err := a.node.Listen([]string{"/ip4/127.0.0.1/tcp/0"}); err != nil {
		t.Fatal(err)
	}
	if err := b.node.Listen([]string{"/ip4/127.0.0.1/tcp/0"}); err != nil {
		t.Fatal(err)
	}
	serverID, peerID := a.local.ServerID, a.node.PeerID()
	firstAddress := a.node.Addrs()[0]
	if err := a.node.Listen([]string{"/ip4/127.0.0.1/tcp/0"}); err != nil {
		t.Fatal(err)
	}
	addresses := a.node.Addrs()
	newEndpoint := false
	for _, address := range addresses {
		if address != firstAddress {
			newEndpoint = true
		}
	}
	if a.local.ServerID != serverID || a.node.PeerID() != peerID || !newEndpoint {
		t.Fatal("changing the active endpoint changed identity or failed to add an endpoint")
	}
	stateAPath := filepath.Join(t.TempDir(), "a.peers.json")
	stateA, err := peerstate.OpenV2(stateAPath)
	if err != nil {
		t.Fatal(err)
	}
	stateB, err := peerstate.OpenV2(filepath.Join(t.TempDir(), "b.peers.json"))
	if err != nil {
		t.Fatal(err)
	}
	handlerA := peerproto.NewHandler(a.local, peerproto.Policy{}, stateA)
	handlerB := peerproto.NewHandler(b.local, peerproto.Policy{}, stateB)
	a.node.InstallHandshake(handlerA)
	b.node.InstallHandshake(handlerB)
	now := uint64(time.Now().Unix())
	aDescriptor, err := serverdescriptor.Create(a.rootSeed, a.local.Binding.Sequence, now, now+3600, a.node.Addrs(), []string{"acord/federation/1"})
	if err != nil {
		t.Fatal(err)
	}
	bDescriptor, err := serverdescriptor.Create(b.rootSeed, b.local.Binding.Sequence, now, now+3600, b.node.Addrs(), []string{"acord/federation/1"})
	if err != nil {
		t.Fatal(err)
	}
	aFederation := federation.NewHandler(stateA, func() (serverdescriptor.Descriptor, bool) { return aDescriptor, true }, a.node.AuthenticatedPeers, true)
	bFederation := federation.NewHandler(stateB, func() (serverdescriptor.Descriptor, bool) { return bDescriptor, true }, b.node.AuthenticatedPeers, true)
	a.node.InstallFederation(func(stream network.Stream, id string) { _ = aFederation.Handle(stream, id) })
	b.node.InstallFederation(func(stream network.Stream, id string) { _ = bFederation.Handle(stream, id) })
	remoteID, err := b.node.BootstrapAttempt(ctx, a.node.Addrs()[0], handlerB)
	if err != nil {
		t.Fatal(err)
	}
	if remoteID != a.node.PeerID() {
		t.Fatalf("authenticated Peer ID = %s", remoteID)
	}
	stream, authenticatedServerID, err := b.node.OpenFederationStream(ctx, remoteID)
	if err != nil {
		t.Fatalf("open federation on authenticated connection: %v", err)
	}
	_ = stream.Close()
	if authenticatedServerID != a.local.ServerID {
		t.Fatalf("federation authenticated server ID = %q", authenticatedServerID)
	}
	responseStream, remoteServerID, err := b.node.OpenFederationStream(ctx, remoteID)
	if err != nil {
		t.Fatal(err)
	}
	response, err := federation.Request(responseStream, "descriptor.get", nil)
	if err != nil {
		t.Fatalf("descriptor.get: %v", err)
	}
	fields, ok := response.([]any)
	if !ok || len(fields) != 2 {
		t.Fatalf("descriptor.get response = %#v", response)
	}
	verified, err := serverdescriptor.Verify(fields[0].([]byte), fields[1].([]byte), uint64(time.Now().Unix()))
	if err != nil || verified.ServerID != remoteServerID {
		t.Fatalf("descriptor does not match authenticated peer: %v", err)
	}
	reopened, err := peerstate.OpenV2(stateAPath)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := reopened.Commit(b.local.ServerID, "libp2p", b.local.Binding.Sequence, b.local.Binding.Payload); err != nil || !ok {
		t.Fatalf("acceptor did not durably commit the remote identity: %v %v", ok, err)
	}
}

func TestUnsupportedHandshakeProtocolIsRejectedByNegotiation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	a := testNode(t, 21)
	defer a.node.Close()
	b := testNode(t, 22)
	defer b.node.Close()
	if err := a.node.Listen([]string{"/ip4/127.0.0.1/tcp/0"}); err != nil {
		t.Fatal(err)
	}
	state, err := peerstate.Open(filepath.Join(t.TempDir(), "peers.json"))
	if err != nil {
		t.Fatal(err)
	}
	a.node.InstallHandshake(peerproto.NewHandler(a.local, peerproto.Policy{}, state))
	address, err := ma.NewMultiaddr(a.node.Addrs()[0])
	if err != nil {
		t.Fatal(err)
	}
	info, err := peer.AddrInfoFromP2pAddr(address)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.node.host.Connect(ctx, *info); err != nil {
		t.Fatal(err)
	}
	stream, err := b.node.host.NewStream(ctx, info.ID, protocol.ID("/acord/peer/handshake/99.0.0"))
	if err == nil {
		_ = stream.Close()
		t.Fatal("unsupported handshake protocol negotiated")
	}
}

func TestThreeNodePeerListEnablesTransitiveDescriptorDial(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	a, b, c := testNode(t, 41), testNode(t, 42), testNode(t, 43)
	defer a.node.Close()
	defer b.node.Close()
	defer c.node.Close()
	for _, node := range []*Node{a.node, b.node, c.node} {
		if err := node.Listen([]string{"/ip4/127.0.0.1/tcp/0"}); err != nil {
			t.Fatal(err)
		}
	}
	stateA, err := peerstate.OpenV2(filepath.Join(t.TempDir(), "a.json"))
	if err != nil {
		t.Fatal(err)
	}
	stateB, err := peerstate.OpenV2(filepath.Join(t.TempDir(), "b.json"))
	if err != nil {
		t.Fatal(err)
	}
	stateC, err := peerstate.OpenV2(filepath.Join(t.TempDir(), "c.json"))
	if err != nil {
		t.Fatal(err)
	}
	handA := peerproto.NewHandler(a.local, peerproto.Policy{}, stateA)
	handB := peerproto.NewHandler(b.local, peerproto.Policy{}, stateB)
	handC := peerproto.NewHandler(c.local, peerproto.Policy{}, stateC)
	for node, handler := range map[*Node]*peerproto.Handler{a.node: handA, b.node: handB, c.node: handC} {
		node.InstallHandshake(handler)
	}
	now := uint64(time.Now().Unix())
	descA := makeTestDescriptor(t, a, now)
	descB := makeTestDescriptor(t, b, now)
	descC := makeTestDescriptor(t, c, now)
	fedA := federation.NewHandler(stateA, func() (serverdescriptor.Descriptor, bool) { return descA, true }, a.node.AuthenticatedPeers, true)
	fedB := federation.NewHandler(stateB, func() (serverdescriptor.Descriptor, bool) { return descB, true }, b.node.AuthenticatedPeers, true)
	fedC := federation.NewHandler(stateC, func() (serverdescriptor.Descriptor, bool) { return descC, true }, c.node.AuthenticatedPeers, true)
	for node, handler := range map[*Node]*federation.Handler{a.node: fedA, b.node: fedB, c.node: fedC} {
		h := handler
		node.InstallFederation(func(stream network.Stream, id string) { _ = h.Handle(stream, id) })
	}
	if _, err := b.node.BootstrapAttempt(ctx, a.node.Addrs()[0], handB); err != nil {
		t.Fatal(err)
	}
	if _, err := c.node.BootstrapAttempt(ctx, b.node.Addrs()[0], handC); err != nil {
		t.Fatal(err)
	}
	refreshDescriptorForTest(t, ctx, a.node, b.node.PeerID(), stateA, b.local.ServerID)
	refreshDescriptorForTest(t, ctx, b.node, c.node.PeerID(), stateB, c.local.ServerID)
	peerStream, _, err := a.node.OpenFederationStream(ctx, b.node.PeerID())
	if err != nil {
		t.Fatal(err)
	}
	response, err := federation.Request(peerStream, "peer.list", []any{uint64(32)})
	if err != nil {
		t.Fatal(err)
	}
	entries, ok := response.([]any)
	if !ok || len(entries) != 1 {
		t.Fatalf("transitive peer list = %#v", response)
	}
	pair, ok := entries[0].([]any)
	if !ok || len(pair) != 2 {
		t.Fatalf("introduced descriptor = %#v", entries[0])
	}
	desc, err := serverdescriptor.Verify(pair[0].([]byte), pair[1].([]byte), uint64(time.Now().Unix()))
	if err != nil || desc.ServerID != c.local.ServerID {
		t.Fatalf("invalid introduced descriptor: %v", err)
	}
	if accepted, err := stateA.CommitDescriptor(desc.Payload, desc.Signature, uint64(time.Now().Unix())); err != nil || !accepted {
		t.Fatalf("persist introduced descriptor: %v %v", accepted, err)
	}
	if err := a.node.DialDescriptor(ctx, desc, true, peerproto.Policy{}, handA); err != nil {
		t.Fatalf("dial transitive descriptor: %v", err)
	}
	if !a.node.HasAuthenticatedServer(c.local.ServerID) {
		t.Fatal("transitively discovered peer did not authenticate")
	}
}

func makeTestDescriptor(t *testing.T, record testNodeRecord, now uint64) serverdescriptor.Descriptor {
	t.Helper()
	d, err := serverdescriptor.Create(record.rootSeed, record.local.Binding.Sequence, now, now+3600, record.node.Addrs(), []string{"acord/federation/1"})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func refreshDescriptorForTest(t *testing.T, ctx context.Context, node *Node, remotePeerID string, state *peerstate.Store, expectedServerID string) {
	t.Helper()
	stream, serverID, err := node.OpenFederationStream(ctx, remotePeerID)
	if err != nil {
		t.Fatal(err)
	}
	if serverID != expectedServerID {
		t.Fatalf("authenticated server ID = %q, want %q", serverID, expectedServerID)
	}
	response, err := federation.Request(stream, "descriptor.get", nil)
	if err != nil {
		t.Fatal(err)
	}
	pair, ok := response.([]any)
	if !ok || len(pair) != 2 {
		t.Fatalf("descriptor response = %#v", response)
	}
	payload, ok0 := pair[0].([]byte)
	signature, ok1 := pair[1].([]byte)
	if !ok0 || !ok1 {
		t.Fatal("descriptor response has invalid types")
	}
	d, err := serverdescriptor.Verify(payload, signature, uint64(time.Now().Unix()))
	if err != nil || d.ServerID != expectedServerID {
		t.Fatalf("invalid descriptor response: %v", err)
	}
	if accepted, err := state.CommitDescriptor(payload, signature, uint64(time.Now().Unix())); err != nil || !accepted {
		t.Fatalf("persist descriptor: %v %v", accepted, err)
	}
}

type testNodeRecord struct {
	node     *Node
	local    peerproto.LocalIdentity
	rootSeed []byte
}

func testNode(t *testing.T, seed byte) testNodeRecord {
	t.Helper()
	hostSeed := make([]byte, 32)
	rootSeed := make([]byte, 32)
	for i := range hostSeed {
		hostSeed[i] = seed
		rootSeed[i] = seed + 4
	}
	n, err := New(hostSeed)
	if err != nil {
		t.Fatal(err)
	}
	local, err := peerproto.NewLocal(rootSeed, n.RawPeerID(), time.Now())
	if err != nil {
		n.Close()
		t.Fatal(err)
	}
	return testNodeRecord{n, local, rootSeed}
}
