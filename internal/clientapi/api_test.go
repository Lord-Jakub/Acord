package clientapi

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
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
	"github.com/Lord-Jakub/Acord/internal/serverdescriptor"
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
	publicUserAvatar := doRaw(t, handler, http.MethodGet, "/api/v1/users/"+user.UserID()+"/avatar", nil, "", "", "", "")
	if publicUserAvatar.Code != http.StatusOK || !bytes.Equal(publicUserAvatar.Body.Bytes(), sourceAvatar) {
		t.Fatalf("public local user avatar status=%d body length=%d", publicUserAvatar.Code, publicUserAvatar.Body.Len())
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

func TestFederatedJoinCreatesScopedSessionAndAllowsCommunityMessaging(t *testing.T) {
	ctx := context.Background()
	store, err := sqliteadapter.Open(ctx, filepath.Join(t.TempDir(), "private", "federated.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.EnsureCommunity(ctx, "Remote Community"); err != nil {
		t.Fatal(err)
	}
	serverSeed := bytes.Repeat([]byte{0x61}, 32)
	serverKey := ed25519.NewKeyFromSeed(serverSeed)
	serverID, _ := identity.ServerID(serverKey[32:])
	accounts, err := useraccount.NewService(store, serverSeed, true, useraccount.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer accounts.Close()
	communities, _ := community.NewService(store)
	authorizer, _ := NewAuthorizer(store, communities)
	messages, _ := messaging.NewService(store, authorizer, 1<<20)
	homeSeed := bytes.Repeat([]byte{0x62}, 32)
	homeKey := ed25519.NewKeyFromSeed(homeSeed)
	homeID, _ := identity.ServerID(homeKey[32:])
	homeDescriptor, err := serverdescriptor.Create(homeSeed, 1, uint64(time.Now().Unix()), uint64(time.Now().Unix())+3600, []string{"/ip4/127.0.0.1/tcp/4100/p2p/12D3KooWK99VoVxNE7XzyBwXEzW7xhK7Gpv85r9F3V3fyKSUKPH5"}, []string{"acord/federation/1"})
	if err != nil {
		t.Fatal(err)
	}
	remote, _, err := useridentity.New()
	if err != nil {
		t.Fatal(err)
	}
	defer remote.Destroy()
	remoteImage := testAvatarPNG(t)
	remoteDigest := sha256.Sum256(remoteImage)
	remoteAvatarRef, remoteMediaType := "66666666-6666-4666-8666-666666666666", "image/png"
	api, err := New(Options{Accounts: accounts, Communities: communities, Messages: messages, ServerID: serverID, ServerRootPublic: serverKey[32:], RegistrationMode: "open", MessageMaxBytes: 1 << 20,
		RemoteMembers: store, FederatedMembership: "open", CommitHomeDescriptor: func([]byte, []byte, uint64) error { return nil },
		SignCommunityChallenge: func(payload []byte) []byte { return ed25519.Sign(serverKey, payload) },
		CurrentDescriptor:      func() ([]byte, []byte) { return []byte{1}, make([]byte, 64) },
		FetchHomeProfile: func(_ context.Context, d serverdescriptor.Descriptor, userID string, nonce []byte) (useraccount.RemoteProfile, error) {
			if d.ServerID != homeID || userID != remote.UserID() || len(nonce) != 32 {
				return useraccount.RemoteProfile{}, errors.New("lookup mismatch")
			}
			return useraccount.RemoteProfile{UserID: userID, HomeServerID: homeID, Username: "federated_user", HomeRootPublicKey: homeKey[32:], UserRootPublicKey: remote.PublicKey(), AvatarRef: &remoteAvatarRef, AvatarMediaType: &remoteMediaType, AvatarSHA256: remoteDigest[:], AvatarBytes: remoteImage, RegisteredAtMS: 1, ProfileUpdatedAtMS: 1}, nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	handler := api.Handler()
	communityView, err := communities.Public(ctx)
	if err != nil {
		t.Fatal(err)
	}
	challengeResponse := doJSON(t, handler, http.MethodPost, "/api/v2/communities/"+communityView.ID+"/join-challenges", map[string]any{"root_public_key": b64(remote.PublicKey()), "home_server_descriptor": map[string]any{"payload_cbor": b64(homeDescriptor.Payload), "signature": b64(homeDescriptor.Signature)}}, "")
	if challengeResponse.Code != 200 {
		t.Fatalf("challenge status=%d body=%s", challengeResponse.Code, challengeResponse.Body.String())
	}
	failedChallenge := doJSON(t, handler, http.MethodPost, "/api/v2/communities/"+communityView.ID+"/join-challenges", map[string]any{"root_public_key": b64(remote.PublicKey()), "home_server_descriptor": map[string]any{"payload_cbor": b64(homeDescriptor.Payload), "signature": b64(homeDescriptor.Signature)}}, "")
	if failedChallenge.Code != http.StatusOK {
		t.Fatalf("second challenge status=%d body=%s", failedChallenge.Code, failedChallenge.Body.String())
	}
	var failedChallengeBody struct {
		ChallengeID string `json:"challenge_id"`
	}
	if err := json.Unmarshal(failedChallenge.Body.Bytes(), &failedChallengeBody); err != nil {
		t.Fatal(err)
	}
	failedJoin := doJSON(t, handler, http.MethodPost, "/api/v2/communities/"+communityView.ID+"/memberships", map[string]any{"challenge_id": failedChallengeBody.ChallengeID, "signature": b64(make([]byte, ed25519.SignatureSize))}, "")
	if failedJoin.Code != http.StatusBadRequest {
		t.Fatalf("invalid join proof status=%d body=%s", failedJoin.Code, failedJoin.Body.String())
	}
	replayJoin := doJSON(t, handler, http.MethodPost, "/api/v2/communities/"+communityView.ID+"/memberships", map[string]any{"challenge_id": failedChallengeBody.ChallengeID, "signature": b64(make([]byte, ed25519.SignatureSize))}, "")
	if replayJoin.Code != http.StatusConflict {
		t.Fatalf("replayed failed challenge status=%d body=%s", replayJoin.Code, replayJoin.Body.String())
	}
	var payload struct {
		CommunityServerID                                              string `json:"community_server_id"`
		CommunityID                                                    string `json:"community_id"`
		UserID                                                         string `json:"user_id"`
		HomeServerID                                                   string `json:"home_server_id"`
		RootPublicKey, ServerRoot, ChallengeID, Nonce, ServerSignature string
		IssuedAt, ExpiresAt                                            uint64
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(challengeResponse.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	decodeField := func(name string) string { var v string; _ = json.Unmarshal(raw[name], &v); return v }
	decodeNumber := func(name string) uint64 { var v uint64; _ = json.Unmarshal(raw[name], &v); return v }
	payload.CommunityServerID = decodeField("community_server_id")
	payload.CommunityID = decodeField("community_id")
	payload.UserID = decodeField("user_id")
	payload.HomeServerID = decodeField("home_server_id")
	challengeID, _ := base64.RawURLEncoding.DecodeString(decodeField("challenge_id"))
	nonce, _ := base64.RawURLEncoding.DecodeString(decodeField("nonce"))
	sig, _ := base64.RawURLEncoding.DecodeString(decodeField("server_signature"))
	joinChallenge := useridentity.CommunityJoinChallenge{CommunityServerID: payload.CommunityServerID, CommunityID: payload.CommunityID, UserID: payload.UserID, HomeServerID: payload.HomeServerID, RootPublicKey: remote.PublicKey(), CommunityServerRootPublicKey: serverKey[32:], IssuedAt: decodeNumber("issued_at"), ExpiresAt: decodeNumber("expires_at"), ServerSignature: sig}
	copy(joinChallenge.ChallengeID[:], challengeID)
	copy(joinChallenge.Nonce[:], nonce)
	proof, err := remote.SignCommunityJoin(joinChallenge, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	joined := doJSON(t, handler, http.MethodPost, "/api/v2/communities/"+communityView.ID+"/memberships", map[string]any{"challenge_id": b64(challengeID), "signature": b64(proof)}, "")
	if joined.Code != http.StatusCreated {
		t.Fatalf("join status=%d body=%s", joined.Code, joined.Body.String())
	}
	var response struct {
		Session struct {
			Token string `json:"token"`
		} `json:"session"`
	}
	if err := json.Unmarshal(joined.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Session.Token == "" {
		t.Fatal("community token missing")
	}
	publicRemote := doJSON(t, handler, http.MethodGet, "/api/v1/users/"+remote.UserID(), nil, "")
	var publicProfile struct {
		Username string `json:"username"`
	}
	if publicRemote.Code != http.StatusOK || json.Unmarshal(publicRemote.Body.Bytes(), &publicProfile) != nil || publicProfile.Username != "federated_user" {
		t.Fatalf("public community member profile status=%d body=%s", publicRemote.Code, publicRemote.Body.String())
	}
	publicAvatar := doRaw(t, handler, http.MethodGet, "/api/v1/users/"+remote.UserID()+"/avatar", nil, "", "", "", "")
	if publicAvatar.Code != http.StatusOK || !bytes.Equal(publicAvatar.Body.Bytes(), remoteImage) {
		t.Fatalf("public community member avatar status=%d body length=%d", publicAvatar.Code, publicAvatar.Body.Len())
	}
	channels := doJSON(t, handler, http.MethodGet, "/api/v2/communities/"+communityView.ID+"/channels", nil, response.Session.Token)
	if channels.Code != 200 {
		t.Fatalf("scoped channels status=%d body=%s", channels.Code, channels.Body.String())
	}
	membership := doJSON(t, handler, http.MethodGet, "/api/v2/communities/"+communityView.ID+"/membership", nil, response.Session.Token)
	if membership.Code != 200 {
		t.Fatalf("membership status=%d body=%s", membership.Code, membership.Body.String())
	}
	memberProfile := doJSON(t, handler, http.MethodGet, "/api/v2/communities/"+communityView.ID+"/members/"+remote.UserID(), nil, response.Session.Token)
	if memberProfile.Code != 200 {
		t.Fatalf("member profile status=%d body=%s", memberProfile.Code, memberProfile.Body.String())
	}
	refresh := doJSON(t, handler, http.MethodPost, "/api/v2/communities/"+communityView.ID+"/members/"+remote.UserID()+"/profile-refresh", map[string]any{}, response.Session.Token)
	if refresh.Code != 200 {
		t.Fatalf("profile refresh status=%d body=%s", refresh.Code, refresh.Body.String())
	}
	var channelValues []community.Channel
	if err := json.Unmarshal(channels.Body.Bytes(), &channelValues); err != nil || len(channelValues) == 0 {
		t.Fatalf("decode channels: %v", err)
	}
	messagePath := "/api/v2/communities/" + communityView.ID + "/channels/" + channelValues[0].ID + "/messages"
	message := doJSONWithHeader(t, handler, http.MethodPost, messagePath, map[string]any{"body": "federated message"}, response.Session.Token, "Idempotency-Key", "d5318a6e-0e19-4e15-8d7f-7d501e820a7a")
	if message.Code != http.StatusCreated || !strings.Contains(message.Body.String(), remote.UserID()) {
		t.Fatalf("remote message status=%d body=%s", message.Code, message.Body.String())
	}
	if other := doJSON(t, handler, http.MethodGet, "/api/v2/communities/another-community/channels", nil, response.Session.Token); other.Code != 401 {
		t.Fatalf("cross-community token status=%d", other.Code)
	}
	leavePath := "/api/v2/communities/" + communityView.ID + "/membership"
	if leave := doJSON(t, handler, http.MethodDelete, leavePath, nil, response.Session.Token); leave.Code != http.StatusNoContent {
		t.Fatalf("leave status=%d body=%s", leave.Code, leave.Body.String())
	}
	if leave := doJSON(t, handler, http.MethodDelete, leavePath, nil, response.Session.Token); leave.Code != http.StatusNoContent {
		t.Fatalf("repeated leave status=%d", leave.Code)
	}
	if channels := doJSON(t, handler, http.MethodGet, "/api/v2/communities/"+communityView.ID+"/channels", nil, response.Session.Token); channels.Code != 403 {
		t.Fatalf("removed membership retained channel access: %d", channels.Code)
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
