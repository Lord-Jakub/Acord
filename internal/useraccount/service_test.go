package useraccount_test

import (
	"context"
	"crypto/ed25519"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/Lord-Jakub/Acord/internal/adapters/storage/sqlite"
	"github.com/Lord-Jakub/Acord/internal/useraccount"
	"github.com/Lord-Jakub/Acord/internal/useridentity"
)

func TestRegistrationLoginReplayAndRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "private", "accounts.sqlite")
	store, err := sqlite.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	rootSeed := testBytes(3, ed25519.SeedSize)
	now := time.Unix(1_700_000_000, 0).UTC()
	service, err := useraccount.NewService(store, rootSeed, true, useraccount.Options{Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()

	user, phrase, err := useridentity.New()
	if err != nil {
		t.Fatal(err)
	}
	defer user.Destroy()
	if phrase == "" {
		t.Fatal("identity generation returned no recovery phrase")
	}
	display := "Alice Example"
	bio := "A test profile"
	intent := useridentity.RegistrationIntent{RootPublicKey: user.PublicKey(), Username: "alice", DisplayName: &display, Bio: &bio}
	avatar := [32]byte{1}
	intent.AvatarDigest = &avatar
	avatarChallenge, err := service.BeginRegistration(ctx, intent)
	if err != nil {
		t.Fatalf("begin registration with avatar digest: %v", err)
	}
	avatarProof, err := user.SignRegistration(avatarChallenge, intent, avatarChallenge.ServerID, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.CompleteRegistrationWithAvatar(ctx, avatarChallenge.ChallengeID, avatarProof, []byte("different bytes")); !errors.Is(err, useraccount.ErrAvatarInvalid) {
		t.Fatalf("avatar digest mismatch error = %v", err)
	}
	intent.AvatarDigest = nil
	challenge, err := service.BeginRegistration(ctx, intent)
	if err != nil {
		t.Fatal(err)
	}
	if err := useridentity.VerifyServerChallenge(challenge, challenge.ServerID, user.UserID(), "register", now); err != nil {
		t.Fatal(err)
	}
	signature, err := user.SignRegistration(challenge, intent, challenge.ServerID, now)
	if err != nil {
		t.Fatal(err)
	}
	registered, err := service.CompleteRegistration(ctx, challenge.ChallengeID, signature)
	if err != nil {
		t.Fatal(err)
	}
	if registered.UserID != user.UserID() || registered.Username != "alice" || registered.HomeServerID != challenge.ServerID {
		t.Fatalf("registered account = %#v", registered)
	}
	if _, err := service.CompleteRegistration(ctx, challenge.ChallengeID, signature); !errors.Is(err, useraccount.ErrChallengeExpired) {
		t.Fatalf("replayed registration error = %v", err)
	}

	login, err := service.BeginLogin(ctx, user.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	loginSignature, err := user.SignLogin(login, login.ServerID, now)
	if err != nil {
		t.Fatal(err)
	}
	principal, err := service.CompleteLogin(ctx, login.ChallengeID, loginSignature)
	if err != nil || principal.UserID != user.UserID() {
		t.Fatalf("login principal = %#v, err=%v", principal, err)
	}
	profile, err := service.GetProfile(ctx, user.UserID())
	if err != nil || profile.Username != "alice" || profile.DisplayName == nil || *profile.DisplayName != display {
		t.Fatalf("profile = %#v, err=%v", profile, err)
	}
	if err := service.UpdateProfile(ctx, principal, useraccount.ProfilePatch{Bio: useraccount.NullableText{Present: true}}); err != nil {
		t.Fatal(err)
	}
	profile, err = service.GetProfile(ctx, user.UserID())
	if err != nil || profile.Bio != nil || profile.Username != "alice" {
		t.Fatalf("profile patch clear/omission semantics: %#v, err=%v", profile, err)
	}
	wrongHome := principal
	wrongHome.HomeServerID = "other"
	newUsername := "alice2"
	if err := service.UpdateProfile(ctx, wrongHome, useraccount.ProfilePatch{Username: &newUsername}); !errors.Is(err, useraccount.ErrAuthenticationFailed) {
		t.Fatalf("wrong-home profile update error = %v", err)
	}

	unknown, _, err := useridentity.New()
	if err != nil {
		t.Fatal(err)
	}
	defer unknown.Destroy()
	unknownChallenge, err := service.BeginLogin(ctx, unknown.PublicKey())
	if err != nil {
		t.Fatalf("unknown user challenge leaked account absence: %v", err)
	}
	unknownProof, err := unknown.SignLogin(unknownChallenge, unknownChallenge.ServerID, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.CompleteLogin(ctx, unknownChallenge.ChallengeID, unknownProof); !errors.Is(err, useraccount.ErrAuthenticationFailed) {
		t.Fatalf("unknown user login error = %v", err)
	}
	for i := 0; i < 5; i++ {
		if _, err := service.BeginLogin(ctx, user.PublicKey()); err != nil {
			t.Fatalf("login challenge %d: %v", i, err)
		}
	}
	if _, err := service.BeginLogin(ctx, user.PublicKey()); !errors.Is(err, useraccount.ErrResourceLimit) {
		t.Fatalf("per-user challenge limit error = %v", err)
	}

	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = sqlite.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	persisted, err := store.GetByUserID(ctx, user.UserID())
	if err != nil || persisted.Username != "alice" || string(persisted.RootPublicKey) != string(user.PublicKey()) {
		t.Fatalf("persisted user = %#v, err=%v", persisted, err)
	}
}

func TestRegistrationPolicyChallengeExpiryAndDisabledLogin(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "private", "accounts.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	rootSeed := testBytes(4, ed25519.SeedSize)
	now := time.Unix(1_700_000_000, 0).UTC()
	closed, err := useraccount.NewService(store, rootSeed, false, useraccount.Options{Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	defer closed.Close()
	user, _, err := useridentity.New()
	if err != nil {
		t.Fatal(err)
	}
	defer user.Destroy()
	intent := useridentity.RegistrationIntent{RootPublicKey: user.PublicKey(), Username: "alice"}
	if _, err := closed.BeginRegistration(ctx, intent); !errors.Is(err, useraccount.ErrRegistrationClosed) {
		t.Fatalf("closed registration error = %v", err)
	}

	open, err := useraccount.NewService(store, rootSeed, true, useraccount.Options{Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	defer open.Close()
	challenge, err := open.BeginRegistration(ctx, intent)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := open.CompleteRegistration(ctx, challenge.ChallengeID, make([]byte, ed25519.SignatureSize)); !errors.Is(err, useraccount.ErrProofInvalid) {
		t.Fatalf("invalid registration proof error = %v", err)
	}
	if _, err := open.CompleteRegistration(ctx, challenge.ChallengeID, make([]byte, ed25519.SignatureSize)); !errors.Is(err, useraccount.ErrChallengeExpired) {
		t.Fatalf("invalid proof did not consume challenge: %v", err)
	}
	challenge, err = open.BeginRegistration(ctx, intent)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(120 * time.Second)
	if _, err := open.CompleteRegistration(ctx, challenge.ChallengeID, make([]byte, ed25519.SignatureSize)); !errors.Is(err, useraccount.ErrChallengeExpired) {
		t.Fatalf("expired registration error = %v", err)
	}
	now = time.Unix(1_700_000_000, 0).UTC()
	challenge, err = open.BeginRegistration(ctx, intent)
	if err != nil {
		t.Fatal(err)
	}
	proof, err := user.SignRegistration(challenge, intent, challenge.ServerID, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := open.CompleteRegistration(ctx, challenge.ChallengeID, proof); err != nil {
		t.Fatal(err)
	}
	if err := store.SetStatus(ctx, user.UserID(), useraccount.Disabled); err != nil {
		t.Fatal(err)
	}
	principal := useraccount.Principal{UserID: user.UserID(), HomeServerID: challenge.ServerID}
	newName := "alice2"
	if err := open.UpdateProfile(ctx, principal, useraccount.ProfilePatch{Username: &newName}); !errors.Is(err, useraccount.ErrAuthenticationFailed) {
		t.Fatalf("disabled profile update error = %v", err)
	}
	login, err := open.BeginLogin(ctx, user.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	proof, err = user.SignLogin(login, login.ServerID, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := open.CompleteLogin(ctx, login.ChallengeID, proof); !errors.Is(err, useraccount.ErrAuthenticationFailed) {
		t.Fatalf("disabled login error = %v", err)
	}
}

func testBytes(value byte, size int) []byte {
	data := make([]byte, size)
	for i := range data {
		data[i] = value
	}
	return data
}
