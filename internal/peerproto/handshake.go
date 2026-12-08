// Package peerproto implements the Acord authenticated server handshake v1.
package peerproto

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"sort"
	"sync"
	"time"

	"github.com/Lord-Jakub/Acord/internal/identity"
	"github.com/Lord-Jakub/Acord/internal/peerstate"
	"github.com/fxamacker/cbor/v2"
)

// ProtocolID is the exact libp2p stream protocol identifier for handshake v1.
const ProtocolID = "/acord/peer/handshake/1.0.0"

// MaxFrame is the maximum CBOR payload size in bytes.
const MaxFrame = 16384
const bindingDomain = identity.BindingDomain

// Stream is the reliable byte-stream boundary supplied by a transport adapter.
// Stream is the reliable byte-stream boundary supplied by a transport adapter.
type Stream interface {
	io.Reader
	io.Writer
	io.Closer
	SetDeadline(time.Time) error
}

var encoder cbor.EncMode
var decoder cbor.DecMode

func init() {
	m, e := cbor.CanonicalEncOptions().EncMode()
	if e != nil {
		panic(e)
	}
	encoder = m
	// The frame size is the protocol's bound on array lengths. In particular,
	// v1 does not define a separate capability-count limit.
	d, e := (cbor.DecOptions{MaxArrayElements: MaxFrame, MaxMapPairs: 0, MaxNestedLevels: 8, IndefLength: cbor.IndefLengthForbidden, TagsMd: cbor.TagsForbidden, ExtraReturnErrors: cbor.ExtraDecErrorUnknownField}).DecMode()
	if e != nil {
		panic(e)
	}
	decoder = d
}

// LocalIdentity contains public identity data and the current signed binding.
type LocalIdentity struct {
	ServerID        string
	RootPublic      []byte
	TransportPeerID []byte
	Binding         identity.Binding
}

// Policy contains local allow, deny and transport-pin admission rules.
type Policy struct {
	Allowlist, Denylist map[string]bool
	Pinned              map[string][]byte
}

// Result describes the authenticated remote identity and common capabilities.
type Result struct {
	ServerID        string
	TransportID     string
	TransportPeerID []byte
	Protocol        string
	Capabilities    []string
}

// State atomically commits a remote binding high-water mark.
type State interface {
	Commit(string, string, uint64, []byte) (bool, error)
}

// Handler validates and exchanges protocol messages over adapter-provided streams.
type Handler struct {
	mu     sync.RWMutex
	Local  LocalIdentity
	Policy Policy
	State  State
	slots  chan struct{}
}

// NewHandler creates a handler with the v1 default limit of 32 concurrent streams.
func NewHandler(local LocalIdentity, policy Policy, state State) *Handler {
	return &Handler{Local: local, Policy: policy, State: state, slots: make(chan struct{}, 32)}
}

// UpdateLocal replaces the signed local binding after a persisted renewal.
func (h *Handler) UpdateLocal(local LocalIdentity) { h.mu.Lock(); h.Local = local; h.mu.Unlock() }

// HandleStream runs the inbound handshake and closes the stream on completion.
func (h *Handler) HandleStream(s Stream, authenticatedPeer []byte) {
	ctx := context.Background()
	if _, err := h.Exchange(ctx, s, authenticatedPeer); err != nil {
		_ = s.Close()
		return
	}
	_ = s.Close()
}

// Exchange completes one bounded symmetric handshake on a transport-authenticated stream.
func (h *Handler) Exchange(ctx context.Context, s Stream, authenticatedPeer []byte) (Result, error) {
	select {
	case h.slots <- struct{}{}:
		defer func() { <-h.slots }()
	default:
		_ = writeReject(s, 6)
		return Result{}, errors.New("handshake concurrency limit reached")
	}
	deadline := time.Now().Add(10 * time.Second)
	if parent, ok := ctx.Deadline(); ok && parent.Before(deadline) {
		deadline = parent
	}
	if err := s.SetDeadline(deadline); err != nil {
		return Result{}, fmt.Errorf("set handshake deadline: %w", err)
	}
	ctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	h.mu.RLock()
	local := h.Local
	h.mu.RUnlock()
	localHello := []any{uint64(1), local.ServerID, local.RootPublic, local.Binding.Payload, local.Binding.Signature, []string{"probe/1"}}
	if err := writeFrame(s, localHello); err != nil {
		return Result{}, err
	}
	msg, err := readFrame(s)
	if err != nil {
		return Result{}, err
	}
	if rejected, code := isReject(msg); rejected {
		return Result{}, fmt.Errorf("remote rejected handshake with code %d", code)
	}
	remote, err := h.verifyHello(msg, authenticatedPeer)
	if err != nil {
		_ = writeReject(s, errorCode(err))
		return Result{}, err
	}
	var localNonce [32]byte
	if _, err := io.ReadFull(rand.Reader, localNonce[:]); err != nil {
		_ = writeReject(s, 7)
		return Result{}, err
	}
	if err := writeFrame(s, []any{uint64(2), localNonce[:]}); err != nil {
		return Result{}, err
	}
	peerRequest, err := readFrame(s)
	if err != nil {
		return Result{}, err
	}
	if rejected, code := isReject(peerRequest); rejected {
		return Result{}, fmt.Errorf("remote rejected probe with code %d", code)
	}
	request, err := array(peerRequest, 2)
	if err != nil {
		_ = writeReject(s, 1)
		return Result{}, err
	}
	requestType, ok := request[0].(uint64)
	peerNonce, nok := request[1].([]byte)
	if !ok || !nok || requestType != 2 || len(peerNonce) != 32 {
		_ = writeReject(s, 1)
		return Result{}, errors.New("invalid probe request")
	}
	if err := writeFrame(s, []any{uint64(3), peerNonce}); err != nil {
		return Result{}, err
	}
	response, err := readFrame(s)
	if err != nil {
		return Result{}, err
	}
	if rejected, code := isReject(response); rejected {
		return Result{}, fmt.Errorf("remote rejected probe response with code %d", code)
	}
	fields, err := array(response, 2)
	if err != nil {
		_ = writeReject(s, 1)
		return Result{}, err
	}
	typ, ok := fields[0].(uint64)
	nonce, nok := fields[1].([]byte)
	if !ok || !nok || typ != 3 || len(nonce) != 32 || !equal(localNonce[:], nonce) {
		_ = writeReject(s, 1)
		return Result{}, errors.New("invalid probe response")
	}
	if h.State == nil {
		return Result{}, errors.New("peer binding state unavailable")
	}
	accepted, err := h.State.Commit(remote.ServerID, "libp2p", remote.Sequence, remote.Payload)
	if err != nil {
		_ = writeReject(s, 7)
		return Result{}, err
	}
	if !accepted {
		_ = writeReject(s, 3)
		return Result{}, errors.New("binding rollback or equivocation")
	}
	caps := []string{"probe/1"}
	return Result{remote.ServerID, identity.TransportID, append([]byte(nil), authenticatedPeer...), ProtocolID, caps}, nil
}

type remoteBinding struct {
	ServerID string
	Sequence uint64
	Payload  []byte
}

func (h *Handler) verifyHello(v any, transportPeer []byte) (remoteBinding, error) {
	a, err := array(v, 6)
	if err != nil {
		return remoteBinding{}, err
	}
	t, ok := a[0].(uint64)
	sid, sok := a[1].(string)
	pub, pok := a[2].([]byte)
	payload, bok := a[3].([]byte)
	sig, sigok := a[4].([]byte)
	caps, cok := a[5].([]any)
	if !(ok && sok && pok && bok && sigok && cok) || t != 1 || len(pub) != 32 || len(payload) > 4096 || len(sig) != 64 {
		return remoteBinding{}, errors.New("malformed peer hello")
	}
	parsed := make([]string, 0, len(caps))
	required := false
	last := ""
	for i, x := range caps {
		c, ok := x.(string)
		if !ok || len(c) < 1 || len(c) > 64 {
			return remoteBinding{}, errors.New("invalid capability")
		}
		for _, r := range c {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '/' || r == '-') {
				return remoteBinding{}, errors.New("invalid capability syntax")
			}
		}
		if i > 0 && c <= last {
			return remoteBinding{}, errors.New("capabilities are not sorted and unique")
		}
		last = c
		parsed = append(parsed, c)
		if c == "probe/1" {
			required = true
		}
	}
	if !required {
		return remoteBinding{}, errors.New("required probe/1 capability missing")
	}
	if len(payload) == 0 {
		return remoteBinding{}, errors.New("missing binding")
	}
	// libp2p Peer IDs use canonical binary multihash bytes in the signed binding.
	remote, err := identity.VerifyBinding(payload, sig, transportPeer, uint64(time.Now().Unix()))
	if err != nil {
		return remoteBinding{}, err
	}
	if remote.ServerID != sid || !equal(remote.RootPublicKey, pub) {
		return remoteBinding{}, errors.New("peer hello identity does not match signed binding")
	}
	if h.Policy.Denylist[sid] {
		return remoteBinding{}, policyError{4, "peer rejected by denylist"}
	}
	if len(h.Policy.Allowlist) > 0 && !h.Policy.Allowlist[sid] {
		return remoteBinding{}, policyError{4, "peer not in allowlist"}
	}
	if pinned, ok := h.Policy.Pinned[sid]; ok && !equal(pinned, transportPeer) {
		return remoteBinding{}, errors.New("pinned transport peer mismatch")
	}
	return remoteBinding{sid, remote.Sequence, payload}, nil
}

type policyError struct {
	code uint64
	msg  string
}

func (e policyError) Error() string { return e.msg }
func errorCode(err error) uint64 {
	var p policyError
	if errors.As(err, &p) {
		return p.code
	}
	var validation *identity.ValidationError
	if errors.As(err, &validation) {
		return validation.Code
	}
	if errors.Is(err, peerstate.ErrLimit) {
		return 6
	}
	if err != nil && contains(err.Error(), "capability") {
		return 5
	}
	if err != nil {
		message := err.Error()
		for _, term := range []string{"identity", "signature", "transport", "server ID", "pinned"} {
			if contains(message, term) {
				return 2
			}
		}
	}
	return 1
}
func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
func array(v any, n int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || len(a) != n {
		return nil, errors.New("malformed protocol array")
	}
	return a, nil
}
func writeReject(w io.Writer, code uint64) error { return writeFrame(w, []any{uint64(4), code}) }
func writeFrame(w io.Writer, value any) error {
	b, err := encoder.Marshal(value)
	if err != nil {
		return err
	}
	if len(b) < 1 || len(b) > MaxFrame {
		return errors.New("frame length outside protocol limit")
	}
	var h [4]byte
	h[0] = byte(len(b) >> 24)
	h[1] = byte(len(b) >> 16)
	h[2] = byte(len(b) >> 8)
	h[3] = byte(len(b))
	if err = writeAll(w, h[:]); err != nil {
		return err
	}
	return writeAll(w, b)
}

func writeAll(w io.Writer, b []byte) error {
	for len(b) > 0 {
		n, err := w.Write(b)
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		b = b[n:]
	}
	return nil
}
func readFrame(r io.Reader) (any, error) {
	var h [4]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return nil, err
	}
	n := int(h[0])<<24 | int(h[1])<<16 | int(h[2])<<8 | int(h[3])
	if n < 1 || n > MaxFrame {
		return nil, errors.New("frame length outside protocol limit")
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return nil, err
	}
	var v any
	if err := decoder.Unmarshal(b, &v); err != nil {
		return nil, err
	}
	canonical, err := encoder.Marshal(v)
	if err != nil || string(canonical) != string(b) {
		return nil, errors.New("non-deterministic or trailing CBOR")
	}
	return v, nil
}
func isReject(v any) (bool, uint64) {
	a, err := array(v, 2)
	if err != nil {
		return false, 0
	}
	t, ok := a[0].(uint64)
	code, cok := a[1].(uint64)
	return ok && cok && t == 4 && code >= 1 && code <= 7, code
}
func equal(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	var x byte
	for i := range a {
		x |= a[i] ^ b[i]
	}
	return x == 0
}

// MakeHello creates the local wire message from its validated identity.
func MakeHello(local LocalIdentity) []any {
	return []any{uint64(1), local.ServerID, local.RootPublic, local.Binding.Payload, local.Binding.Signature, []string{"probe/1"}}
}

// NewLocal creates a signed binding for a current Unix-second sequence.
func NewLocal(rootSeed []byte, hostPeerID []byte, now time.Time) (LocalIdentity, error) {
	rootKey := ed25519.NewKeyFromSeed(rootSeed)
	pub := append(ed25519.PublicKey(nil), rootKey.Public().(ed25519.PublicKey)...)
	clear(rootKey)
	sid, err := identity.ServerID(pub)
	if err != nil {
		return LocalIdentity{}, err
	}
	n := uint64(now.Unix())
	binding, err := identity.CreateBinding(rootSeed, hostPeerID, n, n+7776000)
	if err != nil {
		return LocalIdentity{}, err
	}
	return LocalIdentity{sid, append([]byte(nil), pub...), append([]byte(nil), hostPeerID...), binding}, nil
}

// CanonicalCapabilities returns capabilities sorted according to protocol byte order.
func CanonicalCapabilities(caps []string) []string {
	out := append([]string(nil), caps...)
	sort.Strings(out)
	return out
}
func debug(v any) string { return fmt.Sprint(v) }
