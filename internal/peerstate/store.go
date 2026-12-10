// Package peerstate persists handshake rollback-protection high-water marks.
package peerstate

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Lord-Jakub/Acord/internal/identity"
	"github.com/Lord-Jakub/Acord/internal/jsonstrict"
	"github.com/Lord-Jakub/Acord/internal/securefile"
	"github.com/Lord-Jakub/Acord/internal/serverdescriptor"
)

// Record is a persisted remote server binding high-water mark.
type Record struct {
	ServerID      string `json:"server_id"`
	TransportID   string `json:"transport_id"`
	Sequence      uint64 `json:"sequence"`
	BindingDigest string `json:"binding_digest"`
}
type fileData struct {
	FormatVersion       int                   `json:"format_version"`
	Bindings            []Record              `json:"bindings"`
	DescriptorHighwater []DescriptorHighwater `json:"descriptor_highwater"`
	Descriptors         []CachedDescriptor    `json:"descriptors"`
}

// DescriptorHighwater preserves rollback protection even when a cached descriptor is evicted.
type DescriptorHighwater struct {
	ServerID      string `json:"server_id"`
	Sequence      uint64 `json:"sequence"`
	PayloadDigest string `json:"payload_digest"`
	ExpiresAt     uint64 `json:"expires_at"`
}

// CachedDescriptor stores the exact signed descriptor bytes accepted from a peer.
type CachedDescriptor struct {
	ServerID    string `json:"server_id"`
	PayloadCBOR string `json:"payload_cbor"`
	Signature   string `json:"signature"`
	CachedAt    uint64 `json:"cached_at"`
}

// Store serializes durable binding commits for a single process.
type Store struct {
	mu                  sync.Mutex
	path                string
	formatVersion       int
	records             map[string]Record
	descriptorHighwater []DescriptorHighwater
	descriptors         []CachedDescriptor
}

// ErrLimit signals that the configured high-water record cap has been reached.
var ErrLimit = errors.New("peer state record limit reached")

// Open loads peer state, treating a missing file as an empty store.
func Open(path string) (*Store, error) {
	return open(path, false)
}

// OpenV2 loads descriptor-aware peer state and atomically migrates a valid v1 file.
func OpenV2(path string) (*Store, error) {
	return open(path, true)
}

func open(path string, allowV2 bool) (*Store, error) {
	s := &Store{path: path, records: map[string]Record{}, formatVersion: 1}
	maxBytes := int64(2 << 20)
	if allowV2 {
		maxBytes = 12 << 20
	}
	b, info, err := securefile.ReadRegularNoFollow(path, maxBytes)
	if errors.Is(err, os.ErrNotExist) {
		if allowV2 {
			s.formatVersion = 2
			s.descriptorHighwater = []DescriptorHighwater{}
			s.descriptors = []CachedDescriptor{}
			if err := writeState(path, fileData{FormatVersion: 2, Bindings: []Record{}, DescriptorHighwater: s.descriptorHighwater, Descriptors: s.descriptors}, true); err != nil {
				return nil, fmt.Errorf("initialize peer state v2: %w", err)
			}
		}
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("inspect peer state: %w", err)
	}
	if info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("peer state permissions grant group or other access")
	}
	if !securefile.OwnedByProcess(info) {
		return nil, errors.New("peer state is not owned by the service user")
	}
	if err := jsonstrict.Validate(b); err != nil {
		return nil, fmt.Errorf("invalid peer state: %w", err)
	}
	var f fileData
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("decode peer state: %w", err)
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return nil, errors.New("trailing peer state data")
	}
	if f.FormatVersion != 1 && (!allowV2 || f.FormatVersion != 2) || len(f.Bindings) > 10000 {
		return nil, errors.New("unsupported peer state version or record limit exceeded")
	}
	if f.FormatVersion == 1 && (f.DescriptorHighwater != nil || f.Descriptors != nil) {
		return nil, errors.New("peer state v1 must not contain descriptor collections")
	}
	if f.FormatVersion == 2 {
		if f.DescriptorHighwater == nil || f.Descriptors == nil || len(f.DescriptorHighwater) > 4096 || len(f.Descriptors) > 256 {
			return nil, errors.New("invalid peer state v2 descriptor collections")
		}
		s.formatVersion = 2
		if err := validateDescriptors(f.DescriptorHighwater, f.Descriptors, uint64(time.Now().Unix())); err != nil {
			return nil, err
		}
		s.descriptorHighwater = append([]DescriptorHighwater{}, f.DescriptorHighwater...)
		s.descriptors = append([]CachedDescriptor{}, f.Descriptors...)
	}
	prev := ""
	for _, r := range f.Bindings {
		key := r.ServerID + "\x00" + r.TransportID
		if identity.ValidateServerID(r.ServerID) != nil || r.TransportID != "libp2p" || r.Sequence == 0 || len(r.BindingDigest) != 64 {
			return nil, errors.New("invalid peer state record")
		}
		if _, err := hex.DecodeString(r.BindingDigest); err != nil || r.BindingDigest != strings.ToLower(r.BindingDigest) {
			return nil, errors.New("invalid peer state digest")
		}
		if _, ok := s.records[key]; ok {
			return nil, errors.New("duplicate peer state record")
		}
		if prev != "" && key < prev {
			return nil, errors.New("peer state records are not sorted")
		}
		prev = key
		s.records[key] = r
	}
	if allowV2 && f.FormatVersion == 1 {
		s.formatVersion = 2
		s.descriptorHighwater = []DescriptorHighwater{}
		s.descriptors = []CachedDescriptor{}
		migrated := fileData{FormatVersion: 2, Bindings: f.Bindings, DescriptorHighwater: []DescriptorHighwater{}, Descriptors: []CachedDescriptor{}}
		if err := writeState(path, migrated, false); err != nil {
			return nil, fmt.Errorf("migrate peer state: %w", err)
		}
	}
	return s, nil
}

func validateDescriptors(highwater []DescriptorHighwater, cached []CachedDescriptor, now uint64) error {
	byID := make(map[string]DescriptorHighwater, len(highwater))
	previous := ""
	for _, record := range highwater {
		if identity.ValidateServerID(record.ServerID) != nil || record.Sequence == 0 || record.ExpiresAt == 0 || len(record.PayloadDigest) != 64 || record.PayloadDigest != strings.ToLower(record.PayloadDigest) {
			return errors.New("invalid descriptor high-water record")
		}
		if _, err := hex.DecodeString(record.PayloadDigest); err != nil {
			return errors.New("invalid descriptor digest")
		}
		if previous != "" && record.ServerID <= previous {
			return errors.New("descriptor high-water records are not sorted or are duplicated")
		}
		previous = record.ServerID
		byID[record.ServerID] = record
	}
	previous = ""
	for _, entry := range cached {
		if identity.ValidateServerID(entry.ServerID) != nil || previous != "" && entry.ServerID <= previous {
			return errors.New("descriptor cache is not sorted or contains an invalid ID")
		}
		if entry.CachedAt > now && entry.CachedAt-now > 300 {
			return errors.New("cached descriptor timestamp is in the future")
		}
		previous = entry.ServerID
		payload, err := base64.RawURLEncoding.DecodeString(entry.PayloadCBOR)
		if err != nil || base64.RawURLEncoding.EncodeToString(payload) != entry.PayloadCBOR {
			return errors.New("invalid cached descriptor payload encoding")
		}
		signature, err := base64.RawURLEncoding.DecodeString(entry.Signature)
		if err != nil || base64.RawURLEncoding.EncodeToString(signature) != entry.Signature {
			return errors.New("invalid cached descriptor signature encoding")
		}
		d, err := serverdescriptor.Verify(payload, signature, entry.CachedAt)
		if err != nil || d.ServerID != entry.ServerID {
			return errors.New("cached descriptor failed signature or identity validation")
		}
		h, ok := byID[entry.ServerID]
		if !ok || h.Sequence != d.Sequence || h.PayloadDigest != fmt.Sprintf("%x", d.Digest) || h.ExpiresAt != d.ExpiresAt {
			return errors.New("cached descriptor does not match high-water record")
		}
	}
	return nil
}

func writeState(path string, value any, mustNotExist bool) error {
	encoded, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	maxSize := 2 << 20
	if _, ok := value.(fileData); ok {
		maxSize = 12 << 20
	}
	if len(encoded)+1 > maxSize {
		return errors.New("peer state exceeds its format size limit")
	}
	encoded = append(encoded, '\n')
	return securefile.AtomicWrite(path, encoded, 0600, mustNotExist)
}

// Commit atomically persists a new binding high-water mark. It returns false
// when the binding rolls back or equivocates at an already seen sequence.
// Commit atomically stores a strictly higher binding or an identical replay.
func (s *Store) Commit(serverID, transportID string, sequence uint64, payload []byte) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := serverID + "\x00" + transportID
	digest := sha256.Sum256(payload)
	d := hex.EncodeToString(digest[:])
	if old, ok := s.records[key]; ok {
		if sequence < old.Sequence {
			return false, nil
		}
		if sequence == old.Sequence {
			return d == old.BindingDigest, nil
		}
	} else if len(s.records) >= 10000 {
		return false, ErrLimit
	}
	previous, hadPrevious := s.records[key]
	s.records[key] = Record{serverID, transportID, sequence, d}
	items := make([]Record, 0, len(s.records))
	for _, r := range s.records {
		items = append(items, r)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].ServerID != items[j].ServerID {
			return items[i].ServerID < items[j].ServerID
		}
		return items[i].TransportID < items[j].TransportID
	})
	if err := s.persist(items); err != nil {
		if hadPrevious {
			s.records[key] = previous
		} else {
			delete(s.records, key)
		}
		return false, fmt.Errorf("persist peer state: %w", err)
	}
	return true, nil
}

func (s *Store) persist(bindings []Record) error {
	var output any = struct {
		FormatVersion int      `json:"format_version"`
		Bindings      []Record `json:"bindings"`
	}{1, bindings}
	if s.formatVersion == 2 {
		output = fileData{FormatVersion: 2, Bindings: bindings, DescriptorHighwater: s.descriptorHighwater, Descriptors: s.descriptors}
	}
	return writeState(s.path, output, false)
}

// CommitDescriptor verifies and atomically stores a descriptor before a caller uses its endpoints.
func (s *Store) CommitDescriptor(payload, signature []byte, cachedAt uint64) (bool, error) {
	d, err := serverdescriptor.Verify(payload, signature, cachedAt)
	if err != nil {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.formatVersion != 2 {
		return false, errors.New("descriptor persistence requires peer state v2")
	}
	highwaterIndex := -1
	for i, h := range s.descriptorHighwater {
		if h.ServerID == d.ServerID {
			highwaterIndex = i
			break
		}
	}
	if highwaterIndex >= 0 {
		old := s.descriptorHighwater[highwaterIndex]
		if d.Sequence < old.Sequence {
			return false, nil
		}
		if d.Sequence == old.Sequence && fmt.Sprintf("%x", d.Digest) != old.PayloadDigest {
			return false, nil
		}
	} else if len(s.descriptorHighwater) >= 4096 {
		return false, ErrLimit
	}
	oldHighwater := append([]DescriptorHighwater(nil), s.descriptorHighwater...)
	oldDescriptors := append([]CachedDescriptor(nil), s.descriptors...)
	newHighwater := DescriptorHighwater{ServerID: d.ServerID, Sequence: d.Sequence, PayloadDigest: fmt.Sprintf("%x", d.Digest), ExpiresAt: d.ExpiresAt}
	if highwaterIndex >= 0 {
		s.descriptorHighwater[highwaterIndex] = newHighwater
	} else {
		s.descriptorHighwater = append(s.descriptorHighwater, newHighwater)
	}
	sort.Slice(s.descriptorHighwater, func(i, j int) bool { return s.descriptorHighwater[i].ServerID < s.descriptorHighwater[j].ServerID })
	entry := CachedDescriptor{ServerID: d.ServerID, PayloadCBOR: base64.RawURLEncoding.EncodeToString(payload), Signature: base64.RawURLEncoding.EncodeToString(signature), CachedAt: cachedAt}
	replaced := false
	for i := range s.descriptors {
		if s.descriptors[i].ServerID == d.ServerID {
			s.descriptors[i] = entry
			replaced = true
			break
		}
	}
	if !replaced {
		s.descriptors = append(s.descriptors, entry)
	}
	if len(s.descriptors) > 256 {
		evict := 0
		for i := 1; i < len(s.descriptors); i++ {
			if s.descriptors[i].CachedAt < s.descriptors[evict].CachedAt || s.descriptors[i].CachedAt == s.descriptors[evict].CachedAt && s.descriptors[i].ServerID < s.descriptors[evict].ServerID {
				evict = i
			}
		}
		s.descriptors = append(s.descriptors[:evict], s.descriptors[evict+1:]...)
	}
	sort.Slice(s.descriptors, func(i, j int) bool { return s.descriptors[i].ServerID < s.descriptors[j].ServerID })
	bindings := make([]Record, 0, len(s.records))
	for _, r := range s.records {
		bindings = append(bindings, r)
	}
	sort.Slice(bindings, func(i, j int) bool {
		if bindings[i].ServerID != bindings[j].ServerID {
			return bindings[i].ServerID < bindings[j].ServerID
		}
		return bindings[i].TransportID < bindings[j].TransportID
	})
	if err := s.persist(bindings); err != nil {
		s.descriptorHighwater = oldHighwater
		s.descriptors = oldDescriptors
		return false, fmt.Errorf("persist descriptor state: %w", err)
	}
	return true, nil
}

// CachedDescriptors returns a snapshot of the exact signed descriptor cache.
func (s *Store) CachedDescriptors() []CachedDescriptor {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]CachedDescriptor(nil), s.descriptors...)
}
