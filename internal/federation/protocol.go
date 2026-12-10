// Package federation implements the bounded server-to-server federation v1 stream.
package federation

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sort"
	"sync"
	"time"

	"github.com/Lord-Jakub/Acord/internal/peerstate"
	"github.com/Lord-Jakub/Acord/internal/serverdescriptor"
	"github.com/fxamacker/cbor/v2"
)

const ProtocolID = "/acord/federation/1.0.0"
const MaxFrameBytes = 2 << 20
const MaxPeerListBytes = 512 << 10

var encoder cbor.EncMode
var decoder cbor.DecMode

func init() {
	var err error
	encoder, err = cbor.CanonicalEncOptions().EncMode()
	if err != nil {
		panic(err)
	}
	decoder, err = (cbor.DecOptions{MaxArrayElements: 64, MaxMapPairs: 0, MaxNestedLevels: 8, IndefLength: cbor.IndefLengthForbidden, TagsMd: cbor.TagsForbidden, ExtraReturnErrors: cbor.ExtraDecErrorUnknownField}).DecMode()
	if err != nil {
		panic(err)
	}
}

// Stream is the reliable stream boundary supplied by the libp2p adapter.
type Stream interface {
	io.Reader
	io.Writer
	io.Closer
	SetDeadline(time.Time) error
}

// RemoteError is a protocol-defined federation error returned by an authenticated peer.
type RemoteError struct {
	Code         uint64
	RetryAfterMS *uint64
}

func (e RemoteError) Error() string { return fmt.Sprintf("remote federation error %d", e.Code) }

// State stores verified signed descriptors and their rollback floors.
type State interface {
	CommitDescriptor(payload, signature []byte, cachedAt uint64) (bool, error)
	CachedDescriptors() []peerstate.CachedDescriptor
}

// Handler serves descriptor.get and peer.list after the adapter proves the exact connection identity.
type Handler struct {
	State               State
	Descriptor          func() (serverdescriptor.Descriptor, bool)
	ActivePeers         func() []string
	PeerExchangeEnabled bool
	Profile             ProfileProvider
	mu                  sync.Mutex
	streams             map[string]int
	peerLists           map[string][]time.Time
	requests            map[string][]time.Time
}

// ProfileProvider returns a signed public profile response and a federation
// error code. Unknown and disabled accounts both return code 4 (not_found).
type ProfileProvider func(context.Context, string, []byte) (payload, signature, avatar []byte, errorCode uint64)

// SetProfileProvider enables the authenticated user.profile.get operation.
func (h *Handler) SetProfileProvider(provider ProfileProvider) { h.Profile = provider }

// NewHandler creates the v1 responder. Local functions are called for each request so connection changes are reflected.
func NewHandler(state State, descriptor func() (serverdescriptor.Descriptor, bool), activePeers func() []string, peerExchangeEnabled bool) *Handler {
	return &Handler{State: state, Descriptor: descriptor, ActivePeers: activePeers, PeerExchangeEnabled: peerExchangeEnabled, streams: map[string]int{}, peerLists: map[string][]time.Time{}, requests: map[string][]time.Time{}}
}

// Handle runs one bounded request/response and closes the stream on return.
func (h *Handler) Handle(stream Stream, authenticatedServerID string) error {
	defer stream.Close()
	if authenticatedServerID == "" {
		return errors.New("unauthenticated federation stream")
	}
	if err := stream.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		return err
	}
	frame, err := ReadFrame(stream)
	if err != nil {
		return err
	}
	values, err := decodeCanonical(frame)
	if err != nil || len(values) != 4 {
		return errors.New("malformed federation request")
	}
	version, ok0 := values[0].(uint64)
	requestID, ok1 := values[1].([]byte)
	operation, ok2 := values[2].(string)
	if !(ok0 && ok1 && ok2) || version != 1 || len(requestID) != 16 {
		return errors.New("malformed federation request fields")
	}
	if err := h.acquire(authenticatedServerID); err != nil {
		return writeError(stream, requestID, 7, nil)
	}
	defer h.release(authenticatedServerID)
	if allowed, retry := h.allowRequest(authenticatedServerID, time.Now()); !allowed {
		return writeError(stream, requestID, 5, &retry)
	}
	var response any
	switch operation {
	case "descriptor.get":
		if values[3] != nil {
			return writeError(stream, requestID, 1, nil)
		}
		d, ok := h.Descriptor()
		if !ok || d.ExpiresAt <= uint64(time.Now().Unix()) {
			return writeError(stream, requestID, 6, nil)
		}
		response = []any{d.Payload, d.Signature}
	case "peer.list":
		limit, err := peerListLimit(values[3])
		if err != nil {
			return writeError(stream, requestID, 1, nil)
		}
		if !h.PeerExchangeEnabled {
			response = []any{}
			break
		}
		allowed, retryAfter := h.allowPeerList(authenticatedServerID, time.Now())
		if !allowed {
			retry := uint64(retryAfter)
			return writeError(stream, requestID, 5, &retry)
		}
		response, err = h.peerListPayload(authenticatedServerID, limit)
		if err != nil {
			return writeError(stream, requestID, 8, nil)
		}
	case "user.profile.get":
		args, ok := values[3].([]any)
		if !ok || len(args) != 2 {
			return writeError(stream, requestID, 1, nil)
		}
		userID, ok1 := args[0].(string)
		nonce, ok2 := args[1].([]byte)
		if !ok1 || !ok2 || len(nonce) != 32 || h.Profile == nil {
			return writeError(stream, requestID, 1, nil)
		}
		profileCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		payload, signature, avatar, errorCode := h.Profile(profileCtx, userID, nonce)
		cancel()
		if errorCode != 0 {
			if errorCode != 4 && errorCode != 6 && errorCode != 8 {
				errorCode = 8
			}
			return writeError(stream, requestID, errorCode, nil)
		}
		if len(payload) == 0 || len(payload) > 16<<10 || len(signature) != 64 || len(avatar) > 1<<20 {
			return writeError(stream, requestID, 8, nil)
		}
		var avatarValue any
		if avatar != nil {
			avatarValue = avatar
		}
		response = []any{payload, signature, avatarValue}
	default:
		return writeError(stream, requestID, 3, nil)
	}
	encoded, err := encoder.Marshal([]any{uint64(2), requestID, response})
	if err != nil {
		return err
	}
	if operation == "peer.list" && len(encoded) > MaxPeerListBytes {
		return writeError(stream, requestID, 7, nil)
	}
	return WriteFrame(stream, encoded)
}

func (h *Handler) allowRequest(peerID string, now time.Time) (bool, uint64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	cutoff := now.Add(-time.Minute)
	for key, requests := range h.requests {
		kept := requests[:0]
		for _, at := range requests {
			if at.After(cutoff) {
				kept = append(kept, at)
			}
		}
		if len(kept) == 0 {
			delete(h.requests, key)
		} else {
			h.requests[key] = kept
		}
	}
	if _, exists := h.requests[peerID]; !exists && len(h.requests) >= 4096 {
		return false, 60000
	}
	kept := h.requests[peerID]
	if len(kept) >= 60 {
		retry := kept[0].Add(time.Minute).Sub(now).Milliseconds()
		if retry < 1 {
			retry = 1
		}
		return false, uint64(retry)
	}
	h.requests[peerID] = append(kept, now)
	return true, 0
}

func (h *Handler) peerListPayload(requester string, limit int) ([]any, error) {
	active := map[string]bool{}
	for _, id := range h.ActivePeers() {
		active[id] = true
	}
	entries := h.State.CachedDescriptors()
	sort.Slice(entries, func(i, j int) bool { return entries[i].ServerID < entries[j].ServerID })
	now := uint64(time.Now().Unix())
	out := make([]any, 0, limit)
	for _, entry := range entries {
		if entry.ServerID == requester || !active[entry.ServerID] {
			continue
		}
		payload, err := decodeRawURL(entry.PayloadCBOR)
		if err != nil {
			continue
		}
		signature, err := decodeRawURL(entry.Signature)
		if err != nil {
			continue
		}
		d, err := serverdescriptor.Verify(payload, signature, now)
		if err != nil || d.ServerID != entry.ServerID {
			continue
		}
		item := []any{payload, signature}
		candidate := append(append([]any(nil), out...), item)
		encoded, err := encoder.Marshal([]any{uint64(2), make([]byte, 16), candidate})
		if err != nil {
			return nil, err
		}
		if len(encoded) > MaxPeerListBytes {
			break
		}
		out = candidate
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (h *Handler) acquire(peerID string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.totalStreams() >= 32 || h.streams[peerID] >= 8 {
		return errors.New("federation stream capacity reached")
	}
	h.streams[peerID]++
	return nil
}
func (h *Handler) totalStreams() int {
	n := 0
	for _, count := range h.streams {
		n += count
	}
	return n
}
func (h *Handler) release(peerID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.streams[peerID] <= 1 {
		delete(h.streams, peerID)
	} else {
		h.streams[peerID]--
	}
}
func (h *Handler) allowPeerList(peerID string, now time.Time) (bool, uint64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	cutoff := now.Add(-time.Hour)
	for key, requests := range h.peerLists {
		kept := requests[:0]
		for _, at := range requests {
			if at.After(cutoff) {
				kept = append(kept, at)
			}
		}
		if len(kept) == 0 {
			delete(h.peerLists, key)
		} else {
			h.peerLists[key] = kept
		}
	}
	if _, exists := h.peerLists[peerID]; !exists && len(h.peerLists) >= 4096 {
		return false, 3600000
	}
	kept := h.peerLists[peerID][:0]
	for _, item := range h.peerLists[peerID] {
		if item.After(cutoff) {
			kept = append(kept, item)
		}
	}
	if len(kept) >= 7 {
		h.peerLists[peerID] = kept
		retry := kept[0].Add(time.Hour).Sub(now).Milliseconds()
		if retry < 1 {
			retry = 1
		}
		return false, uint64(retry)
	}
	h.peerLists[peerID] = append(kept, now)
	return true, 0
}

// Request sends one canonical request and validates the matching response or error.
func Request(stream Stream, operation string, payload any) (any, error) {
	defer stream.Close()
	if err := stream.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		return nil, err
	}
	requestID := make([]byte, 16)
	if _, err := rand.Read(requestID); err != nil {
		return nil, fmt.Errorf("generate federation request ID: %w", err)
	}
	body, err := encoder.Marshal([]any{uint64(1), requestID, operation, payload})
	if err != nil {
		return nil, err
	}
	if err := WriteFrame(stream, body); err != nil {
		return nil, err
	}
	frame, err := ReadFrame(stream)
	if err != nil {
		return nil, err
	}
	values, err := decodeCanonical(frame)
	if err != nil || len(values) < 2 {
		return nil, errors.New("malformed federation response")
	}
	version, ok0 := values[0].(uint64)
	id, ok1 := values[1].([]byte)
	if !(ok0 && ok1) || string(id) != string(requestID) {
		return nil, errors.New("federation response request ID mismatch")
	}
	switch version {
	case 2:
		if len(values) != 3 {
			return nil, errors.New("malformed federation response")
		}
		return values[2], nil
	case 3:
		if len(values) != 4 {
			return nil, errors.New("malformed federation error")
		}
		code, ok := values[2].(uint64)
		if !ok || code < 1 || code > 8 {
			return nil, errors.New("invalid federation error code")
		}
		if values[3] != nil {
			if _, ok := values[3].(uint64); !ok {
				return nil, errors.New("invalid federation retry delay")
			}
		}
		var retry *uint64
		if values[3] != nil {
			value := values[3].(uint64)
			retry = &value
		}
		return nil, RemoteError{Code: code, RetryAfterMS: retry}
	default:
		return nil, errors.New("unexpected federation message type")
	}
}

// ReadFrame reads one four-byte big-endian bounded frame before allocating its payload.
func ReadFrame(reader io.Reader) ([]byte, error) {
	var header [4]byte
	if _, err := io.ReadFull(reader, header[:]); err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint32(header[:])
	if n < 1 || n > MaxFrameBytes {
		return nil, errors.New("federation frame length is invalid")
	}
	payload := make([]byte, n)
	if _, err := io.ReadFull(reader, payload); err != nil {
		return nil, err
	}
	return payload, nil
}

// WriteFrame writes one bounded four-byte big-endian frame.
func WriteFrame(writer io.Writer, payload []byte) error {
	if len(payload) < 1 || len(payload) > MaxFrameBytes {
		return errors.New("federation frame length is invalid")
	}
	var header [4]byte
	binary.BigEndian.PutUint32(header[:], uint32(len(payload)))
	if err := writeFull(writer, header[:]); err != nil {
		return err
	}
	return writeFull(writer, payload)
}

func writeFull(w io.Writer, b []byte) error {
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

func decodeCanonical(payload []byte) ([]any, error) {
	var values []any
	if err := decoder.Unmarshal(payload, &values); err != nil {
		return nil, err
	}
	canonical, err := encoder.Marshal(values)
	if err != nil || string(canonical) != string(payload) {
		return nil, errors.New("noncanonical CBOR")
	}
	return values, nil
}
func peerListLimit(value any) (int, error) {
	arr, ok := value.([]any)
	if !ok || len(arr) != 1 {
		return 0, errors.New("peer.list payload must contain one limit")
	}
	n, ok := arr[0].(uint64)
	if !ok || n < 1 || n > 32 {
		return 0, errors.New("peer.list limit must be 1 through 32")
	}
	return int(n), nil
}
func writeError(stream Stream, id []byte, code uint64, retry *uint64) error {
	var value any
	if retry != nil {
		value = *retry
	}
	frame, err := encoder.Marshal([]any{uint64(3), id, code, value})
	if err != nil {
		return err
	}
	return WriteFrame(stream, frame)
}

func decodeRawURL(value string) ([]byte, error) { return base64.RawURLEncoding.DecodeString(value) }
