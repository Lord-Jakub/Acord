// Package useridentity implements the client-held user identity and v1 proof
// payloads. It is separate from internal/identity, which represents servers.
package useridentity

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base32"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	serveridentity "github.com/Lord-Jakub/Acord/internal/identity"
	"github.com/fxamacker/cbor/v2"
	"github.com/tyler-smith/go-bip39"
	"golang.org/x/crypto/hkdf"
)

const (
	// UserProofDomain separates signatures for user registration and login.
	UserProofDomain = "Acord UserProof v1\x00"
	// ServerChallengeDomain separates signatures on home-server challenges.
	ServerChallengeDomain        = "Acord Server UserChallenge v1\x00"
	CommunityJoinChallengeDomain = "Acord CommunityJoinChallenge v1\x00"
	CommunityJoinDomain          = "Acord CommunityJoin v1\x00"
	identityHKDFInfo             = "acord/user-identity/v1"
	challengeLifetime            = 120 * time.Second
)

var canonicalCBOR cbor.EncMode

func init() {
	mode, err := cbor.CanonicalEncOptions().EncMode()
	if err != nil {
		panic(err)
	}
	canonicalCBOR = mode
}

// Identity holds a user's Ed25519 key in memory. The private key is not
// exported or serializable; call Destroy when its lifetime ends. Go cannot
// guarantee erasure of compiler or runtime copies.
type Identity struct {
	privateKey ed25519.PrivateKey
	publicKey  ed25519.PublicKey
	userID     string
	entropy    []byte
}

// New creates a random v1 identity and returns its one-time 24-word recovery
// phrase. The phrase is a bearer secret and must never be sent to a server.
func New() (*Identity, string, error) {
	entropy, err := bip39.NewEntropy(256)
	if err != nil {
		return nil, "", fmt.Errorf("generate user identity entropy: %w", err)
	}
	defer clear(entropy)
	phrase, err := bip39.NewMnemonic(entropy)
	if err != nil {
		return nil, "", fmt.Errorf("encode user recovery phrase: %w", err)
	}
	user, err := Restore(phrase)
	if err != nil {
		return nil, "", err
	}
	return user, phrase, nil
}

// Restore derives the same identity from a canonical v1 BIP-39 recovery
// phrase. The v1 optional BIP-39 passphrase is always the empty string.
func Restore(phrase string) (*Identity, error) {
	if !canonicalMnemonic(phrase) || !bip39.IsMnemonicValid(phrase) {
		return nil, errors.New("invalid v1 user recovery phrase")
	}
	entropy, err := bip39.EntropyFromMnemonic(phrase)
	if err != nil {
		return nil, errors.New("invalid v1 user recovery phrase")
	}
	seed, err := deriveSeed(phrase)
	if err != nil {
		clear(entropy)
		return nil, err
	}
	defer clear(seed)
	private := ed25519.NewKeyFromSeed(seed)
	public := append(ed25519.PublicKey(nil), private[ed25519.SeedSize:]...)
	userID, err := UserID(public)
	if err != nil {
		clear(private)
		clear(entropy)
		return nil, err
	}
	return &Identity{privateKey: private, publicKey: public, userID: userID, entropy: entropy}, nil
}

// RestoreEntropy restores identity from the exact 32-byte BIP-39 entropy.
func RestoreEntropy(entropy []byte) (*Identity, error) {
	if len(entropy) != 32 {
		return nil, errors.New("user identity entropy must be 32 bytes")
	}
	phrase, err := bip39.NewMnemonic(entropy)
	if err != nil {
		return nil, fmt.Errorf("encode user recovery phrase: %w", err)
	}
	return Restore(phrase)
}

func deriveSeed(phrase string) ([]byte, error) {
	bip39Seed := bip39.NewSeed(phrase, "")
	defer clear(bip39Seed)
	reader := hkdf.New(sha256.New, bip39Seed, nil, []byte(identityHKDFInfo))
	seed := make([]byte, ed25519.SeedSize)
	if _, err := io.ReadFull(reader, seed); err != nil {
		clear(seed)
		return nil, fmt.Errorf("derive user identity seed: %w", err)
	}
	return seed, nil
}

// UserID derives the exact canonical v1 identifier from a raw Ed25519 public key.
func UserID(publicKey []byte) (string, error) {
	if len(publicKey) != ed25519.PublicKeySize {
		return "", fmt.Errorf("user root public key must be %d bytes", ed25519.PublicKeySize)
	}
	digestInput := make([]byte, 0, len("Acord user ID v1")+1+len(publicKey))
	digestInput = append(digestInput, "Acord user ID v1"...)
	digestInput = append(digestInput, 0)
	digestInput = append(digestInput, publicKey...)
	digest := sha256.Sum256(digestInput)
	encoded := strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(digest[:]))
	return "acord:usr1:" + encoded, nil
}

// ValidateUserID validates canonical v1 user-ID syntax without asserting that
// it corresponds to a particular key.
func ValidateUserID(value string) error {
	const prefix = "acord:usr1:"
	if !strings.HasPrefix(value, prefix) {
		return errors.New("invalid user ID prefix")
	}
	encoded := strings.TrimPrefix(value, prefix)
	if len(encoded) != 52 {
		return errors.New("invalid user ID length")
	}
	decoded, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(encoded))
	if err != nil || len(decoded) != sha256.Size {
		return errors.New("invalid user ID base32 encoding")
	}
	if strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(decoded)) != encoded {
		return errors.New("noncanonical user ID encoding")
	}
	return nil
}

// UserID returns this identity's stable public identifier.
func (u *Identity) UserID() string { return u.userID }

// PublicKey returns a copy of the raw Ed25519 public key.
func (u *Identity) PublicKey() []byte { return append([]byte(nil), u.publicKey...) }

// Entropy returns a copy for passphrase-encrypted local vault storage.
func (u *Identity) Entropy() []byte { return append([]byte(nil), u.entropy...) }

// Destroy clears the in-memory private key and makes future signing fail.
func (u *Identity) Destroy() {
	clear(u.privateKey)
	u.privateKey = nil
	clear(u.publicKey)
	u.publicKey = nil
	clear(u.entropy)
	u.entropy = nil
	u.userID = ""
}

// RegistrationIntent binds a key to the requested home-server profile.
type RegistrationIntent struct {
	RootPublicKey []byte
	Username      string
	DisplayName   *string
	Bio           *string
	AvatarDigest  *[sha256.Size]byte
}

// UserChallenge is a signed, short-lived, single-use server challenge. The
// signature covers ServerPayload, not the public-key field, because the
// server ID is derived from and verified against that key.
type UserChallenge struct {
	ChallengeID         [16]byte
	Nonce               [32]byte
	RootPublicKey       []byte
	ServerID            string
	UserID              string
	Purpose             string
	IssuedAt            uint64
	ExpiresAt           uint64
	ServerRootPublicKey []byte
	ServerSignature     []byte
}

// CommunityJoinChallenge is the community-server challenge bound to one user,
// home server and community. Its wire signature uses cross-server membership v1.
type CommunityJoinChallenge struct {
	CommunityServerID, CommunityID, UserID, HomeServerID string
	RootPublicKey, CommunityServerRootPublicKey          []byte
	ChallengeID                                          [16]byte
	Nonce                                                [32]byte
	IssuedAt, ExpiresAt                                  uint64
	ServerSignature                                      []byte
}

// SignCommunityJoin verifies the community server's challenge and signs its
// exact v1 proof payload using the active user root key.
func (i *Identity) SignCommunityJoin(challenge CommunityJoinChallenge, now time.Time) ([]byte, error) {
	if i == nil || len(i.privateKey) != ed25519.PrivateKeySize {
		return nil, errors.New("identity is unavailable")
	}
	if challenge.UserID != i.userID || !equalBytes(challenge.RootPublicKey, i.publicKey) {
		return nil, errors.New("join challenge is for another user")
	}
	serverID, err := serveridentity.ServerID(challenge.CommunityServerRootPublicKey)
	if err != nil || serverID != challenge.CommunityServerID {
		return nil, errors.New("join challenge server identity mismatch")
	}
	if err := serveridentity.ValidateServerID(challenge.HomeServerID); err != nil {
		return nil, errors.New("join challenge home identity is invalid")
	}
	if len(challenge.ServerSignature) != ed25519.SignatureSize || !ed25519.Verify(challenge.CommunityServerRootPublicKey, append([]byte(CommunityJoinChallengeDomain), CommunityJoinChallengePayload(challenge)...), challenge.ServerSignature) {
		return nil, errors.New("join challenge signature is invalid")
	}
	current := uint64(now.UTC().Unix())
	if challenge.ExpiresAt <= challenge.IssuedAt || challenge.ExpiresAt-challenge.IssuedAt != 120 || current+300 < challenge.IssuedAt || current >= challenge.ExpiresAt || challenge.IssuedAt > current+300 {
		return nil, errors.New("join challenge is expired or invalid")
	}
	payload := CommunityJoinProofPayload(challenge)
	return ed25519.Sign(i.privateKey, append([]byte(CommunityJoinDomain), payload...)), nil
}

// CommunityJoinChallengePayload returns the exact deterministic-CBOR v1 bytes signed by the community server.
func CommunityJoinChallengePayload(c CommunityJoinChallenge) []byte {
	value, _ := canonicalCBOR.Marshal([]any{uint64(1), c.CommunityServerID, c.CommunityID, c.UserID, c.RootPublicKey, c.HomeServerID, c.ChallengeID[:], c.Nonce[:], c.IssuedAt, c.ExpiresAt})
	return value
}

// CommunityJoinProofPayload returns the exact deterministic-CBOR v1 bytes signed by the user.
func CommunityJoinProofPayload(c CommunityJoinChallenge) []byte {
	value, _ := canonicalCBOR.Marshal([]any{uint64(1), c.CommunityServerID, c.CommunityID, c.UserID, c.HomeServerID, c.ChallengeID[:], c.Nonce[:], c.IssuedAt, c.ExpiresAt})
	return value
}

// VerifyCommunityJoin verifies a user proof against the exact issued challenge.
func VerifyCommunityJoin(publicKey []byte, challenge CommunityJoinChallenge, signature []byte) error {
	userID, err := UserID(publicKey)
	if err != nil || userID != challenge.UserID || !equalBytes(publicKey, challenge.RootPublicKey) {
		return errors.New("join proof user identity mismatch")
	}
	if len(signature) != ed25519.SignatureSize || !ed25519.Verify(publicKey, append([]byte(CommunityJoinDomain), CommunityJoinProofPayload(challenge)...), signature) {
		return errors.New("join proof signature is invalid")
	}
	return nil
}

// SignServerChallenge signs the canonical server-challenge payload using the
// server's existing Ed25519 root seed.
func SignServerChallenge(rootSeed []byte, challenge UserChallenge) (UserChallenge, error) {
	if len(rootSeed) != ed25519.SeedSize {
		return UserChallenge{}, errors.New("server root seed must be 32 bytes")
	}
	private := ed25519.NewKeyFromSeed(rootSeed)
	defer clear(private)
	public := append(ed25519.PublicKey(nil), private[ed25519.SeedSize:]...)
	serverID, err := serveridentity.ServerID(public)
	if err != nil || serverID != challenge.ServerID {
		return UserChallenge{}, errors.New("challenge server ID does not match server root key")
	}
	if err := validateChallengeFields(challenge); err != nil {
		return UserChallenge{}, err
	}
	payload, err := ServerChallengePayload(challenge)
	if err != nil {
		return UserChallenge{}, err
	}
	challenge.ServerRootPublicKey = public
	challenge.ServerSignature = ed25519.Sign(private, append([]byte(ServerChallengeDomain), payload...))
	return challenge, nil
}

// ServerChallengePayload encodes the exact v1 eight-element CBOR array.
func ServerChallengePayload(challenge UserChallenge) ([]byte, error) {
	if err := validateChallengeFields(challenge); err != nil {
		return nil, err
	}
	return canonicalCBOR.Marshal([]any{uint64(1), challenge.ServerID, challenge.UserID, challenge.Purpose,
		challenge.ChallengeID[:], challenge.Nonce[:], challenge.IssuedAt, challenge.ExpiresAt})
}

// VerifyServerChallenge checks server identity, purpose, target user, clock
// window and the Ed25519 signature before a client signs a proof.
func VerifyServerChallenge(challenge UserChallenge, expectedServerID, expectedUserID, expectedPurpose string, now time.Time) error {
	if err := validateChallengeFields(challenge); err != nil {
		return err
	}
	if challenge.ServerID != expectedServerID || challenge.UserID != expectedUserID || challenge.Purpose != expectedPurpose {
		return errors.New("challenge is for a different server, identity, or purpose")
	}
	derivedServerID, err := serveridentity.ServerID(challenge.ServerRootPublicKey)
	if err != nil || derivedServerID != challenge.ServerID {
		return errors.New("challenge server ID does not match server root key")
	}
	unixNow := now.UTC().Unix()
	if unixNow < 0 || challenge.IssuedAt > uint64(unixNow)+300 || challenge.ExpiresAt <= uint64(unixNow) {
		return errors.New("challenge is outside its valid time window")
	}
	payload, err := ServerChallengePayload(challenge)
	if err != nil {
		return err
	}
	if len(challenge.ServerSignature) != ed25519.SignatureSize || !ed25519.Verify(ed25519.PublicKey(challenge.ServerRootPublicKey), append([]byte(ServerChallengeDomain), payload...), challenge.ServerSignature) {
		return errors.New("invalid server challenge signature")
	}
	return nil
}

// RegistrationProofPayload returns the exact v1 twelve-element CBOR array.
func RegistrationProofPayload(challenge UserChallenge, intent RegistrationIntent) ([]byte, error) {
	if challenge.Purpose != "register" {
		return nil, errors.New("registration proof requires a register challenge")
	}
	if err := ValidateProfile(intent.Username, intent.DisplayName, intent.Bio); err != nil {
		return nil, err
	}
	userID, err := UserID(intent.RootPublicKey)
	if err != nil || userID != challenge.UserID {
		return nil, errors.New("registration public key does not match challenged user ID")
	}
	if intent.DisplayName != nil && !utf8.ValidString(*intent.DisplayName) || intent.Bio != nil && !utf8.ValidString(*intent.Bio) {
		return nil, errors.New("profile text must be valid UTF-8")
	}
	var displayName, bio, avatarDigest any
	if intent.DisplayName != nil {
		displayName = *intent.DisplayName
	}
	if intent.Bio != nil {
		bio = *intent.Bio
	}
	if intent.AvatarDigest != nil {
		avatarDigest = intent.AvatarDigest[:]
	}
	return canonicalCBOR.Marshal([]any{uint64(1), challenge.ServerID, "register", challenge.UserID,
		intent.Username, displayName, bio, avatarDigest, challenge.ChallengeID[:], challenge.Nonce[:], challenge.IssuedAt, challenge.ExpiresAt})
}

// LoginProofPayload returns the exact v1 eight-element CBOR array.
func LoginProofPayload(challenge UserChallenge) ([]byte, error) {
	if challenge.Purpose != "login" {
		return nil, errors.New("login proof requires a login challenge")
	}
	if err := validateChallengeFields(challenge); err != nil {
		return nil, err
	}
	return canonicalCBOR.Marshal([]any{uint64(1), challenge.ServerID, "login", challenge.UserID,
		challenge.ChallengeID[:], challenge.Nonce[:], challenge.IssuedAt, challenge.ExpiresAt})
}

// SignRegistration signs a profile-bound proof using this user's root key.
func (u *Identity) SignRegistration(challenge UserChallenge, intent RegistrationIntent, expectedServerID string, now time.Time) ([]byte, error) {
	if u == nil || len(u.privateKey) != ed25519.PrivateKeySize {
		return nil, errors.New("user identity has been destroyed")
	}
	if err := VerifyServerChallenge(challenge, expectedServerID, u.userID, "register", now); err != nil {
		return nil, err
	}
	if !equalBytes(intent.RootPublicKey, u.publicKey) {
		return nil, errors.New("registration intent public key does not match identity")
	}
	payload, err := RegistrationProofPayload(challenge, intent)
	if err != nil {
		return nil, err
	}
	return ed25519.Sign(u.privateKey, append([]byte(UserProofDomain), payload...)), nil
}

// SignLogin signs a fresh login challenge using this user's root key.
func (u *Identity) SignLogin(challenge UserChallenge, expectedServerID string, now time.Time) ([]byte, error) {
	if u == nil || len(u.privateKey) != ed25519.PrivateKeySize {
		return nil, errors.New("user identity has been destroyed")
	}
	if err := VerifyServerChallenge(challenge, expectedServerID, u.userID, "login", now); err != nil {
		return nil, err
	}
	payload, err := LoginProofPayload(challenge)
	if err != nil {
		return nil, err
	}
	return ed25519.Sign(u.privateKey, append([]byte(UserProofDomain), payload...)), nil
}

// VerifyRegistrationProof validates a registration signature against the
// precise intent retained by the server for this challenge.
func VerifyRegistrationProof(publicKey []byte, challenge UserChallenge, intent RegistrationIntent, signature []byte) error {
	if err := verifyUserKey(publicKey, challenge.UserID); err != nil {
		return err
	}
	payload, err := RegistrationProofPayload(challenge, intent)
	if err != nil {
		return err
	}
	if len(signature) != ed25519.SignatureSize || !ed25519.Verify(ed25519.PublicKey(publicKey), append([]byte(UserProofDomain), payload...), signature) {
		return errors.New("invalid registration proof")
	}
	return nil
}

// VerifyLoginProof validates a login signature against the challenged key.
func VerifyLoginProof(publicKey []byte, challenge UserChallenge, signature []byte) error {
	if err := verifyUserKey(publicKey, challenge.UserID); err != nil {
		return err
	}
	payload, err := LoginProofPayload(challenge)
	if err != nil {
		return err
	}
	if len(signature) != ed25519.SignatureSize || !ed25519.Verify(ed25519.PublicKey(publicKey), append([]byte(UserProofDomain), payload...), signature) {
		return errors.New("invalid login proof")
	}
	return nil
}

// ValidateProfile enforces v1 username, display-name and bio syntax and limits.
func ValidateProfile(username string, displayName, bio *string) error {
	if len(username) < 3 || len(username) > 32 {
		return errors.New("username must be 3 through 32 lowercase ASCII letters, digits, or underscores")
	}
	for _, r := range username {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_') {
			return errors.New("username must be 3 through 32 lowercase ASCII letters, digits, or underscores")
		}
	}
	if displayName != nil {
		if !utf8.ValidString(*displayName) || len(*displayName) < 1 || len(*displayName) > 128 || hasDisallowedControl(*displayName, false) {
			return errors.New("display name must be valid UTF-8, 1 through 128 bytes, and contain no control characters")
		}
	}
	if bio != nil {
		if !utf8.ValidString(*bio) || len(*bio) > 1024 || hasDisallowedControl(*bio, true) {
			return errors.New("bio must be valid UTF-8, at most 1,024 bytes, and contain only permitted controls")
		}
	}
	return nil
}

func hasDisallowedControl(value string, allowFormatting bool) bool {
	for _, r := range value {
		if unicode.IsControl(r) && !(allowFormatting && (r == '\n' || r == '\t')) {
			return true
		}
	}
	return false
}

func canonicalMnemonic(phrase string) bool {
	words := strings.Split(phrase, " ")
	if len(words) != 24 || strings.TrimSpace(phrase) != phrase {
		return false
	}
	for _, word := range words {
		if word == "" || strings.ToLower(word) != word {
			return false
		}
	}
	return true
}

func validateChallengeFields(challenge UserChallenge) error {
	if err := serveridentity.ValidateServerID(challenge.ServerID); err != nil {
		return errors.New("invalid challenge server ID")
	}
	if err := ValidateUserID(challenge.UserID); err != nil {
		return errors.New("invalid challenge user ID")
	}
	if challenge.Purpose != "register" && challenge.Purpose != "login" {
		return errors.New("invalid challenge purpose")
	}
	if challenge.IssuedAt > ^uint64(0)-uint64(challengeLifetime/time.Second) || challenge.ExpiresAt-challenge.IssuedAt != uint64(challengeLifetime/time.Second) {
		return errors.New("invalid challenge expiry")
	}
	return nil
}

func verifyUserKey(publicKey []byte, expectedID string) error {
	if len(publicKey) != ed25519.PublicKeySize {
		return errors.New("user public key must be 32 bytes")
	}
	userID, err := UserID(publicKey)
	if err != nil || userID != expectedID {
		return errors.New("user public key does not match challenged user ID")
	}
	return nil
}

func equalBytes(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	var diff byte
	for i := range a {
		diff |= a[i] ^ b[i]
	}
	return diff == 0
}
