package useridentity

import (
	"bytes"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	serveridentity "github.com/Lord-Jakub/Acord/internal/identity"
	"github.com/tyler-smith/go-bip39"
)

func TestCommunityJoinChallengeProofBindsServerCommunityAndIdentity(t *testing.T) {
	user, _, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer user.Destroy()
	rootSeed := bytes.Repeat([]byte{77}, 32)
	root := ed25519.NewKeyFromSeed(rootSeed)
	communityServerID, _ := serveridentity.ServerID(root[32:])
	homeSeed := bytes.Repeat([]byte{78}, 32)
	homeRoot := ed25519.NewKeyFromSeed(homeSeed)
	homeID, _ := serveridentity.ServerID(homeRoot[32:])
	challenge := CommunityJoinChallenge{CommunityServerID: communityServerID, CommunityID: "community-test", UserID: user.UserID(), HomeServerID: homeID,
		RootPublicKey: user.PublicKey(), CommunityServerRootPublicKey: root[32:], IssuedAt: uint64(time.Now().Unix()), ExpiresAt: uint64(time.Now().Unix()) + 120}
	challenge.ChallengeID[0] = 1
	challenge.Nonce[0] = 2
	challenge.ServerSignature = ed25519.Sign(root, append([]byte(CommunityJoinChallengeDomain), CommunityJoinChallengePayload(challenge)...))
	signature, err := user.SignCommunityJoin(challenge, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyCommunityJoin(user.PublicKey(), challenge, signature); err != nil {
		t.Fatal(err)
	}
	challenge.CommunityID = "other-community"
	if err := VerifyCommunityJoin(user.PublicKey(), challenge, signature); err == nil {
		t.Fatal("proof verified for a different community")
	}
}

func TestIdentityAndProofVectors(t *testing.T) {
	data, err := os.ReadFile("../../docs/protocols/test-vectors/user-identity-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Identity struct {
			Mnemonic     string `json:"mnemonic"`
			BIP39SeedHex string `json:"bip39_seed_hex"`
			SeedHex      string `json:"ed25519_seed_hex"`
			PublicKeyHex string `json:"root_public_key_hex"`
			UserID       string `json:"user_id"`
		} `json:"identity"`
		Server struct {
			RootPublicKeyHex string `json:"root_public_key_hex"`
			ServerID         string `json:"server_id"`
		} `json:"server"`
		Challenge struct {
			IDHex       string `json:"challenge_id_hex"`
			NonceHex    string `json:"nonce_hex"`
			IssuedAt    uint64 `json:"issued_at"`
			ExpiresAt   uint64 `json:"expires_at"`
			Now         int64  `json:"reference_now"`
			RegisterHex string `json:"registration_server_payload_cbor_hex"`
			RegisterSig string `json:"registration_server_signature_hex"`
			LoginHex    string `json:"login_server_payload_cbor_hex"`
			LoginSig    string `json:"login_server_signature_hex"`
		} `json:"challenge"`
		Registration struct {
			Username    string  `json:"username"`
			DisplayName *string `json:"display_name"`
			Bio         *string `json:"bio"`
			PayloadHex  string  `json:"payload_cbor_hex"`
			Signature   string  `json:"signature_hex"`
		} `json:"registration_proof"`
		Login struct {
			PayloadHex string `json:"payload_cbor_hex"`
			Signature  string `json:"signature_hex"`
		} `json:"login_proof"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	bip39Seed := bip39.NewSeed(fixture.Identity.Mnemonic, "")
	if hex.EncodeToString(bip39Seed) != fixture.Identity.BIP39SeedHex {
		t.Fatal("BIP-39 seed vector mismatch")
	}
	clear(bip39Seed)
	derivedSeed, err := deriveSeed(fixture.Identity.Mnemonic)
	if err != nil {
		t.Fatal(err)
	}
	if hex.EncodeToString(derivedSeed) != fixture.Identity.SeedHex {
		t.Fatal("HKDF Ed25519 seed vector mismatch")
	}
	clear(derivedSeed)
	user, err := Restore(fixture.Identity.Mnemonic)
	if err != nil {
		t.Fatal(err)
	}
	defer user.Destroy()
	if got := hex.EncodeToString(user.PublicKey()); got != fixture.Identity.PublicKeyHex {
		t.Fatalf("public key = %s", got)
	}
	if user.UserID() != fixture.Identity.UserID {
		t.Fatalf("user ID = %s", user.UserID())
	}
	publicServer, err := hex.DecodeString(fixture.Server.RootPublicKeyHex)
	if err != nil {
		t.Fatal(err)
	}
	challengeID, _ := hex.DecodeString(fixture.Challenge.IDHex)
	nonce, _ := hex.DecodeString(fixture.Challenge.NonceHex)
	register := UserChallenge{ServerID: fixture.Server.ServerID, UserID: user.UserID(), Purpose: "register",
		IssuedAt: fixture.Challenge.IssuedAt, ExpiresAt: fixture.Challenge.ExpiresAt,
		ServerRootPublicKey: publicServer}
	copy(register.ChallengeID[:], challengeID)
	copy(register.Nonce[:], nonce)
	register.ServerSignature, _ = hex.DecodeString(fixture.Challenge.RegisterSig)
	registerPayload, err := ServerChallengePayload(register)
	if err != nil || hex.EncodeToString(registerPayload) != fixture.Challenge.RegisterHex {
		t.Fatalf("registration challenge payload mismatch: %v", err)
	}
	if err := VerifyServerChallenge(register, fixture.Server.ServerID, user.UserID(), "register", time.Unix(fixture.Challenge.Now, 0)); err != nil {
		t.Fatal(err)
	}
	intent := RegistrationIntent{RootPublicKey: user.PublicKey(), Username: fixture.Registration.Username,
		DisplayName: fixture.Registration.DisplayName, Bio: fixture.Registration.Bio}
	registrationPayload, err := RegistrationProofPayload(register, intent)
	if err != nil || hex.EncodeToString(registrationPayload) != fixture.Registration.PayloadHex {
		t.Fatalf("registration proof payload mismatch: %v", err)
	}
	referenceNow := time.Unix(fixture.Challenge.Now, 0)
	registrationSignature, err := user.SignRegistration(register, intent, fixture.Server.ServerID, referenceNow)
	if err != nil || hex.EncodeToString(registrationSignature) != fixture.Registration.Signature {
		t.Fatalf("registration signature mismatch: %v", err)
	}
	if err := VerifyRegistrationProof(user.PublicKey(), register, intent, registrationSignature); err != nil {
		t.Fatal(err)
	}
	modified := intent
	modified.Username = "mallory"
	if err := VerifyRegistrationProof(user.PublicKey(), register, modified, registrationSignature); err == nil {
		t.Fatal("accepted proof for modified registration intent")
	}
	register.ServerSignature[0] ^= 1
	if err := VerifyServerChallenge(register, fixture.Server.ServerID, user.UserID(), "register", time.Unix(fixture.Challenge.Now, 0)); err == nil {
		t.Fatal("accepted invalid server challenge signature")
	}

	login := register
	login.Purpose = "login"
	login.ServerSignature, _ = hex.DecodeString(fixture.Challenge.LoginSig)
	loginPayload, err := ServerChallengePayload(login)
	if err != nil || hex.EncodeToString(loginPayload) != fixture.Challenge.LoginHex {
		t.Fatalf("login challenge payload mismatch: %v", err)
	}
	loginProof, err := LoginProofPayload(login)
	if err != nil || hex.EncodeToString(loginProof) != fixture.Login.PayloadHex {
		t.Fatalf("login proof payload mismatch: %v", err)
	}
	loginSignature, err := user.SignLogin(login, fixture.Server.ServerID, referenceNow)
	if err != nil || hex.EncodeToString(loginSignature) != fixture.Login.Signature {
		t.Fatalf("login signature mismatch: %v", err)
	}
	if err := VerifyLoginProof(user.PublicKey(), login, loginSignature); err != nil {
		t.Fatal(err)
	}
}

func TestNewAndRestoreRoundTripAndDestroy(t *testing.T) {
	created, phrase, err := New()
	if err != nil {
		t.Fatal(err)
	}
	restored, err := Restore(phrase)
	if err != nil {
		t.Fatal(err)
	}
	if created.UserID() != restored.UserID() || string(created.PublicKey()) != string(restored.PublicKey()) {
		t.Fatal("recovery phrase did not restore the same identity")
	}
	created.Destroy()
	if _, err := created.SignLogin(UserChallenge{Purpose: "login", UserID: restored.UserID()}, "", time.Now()); err == nil {
		t.Fatal("destroyed identity still signed")
	}
	restored.Destroy()
}

func TestIdentityAndProfileValidation(t *testing.T) {
	if _, err := UserID(make([]byte, ed25519.PublicKeySize-1)); err == nil {
		t.Fatal("accepted short public key")
	}
	if err := ValidateUserID("ACORD:USR1:" + strings.Repeat("a", 52)); err == nil {
		t.Fatal("accepted noncanonical user ID")
	}
	for _, username := range []string{"ab", "Alice", "has-dash", strings.Repeat("a", 33)} {
		if err := ValidateProfile(username, nil, nil); err == nil {
			t.Errorf("accepted username %q", username)
		}
	}
	badName := "line\nbreak"
	if err := ValidateProfile("alice", &badName, nil); err == nil {
		t.Fatal("accepted control character in display name")
	}
	badBio := "line\rbreak"
	if err := ValidateProfile("alice", nil, &badBio); err == nil {
		t.Fatal("accepted disallowed bio control character")
	}
	goodBio := strings.Repeat("x", 1024) + "\n\t"
	if err := ValidateProfile("alice", nil, &goodBio); err == nil {
		t.Fatal("accepted oversized bio")
	}
	goodBio = strings.Repeat("x", 1022) + "\n\t"
	if err := ValidateProfile("alice", nil, &goodBio); err != nil {
		t.Fatalf("rejected valid bio boundary: %v", err)
	}
}
