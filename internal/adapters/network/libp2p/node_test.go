package libp2p

import (
	"context"
	"encoding/hex"
	"path/filepath"
	"testing"
	"time"

	"github.com/Lord-Jakub/Acord/internal/peerproto"
	"github.com/Lord-Jakub/Acord/internal/peerstate"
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
	stateA, err := peerstate.Open(stateAPath)
	if err != nil {
		t.Fatal(err)
	}
	stateB, err := peerstate.Open(filepath.Join(t.TempDir(), "b.peers.json"))
	if err != nil {
		t.Fatal(err)
	}
	handlerA := peerproto.NewHandler(a.local, peerproto.Policy{}, stateA)
	handlerB := peerproto.NewHandler(b.local, peerproto.Policy{}, stateB)
	a.node.InstallHandshake(handlerA)
	b.node.InstallHandshake(handlerB)
	remoteID, err := b.node.BootstrapAttempt(ctx, a.node.Addrs()[0], handlerB)
	if err != nil {
		t.Fatal(err)
	}
	if remoteID != a.node.PeerID() {
		t.Fatalf("authenticated Peer ID = %s", remoteID)
	}
	reopened, err := peerstate.Open(stateAPath)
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

type testNodeRecord struct {
	node  *Node
	local peerproto.LocalIdentity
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
	return testNodeRecord{n, local}
}
