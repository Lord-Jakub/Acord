package clientapi

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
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
	sourceAvatar := testAvatarPNG(t)
	avatarDigest := sha256.Sum256(sourceAvatar)
	intent.AvatarDigest = &avatarDigest
	registrationChallengeBody := map[string]any{"root_public_key": b64(intent.RootPublicKey), "username": intent.Username,
		"display_name": display, "bio": bio, "avatar_digest": b64(avatarDigest[:])}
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
		"challenge_id": b64(challenge.ChallengeID[:]), "signature": b64(signature), "avatar_bytes": b64(sourceAvatar),
	}, "")
	if registration.Code != http.StatusCreated {
		t.Fatalf("registration status=%d body=%s", registration.Code, registration.Body.String())
	}
	var registeredProfile struct {
		AvatarRef *string `json:"avatar_ref"`
	}
	if err := json.Unmarshal(registration.Body.Bytes(), &registeredProfile); err != nil || registeredProfile.AvatarRef == nil {
		t.Fatalf("registration avatar profile: %s (%v)", registration.Body.String(), err)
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

	replacement := testAvatarPNG(t)
	preflight := doRaw(t, handler, http.MethodOptions, "/api/v1/me/avatar", nil, "", "", "Origin", "https://client.example")
	if preflight.Code != http.StatusNoContent || !strings.Contains(preflight.Header().Get("Access-Control-Allow-Methods"), "PUT") {
		t.Fatalf("avatar CORS preflight = %d, methods=%q", preflight.Code, preflight.Header().Get("Access-Control-Allow-Methods"))
	}
	if rejected := doRaw(t, handler, http.MethodPut, "/api/v1/me/avatar", replacement, "image/png", "", "", ""); rejected.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated avatar replacement status=%d", rejected.Code)
	}
	if rejected := doRaw(t, handler, http.MethodPut, "/api/v1/me/avatar", replacement, "image/gif", session.Token, "", ""); rejected.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("unsupported avatar MIME status=%d", rejected.Code)
	}
	put := doRaw(t, handler, http.MethodPut, "/api/v1/me/avatar", replacement, "image/png", session.Token, "", "")
	if put.Code != http.StatusOK {
		t.Fatalf("avatar replacement status=%d body=%s", put.Code, put.Body.String())
	}
	var replaced struct {
		AvatarRef string `json:"avatar_ref"`
		ETag      string `json:"etag"`
		MediaType string `json:"media_type"`
	}
	if err := json.Unmarshal(put.Body.Bytes(), &replaced); err != nil || replaced.AvatarRef == "" || replaced.MediaType != "image/png" || replaced.ETag == "" {
		t.Fatalf("avatar replacement response: %s (%v)", put.Body.String(), err)
	}
	if replaced.AvatarRef == *registeredProfile.AvatarRef {
		t.Fatal("avatar replacement reused the previous reference")
	}
	get := doRaw(t, handler, http.MethodGet, "/api/v1/avatars/"+replaced.AvatarRef, nil, "", "", "", "")
	if get.Code != http.StatusOK || get.Header().Get("ETag") != replaced.ETag || get.Header().Get("X-Content-Type-Options") != "nosniff" || get.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Fatalf("avatar retrieval headers/status: %d %#v", get.Code, get.Header())
	}
	conditional := doRaw(t, handler, http.MethodGet, "/api/v1/avatars/"+replaced.AvatarRef, nil, "", "", "If-None-Match", replaced.ETag)
	if conditional.Code != http.StatusNotModified {
		t.Fatalf("avatar conditional request status=%d", conditional.Code)
	}
	if deleted := doRaw(t, handler, http.MethodDelete, "/api/v1/me/avatar", nil, "", session.Token, "", ""); deleted.Code != http.StatusNoContent {
		t.Fatalf("avatar delete status=%d body=%s", deleted.Code, deleted.Body.String())
	}
	if missing := doRaw(t, handler, http.MethodGet, "/api/v1/avatars/"+replaced.AvatarRef, nil, "", "", "", ""); missing.Code != http.StatusNotFound {
		t.Fatalf("deleted avatar status=%d", missing.Code)
	}

	channels := doJSON(t, handler, http.MethodGet, "/api/v1/channels", nil, session.Token)
	var channelValues []community.Channel
	if err := json.Unmarshal(channels.Body.Bytes(), &channelValues); err != nil || len(channelValues) != 1 {
		t.Fatalf("channels response: %s (%v)", channels.Body.String(), err)
	}
	secondUser, _, err := useridentity.New()
	if err != nil {
		t.Fatal(err)
	}
	defer secondUser.Destroy()
	secondIntent := useridentity.RegistrationIntent{RootPublicKey: secondUser.PublicKey(), Username: "second_user"}
	secondChallengeResponse := doJSON(t, handler, http.MethodPost, "/api/v1/auth/registration-challenges", map[string]any{
		"root_public_key": b64(secondIntent.RootPublicKey), "username": secondIntent.Username, "display_name": nil, "bio": nil, "avatar_digest": nil,
	}, "")
	secondChallenge := decodeChallenge(t, secondChallengeResponse.Body.Bytes())
	secondProof, err := secondUser.SignRegistration(secondChallenge, secondIntent, serverID, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	secondRegistration := doJSON(t, handler, http.MethodPost, "/api/v1/auth/registrations", map[string]any{
		"challenge_id": b64(secondChallenge.ChallengeID[:]), "signature": b64(secondProof), "avatar_bytes": nil,
	}, "")
	if secondRegistration.Code != http.StatusCreated {
		t.Fatalf("second registration status=%d body=%s", secondRegistration.Code, secondRegistration.Body.String())
	}
	secondLoginChallengeResponse := doJSON(t, handler, http.MethodPost, "/api/v1/auth/login-challenges", map[string]any{"root_public_key": b64(secondIntent.RootPublicKey)}, "")
	secondLoginChallenge := decodeChallenge(t, secondLoginChallengeResponse.Body.Bytes())
	secondLoginProof, err := secondUser.SignLogin(secondLoginChallenge, serverID, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	secondLogin := doJSON(t, handler, http.MethodPost, "/api/v1/auth/sessions", map[string]any{
		"challenge_id": b64(secondLoginChallenge.ChallengeID[:]), "signature": b64(secondLoginProof),
	}, "")
	var secondSession struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(secondLogin.Body.Bytes(), &secondSession); err != nil || secondSession.Token == "" {
		t.Fatalf("second session: %s (%v)", secondLogin.Body.String(), err)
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
	secondMessage := doJSONWithHeader(t, handler, http.MethodPost, "/api/v1/channels/"+channelValues[0].ID+"/messages",
		map[string]any{"body": "message from the second user"}, secondSession.Token, "Idempotency-Key", "20000000-0000-4000-8000-000000000002")
	if secondMessage.Code != http.StatusCreated {
		t.Fatalf("second user send status=%d body=%s", secondMessage.Code, secondMessage.Body.String())
	}
	history := doJSON(t, handler, http.MethodGet, "/api/v1/channels/"+channelValues[0].ID+"/messages", nil, session.Token)
	var page messaging.Page
	if err := json.Unmarshal(history.Body.Bytes(), &page); err != nil || len(page.Items) != 2 || page.Items[0].Body != nil || page.Items[0].DeletedAtMS == nil || page.Items[1].AuthorUserID != secondUser.UserID() {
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

func doRaw(t *testing.T, handler http.Handler, method, path string, body []byte, contentType, token, header, value string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(method, path, bytes.NewReader(body))
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	if header != "" {
		request.Header.Set(header, value)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func testAvatarPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 1))
	img.Set(0, 0, color.RGBA{R: 220, A: 255})
	img.Set(1, 0, color.RGBA{B: 180, A: 255})
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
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
