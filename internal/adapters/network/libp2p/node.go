// Package libp2p adapts the v1 TCP transport to Acord's transport-independent
// peer handshake contract.
package libp2p

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/Lord-Jakub/Acord/internal/federation"
	"github.com/Lord-Jakub/Acord/internal/peerproto"
	"github.com/Lord-Jakub/Acord/internal/routepolicy"
	"github.com/Lord-Jakub/Acord/internal/serverdescriptor"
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
type Node struct {
	host                  host.Host
	authMu                sync.RWMutex
	authenticated         map[string]string // connection ID -> verified Acord server ID
	callbackNotified      map[string]bool
	authenticatedCallback func(string, string)
}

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
	return &Node{host: h, authenticated: make(map[string]string), callbackNotified: make(map[string]bool)}, nil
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
	n.host.SetStreamHandler(protocol.ID(peerproto.ProtocolID), func(s network.Stream) {
		result, err := h.Exchange(context.Background(), s, []byte(s.Conn().RemotePeer()))
		if err == nil && !s.Conn().IsClosed() {
			if !n.rememberAuthenticated(s.Conn(), result.ServerID) {
				_ = s.Conn().Close()
			}
		}
		_ = s.Close()
	})
}

func (n *Node) rememberAuthenticated(conn network.Conn, serverID string) bool {
	liveConnections := make(map[string]bool)
	for _, live := range n.host.Network().Conns() {
		if !live.IsClosed() {
			liveConnections[live.ID()] = true
		}
	}
	n.authMu.Lock()
	for id := range n.authenticated {
		if !liveConnections[id] {
			delete(n.authenticated, id)
			delete(n.callbackNotified, id)
		}
	}
	previous, alreadyAuthenticated := n.authenticated[conn.ID()]
	if alreadyAuthenticated && previous != serverID {
		n.authMu.Unlock()
		return false
	}
	unique := map[string]bool{}
	for connectionID, id := range n.authenticated {
		if liveConnections[connectionID] {
			unique[id] = true
		}
	}
	if !alreadyAuthenticated && !unique[serverID] && len(unique) >= 32 {
		n.authMu.Unlock()
		return false
	}
	n.authenticated[conn.ID()] = serverID
	callback := n.authenticatedCallback
	notify := callback != nil && !n.callbackNotified[conn.ID()]
	if notify {
		n.callbackNotified[conn.ID()] = true
	}
	n.authMu.Unlock()
	if notify {
		callback(conn.RemotePeer().String(), serverID)
	}
	return true
}

// SetAuthenticatedCallback registers a notification fired after each successful handshake.
func (n *Node) SetAuthenticatedCallback(callback func(peerID, serverID string)) {
	liveConnections := make(map[string]string)
	for _, conn := range n.host.Network().Conns() {
		if !conn.IsClosed() {
			liveConnections[conn.ID()] = conn.RemotePeer().String()
		}
	}
	n.authMu.Lock()
	n.authenticatedCallback = callback
	type item struct{ peerID, serverID string }
	var pending []item
	for id, serverID := range n.authenticated {
		if peerID, live := liveConnections[id]; live && !n.callbackNotified[id] {
			pending = append(pending, item{peerID, serverID})
			n.callbackNotified[id] = true
		}
	}
	n.authMu.Unlock()
	if callback != nil {
		for _, item := range pending {
			callback(item.peerID, item.serverID)
		}
	}
}

// AuthenticatedServerID returns the handshake identity only for the stream's exact live connection.
func (n *Node) AuthenticatedServerID(stream network.Stream) (string, bool) {
	if stream == nil || stream.Conn().IsClosed() {
		return "", false
	}
	n.authMu.RLock()
	serverID, ok := n.authenticated[stream.Conn().ID()]
	n.authMu.RUnlock()
	return serverID, ok
}

// AuthenticatedPeers snapshots server identities bound to currently live connections.
func (n *Node) AuthenticatedPeers() []string {
	out := make([]string, 0)
	n.authMu.RLock()
	defer n.authMu.RUnlock()
	seen := make(map[string]bool)
	for _, conn := range n.host.Network().Conns() {
		if serverID, ok := n.authenticated[conn.ID()]; ok && !conn.IsClosed() && !seen[serverID] {
			seen[serverID] = true
			out = append(out, serverID)
		}
	}
	return out
}

// PeerIDForServer returns a live transport peer ID only when that connection
// has completed handshake v1 and its Acord server identity matches serverID.
func (n *Node) PeerIDForServer(serverID string) (string, bool) {
	n.authMu.RLock()
	defer n.authMu.RUnlock()
	for _, conn := range n.host.Network().Conns() {
		if !conn.IsClosed() && n.authenticated[conn.ID()] == serverID {
			return conn.RemotePeer().String(), true
		}
	}
	return "", false
}

// RemoveHandshake stops accepting new handshake streams.
func (n *Node) RemoveHandshake() { n.host.RemoveStreamHandler(protocol.ID(peerproto.ProtocolID)) }

// InstallFederation accepts streams only when their exact live connection completed handshake v1.
func (n *Node) InstallFederation(handle func(network.Stream, string)) {
	n.host.SetStreamHandler(protocol.ID(federation.ProtocolID), func(s network.Stream) {
		serverID, ok := n.AuthenticatedServerID(s)
		if !ok {
			_ = s.Reset()
			return
		}
		handle(s, serverID)
	})
}

// OpenFederationStream opens v1 only over a connection already authenticated by handshake v1.
func (n *Node) OpenFederationStream(ctx context.Context, peerID string) (network.Stream, string, error) {
	id, err := peer.Decode(peerID)
	if err != nil {
		return nil, "", fmt.Errorf("decode peer ID: %w", err)
	}
	for attempt := 0; attempt < 3; attempt++ {
		stream, err := n.host.NewStream(ctx, id, protocol.ID(federation.ProtocolID))
		if err != nil {
			return nil, "", err
		}
		serverID, ok := n.AuthenticatedServerID(stream)
		if ok && stream.Conn().RemotePeer() == id {
			return stream, serverID, nil
		}
		_ = stream.Reset()
	}
	return nil, "", errors.New("no federation stream on an authenticated peer connection")
}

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
	result, exchangeErr := h.Exchange(ctx, s, []byte(info.ID))
	if exchangeErr == nil && !s.Conn().IsClosed() {
		if !n.rememberAuthenticated(s.Conn(), result.ServerID) {
			_ = s.Conn().Close()
			return info.ID.String(), errors.New("connection rejected by authenticated peer identity or capacity policy")
		}
	}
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

// DialDescriptor verifies local identity policy before resolving or dialing a signed endpoint.
func (n *Node) DialDescriptor(ctx context.Context, descriptor serverdescriptor.Descriptor, allowPrivate bool, policy peerproto.Policy, handshake *peerproto.Handler) error {
	verified, err := serverdescriptor.Verify(descriptor.Payload, descriptor.Signature, uint64(time.Now().Unix()))
	if err != nil {
		return fmt.Errorf("verify descriptor before dialing: %w", err)
	}
	if verified.ServerID != descriptor.ServerID {
		return errors.New("descriptor server ID changed before dialing")
	}
	descriptor = verified
	if policy.Denylist[descriptor.ServerID] {
		return errors.New("descriptor server ID is denied by local policy")
	}
	if len(policy.Allowlist) > 0 && !policy.Allowlist[descriptor.ServerID] {
		return errors.New("descriptor server ID is not in the local allowlist")
	}
	if pinned, ok := policy.Pinned[descriptor.ServerID]; ok {
		matched := false
		for _, endpoint := range descriptor.Endpoints {
			a, err := ma.NewMultiaddr(endpoint)
			if err != nil {
				continue
			}
			parts := ma.Split(a)
			if len(parts) != 3 {
				continue
			}
			peerText, err := parts[2].ValueForProtocol(ma.P_P2P)
			if err != nil {
				continue
			}
			_, raw, err := transportid.CanonicalLibp2pPeerID(peerText)
			if err == nil && string(raw) == string(pinned) {
				matched = true
				break
			}
		}
		if !matched {
			return errors.New("descriptor endpoints do not match the pinned transport peer")
		}
	}
	var failures []error
	for _, endpoint := range descriptor.Endpoints {
		routes, err := routepolicy.ResolveDescriptorEndpoint(ctx, endpoint, allowPrivate, nil)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		for _, route := range routes {
			peerID, err := n.BootstrapAttempt(ctx, route, handshake)
			if err != nil {
				failures = append(failures, err)
				continue
			}
			serverID, ok := n.AuthenticatedServerIDForPeerID(peerID)
			if !ok || serverID != descriptor.ServerID {
				failures = append(failures, errors.New("descriptor server ID does not match authenticated peer"))
				continue
			}
			return nil
		}
	}
	return errors.Join(failures...)
}

// HasAuthenticatedServer reports whether any live connection completed handshake v1 for serverID.
func (n *Node) HasAuthenticatedServer(serverID string) bool {
	for _, id := range n.AuthenticatedPeers() {
		if id == serverID {
			return true
		}
	}
	return false
}

// AuthenticatedServerIDForPeerID returns the unique handshake identity on live connections to a Peer ID.
func (n *Node) AuthenticatedServerIDForPeerID(peerID string) (string, bool) {
	id, err := peer.Decode(peerID)
	if err != nil {
		return "", false
	}
	n.authMu.RLock()
	defer n.authMu.RUnlock()
	serverID := ""
	for _, conn := range n.host.Network().ConnsToPeer(id) {
		if value, ok := n.authenticated[conn.ID()]; ok && !conn.IsClosed() {
			if serverID != "" && serverID != value {
				return "", false
			}
			serverID = value
		}
	}
	return serverID, serverID != ""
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
