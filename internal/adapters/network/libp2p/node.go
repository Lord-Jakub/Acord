// Package libp2p adapts the v1 TCP transport to Acord's transport-independent
// peer handshake contract.
package libp2p

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"time"

	"github.com/Lord-Jakub/Acord/internal/peerproto"
	"github.com/Lord-Jakub/Acord/internal/transportid"
	lib "github.com/libp2p/go-libp2p"
	libcrypto "github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/core/protocol"
	libtcp "github.com/libp2p/go-libp2p/p2p/transport/tcp"
	ma "github.com/multiformats/go-multiaddr"
)

// Node wraps the libp2p host and exposes transport operations to composition code.
type Node struct{ host host.Host }

// New builds a host with a persistent Ed25519 seed and only the TCP transport.
// Listening is a separate step so the caller can persist its binding before
// the network accepts streams.
func New(hostSeed []byte) (*Node, error) {
	if len(hostSeed) != ed25519.SeedSize {
		return nil, errors.New("libp2p host seed must be 32 bytes")
	}
	private, err := libcrypto.UnmarshalEd25519PrivateKey(ed25519.NewKeyFromSeed(hostSeed))
	if err != nil {
		return nil, fmt.Errorf("decode libp2p host key: %w", err)
	}
	h, err := lib.New(lib.Identity(private), lib.NoListenAddrs, lib.NoTransports, lib.Transport(libtcp.NewTCPTransport), lib.DisableRelay())
	if err != nil {
		return nil, fmt.Errorf("create libp2p host: %w", err)
	}
	return &Node{host: h}, nil
}

// PeerID returns the canonical printable libp2p Peer ID.
func (n *Node) PeerID() string { return n.host.ID().String() }

// RawPeerID returns the authenticated binary Peer ID used in signed bindings.
func (n *Node) RawPeerID() []byte { return []byte(n.host.ID()) }

// Addrs returns active listen addresses with the node's Peer ID appended.
func (n *Node) Addrs() []string {
	out := make([]string, 0, len(n.host.Addrs()))
	for _, a := range n.host.Addrs() {
		out = append(out, a.String()+"/p2p/"+n.host.ID().String())
	}
	return out
}

// Close shuts down the libp2p host and its active streams.
func (n *Node) Close() error { return n.host.Close() }

// Listen binds the configured supported multiaddresses.
func (n *Node) Listen(addresses []string) error {
	addrs := make([]ma.Multiaddr, 0, len(addresses))
	for _, text := range addresses {
		a, err := ma.NewMultiaddr(text)
		if err != nil {
			return err
		}
		addrs = append(addrs, a)
	}
	return n.host.Network().Listen(addrs...)
}

// InstallHandshake registers Acord handshake v1 and supplies authenticated Peer IDs.
func (n *Node) InstallHandshake(h *peerproto.Handler) {
	n.host.SetStreamHandler(protocol.ID(peerproto.ProtocolID), func(s network.Stream) { h.HandleStream(s, []byte(s.Conn().RemotePeer())) })
}

// RemoveHandshake stops accepting new handshake streams.
func (n *Node) RemoveHandshake() { n.host.RemoveStreamHandler(protocol.ID(peerproto.ProtocolID)) }

// BootstrapAttempt dials one configured peer and runs one bounded v1 handshake.
func (n *Node) BootstrapAttempt(ctx context.Context, address string, h *peerproto.Handler) (string, error) {
	a, err := ma.NewMultiaddr(address)
	if err != nil {
		return "", fmt.Errorf("parse bootstrap multiaddress: %w", err)
	}
	info, err := peer.AddrInfoFromP2pAddr(a)
	if err != nil {
		return "", fmt.Errorf("parse bootstrap Peer ID: %w", err)
	}
	n.host.Peerstore().AddAddrs(info.ID, info.Addrs, peerstoreTempAddrTTL)
	if err := n.host.Connect(ctx, *info); err != nil {
		return info.ID.String(), err
	}
	s, err := n.host.NewStream(ctx, info.ID, protocol.ID(peerproto.ProtocolID))
	if err != nil {
		return info.ID.String(), err
	}
	_, exchangeErr := h.Exchange(ctx, s, []byte(info.ID))
	closeErr := s.Close()
	if exchangeErr != nil {
		return info.ID.String(), exchangeErr
	}
	if closeErr != nil {
		return info.ID.String(), closeErr
	}
	return info.ID.String(), nil
}

// Connected reports whether the host currently retains a connection to a Peer ID.
func (n *Node) Connected(text string) bool {
	id, err := peer.Decode(text)
	if err != nil {
		return false
	}
	return n.host.Network().Connectedness(id) == network.Connected
}

// CanonicalPeerID validates and decodes canonical libp2p Peer ID text.
func CanonicalPeerID(text string) (string, []byte, error) {
	return transportid.CanonicalLibp2pPeerID(text)
}

// PeerIDFromSeed derives the canonical Peer ID for the stored Ed25519 host seed.
func PeerIDFromSeed(seed []byte) (string, error) {
	if len(seed) != ed25519.SeedSize {
		return "", errors.New("libp2p host seed must be 32 bytes")
	}
	key, err := libcrypto.UnmarshalEd25519PrivateKey(ed25519.NewKeyFromSeed(seed))
	if err != nil {
		return "", err
	}
	id, err := peer.IDFromPrivateKey(key)
	if err != nil {
		return "", err
	}
	return id.String(), nil
}

const peerstoreTempAddrTTL = time.Minute
