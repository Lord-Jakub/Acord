package federation

import (
	"crypto/ed25519"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"github.com/Lord-Jakub/Acord/internal/identity"
	"github.com/Lord-Jakub/Acord/internal/useridentity"
)

const homeProfileDomain = "Acord HomeProfile v1\x00"

// HomeProfile is the public, short-lived profile projection attested by a
// user's home server. Avatar is normalized image data, never executable data.
type HomeProfile struct {
	HomeServerID, UserID, Username                          string
	HomeRootPublicKey, UserRootPublicKey                    []byte
	DisplayName, Bio, AvatarRef, AvatarMediaType            *string
	RegisteredAtMS, ProfileUpdatedAtMS, IssuedAt, ExpiresAt uint64
	AvatarSHA256, Nonce                                     []byte
	Avatar                                                  []byte
}

// SignHomeProfile encodes and signs the exact deterministic-CBOR v1 payload.
func SignHomeProfile(profile HomeProfile, rootSeed []byte) ([]byte, []byte, error) {
	if len(rootSeed) != ed25519.SeedSize {
		return nil, nil, errors.New("home root seed must be 32 bytes")
	}
	key := ed25519.NewKeyFromSeed(rootSeed)
	defer clear(key)
	profile.HomeRootPublicKey = append([]byte(nil), key[ed25519.SeedSize:]...)
	id, err := identity.ServerID(profile.HomeRootPublicKey)
	if err != nil || id != profile.HomeServerID {
		return nil, nil, errors.New("home profile root key does not match server ID")
	}
	if err := validateHomeProfile(profile, uint64(time.Now().Unix()), false); err != nil {
		return nil, nil, err
	}
	payload, err := encoder.Marshal(homeProfileValues(profile))
	if err != nil {
		return nil, nil, fmt.Errorf("encode home profile: %w", err)
	}
	signature := ed25519.Sign(key, append([]byte(homeProfileDomain), payload...))
	return payload, signature, nil
}

// VerifyHomeProfile validates the attestation, request nonce, time window and
// avatar digest before returning any profile fields to callers.
func VerifyHomeProfile(payload, signature, avatar []byte, expectedServerID string, expectedRootKey, nonce []byte, now time.Time) (HomeProfile, error) {
	var zero HomeProfile
	if len(payload) == 0 || len(payload) > 16<<10 || len(signature) != ed25519.SignatureSize {
		return zero, errors.New("home profile payload or signature size is invalid")
	}
	values, err := decodeCanonical(payload)
	if err != nil || len(values) != 17 {
		return zero, errors.New("home profile payload is not the exact v1 array")
	}
	p, err := homeProfileFromValues(values, avatar)
	if err != nil {
		return zero, err
	}
	if err := validateHomeProfile(p, uint64(now.UTC().Unix()), true); err != nil {
		return zero, err
	}
	if p.HomeServerID != expectedServerID || !equalBytes(p.HomeRootPublicKey, expectedRootKey) || !equalBytes(p.Nonce, nonce) {
		return zero, errors.New("home profile identity or nonce mismatch")
	}
	if !ed25519.Verify(ed25519.PublicKey(p.HomeRootPublicKey), append([]byte(homeProfileDomain), payload...), signature) {
		return zero, errors.New("home profile signature is invalid")
	}
	return p, nil
}

func homeProfileValues(p HomeProfile) []any {
	return []any{uint64(1), p.HomeServerID, p.HomeRootPublicKey, p.UserID, p.UserRootPublicKey, p.Username,
		p.DisplayName, p.Bio, p.RegisteredAtMS, p.ProfileUpdatedAtMS, "active", p.AvatarRef,
		p.AvatarMediaType, nullableBytes(p.AvatarSHA256), p.Nonce, p.IssuedAt, p.ExpiresAt}
}

func homeProfileFromValues(v []any, avatar []byte) (HomeProfile, error) {
	var p HomeProfile
	text := func(i int) (string, bool) { x, ok := v[i].(string); return x, ok }
	bytesAt := func(i int) ([]byte, bool) { x, ok := v[i].([]byte); return x, ok }
	optionalText := func(i int) (*string, bool) {
		if v[i] == nil {
			return nil, true
		}
		x, ok := v[i].(string)
		return &x, ok
	}
	version, ok := v[0].(uint64)
	if !ok || version != 1 {
		return p, errors.New("home profile version is invalid")
	}
	if p.HomeServerID, ok = text(1); !ok {
		return p, errors.New("home server ID has invalid type")
	}
	if p.HomeRootPublicKey, ok = bytesAt(2); !ok {
		return p, errors.New("home root key has invalid type")
	}
	if p.UserID, ok = text(3); !ok {
		return p, errors.New("user ID has invalid type")
	}
	if p.UserRootPublicKey, ok = bytesAt(4); !ok {
		return p, errors.New("user root key has invalid type")
	}
	if p.Username, ok = text(5); !ok {
		return p, errors.New("username has invalid type")
	}
	if p.DisplayName, ok = optionalText(6); !ok {
		return p, errors.New("display name has invalid type")
	}
	if p.Bio, ok = optionalText(7); !ok {
		return p, errors.New("bio has invalid type")
	}
	if p.RegisteredAtMS, ok = v[8].(uint64); !ok {
		return p, errors.New("registration time has invalid type")
	}
	if p.ProfileUpdatedAtMS, ok = v[9].(uint64); !ok {
		return p, errors.New("profile time has invalid type")
	}
	status, ok := text(10)
	if !ok || status != "active" {
		return p, errors.New("home account is not active")
	}
	if p.AvatarRef, ok = optionalText(11); !ok {
		return p, errors.New("avatar reference has invalid type")
	}
	if p.AvatarMediaType, ok = optionalText(12); !ok {
		return p, errors.New("avatar media type has invalid type")
	}
	if v[13] != nil {
		if p.AvatarSHA256, ok = bytesAt(13); !ok {
			return p, errors.New("avatar digest has invalid type")
		}
	}
	if p.Nonce, ok = bytesAt(14); !ok {
		return p, errors.New("profile nonce has invalid type")
	}
	if p.IssuedAt, ok = v[15].(uint64); !ok {
		return p, errors.New("issued time has invalid type")
	}
	if p.ExpiresAt, ok = v[16].(uint64); !ok {
		return p, errors.New("expiry has invalid type")
	}
	p.Avatar = append([]byte(nil), avatar...)
	return p, nil
}

func validateHomeProfile(p HomeProfile, now uint64, verify bool) error {
	if len(p.HomeRootPublicKey) != ed25519.PublicKeySize || len(p.UserRootPublicKey) != ed25519.PublicKeySize || len(p.Nonce) != 32 {
		return errors.New("home profile keys or nonce have invalid length")
	}
	serverID, err := identity.ServerID(p.HomeRootPublicKey)
	if err != nil || serverID != p.HomeServerID {
		return errors.New("home profile server identity is invalid")
	}
	userID, err := useridentity.UserID(p.UserRootPublicKey)
	if err != nil || userID != p.UserID {
		return errors.New("home profile user identity is invalid")
	}
	if err := useridentity.ValidateUserID(p.UserID); err != nil {
		return err
	}
	if err := useridentity.ValidateProfile(p.Username, p.DisplayName, p.Bio); err != nil {
		return fmt.Errorf("home profile fields are invalid: %w", err)
	}
	if p.RegisteredAtMS == 0 || p.ProfileUpdatedAtMS < p.RegisteredAtMS {
		return errors.New("home profile fields are invalid")
	}
	if p.ExpiresAt <= p.IssuedAt || p.ExpiresAt-p.IssuedAt > 120 {
		return errors.New("home profile validity interval is invalid")
	}
	if verify && (now+300 < p.IssuedAt || now >= p.ExpiresAt || p.IssuedAt > now+300) {
		return errors.New("home profile is expired or from the future")
	}
	if p.AvatarRef == nil {
		if p.AvatarMediaType != nil || p.AvatarSHA256 != nil || len(p.Avatar) != 0 {
			return errors.New("avatar fields must all be absent")
		}
	} else {
		if p.AvatarMediaType == nil || (*p.AvatarMediaType != "image/png" && *p.AvatarMediaType != "image/jpeg") || len(p.AvatarSHA256) != sha256.Size || len(p.Avatar) == 0 || len(p.Avatar) > 1<<20 {
			return errors.New("avatar fields are invalid")
		}
		digest := sha256.Sum256(p.Avatar)
		if !equalBytes(digest[:], p.AvatarSHA256) {
			return errors.New("avatar digest mismatch")
		}
	}
	return nil
}

func nullableBytes(value []byte) any {
	if value == nil {
		return nil
	}
	return value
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
