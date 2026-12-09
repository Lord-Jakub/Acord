// Package serverdescriptor implements the signed server descriptor v1 contract.
package serverdescriptor

import (
	"crypto/ed25519"
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"strings"

	"github.com/Lord-Jakub/Acord/internal/identity"
	"github.com/Lord-Jakub/Acord/internal/transportid"
	"github.com/fxamacker/cbor/v2"
	ma "github.com/multiformats/go-multiaddr"
)

const (
	MaxPayloadBytes    = 16 << 10
	MaxValiditySeconds = 604800
	Domain             = "Acord ServerDescriptor v1\x00"
)

var encoder cbor.EncMode

func init() {
	var err error
	encoder, err = cbor.CanonicalEncOptions().EncMode()
	if err != nil {
		panic(err)
	}
}

// Descriptor is the verified public identity and endpoint statement of a server.
type Descriptor struct {
	ServerID                      string
	RootPublicKey                 ed25519.PublicKey
	Sequence, IssuedAt, ExpiresAt uint64
	Endpoints, Capabilities       []string
	Payload, Signature            []byte
	Digest                        [32]byte
}

// Create encodes and signs a descriptor using the server root key.
func Create(rootSeed []byte, sequence, issuedAt, expiresAt uint64, endpoints, capabilities []string) (Descriptor, error) {
	if len(rootSeed) != ed25519.SeedSize {
		return Descriptor{}, errors.New("root seed must be 32 bytes")
	}
	key := ed25519.NewKeyFromSeed(rootSeed)
	defer clear(key)
	pub := append(ed25519.PublicKey(nil), key[ed25519.SeedSize:]...)
	sid, err := identity.ServerID(pub)
	if err != nil {
		return Descriptor{}, err
	}
	d := Descriptor{ServerID: sid, RootPublicKey: pub, Sequence: sequence, IssuedAt: issuedAt, ExpiresAt: expiresAt, Endpoints: append([]string(nil), endpoints...), Capabilities: append([]string(nil), capabilities...)}
	if err := validateFields(&d, issuedAt); err != nil {
		return Descriptor{}, err
	}
	payload, err := encoder.Marshal([]any{uint64(1), sid, []byte(pub), sequence, issuedAt, expiresAt, endpoints, capabilities})
	if err != nil {
		return Descriptor{}, fmt.Errorf("encode descriptor: %w", err)
	}
	if len(payload) > MaxPayloadBytes {
		return Descriptor{}, errors.New("descriptor exceeds 16 KiB")
	}
	d.Payload = payload
	d.Signature = ed25519.Sign(key, append([]byte(Domain), payload...))
	d.Digest = sha256.Sum256(payload)
	return d, nil
}

// Verify checks exact canonical CBOR, identity, signature, freshness and endpoint syntax.
func Verify(payload, signature []byte, now uint64) (Descriptor, error) {
	if len(payload) == 0 || len(payload) > MaxPayloadBytes {
		return Descriptor{}, errors.New("descriptor payload size is invalid")
	}
	if len(signature) != ed25519.SignatureSize {
		return Descriptor{}, errors.New("descriptor signature must be 64 bytes")
	}
	var values []any
	if err := cbor.Unmarshal(payload, &values); err != nil {
		return Descriptor{}, fmt.Errorf("decode descriptor: %w", err)
	}
	canonical, err := encoder.Marshal(values)
	if err != nil || string(canonical) != string(payload) || len(values) != 8 {
		return Descriptor{}, errors.New("descriptor is not an exact deterministic v1 array")
	}
	version, ok0 := values[0].(uint64)
	sid, ok1 := values[1].(string)
	pub, ok2 := values[2].([]byte)
	seq, ok3 := values[3].(uint64)
	issued, ok4 := values[4].(uint64)
	expires, ok5 := values[5].(uint64)
	endpoints, ok6 := values[6].([]any)
	caps, ok7 := values[7].([]any)
	if !(ok0 && ok1 && ok2 && ok3 && ok4 && ok5 && ok6 && ok7) || version != 1 || len(pub) != ed25519.PublicKeySize {
		return Descriptor{}, errors.New("descriptor fields have invalid types or values")
	}
	d := Descriptor{ServerID: sid, RootPublicKey: append(ed25519.PublicKey(nil), pub...), Sequence: seq, IssuedAt: issued, ExpiresAt: expires}
	for _, value := range endpoints {
		s, ok := value.(string)
		if !ok {
			return Descriptor{}, errors.New("descriptor endpoint has invalid type")
		}
		d.Endpoints = append(d.Endpoints, s)
	}
	for _, value := range caps {
		s, ok := value.(string)
		if !ok {
			return Descriptor{}, errors.New("descriptor capability has invalid type")
		}
		d.Capabilities = append(d.Capabilities, s)
	}
	if err := validateFields(&d, now); err != nil {
		return Descriptor{}, err
	}
	if !ed25519.Verify(d.RootPublicKey, append([]byte(Domain), payload...), signature) {
		return Descriptor{}, errors.New("invalid descriptor signature")
	}
	d.Payload = append([]byte(nil), payload...)
	d.Signature = append([]byte(nil), signature...)
	d.Digest = sha256.Sum256(payload)
	return d, nil
}

func validateFields(d *Descriptor, now uint64) error {
	sid, err := identity.ServerID(d.RootPublicKey)
	if err != nil || sid != d.ServerID {
		return errors.New("descriptor server ID does not match root key")
	}
	if d.Sequence == 0 || d.IssuedAt > now+300 || d.ExpiresAt <= now || d.ExpiresAt <= d.IssuedAt || d.ExpiresAt-d.IssuedAt > MaxValiditySeconds {
		return errors.New("descriptor sequence or validity is invalid")
	}
	if len(d.Endpoints) < 1 || len(d.Endpoints) > 16 {
		return errors.New("descriptor must contain 1 through 16 endpoints")
	}
	if len(d.Capabilities) < 1 || len(d.Capabilities) > 32 {
		return errors.New("descriptor must contain 1 through 32 capabilities")
	}
	if !sortedUnique(d.Endpoints) {
		return errors.New("descriptor endpoints must be sorted and unique")
	}
	if !sortedUnique(d.Capabilities) {
		return errors.New("descriptor capabilities must be sorted and unique")
	}
	for _, endpoint := range d.Endpoints {
		if err := validateEndpoint(endpoint); err != nil {
			return fmt.Errorf("invalid descriptor endpoint %q: %w", endpoint, err)
		}
	}
	for _, capability := range d.Capabilities {
		if len(capability) < 1 || len(capability) > 64 {
			return errors.New("descriptor capability length is invalid")
		}
		for _, c := range capability {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || strings.ContainsRune("._/-", c)) {
				return errors.New("descriptor capability contains invalid characters")
			}
		}
	}
	return nil
}

func sortedUnique(values []string) bool {
	if len(values) == 0 {
		return false
	}
	for i, s := range values {
		if s == "" || i > 0 && values[i-1] >= s {
			return false
		}
	}
	return true
}

func validateEndpoint(text string) error {
	a, err := ma.NewMultiaddr(text)
	if err != nil || a.String() != text {
		return errors.New("endpoint is not a canonical multiaddress")
	}
	parts := ma.Split(a)
	if len(parts) != 3 {
		return errors.New("endpoint must contain address, TCP, and Peer ID")
	}
	p0 := parts[0].Protocols()[0].Code
	if p0 != ma.P_IP4 && p0 != ma.P_IP6 && p0 != ma.P_DNS4 && p0 != ma.P_DNS6 {
		return errors.New("unsupported endpoint address protocol")
	}
	if _, err := parts[1].ValueForProtocol(ma.P_TCP); err != nil {
		return errors.New("endpoint must use TCP")
	}
	port, _ := parts[1].ValueForProtocol(ma.P_TCP)
	var n int
	if _, err := fmt.Sscanf(port, "%d", &n); err != nil || n < 1 || n > 65535 {
		return errors.New("endpoint TCP port is invalid")
	}
	peer, err := parts[2].ValueForProtocol(ma.P_P2P)
	if err != nil {
		return errors.New("endpoint must end in /p2p/<PeerID>")
	}
	if _, _, err := transportid.CanonicalLibp2pPeerID(peer); err != nil {
		return errors.New("endpoint Peer ID is not canonical")
	}
	if p0 == ma.P_IP4 || p0 == ma.P_IP6 {
		address, err := parts[0].ValueForProtocol(p0)
		ip := net.ParseIP(address)
		if err != nil || ip == nil || ip.IsUnspecified() || ip.IsMulticast() {
			return errors.New("endpoint IP is invalid, unspecified or multicast")
		}
	}
	return nil
}
