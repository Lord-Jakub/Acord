package federation

import (
	"crypto/ed25519"
	"crypto/sha256"
	"testing"
	"time"

	"github.com/Lord-Jakub/Acord/internal/identity"
	"github.com/Lord-Jakub/Acord/internal/useridentity"
)

func TestHomeProfileRoundTripAndRejectReplayOrTampering(t *testing.T) {
	homeSeed := make([]byte, 32)
	for i := range homeSeed {
		homeSeed[i] = byte(i + 1)
	}
	userSeed := make([]byte, 32)
	for i := range userSeed {
		userSeed[i] = byte(200 - i)
	}
	homeKey := ed25519.NewKeyFromSeed(homeSeed)
	homeID, _ := identity.ServerID(homeKey[32:])
	userKey := ed25519.NewKeyFromSeed(userSeed)
	userID, _ := useridentity.UserID(userKey[32:])
	name, bio := "alice", "hello"
	now := time.Unix(1_700_000_000, 0)
	p := HomeProfile{HomeServerID: homeID, UserID: userID, UserRootPublicKey: userKey[32:], Username: name,
		DisplayName: &name, Bio: &bio, RegisteredAtMS: 1_699_999_000_000, ProfileUpdatedAtMS: 1_699_999_500_000,
		Nonce: make([]byte, 32), IssuedAt: 1_700_000_000, ExpiresAt: 1_700_000_120}
	payload, sig, err := SignHomeProfile(p, homeSeed)
	if err != nil {
		t.Fatal(err)
	}
	got, err := VerifyHomeProfile(payload, sig, nil, homeID, homeKey[32:], p.Nonce, now)
	if err != nil {
		t.Fatal(err)
	}
	if got.UserID != userID || *got.DisplayName != name {
		t.Fatalf("unexpected verified profile: %+v", got)
	}
	wrongNonce := append([]byte(nil), p.Nonce...)
	wrongNonce[0] = 1
	if _, err := VerifyHomeProfile(payload, sig, nil, homeID, homeKey[32:], wrongNonce, now); err == nil {
		t.Fatal("accepted replayed nonce")
	}
	if _, err := VerifyHomeProfile(payload, sig, nil, "wrong", homeKey[32:], p.Nonce, now); err == nil {
		t.Fatal("accepted wrong server identity")
	}
	bad := append([]byte(nil), payload...)
	bad[len(bad)-1] ^= 1
	if _, err := VerifyHomeProfile(bad, sig, nil, homeID, homeKey[32:], p.Nonce, now); err == nil {
		t.Fatal("accepted modified payload")
	}
}

func TestHomeProfileAvatarDigestIsChecked(t *testing.T) {
	seed := make([]byte, 32)
	seed[0] = 7
	homeKey := ed25519.NewKeyFromSeed(seed)
	homeID, _ := identity.ServerID(homeKey[32:])
	userSeed := make([]byte, 32)
	userSeed[0] = 8
	userKey := ed25519.NewKeyFromSeed(userSeed)
	userID, _ := useridentity.UserID(userKey[32:])
	ref, media := "avatar", "image/png"
	avatar := []byte{1, 2, 3}
	digest := sha256.Sum256(avatar)
	p := HomeProfile{HomeServerID: homeID, UserID: userID, UserRootPublicKey: userKey[32:], Username: "alice",
		RegisteredAtMS: 1, ProfileUpdatedAtMS: 1, AvatarRef: &ref, AvatarMediaType: &media, AvatarSHA256: digest[:], Avatar: avatar,
		Nonce: make([]byte, 32), IssuedAt: 1, ExpiresAt: 2}
	payload, sig, err := SignHomeProfile(p, seed)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyHomeProfile(payload, sig, []byte{3, 2, 1}, homeID, homeKey[32:], p.Nonce, time.Unix(1, 0)); err == nil {
		t.Fatal("accepted avatar with wrong digest")
	}
}
