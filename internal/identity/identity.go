// Package identity implements Acord server identity derivation and the v1
// signed association between an Acord identity and a libp2p transport key.
package identity

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base32"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/fxamacker/cbor/v2"
	"github.com/tyler-smith/go-bip39"
	"golang.org/x/crypto/hkdf"
)

var canonicalCBOR cbor.EncMode

func init() {
	mode, err := cbor.CanonicalEncOptions().EncMode()
	if err != nil {
		panic(err)
	}
	canonicalCBOR = mode
}

const (
	// TransportID is the v1 transport profile identifier.
	TransportID = "libp2p"
	// BindingDomain domain-separates signed v1 server-peer bindings.
	BindingDomain = "Acord ServerPeerBinding v1\x00"
)

// ServerID derives the stable application identity string from a raw Ed25519
// public key. It is independent of every network endpoint and Peer ID.
func ServerID(rootPublicKey []byte) (string, error) {
	if len(rootPublicKey) != ed25519.PublicKeySize {
		return "", fmt.Errorf("root public key must be %d bytes", ed25519.PublicKeySize)
	}
	h := sha256.New()
	_, _ = h.Write([]byte("Acord server ID v1\x00"))
	_, _ = h.Write(rootPublicKey)
	return "acord:srv1:" + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(h.Sum(nil))), nil
}

// ValidateServerID checks the exact lowercase, unpadded base32 syntax used by
// v1 server IDs. It does not claim the ID corresponds to a particular key.
func ValidateServerID(id string) error {
	const prefix = "acord:srv1:"
	if !strings.HasPrefix(id, prefix) {
		return errors.New("invalid server ID prefix")
	}
	encoded := strings.TrimPrefix(id, prefix)
	if len(encoded) != 52 {
		return errors.New("invalid server ID length")
	}
	decoded, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(encoded))
	if err != nil || len(decoded) != 32 {
		return errors.New("invalid server ID base32 encoding")
	}
	canonical := strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(decoded))
	if canonical != encoded {
		return errors.New("noncanonical server ID encoding")
	}
	return nil
}

// DeriveRootSeed validates a canonical 24-word BIP-39 English mnemonic and
// derives the v1 Ed25519 seed using the protocol's fixed empty passphrase.
func DeriveRootSeed(mnemonic string) ([]byte, error) {
	words := strings.Split(mnemonic, " ")
	if len(words) != 24 || strings.TrimSpace(mnemonic) != mnemonic || strings.Contains(mnemonic, "\t") || strings.Contains(mnemonic, "\n") {
		return nil, errors.New("recovery phrase must be exactly 24 lowercase English words separated by single spaces")
	}
	for _, word := range words {
		if word == "" || strings.ToLower(word) != word {
			return nil, errors.New("recovery phrase words must be lowercase")
		}
	}
	if !bip39.IsMnemonicValid(mnemonic) {
		return nil, errors.New("invalid BIP-39 recovery phrase")
	}
	seed := bip39.NewSeed(mnemonic, "")
	defer clear(seed)
	reader := hkdf.New(sha256.New, seed, nil, []byte("acord/server-identity/v1"))
	out := make([]byte, ed25519.SeedSize)
	if _, err := io.ReadFull(reader, out); err != nil {
		return nil, fmt.Errorf("derive root seed: %w", err)
	}
	return out, nil
}

// NewRecoveryPhrase creates a random 256-bit BIP-39 recovery phrase.
func NewRecoveryPhrase() (string, error) {
	entropy, err := bip39.NewEntropy(256)
	if err != nil {
		return "", fmt.Errorf("generate recovery entropy: %w", err)
	}
	phrase, err := bip39.NewMnemonic(entropy)
	if err != nil {
		return "", fmt.Errorf("encode recovery phrase: %w", err)
	}
	return phrase, nil
}

// Binding is the signed v1 association between an Acord root identity and a
// transport peer identity.
// Binding contains a v1 signed association between a root key and transport peer.
type Binding struct {
	ServerID        string
	RootPublicKey   []byte
	TransportID     string
	TransportPeerID []byte
	Sequence        uint64
	IssuedAt        uint64
	ExpiresAt       uint64
	Payload         []byte
	Signature       []byte
}

// ValidationError carries the protocol reject code associated with a binding
// validation failure.
// ValidationError contains the v1 Reject code for invalid binding data.
type ValidationError struct {
	Code    uint64
	Message string
}

func (e *ValidationError) Error() string { return e.Message }

// CreateBinding serializes and signs the exact deterministic CBOR payload
// defined by the v1 protocol.
func CreateBinding(rootSeed, peerID []byte, sequence, expires uint64) (Binding, error) {
	if len(rootSeed) != ed25519.SeedSize {
		return Binding{}, errors.New("root seed must be 32 bytes")
	}
	root := ed25519.NewKeyFromSeed(rootSeed)
	defer clear(root)
	pub := root.Public().(ed25519.PublicKey)
	sid, err := ServerID(pub)
	if err != nil {
		return Binding{}, err
	}
	if sequence == 0 || expires <= sequence || expires-sequence > 7776000 {
		return Binding{}, errors.New("invalid binding sequence or expiry")
	}
	values := []any{uint64(1), sid, []byte(pub), TransportID, append([]byte(nil), peerID...), sequence, sequence, expires}
	payload, err := canonicalCBOR.Marshal(values)
	if err != nil {
		return Binding{}, fmt.Errorf("encode binding: %w", err)
	}
	sig := ed25519.Sign(root, append([]byte(BindingDomain), payload...))
	return Binding{sid, append([]byte(nil), pub...), TransportID, append([]byte(nil), peerID...), sequence, sequence, expires, payload, sig}, nil
}

// VerifyBinding validates a received binding against the authenticated
// transport peer, exact canonical bytes, signature and clock window.
func VerifyBinding(payload, signature, authenticatedPeer []byte, now uint64) (Binding, error) {
	var fields []any
	if err := cbor.Unmarshal(payload, &fields); err != nil {
		return Binding{}, &ValidationError{1, fmt.Sprintf("decode binding: %v", err)}
	}
	canonical, err := canonicalCBOR.Marshal(fields)
	if err != nil || string(canonical) != string(payload) || len(fields) != 8 {
		return Binding{}, &ValidationError{1, "binding is not an exact deterministic v1 array"}
	}
	version, ok0 := fields[0].(uint64)
	sid, ok1 := fields[1].(string)
	pub, ok2 := fields[2].([]byte)
	transport, ok3 := fields[3].(string)
	peer, ok4 := fields[4].([]byte)
	seq, ok5 := fields[5].(uint64)
	issued, ok6 := fields[6].(uint64)
	expires, ok7 := fields[7].(uint64)
	if !(ok0 && ok1 && ok2 && ok3 && ok4 && ok5 && ok6 && ok7) || version != 1 || len(pub) != 32 || len(signature) != 64 {
		return Binding{}, &ValidationError{1, "binding fields have invalid types or values"}
	}
	computed, err := ServerID(pub)
	if err != nil || computed != sid {
		return Binding{}, &ValidationError{2, "binding server ID does not match root key"}
	}
	if transport != TransportID {
		return Binding{}, &ValidationError{5, "unsupported binding transport profile"}
	}
	if !equal(peer, authenticatedPeer) {
		return Binding{}, &ValidationError{2, "binding transport identity mismatch"}
	}
	if seq == 0 || seq != issued || expires <= issued || expires-issued > 7776000 || issued > now+300 || expires <= now {
		return Binding{}, &ValidationError{3, "binding time or sequence is invalid"}
	}
	if !ed25519.Verify(ed25519.PublicKey(pub), append([]byte(BindingDomain), payload...), signature) {
		return Binding{}, &ValidationError{2, "invalid binding signature"}
	}
	return Binding{sid, pub, transport, peer, seq, issued, expires, append([]byte(nil), payload...), append([]byte(nil), signature...)}, nil
}

func equal(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	var v byte
	for i := range a {
		v |= a[i] ^ b[i]
	}
	return v == 0
}
