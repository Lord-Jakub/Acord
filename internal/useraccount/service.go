package useraccount

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/Lord-Jakub/Acord/internal/avatar"
	serveridentity "github.com/Lord-Jakub/Acord/internal/identity"
	"github.com/Lord-Jakub/Acord/internal/useridentity"
)

var (
	// ErrNotFound indicates that no local account matched a lookup.
	ErrNotFound = errors.New("account not found")
	// ErrAlreadyRegistered indicates that a user ID or key already has an account.
	ErrAlreadyRegistered = errors.New("user already registered")
	// ErrUsernameUnavailable indicates a local username conflict.
	ErrUsernameUnavailable = errors.New("username unavailable")
	// ErrRegistrationClosed indicates that local policy rejects new accounts.
	ErrRegistrationClosed = errors.New("registration closed")
	// ErrChallengeExpired covers expired, consumed, and unknown challenges.
	ErrChallengeExpired = errors.New("challenge expired or unavailable")
	// ErrProofInvalid indicates a bad signature or mismatched proof.
	ErrProofInvalid = errors.New("proof invalid")
	// ErrAuthenticationFailed intentionally does not distinguish absent,
	// disabled, or invalidly authenticated accounts.
	ErrAuthenticationFailed = errors.New("authentication failed")
	// ErrResourceLimit indicates that bounded in-memory challenge capacity is full.
	ErrResourceLimit = errors.New("resource limit")
	// ErrAvatarInvalid indicates avatar bytes do not match the signed intent or
	// violate avatar API v1 validation rules.
	ErrAvatarInvalid = errors.New("avatar invalid")
)

const (
	maxChallenges           = 10_000
	maxChallengesPerSubject = 5
)

// Options injects deterministic dependencies for tests. Nil fields select
// the system clock and cryptographic random source.
type Options struct {
	Now    func() time.Time
	Random io.Reader
}

type pendingChallenge struct {
	challenge useridentity.UserChallenge
	publicKey []byte
	intent    useridentity.RegistrationIntent
}

// Service implements the transport-independent registration and login core.
// It must be closed when the server stops to clear its copy of the root seed
// and discard all process-local challenges.
type Service struct {
	store      Store
	serverID   string
	rootSeed   []byte
	open       bool
	now        func() time.Time
	random     io.Reader
	mu         sync.Mutex
	challenges map[string]pendingChallenge
}

// NewService constructs the local identity service from the server root key.
func NewService(store Store, serverRootSeed []byte, registrationOpen bool, options Options) (*Service, error) {
	if store == nil {
		return nil, errors.New("account store is required")
	}
	if len(serverRootSeed) != ed25519.SeedSize {
		return nil, errors.New("server root seed must be 32 bytes")
	}
	serverKey := ed25519.NewKeyFromSeed(serverRootSeed)
	public := append(ed25519.PublicKey(nil), serverKey[ed25519.SeedSize:]...)
	clear(serverKey)
	serverID, err := serveridentity.ServerID(public)
	if err != nil {
		return nil, err
	}
	now := options.Now
	if now == nil {
		now = time.Now
	}
	random := options.Random
	if random == nil {
		random = rand.Reader
	}
	return &Service{store: store, serverID: serverID, rootSeed: append([]byte(nil), serverRootSeed...),
		open: registrationOpen, now: now, random: random, challenges: make(map[string]pendingChallenge)}, nil
}

// Close clears the retained server root seed and invalidates outstanding
// challenges. It is safe to call more than once.
func (s *Service) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.rootSeed)
	s.rootSeed = nil
	for key, pending := range s.challenges {
		clear(pending.publicKey)
		clear(pending.intent.RootPublicKey)
		delete(s.challenges, key)
	}
	clear(s.challenges)
	s.challenges = make(map[string]pendingChallenge)
}

// BeginRegistration validates local intent and returns a signed challenge.
func (s *Service) BeginRegistration(ctx context.Context, intent useridentity.RegistrationIntent) (useridentity.UserChallenge, error) {
	if err := ctx.Err(); err != nil {
		return useridentity.UserChallenge{}, err
	}
	if !s.open {
		return useridentity.UserChallenge{}, ErrRegistrationClosed
	}
	if err := useridentity.ValidateProfile(intent.Username, intent.DisplayName, intent.Bio); err != nil {
		return useridentity.UserChallenge{}, err
	}
	userID, err := useridentity.UserID(intent.RootPublicKey)
	if err != nil {
		return useridentity.UserChallenge{}, err
	}
	if _, err := s.store.GetByUserID(ctx, userID); err == nil {
		return useridentity.UserChallenge{}, ErrAlreadyRegistered
	} else if !errors.Is(err, ErrNotFound) {
		return useridentity.UserChallenge{}, fmt.Errorf("check registered user: %w", err)
	}
	if _, err := s.store.GetByUsername(ctx, intent.Username); err == nil {
		return useridentity.UserChallenge{}, ErrUsernameUnavailable
	} else if !errors.Is(err, ErrNotFound) {
		return useridentity.UserChallenge{}, fmt.Errorf("check username: %w", err)
	}
	return s.issue("register", userID, intent.RootPublicKey, intent)
}

// BeginLogin returns the same challenge shape for known and unknown valid
// public keys to reduce account enumeration.
func (s *Service) BeginLogin(ctx context.Context, rootPublicKey []byte) (useridentity.UserChallenge, error) {
	if err := ctx.Err(); err != nil {
		return useridentity.UserChallenge{}, err
	}
	userID, err := useridentity.UserID(rootPublicKey)
	if err != nil {
		return useridentity.UserChallenge{}, err
	}
	return s.issue("login", userID, rootPublicKey, useridentity.RegistrationIntent{})
}

// CompleteRegistration verifies and consumes a challenge, then atomically
// creates the account through Store. A failed storage write does not restore
// the consumed challenge.
func (s *Service) CompleteRegistration(ctx context.Context, challengeID [16]byte, signature []byte) (Account, error) {
	return s.CompleteRegistrationWithAvatar(ctx, challengeID, signature, nil)
}

// CompleteRegistrationWithAvatar verifies the signed intent and atomically
// stores the account, membership and optional normalized avatar.
func (s *Service) CompleteRegistrationWithAvatar(ctx context.Context, challengeID [16]byte, signature, avatarBytes []byte) (Account, error) {
	if err := ctx.Err(); err != nil {
		return Account{}, err
	}
	key := string(challengeID[:])
	s.mu.Lock()
	pending, ok := s.challenges[key]
	if !ok || !s.validNow(pending.challenge) {
		delete(s.challenges, key)
		s.mu.Unlock()
		return Account{}, ErrChallengeExpired
	}
	delete(s.challenges, key)
	s.mu.Unlock()
	if pending.challenge.Purpose != "register" || useridentity.VerifyRegistrationProof(pending.publicKey, pending.challenge, pending.intent, signature) != nil {
		return Account{}, ErrProofInvalid
	}
	var image Avatar
	if pending.intent.AvatarDigest == nil {
		if len(avatarBytes) != 0 {
			return Account{}, ErrAvatarInvalid
		}
	} else {
		digest := sha256.Sum256(avatarBytes)
		if len(avatarBytes) == 0 || !bytes.Equal(digest[:], pending.intent.AvatarDigest[:]) {
			return Account{}, ErrAvatarInvalid
		}
		normalized, err := normalizeAvatar(avatarBytes, "")
		if err != nil {
			return Account{}, err
		}
		image, err = s.makeAvatar(normalized)
		if err != nil {
			return Account{}, err
		}
	}

	now := s.now().UTC().Unix()
	if now < 0 {
		return Account{}, errors.New("server clock predates Unix epoch")
	}
	account := Account{UserID: pending.challenge.UserID, RootPublicKey: append([]byte(nil), pending.publicKey...),
		HomeServerID: s.serverID, Username: pending.intent.Username, DisplayName: cloneString(pending.intent.DisplayName),
		Bio: cloneString(pending.intent.Bio), RegisteredAt: now, ProfileUpdatedAt: now, Status: Active}
	var err error
	if pending.intent.AvatarDigest == nil {
		err = s.store.Create(ctx, account)
	} else if persistence, ok := s.store.(AvatarStore); ok {
		account.AvatarRef = cloneString(&image.Ref)
		err = persistence.CreateWithAvatar(ctx, account, image)
	} else {
		return Account{}, errors.New("avatar persistence is unavailable")
	}
	if err != nil {
		if errors.Is(err, ErrAlreadyRegistered) || errors.Is(err, ErrUsernameUnavailable) {
			return Account{}, err
		}
		return Account{}, fmt.Errorf("persist registered account: %w", err)
	}
	return cloneAccount(account), nil
}

// ReplaceAvatar validates and normalizes new public image bytes before an
// atomic replacement. The previous image remains intact on any failure.
func (s *Service) ReplaceAvatar(ctx context.Context, principal Principal, source []byte, mediaType string) (Avatar, error) {
	if err := s.authenticatePrincipal(ctx, principal); err != nil {
		return Avatar{}, err
	}
	normalized, err := normalizeAvatar(source, mediaType)
	if err != nil {
		return Avatar{}, err
	}
	image, err := s.makeAvatar(normalized)
	if err != nil {
		return Avatar{}, err
	}
	persistence, ok := s.store.(AvatarStore)
	if !ok {
		return Avatar{}, errors.New("avatar persistence is unavailable")
	}
	now := s.now().UTC().UnixMilli()
	if now < 0 {
		return Avatar{}, errors.New("server clock predates Unix epoch")
	}
	if err := persistence.ReplaceAvatar(ctx, principal.UserID, image, now); err != nil {
		return Avatar{}, fmt.Errorf("persist avatar: %w", err)
	}
	return cloneAvatar(image), nil
}

// DeleteAvatar clears the profile reference and blob in one storage transaction.
func (s *Service) DeleteAvatar(ctx context.Context, principal Principal) error {
	if err := s.authenticatePrincipal(ctx, principal); err != nil {
		return err
	}
	persistence, ok := s.store.(AvatarStore)
	if !ok {
		return errors.New("avatar persistence is unavailable")
	}
	now := s.now().UTC().UnixMilli()
	if now < 0 {
		return errors.New("server clock predates Unix epoch")
	}
	return persistence.DeleteAvatar(ctx, principal.UserID, now)
}

// GetAvatar returns normalized public image data by immutable reference.
func (s *Service) GetAvatar(ctx context.Context, ref string) (Avatar, error) {
	persistence, ok := s.store.(AvatarStore)
	if !ok {
		return Avatar{}, errors.New("avatar persistence is unavailable")
	}
	return persistence.GetAvatar(ctx, ref)
}

func (s *Service) authenticatePrincipal(ctx context.Context, principal Principal) error {
	if principal.UserID == "" || principal.HomeServerID != s.serverID {
		return ErrAuthenticationFailed
	}
	account, err := s.store.GetByUserID(ctx, principal.UserID)
	if err != nil || account.Status != Active {
		return ErrAuthenticationFailed
	}
	return nil
}

func (s *Service) makeAvatar(normalized avatar.Image) (Avatar, error) {
	var id [16]byte
	s.mu.Lock()
	_, err := io.ReadFull(s.random, id[:])
	s.mu.Unlock()
	if err != nil {
		return Avatar{}, fmt.Errorf("generate avatar reference: %w", err)
	}
	id[6] = id[6]&0x0f | 0x40
	id[8] = id[8]&0x3f | 0x80
	ref := fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", id[0:4], id[4:6], id[6:8], id[8:10], id[10:16])
	digest := sha256.Sum256(normalized.Bytes)
	return Avatar{Ref: ref, MediaType: normalized.MediaType, Width: normalized.Width, Height: normalized.Height,
		Digest: append([]byte(nil), digest[:]...), Bytes: append([]byte(nil), normalized.Bytes...)}, nil
}

func cloneAvatar(value Avatar) Avatar {
	value.Digest = append([]byte(nil), value.Digest...)
	value.Bytes = append([]byte(nil), value.Bytes...)
	return value
}

func normalizeAvatar(source []byte, mediaType string) (avatar.Image, error) {
	value, err := avatar.Normalize(source, mediaType)
	if errors.Is(err, avatar.ErrBusy) {
		return avatar.Image{}, ErrResourceLimit
	}
	if err != nil {
		return avatar.Image{}, fmt.Errorf("%w: %v", ErrAvatarInvalid, err)
	}
	return value, nil
}

// CompleteLogin verifies a proof and returns an in-process authenticated
// principal. It does not create a bearer session or expose a remote API.
func (s *Service) CompleteLogin(ctx context.Context, challengeID [16]byte, signature []byte) (Principal, error) {
	if err := ctx.Err(); err != nil {
		return Principal{}, err
	}
	key := string(challengeID[:])
	s.mu.Lock()
	pending, ok := s.challenges[key]
	if !ok || !s.validNow(pending.challenge) {
		delete(s.challenges, key)
		s.mu.Unlock()
		return Principal{}, ErrAuthenticationFailed
	}
	delete(s.challenges, key)
	s.mu.Unlock()
	if pending.challenge.Purpose != "login" || useridentity.VerifyLoginProof(pending.publicKey, pending.challenge, signature) != nil {
		return Principal{}, ErrAuthenticationFailed
	}

	account, err := s.store.GetByUserID(ctx, pending.challenge.UserID)
	if errors.Is(err, ErrNotFound) || err == nil && account.Status != Active {
		return Principal{}, ErrAuthenticationFailed
	}
	if err != nil {
		return Principal{}, fmt.Errorf("load authenticated account: %w", err)
	}
	return Principal{UserID: account.UserID, HomeServerID: s.serverID}, nil
}

// GetProfile returns a local public account profile by stable user ID.
func (s *Service) GetProfile(ctx context.Context, userID string) (Account, error) {
	if err := useridentity.ValidateUserID(userID); err != nil {
		return Account{}, err
	}
	account, err := s.store.GetByUserID(ctx, userID)
	if err != nil {
		return Account{}, err
	}
	account.HomeServerID = s.serverID
	return cloneAccount(account), nil
}

// UpdateProfile applies a complete validated profile atomically for the
// authenticated principal. Avatar references remain server-managed.
func (s *Service) UpdateProfile(ctx context.Context, principal Principal, patch ProfilePatch) error {
	if principal.UserID == "" || principal.HomeServerID != s.serverID {
		return ErrAuthenticationFailed
	}
	if patch.Username == nil && !patch.DisplayName.Present && !patch.Bio.Present {
		return errors.New("profile patch is empty")
	}
	current, err := s.store.GetByUserID(ctx, principal.UserID)
	if err != nil {
		return err
	}
	if current.Status != Active {
		return ErrAuthenticationFailed
	}
	username := current.Username
	if patch.Username != nil {
		username = *patch.Username
	}
	displayName := current.DisplayName
	if patch.DisplayName.Present {
		displayName = patch.DisplayName.Value
	}
	bio := current.Bio
	if patch.Bio.Present {
		bio = patch.Bio.Value
	}
	if err := useridentity.ValidateProfile(username, displayName, bio); err != nil {
		return err
	}
	now := s.now().UTC().Unix()
	if now < 0 {
		return errors.New("server clock predates Unix epoch")
	}
	if patch.Username != nil {
		usernameCopy := *patch.Username
		patch.Username = &usernameCopy
	}
	if patch.DisplayName.Present {
		patch.DisplayName.Value = cloneString(patch.DisplayName.Value)
	}
	if patch.Bio.Present {
		patch.Bio.Value = cloneString(patch.Bio.Value)
	}
	return s.store.UpdateProfile(ctx, principal.UserID, patch, now)
}

func (s *Service) issue(purpose, userID string, publicKey []byte, intent useridentity.RegistrationIntent) (useridentity.UserChallenge, error) {
	now := s.now().UTC().Unix()
	if now < 0 {
		return useridentity.UserChallenge{}, errors.New("server clock predates Unix epoch")
	}
	issued := uint64(now)
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.rootSeed) != ed25519.SeedSize {
		return useridentity.UserChallenge{}, errors.New("user account service is closed")
	}
	s.pruneExpired(issued)
	perSubject := 0
	for _, current := range s.challenges {
		if current.challenge.Purpose == purpose && current.challenge.UserID == userID {
			perSubject++
		}
	}
	if len(s.challenges) >= maxChallenges || perSubject >= maxChallengesPerSubject {
		return useridentity.UserChallenge{}, ErrResourceLimit
	}
	for attempt := 0; attempt < 4; attempt++ {
		var challenge useridentity.UserChallenge
		if _, err := io.ReadFull(s.random, challenge.ChallengeID[:]); err != nil {
			return useridentity.UserChallenge{}, fmt.Errorf("generate challenge ID: %w", err)
		}
		if _, err := io.ReadFull(s.random, challenge.Nonce[:]); err != nil {
			return useridentity.UserChallenge{}, fmt.Errorf("generate challenge nonce: %w", err)
		}
		key := string(challenge.ChallengeID[:])
		if _, collision := s.challenges[key]; collision {
			continue
		}
		challenge.ServerID = s.serverID
		challenge.UserID = userID
		challenge.RootPublicKey = append([]byte(nil), publicKey...)
		challenge.Purpose = purpose
		challenge.IssuedAt = issued
		challenge.ExpiresAt = issued + 120
		challenge, err := useridentity.SignServerChallenge(s.rootSeed, challenge)
		if err != nil {
			return useridentity.UserChallenge{}, err
		}
		intent.RootPublicKey = append([]byte(nil), publicKey...)
		intent.DisplayName = cloneString(intent.DisplayName)
		intent.Bio = cloneString(intent.Bio)
		if intent.AvatarDigest != nil {
			digest := *intent.AvatarDigest
			intent.AvatarDigest = &digest
		}
		s.challenges[key] = pendingChallenge{challenge: challenge, publicKey: append([]byte(nil), publicKey...), intent: intent}
		return challenge, nil
	}
	return useridentity.UserChallenge{}, ErrResourceLimit
}

func (s *Service) validNow(challenge useridentity.UserChallenge) bool {
	now := s.now().UTC().Unix()
	return now >= 0 && uint64(now) < challenge.ExpiresAt
}

func (s *Service) pruneExpired(now uint64) {
	for key, pending := range s.challenges {
		if now >= pending.challenge.ExpiresAt {
			clear(pending.publicKey)
			clear(pending.intent.RootPublicKey)
			delete(s.challenges, key)
		}
	}
}

func cloneString(value *string) *string {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func cloneAccount(value Account) Account {
	value.RootPublicKey = append([]byte(nil), value.RootPublicKey...)
	value.DisplayName = cloneString(value.DisplayName)
	value.Bio = cloneString(value.Bio)
	value.AvatarRef = cloneString(value.AvatarRef)
	return value
}
