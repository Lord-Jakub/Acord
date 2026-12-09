package clientapi

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	sqliteadapter "github.com/Lord-Jakub/Acord/internal/adapters/storage/sqlite"
	"github.com/Lord-Jakub/Acord/internal/community"
	"github.com/Lord-Jakub/Acord/internal/identity"
	"github.com/Lord-Jakub/Acord/internal/messaging"
	"github.com/Lord-Jakub/Acord/internal/useraccount"
	"github.com/Lord-Jakub/Acord/internal/useridentity"
)

func TestRegisterLoginSendEditDeleteMessage(t *testing.T) {
	ctx := context.Background()
	store, err := sqliteadapter.Open(ctx, filepath.Join(t.TempDir(), "private", "accounts.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.EnsureCommunity(ctx, "Test Community"); err != nil {
		t.Fatal(err)
	}
	serverSeed := bytes.Repeat([]byte{0x42}, ed25519.SeedSize)
	serverKey := ed25519.NewKeyFromSeed(serverSeed)
	serverID, err := identity.ServerID(serverKey[ed25519.SeedSize:])
	if err != nil {
		t.Fatal(err)
	}
	accounts, err := useraccount.NewService(store, serverSeed, true, useraccount.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer accounts.Close()
	communityService, err := community.NewService(store)
	if err != nil {
		t.Fatal(err)
	}
	authorizer, err := NewAuthorizer(store, communityService)
	if err != nil {
		t.Fatal(err)
	}
	messageService, err := messaging.NewService(store, authorizer, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	api, err := New(Options{Accounts: accounts, Communities: communityService, Messages: messageService,
		ServerID: serverID, ServerRootPublic: serverKey[ed25519.SeedSize:], RegistrationMode: "open",
		MessageMaxBytes: 1 << 20, AllowedOrigins: []string{"*"}})
	if err != nil {
		t.Fatal(err)
	}
	handler := api.Handler()
	user, _, err := useridentity.New()
	if err != nil {
		t.Fatal(err)
	}
	defer user.Destroy()
	display := "Example"
	bio := "Testing the client API"
	intent := useridentity.RegistrationIntent{RootPublicKey: user.PublicKey(), Username: "example_user", DisplayName: &display, Bio: &bio}
	registrationChallengeBody := map[string]any{"root_public_key": b64(intent.RootPublicKey), "username": intent.Username,
		"display_name": display, "bio": bio, "avatar_digest": nil}
	challengeResponse := doJSON(t, handler, http.MethodPost, "/api/v1/auth/registration-challenges", registrationChallengeBody, "")
	if challengeResponse.Code != http.StatusOK {
		t.Fatalf("registration challenge status=%d body=%s", challengeResponse.Code, challengeResponse.Body.String())
	}
	challenge := decodeChallenge(t, challengeResponse.Body.Bytes())
	if string(challenge.RootPublicKey) != string(intent.RootPublicKey) {
		t.Fatal("challenge did not return the user's root public key")
	}
	signature, err := user.SignRegistration(challenge, intent, serverID, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	registration := doJSON(t, handler, http.MethodPost, "/api/v1/auth/registrations", map[string]any{
		"challenge_id": b64(challenge.ChallengeID[:]), "signature": b64(signature), "avatar_bytes": nil,
	}, "")
	if registration.Code != http.StatusCreated {
		t.Fatalf("registration status=%d body=%s", registration.Code, registration.Body.String())
	}

	loginChallengeResponse := doJSON(t, handler, http.MethodPost, "/api/v1/auth/login-challenges", map[string]any{"root_public_key": b64(intent.RootPublicKey)}, "")
	if loginChallengeResponse.Code != http.StatusOK {
		t.Fatalf("login challenge status=%d body=%s", loginChallengeResponse.Code, loginChallengeResponse.Body.String())
	}
	loginChallenge := decodeChallenge(t, loginChallengeResponse.Body.Bytes())
	loginSignature, err := user.SignLogin(loginChallenge, serverID, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	login := doJSON(t, handler, http.MethodPost, "/api/v1/auth/sessions", map[string]any{
		"challenge_id": b64(loginChallenge.ChallengeID[:]), "signature": b64(loginSignature),
	}, "")
	if login.Code != http.StatusCreated {
		t.Fatalf("login status=%d body=%s", login.Code, login.Body.String())
	}
	var session struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(login.Body.Bytes(), &session); err != nil || session.Token == "" {
		t.Fatalf("session response: %s (%v)", login.Body.String(), err)
	}

	channels := doJSON(t, handler, http.MethodGet, "/api/v1/channels", nil, session.Token)
	var channelValues []community.Channel
	if err := json.Unmarshal(channels.Body.Bytes(), &channelValues); err != nil || len(channelValues) != 1 {
		t.Fatalf("channels response: %s (%v)", channels.Body.String(), err)
	}
	message := doJSONWithHeader(t, handler, http.MethodPost, "/api/v1/channels/"+channelValues[0].ID+"/messages",
		map[string]any{"body": "hello from the API"}, session.Token, "Idempotency-Key", "10000000-0000-4000-8000-000000000001")
	if message.Code != http.StatusCreated {
		t.Fatalf("create message status=%d body=%s", message.Code, message.Body.String())
	}
	var created messaging.Message
	if err := json.Unmarshal(message.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	edit := doJSON(t, handler, http.MethodPatch, "/api/v1/messages/"+created.ID, map[string]any{"expected_revision": 1, "body": "edited"}, session.Token)
	if edit.Code != http.StatusOK {
		t.Fatalf("edit status=%d body=%s", edit.Code, edit.Body.String())
	}
	deleted := doJSON(t, handler, http.MethodDelete, "/api/v1/messages/"+created.ID, nil, session.Token)
	if deleted.Code != http.StatusNoContent {
		t.Fatalf("delete status=%d body=%s", deleted.Code, deleted.Body.String())
	}
	history := doJSON(t, handler, http.MethodGet, "/api/v1/channels/"+channelValues[0].ID+"/messages", nil, session.Token)
	var page messaging.Page
	if err := json.Unmarshal(history.Body.Bytes(), &page); err != nil || len(page.Items) != 1 || page.Items[0].Body != nil || page.Items[0].DeletedAtMS == nil {
		t.Fatalf("history tombstone: %s (%v)", history.Body.String(), err)
	}
	logout := doJSON(t, handler, http.MethodDelete, "/api/v1/session", nil, session.Token)
	if logout.Code != http.StatusNoContent {
		t.Fatalf("logout status=%d", logout.Code)
	}
	unauthorized := doJSON(t, handler, http.MethodGet, "/api/v1/me", nil, session.Token)
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("revoked session status=%d", unauthorized.Code)
	}
}

func doJSON(t *testing.T, handler http.Handler, method, path string, body any, token string) *httptest.ResponseRecorder {
	t.Helper()
	return doJSONWithHeader(t, handler, method, path, body, token, "", "")
}

func doJSONWithHeader(t *testing.T, handler http.Handler, method, path string, body any, token, header, value string) *httptest.ResponseRecorder {
	t.Helper()
	var encoded []byte
	if body != nil {
		var err error
		encoded, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(encoded))
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if header != "" {
		req.Header.Set(header, value)
	}
	result := httptest.NewRecorder()
	handler.ServeHTTP(result, req)
	return result
}

func decodeChallenge(t *testing.T, data []byte) useridentity.UserChallenge {
	t.Helper()
	var value struct {
		ServerID            string `json:"server_id"`
		UserID              string `json:"user_id"`
		RootPublicKey       string `json:"root_public_key"`
		Purpose             string `json:"purpose"`
		ChallengeID         string `json:"challenge_id"`
		Nonce               string `json:"nonce"`
		IssuedAt            uint64 `json:"issued_at"`
		ExpiresAt           uint64 `json:"expires_at"`
		ServerRootPublicKey string `json:"server_root_public_key"`
		ServerSignature     string `json:"server_signature"`
	}
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatal(err)
	}
	decode := func(text string, size int) []byte {
		result, err := base64.RawURLEncoding.DecodeString(text)
		if err != nil || len(result) != size {
			t.Fatalf("invalid encoded challenge value: %v", err)
		}
		return result
	}
	challenge := useridentity.UserChallenge{ServerID: value.ServerID, UserID: value.UserID, Purpose: value.Purpose, IssuedAt: value.IssuedAt, ExpiresAt: value.ExpiresAt,
		RootPublicKey: decode(value.RootPublicKey, 32), ServerRootPublicKey: decode(value.ServerRootPublicKey, 32), ServerSignature: decode(value.ServerSignature, 64)}
	copy(challenge.ChallengeID[:], decode(value.ChallengeID, 16))
	copy(challenge.Nonce[:], decode(value.Nonce, 32))
	return challenge
}
