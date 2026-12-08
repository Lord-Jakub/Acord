// Package peerstate persists handshake rollback-protection high-water marks.
package peerstate

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"sync"

	"github.com/Lord-Jakub/Acord/internal/identity"
	"github.com/Lord-Jakub/Acord/internal/jsonstrict"
	"github.com/Lord-Jakub/Acord/internal/securefile"
)

// Record is a persisted remote server binding high-water mark.
type Record struct {
	ServerID      string `json:"server_id"`
	TransportID   string `json:"transport_id"`
	Sequence      uint64 `json:"sequence"`
	BindingDigest string `json:"binding_digest"`
}
type fileData struct {
	FormatVersion int      `json:"format_version"`
	Bindings      []Record `json:"bindings"`
}

// Store serializes durable binding commits for a single process.
type Store struct {
	mu      sync.Mutex
	path    string
	records map[string]Record
}

// ErrLimit signals that the configured high-water record cap has been reached.
var ErrLimit = errors.New("peer state record limit reached")

// Open loads peer state, treating a missing file as an empty store.
func Open(path string) (*Store, error) {
	s := &Store{path: path, records: map[string]Record{}}
	b, info, err := securefile.ReadRegularNoFollow(path, 2<<20)
	if errors.Is(err, os.ErrNotExist) {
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
	if f.FormatVersion != 1 || len(f.Bindings) > 10000 {
		return nil, errors.New("unsupported peer state version or record limit exceeded")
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
	return s, nil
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
	b, err := json.MarshalIndent(fileData{1, items}, "", "  ")
	if err != nil {
		return false, err
	}
	b = append(b, '\n')
	if err := securefile.AtomicWrite(s.path, b, 0600, false); err != nil {
		if hadPrevious {
			s.records[key] = previous
		} else {
			delete(s.records, key)
		}
		return false, fmt.Errorf("persist peer state: %w", err)
	}
	return true, nil
}
