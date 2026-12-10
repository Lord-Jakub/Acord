// Package clientapi implements the versioned HTTP/JSON API used by desktop and
// browser clients. It adapts requests to the account, community and messaging
// application services; handlers do not issue SQL queries.
package clientapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Lord-Jakub/Acord/internal/community"
	"github.com/Lord-Jakub/Acord/internal/jsonstrict"
	"github.com/Lord-Jakub/Acord/internal/messaging"
	"github.com/Lord-Jakub/Acord/internal/useraccount"
	"github.com/Lord-Jakub/Acord/internal/useridentity"
)

const (
	maxJSONBody  = 2 << 20
	sessionLife  = 7 * 24 * time.Hour
	sessionIdle  = 24 * time.Hour
	wsTicketLife = 30 * time.Second
)

var (
	errForbidden = errors.New("forbidden")
	errSession   = errors.New("session expired")
)

type Accounts interface {
	BeginRegistration(context.Context, useridentity.RegistrationIntent) (useridentity.UserChallenge, error)
	CompleteRegistration(context.Context, [16]byte, []byte) (useraccount.Account, error)
	CompleteRegistrationWithAvatar(context.Context, [16]byte, []byte, []byte) (useraccount.Account, error)
	BeginLogin(context.Context, []byte) (useridentity.UserChallenge, error)
	CompleteLogin(context.Context, [16]byte, []byte) (useraccount.Principal, error)
	GetProfile(context.Context, string) (useraccount.Account, error)
	UpdateProfile(context.Context, useraccount.Principal, useraccount.ProfilePatch) error
	ReplaceAvatar(context.Context, useraccount.Principal, []byte, string) (useraccount.Avatar, error)
	DeleteAvatar(context.Context, useraccount.Principal) error
	GetAvatar(context.Context, string) (useraccount.Avatar, error)
}

type Communities interface {
	Public(context.Context) (community.Community, error)
	Get(context.Context, string) (community.Community, error)
	Channels(context.Context, string) ([]community.Channel, error)
	CreateChannel(context.Context, string, string) (community.Channel, error)
	SetMemberRole(context.Context, string, string, community.Role) error
}

type Messages interface {
	Create(context.Context, string, string, string, string) (messaging.Message, bool, error)
	List(context.Context, string, string, int, *int64, *int64) (messaging.Page, error)
	Get(context.Context, string, string) (messaging.Message, error)
	Edit(context.Context, string, string, int64, string) (messaging.Message, error)
	Delete(context.Context, string, string) error
}

type Options struct {
	Accounts               Accounts
	Communities            Communities
	Messages               Messages
	ServerID               string
	ServerRootPublic       []byte
	RegistrationMode       string
	MessageMaxBytes        int
	AllowedOrigins         []string
	FederatedMembership    string
	RemoteMembers          RemoteMembers
	FetchHomeProfile       HomeProfileFetcher
	CurrentDescriptor      func() ([]byte, []byte)
	CommitHomeDescriptor   func([]byte, []byte, uint64) error
	SignCommunityChallenge func([]byte) []byte
}

type API struct {
	opts           Options
	sessions       *sessionStore
	limiter        *limiter
	request        func() string
	hub            *eventHub
	joinMu         sync.Mutex
	joinChallenges map[string]pendingJoin
}

func New(options Options) (*API, error) {
	if options.Accounts == nil || options.Communities == nil || options.Messages == nil {
		return nil, errors.New("account, community, and message services are required")
	}
	if len(options.ServerRootPublic) != 32 || options.ServerID == "" {
		return nil, errors.New("server identity is required")
	}
	if options.RegistrationMode != "open" && options.RegistrationMode != "closed" {
		return nil, errors.New("registration mode must be open or closed")
	}
	// The caller clears its temporary public-key buffer after construction.
	options.ServerRootPublic = append([]byte(nil), options.ServerRootPublic...)
	if options.FederatedMembership == "" {
		options.FederatedMembership = "open"
	}
	if options.FederatedMembership != "open" && options.FederatedMembership != "closed" {
		return nil, errors.New("federated membership must be open or closed")
	}
	return &API{opts: options, sessions: newSessionStore(), limiter: newLimiter(), request: uuid, hub: newEventHub(), joinChallenges: map[string]pendingJoin{}}, nil
}

func (a *API) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/server", a.serverInfo)
	mux.HandleFunc("POST /api/v1/auth/registration-challenges", a.registrationChallenge)
	mux.HandleFunc("POST /api/v1/auth/registrations", a.registrationComplete)
	mux.HandleFunc("POST /api/v1/auth/login-challenges", a.loginChallenge)
	mux.HandleFunc("POST /api/v1/auth/sessions", a.loginComplete)
	mux.HandleFunc("GET /api/v1/session", a.requireAuth(a.sessionInfo))
	mux.HandleFunc("DELETE /api/v1/session", a.requireAuth(a.logout))
	mux.HandleFunc("GET /api/v1/me", a.requireAuth(a.getMe))
	mux.HandleFunc("PATCH /api/v1/me", a.requireAuth(a.patchMe))
	mux.HandleFunc("PUT /api/v1/me/avatar", a.requireAuth(a.putAvatar))
	mux.HandleFunc("DELETE /api/v1/me/avatar", a.requireAuth(a.deleteAvatar))
	mux.HandleFunc("GET /api/v1/users/{user_id}", a.getUser)
	mux.HandleFunc("GET /api/v1/users/{user_id}/avatar", a.getUserAvatar)
	mux.HandleFunc("POST /api/v1/users/{user_id}/profile-refresh", a.requireAuth(a.refreshFederatedMember))
	mux.HandleFunc("GET /api/v1/avatars/{avatar_ref}", a.getAvatar)
	mux.HandleFunc("GET /api/v1/community", a.requireAuth(a.getCommunity))
	mux.HandleFunc("GET /api/v1/channels", a.requireAuth(a.getChannels))
	mux.HandleFunc("POST /api/v1/channels", a.requireAuth(a.createChannel))
	mux.HandleFunc("PATCH /api/v1/community/members/{user_id}", a.requireAuth(a.setMemberRole))
	mux.HandleFunc("GET /api/v1/channels/{channel_id}/messages", a.requireAuth(a.listMessages))
	mux.HandleFunc("POST /api/v1/channels/{channel_id}/messages", a.requireAuth(a.createMessage))
	mux.HandleFunc("PATCH /api/v1/messages/{message_id}", a.requireAuth(a.editMessage))
	mux.HandleFunc("DELETE /api/v1/messages/{message_id}", a.requireAuth(a.deleteMessage))
	mux.HandleFunc("POST /api/v1/session/ws-tickets", a.requireAuth(a.newWSTicket))
	mux.HandleFunc("GET /api/v1/events", a.events)
	mux.HandleFunc("GET /api/v2/server/descriptor", a.getFederationDescriptor)
	mux.HandleFunc("GET /api/v2/community", a.getFederatedCommunityRoot)
	mux.HandleFunc("GET /api/v2/communities/{community_id}", a.getFederatedCommunity)
	mux.HandleFunc("POST /api/v2/communities/{community_id}/join-challenges", a.newJoinChallenge)
	mux.HandleFunc("POST /api/v2/communities/{community_id}/memberships", a.completeJoin)
	mux.HandleFunc("GET /api/v2/communities/{community_id}/membership", a.requireCommunityAuth(a.getFederatedMembership))
	mux.HandleFunc("DELETE /api/v2/communities/{community_id}/membership", a.requireCommunitySession(a.leaveFederatedMembership))
	mux.HandleFunc("GET /api/v2/communities/{community_id}/members/{user_id}", a.requireCommunityAuth(a.getFederatedMember))
	mux.HandleFunc("POST /api/v2/communities/{community_id}/members/{user_id}/profile-refresh", a.requireCommunityAuth(a.refreshFederatedMember))
	mux.HandleFunc("GET /api/v2/communities/{community_id}/members/{user_id}/avatar", a.requireCommunityAuth(a.getFederatedAvatar))
	mux.HandleFunc("GET /api/v2/communities/{community_id}/channels", a.requireCommunityAuth(a.getChannels))
	mux.HandleFunc("GET /api/v2/communities/{community_id}/channels/{channel_id}/messages", a.requireCommunityAuth(a.listMessages))
	mux.HandleFunc("POST /api/v2/communities/{community_id}/channels/{channel_id}/messages", a.requireCommunityAuth(a.createMessage))
	mux.HandleFunc("POST /api/v2/communities/{community_id}/session/ws-tickets", a.requireCommunityAuth(a.newCommunityWSTicket))
	mux.HandleFunc("DELETE /api/v2/communities/{community_id}/session", a.requireCommunitySession(a.logoutCommunity))
	mux.HandleFunc("GET /api/v2/communities/{community_id}/events", a.events)
	mux.HandleFunc("PATCH /api/v2/communities/{community_id}/messages/{message_id}", a.requireCommunityAuth(a.editMessage))
	mux.HandleFunc("DELETE /api/v2/communities/{community_id}/messages/{message_id}", a.requireCommunityAuth(a.deleteMessage))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID := a.request()
		w.Header().Set("X-Request-ID", requestID)
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		if !a.cors(w, r) {
			a.writeError(w, requestID, http.StatusForbidden, "forbidden", "Origin is not allowed", nil)
			return
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		mux.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestIDKey{}, requestID)))
	})
}

type requestIDKey struct{}
type principalKey struct{}
type sessionKey struct{}
type session struct {
	userID      string
	communityID string
	federated   bool
	created     time.Time
	expires     time.Time
	lastSeen    time.Time
}

func (a *API) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		requestID := requestIDFrom(r)
		value := strings.TrimSpace(r.Header.Get("Authorization"))
		if !strings.HasPrefix(value, "Bearer ") {
			a.writeError(w, requestID, 401, "authentication_failed", "Authentication required", nil)
			return
		}
		token := strings.TrimPrefix(value, "Bearer ")
		sessionValue, err := a.sessions.get(token)
		if err != nil || sessionValue.federated {
			a.writeError(w, requestID, 401, "session_expired", "Session expired; sign in again", nil)
			return
		}
		ctx := context.WithValue(r.Context(), principalKey{}, useraccount.Principal{UserID: sessionValue.userID, HomeServerID: a.opts.ServerID})
		ctx = context.WithValue(ctx, sessionKey{}, sessionValue)
		next(w, r.WithContext(ctx))
	}
}

func (a *API) requireCommunityAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		requestID := requestIDFrom(r)
		value := strings.TrimSpace(r.Header.Get("Authorization"))
		if !strings.HasPrefix(value, "Bearer ") {
			a.writeError(w, requestID, 401, "authentication_failed", "Authentication required", nil)
			return
		}
		sessionValue, err := a.sessions.get(strings.TrimPrefix(value, "Bearer "))
		if err != nil || !sessionValue.federated || sessionValue.communityID != r.PathValue("community_id") {
			a.writeError(w, requestID, 401, "authentication_failed", "Community session is invalid for this community", nil)
			return
		}
		membership, memberErr := a.opts.Communities.Get(r.Context(), sessionValue.userID)
		if memberErr != nil || membership.ID != sessionValue.communityID {
			a.writeError(w, requestID, 403, "membership_removed", "Community membership is no longer active", nil)
			return
		}
		ctx := context.WithValue(r.Context(), principalKey{}, useraccount.Principal{UserID: sessionValue.userID})
		ctx = context.WithValue(ctx, sessionKey{}, sessionValue)
		next(w, r.WithContext(ctx))
	}
}

func (a *API) requireCommunitySession(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		requestID := requestIDFrom(r)
		value := strings.TrimSpace(r.Header.Get("Authorization"))
		if !strings.HasPrefix(value, "Bearer ") {
			a.writeError(w, requestID, 401, "authentication_failed", "Authentication required", nil)
			return
		}
		sessionValue, err := a.sessions.get(strings.TrimPrefix(value, "Bearer "))
		if err != nil || !sessionValue.federated || sessionValue.communityID != r.PathValue("community_id") {
			a.writeError(w, requestID, 401, "authentication_failed", "Community session is invalid for this community", nil)
			return
		}
		ctx := context.WithValue(r.Context(), principalKey{}, useraccount.Principal{UserID: sessionValue.userID})
		ctx = context.WithValue(ctx, sessionKey{}, sessionValue)
		next(w, r.WithContext(ctx))
	}
}

func principalFrom(r *http.Request) useraccount.Principal {
	value, _ := r.Context().Value(principalKey{}).(useraccount.Principal)
	return value
}

func (a *API) serverInfo(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"server_id": a.opts.ServerID,
		"root_public_key": b64(a.opts.ServerRootPublic), "api_version": 1,
		"registration_mode": a.opts.RegistrationMode, "message_max_bytes": a.opts.MessageMaxBytes})
}

type registrationChallengeRequest struct {
	RootPublicKey string  `json:"root_public_key"`
	Username      string  `json:"username"`
	DisplayName   *string `json:"display_name"`
	Bio           *string `json:"bio"`
	AvatarDigest  *string `json:"avatar_digest"`
}

func (a *API) registrationChallenge(w http.ResponseWriter, r *http.Request) {
	if !a.limitRequest(w, r, "registration-challenge", 5) {
		return
	}
	var req registrationChallengeRequest
	if !a.decode(w, r, &req) {
		return
	}
	publicKey, err := unb64(req.RootPublicKey, 32)
	if err != nil {
		a.fail(w, r, 400, "malformed_request", "Invalid public key", nil)
		return
	}
	var digest *[32]byte
	if req.AvatarDigest != nil {
		bytes, err := unb64(*req.AvatarDigest, 32)
		if err != nil {
			a.fail(w, r, 400, "malformed_request", "Invalid avatar digest", nil)
			return
		}
		value := [32]byte{}
		copy(value[:], bytes)
		digest = &value
	}
	challenge, err := a.opts.Accounts.BeginRegistration(r.Context(), useridentity.RegistrationIntent{
		RootPublicKey: publicKey, Username: req.Username, DisplayName: req.DisplayName, Bio: req.Bio, AvatarDigest: digest,
	})
	if err != nil {
		a.writeDomainError(w, r, err)
		return
	}
	writeJSON(w, 200, challengeJSON(challenge))
}

type registrationCompleteRequest struct {
	ChallengeID string  `json:"challenge_id"`
	Signature   string  `json:"signature"`
	AvatarBytes *string `json:"avatar_bytes"`
}

func (a *API) registrationComplete(w http.ResponseWriter, r *http.Request) {
	if !a.limitRequest(w, r, "registration-complete", 5) {
		return
	}
	var req registrationCompleteRequest
	if !a.decode(w, r, &req) {
		return
	}
	challenge, err := unb64(req.ChallengeID, 16)
	if err != nil {
		a.fail(w, r, 400, "malformed_request", "Invalid challenge ID", nil)
		return
	}
	signature, err := unb64(req.Signature, 64)
	if err != nil {
		a.fail(w, r, 400, "malformed_request", "Invalid signature", nil)
		return
	}
	var avatarBytes []byte
	if req.AvatarBytes != nil {
		if len(*req.AvatarBytes) > (1<<20)*4/3+8 {
			a.fail(w, r, 413, "payload_too_large", "Avatar exceeds the upload limit", nil)
			return
		}
		avatarBytes, err = base64.RawURLEncoding.DecodeString(*req.AvatarBytes)
		if err != nil || len(avatarBytes) == 0 {
			a.fail(w, r, 400, "malformed_request", "Invalid avatar bytes", nil)
			return
		}
		if len(avatarBytes) > 1<<20 {
			a.fail(w, r, 413, "payload_too_large", "Avatar exceeds the upload limit", nil)
			return
		}
	}
	var id [16]byte
	copy(id[:], challenge)
	account, err := a.opts.Accounts.CompleteRegistrationWithAvatar(r.Context(), id, signature, avatarBytes)
	if err != nil {
		a.writeDomainError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(profileJSON(account))
}

func (a *API) putAvatar(w http.ResponseWriter, r *http.Request) {
	if !a.allowWindow(w, r, "avatar-upload", principalFrom(r).UserID, 10, time.Hour) {
		return
	}
	mediaType := r.Header.Get("Content-Type")
	if mediaType != "image/png" && mediaType != "image/jpeg" {
		a.fail(w, r, 415, "unsupported_media_type", "Avatar must be PNG or JPEG", nil)
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			a.fail(w, r, 413, "payload_too_large", "Avatar exceeds the upload limit", nil)
		} else {
			a.fail(w, r, 400, "malformed_request", "Could not read avatar", nil)
		}
		return
	}
	value, err := a.opts.Accounts.ReplaceAvatar(r.Context(), principalFrom(r), data, mediaType)
	if err != nil {
		a.writeDomainError(w, r, err)
		return
	}
	a.writeJSON(w, 200, avatarJSON(value))
}

func (a *API) deleteAvatar(w http.ResponseWriter, r *http.Request) {
	if err := a.opts.Accounts.DeleteAvatar(r.Context(), principalFrom(r)); err != nil {
		a.writeDomainError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) getAvatar(w http.ResponseWriter, r *http.Request) {
	if !validUUIDv4(r.PathValue("avatar_ref")) {
		a.fail(w, r, 404, "not_found", "Resource not found", nil)
		return
	}
	value, err := a.opts.Accounts.GetAvatar(r.Context(), r.PathValue("avatar_ref"))
	if err != nil {
		a.writeDomainError(w, r, err)
		return
	}
	etag := `"` + hex.EncodeToString(value.Digest) + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("Content-Type", value.MediaType)
	w.Header().Set("Content-Length", strconv.Itoa(len(value.Bytes)))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(value.Bytes)
}

func (a *API) getUserAvatar(w http.ResponseWriter, r *http.Request) {
	userID := r.PathValue("user_id")
	account, err := a.opts.Accounts.GetProfile(r.Context(), userID)
	if err != nil && !errors.Is(err, useraccount.ErrNotFound) {
		a.writeDomainError(w, r, err)
		return
	}
	if err == nil && account.AvatarRef != nil {
		image, imageErr := a.opts.Accounts.GetAvatar(r.Context(), *account.AvatarRef)
		if imageErr != nil {
			a.writeDomainError(w, r, imageErr)
			return
		}
		writePublicAvatar(w, r, image)
		return
	}
	if a.opts.RemoteMembers != nil {
		profile, profileErr := a.opts.RemoteMembers.GetRemoteProfile(r.Context(), userID)
		if profileErr != nil && !errors.Is(profileErr, useraccount.ErrNotFound) {
			a.writeDomainError(w, r, profileErr)
			return
		}
		if profileErr == nil && profile.AvatarRef != nil && profile.AvatarMediaType != nil {
			writePublicAvatar(w, r, useraccount.Avatar{Ref: *profile.AvatarRef, MediaType: *profile.AvatarMediaType, Digest: profile.AvatarSHA256, Bytes: profile.AvatarBytes})
			return
		}
	}
	a.fail(w, r, 404, "not_found", "Resource not found", nil)
}

func writePublicAvatar(w http.ResponseWriter, r *http.Request, value useraccount.Avatar) {
	etag := `"` + hex.EncodeToString(value.Digest) + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.Header().Set("Content-Type", value.MediaType)
	w.Header().Set("Content-Length", strconv.Itoa(len(value.Bytes)))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(value.Bytes)
}

func avatarJSON(value useraccount.Avatar) map[string]any {
	return map[string]any{"avatar_ref": value.Ref, "media_type": value.MediaType, "width": value.Width,
		"height": value.Height, "etag": `"` + hex.EncodeToString(value.Digest) + `"`}
}

type loginChallengeRequest struct {
	RootPublicKey string `json:"root_public_key"`
}

func (a *API) loginChallenge(w http.ResponseWriter, r *http.Request) {
	if !a.limitRequest(w, r, "login-challenge", 20) {
		return
	}
	var req loginChallengeRequest
	if !a.decode(w, r, &req) {
		return
	}
	publicKey, err := unb64(req.RootPublicKey, 32)
	if err != nil {
		a.fail(w, r, 400, "malformed_request", "Invalid public key", nil)
		return
	}
	challenge, err := a.opts.Accounts.BeginLogin(r.Context(), publicKey)
	if err != nil {
		a.writeDomainError(w, r, err)
		return
	}
	writeJSON(w, 200, challengeJSON(challenge))
}

type loginCompleteRequest struct {
	ChallengeID string `json:"challenge_id"`
	Signature   string `json:"signature"`
}

func (a *API) loginComplete(w http.ResponseWriter, r *http.Request) {
	if !a.limitRequest(w, r, "login-complete", 20) {
		return
	}
	var req loginCompleteRequest
	if !a.decode(w, r, &req) {
		return
	}
	idBytes, err := unb64(req.ChallengeID, 16)
	if err != nil {
		a.fail(w, r, 400, "malformed_request", "Invalid challenge ID", nil)
		return
	}
	signature, err := unb64(req.Signature, 64)
	if err != nil {
		a.fail(w, r, 400, "malformed_request", "Invalid signature", nil)
		return
	}
	var challengeID [16]byte
	copy(challengeID[:], idBytes)
	principal, err := a.opts.Accounts.CompleteLogin(r.Context(), challengeID, signature)
	if err != nil {
		a.writeDomainError(w, r, err)
		return
	}
	token, expires, err := a.sessions.create(principal.UserID)
	if err != nil {
		a.fail(w, r, 503, "resource_limit", "Cannot allocate a session", nil)
		return
	}
	account, err := a.opts.Accounts.GetProfile(r.Context(), principal.UserID)
	if err != nil {
		a.fail(w, r, 500, "internal_error", "Unable to load account", nil)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"token": token, "expires_at_ms": expires.UnixMilli(), "user": profileJSON(account)})
}

func (a *API) sessionInfo(w http.ResponseWriter, r *http.Request) {
	value := r.Context().Value(sessionKey{}).(session)
	writeJSON(w, 200, map[string]any{"user_id": value.userID, "created_at_ms": value.created.UnixMilli(), "expires_at_ms": value.expires.UnixMilli()})
}
func (a *API) logout(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimPrefix(strings.TrimSpace(r.Header.Get("Authorization")), "Bearer ")
	a.sessions.revoke(token)
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) getMe(w http.ResponseWriter, r *http.Request) {
	account, err := a.opts.Accounts.GetProfile(r.Context(), principalFrom(r).UserID)
	if err != nil {
		a.writeDomainError(w, r, err)
		return
	}
	writeJSON(w, 200, profileJSON(account))
}

func (a *API) getUser(w http.ResponseWriter, r *http.Request) {
	account, err := a.opts.Accounts.GetProfile(r.Context(), r.PathValue("user_id"))
	if err == nil {
		writeJSON(w, 200, profileJSON(account))
		return
	}
	if !errors.Is(err, useraccount.ErrNotFound) {
		a.writeDomainError(w, r, err)
		return
	}
	if a.opts.RemoteMembers != nil {
		profile, remoteErr := a.opts.RemoteMembers.GetRemoteProfile(r.Context(), r.PathValue("user_id"))
		if remoteErr == nil {
			writeJSON(w, 200, map[string]any{"user_id": profile.UserID, "home_server_id": profile.HomeServerID, "username": profile.Username, "display_name": profile.DisplayName, "bio": profile.Bio, "avatar_ref": profile.AvatarRef, "registered_at_ms": profile.RegisteredAtMS, "profile_updated_at_ms": profile.ProfileUpdatedAtMS, "account_status": "active", "avatar_available": profile.AvatarRef != nil, "profile_observed_at_ms": profile.ProfileObservedAtMS})
			return
		}
	}
	a.writeDomainError(w, r, err)
}

func (a *API) patchMe(w http.ResponseWriter, r *http.Request) {
	var fields map[string]json.RawMessage
	if !a.decode(w, r, &fields) {
		return
	}
	for key := range fields {
		if key != "username" && key != "display_name" && key != "bio" {
			a.fail(w, r, 400, "malformed_request", "Unknown profile field", nil)
			return
		}
	}
	var patch useraccount.ProfilePatch
	if raw, ok := fields["username"]; ok {
		var value *string
		if string(raw) == "null" || json.Unmarshal(raw, &value) != nil || value == nil {
			a.fail(w, r, 400, "malformed_request", "Username must be a string", nil)
			return
		}
		patch.Username = value
	}
	if raw, ok := fields["display_name"]; ok {
		patch.DisplayName, _ = nullable(raw)
		if !patch.DisplayName.Present {
			a.fail(w, r, 400, "malformed_request", "Invalid display name", nil)
			return
		}
	}
	if raw, ok := fields["bio"]; ok {
		patch.Bio, _ = nullable(raw)
		if !patch.Bio.Present {
			a.fail(w, r, 400, "malformed_request", "Invalid bio", nil)
			return
		}
	}
	if err := a.opts.Accounts.UpdateProfile(r.Context(), principalFrom(r), patch); err != nil {
		a.writeDomainError(w, r, err)
		return
	}
	a.getMe(w, r)
}

func nullable(raw json.RawMessage) (useraccount.NullableText, error) {
	if string(raw) == "null" {
		return useraccount.NullableText{Present: true}, nil
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return useraccount.NullableText{}, err
	}
	return useraccount.NullableText{Present: true, Value: &value}, nil
}

func (a *API) getCommunity(w http.ResponseWriter, r *http.Request) {
	value, err := a.opts.Communities.Get(r.Context(), principalFrom(r).UserID)
	if err != nil {
		a.writeDomainError(w, r, err)
		return
	}
	writeJSON(w, 200, value)
}
func (a *API) getChannels(w http.ResponseWriter, r *http.Request) {
	values, err := a.opts.Communities.Channels(r.Context(), principalFrom(r).UserID)
	if err != nil {
		a.writeDomainError(w, r, err)
		return
	}
	writeJSON(w, 200, values)
}

type createChannelRequest struct {
	Name string `json:"name"`
}

func (a *API) createChannel(w http.ResponseWriter, r *http.Request) {
	if !a.limitAccount(w, r, "write", 60) {
		return
	}
	var req createChannelRequest
	if !a.decode(w, r, &req) {
		return
	}
	value, err := a.opts.Communities.CreateChannel(r.Context(), principalFrom(r).UserID, req.Name)
	if err != nil {
		a.writeDomainError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(value)
}

type roleRequest struct {
	Role community.Role `json:"role"`
}

func (a *API) setMemberRole(w http.ResponseWriter, r *http.Request) {
	if !a.limitAccount(w, r, "write", 60) {
		return
	}
	var req roleRequest
	if !a.decode(w, r, &req) {
		return
	}
	if err := a.opts.Communities.SetMemberRole(r.Context(), principalFrom(r).UserID, r.PathValue("user_id"), req.Role); err != nil {
		a.writeDomainError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) listMessages(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	before, err := optionalInt64(r.URL.Query().Get("before_sequence"))
	if err != nil {
		a.fail(w, r, 400, "malformed_request", "Invalid before_sequence", nil)
		return
	}
	after, err := optionalInt64(r.URL.Query().Get("after_sequence"))
	if err != nil {
		a.fail(w, r, 400, "malformed_request", "Invalid after_sequence", nil)
		return
	}
	value, err := a.opts.Messages.List(r.Context(), principalFrom(r).UserID, r.PathValue("channel_id"), limit, before, after)
	if err != nil {
		a.writeDomainError(w, r, err)
		return
	}
	writeJSON(w, 200, value)
}
func optionalInt64(value string) (*int64, error) {
	if value == "" {
		return nil, nil
	}
	n, err := strconv.ParseInt(value, 10, 64)
	return &n, err
}

type messageBodyRequest struct {
	Body string `json:"body"`
}

func (a *API) createMessage(w http.ResponseWriter, r *http.Request) {
	if !a.limitAccount(w, r, "write", 60) {
		return
	}
	key := r.Header.Get("Idempotency-Key")
	if !validUUIDv4(key) {
		a.fail(w, r, 400, "malformed_request", "Idempotency-Key must be a UUIDv4", nil)
		return
	}
	var req messageBodyRequest
	if !a.decode(w, r, &req) {
		return
	}
	value, created, err := a.opts.Messages.Create(r.Context(), principalFrom(r).UserID, r.PathValue("channel_id"), key, req.Body)
	if err != nil {
		a.writeDomainError(w, r, err)
		return
	}
	if created {
		a.hub.publish("message.created", value)
	}
	status := http.StatusCreated
	if !created {
		status = http.StatusOK
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

type editMessageRequest struct {
	ExpectedRevision int64  `json:"expected_revision"`
	Body             string `json:"body"`
}

func (a *API) editMessage(w http.ResponseWriter, r *http.Request) {
	if !a.limitAccount(w, r, "write", 60) {
		return
	}
	var req editMessageRequest
	if !a.decode(w, r, &req) {
		return
	}
	if req.ExpectedRevision < 1 {
		a.fail(w, r, 400, "malformed_request", "expected_revision must be positive", nil)
		return
	}
	value, err := a.opts.Messages.Edit(r.Context(), principalFrom(r).UserID, r.PathValue("message_id"), req.ExpectedRevision, req.Body)
	if err != nil {
		a.writeDomainError(w, r, err)
		return
	}
	a.hub.publish("message.updated", value)
	writeJSON(w, 200, value)
}
func (a *API) deleteMessage(w http.ResponseWriter, r *http.Request) {
	if !a.limitAccount(w, r, "write", 60) {
		return
	}
	userID := principalFrom(r).UserID
	messageID := r.PathValue("message_id")
	if err := a.opts.Messages.Delete(r.Context(), userID, messageID); err != nil {
		a.writeDomainError(w, r, err)
		return
	}
	if value, err := a.opts.Messages.Get(r.Context(), userID, messageID); err == nil {
		a.hub.publish("message.deleted", value)
	}
	w.WriteHeader(http.StatusNoContent)
}

type wsTicketRequest struct{}

func (a *API) newWSTicket(w http.ResponseWriter, r *http.Request) {
	var req wsTicketRequest
	if !a.decode(w, r, &req) {
		return
	}
	ticket, expires, err := a.sessions.newTicket(principalFrom(r).UserID)
	if err != nil {
		a.fail(w, r, 503, "resource_limit", "Cannot allocate a WebSocket ticket", nil)
		return
	}
	writeJSON(w, 200, map[string]any{"ticket": ticket, "expires_at_ms": expires.UnixMilli()})
}

func (a *API) decode(w http.ResponseWriter, r *http.Request, dest any) bool {
	if r.Method != "GET" && r.Method != "DELETE" && r.Header.Get("Content-Type") != "application/json" && !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json;") {
		a.fail(w, r, 415, "unsupported_media_type", "Content-Type must be application/json", nil)
		return false
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxJSONBody+1))
	if err != nil || len(b) > maxJSONBody {
		a.fail(w, r, 413, "payload_too_large", "Request body exceeds 2 MiB", nil)
		return false
	}
	if err := jsonstrict.ValidateAllowNull(b); err != nil {
		a.fail(w, r, 400, "malformed_request", "Malformed JSON", nil)
		return false
	}
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dest); err != nil {
		a.fail(w, r, 400, "malformed_request", "Invalid request body", nil)
		return false
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		a.fail(w, r, 400, "malformed_request", "Request must contain one JSON value", nil)
		return false
	}
	return true
}

func (a *API) cors(w http.ResponseWriter, r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	allowed := false
	for _, candidate := range a.opts.AllowedOrigins {
		if candidate == "*" || candidate == origin {
			allowed = true
			break
		}
	}
	if !allowed {
		return false
	}
	if slicesContains(a.opts.AllowedOrigins, "*") {
		w.Header().Set("Access-Control-Allow-Origin", "*")
	} else {
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Add("Vary", "Origin")
	}
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Idempotency-Key, If-None-Match")
	w.Header().Set("Access-Control-Expose-Headers", "ETag, Retry-After, X-Request-ID")
	return true
}

func (a *API) limitRequest(w http.ResponseWriter, r *http.Request, action string, max int) bool {
	return a.limit(w, r, action, clientIP(r), max)
}
func (a *API) limitAccount(w http.ResponseWriter, r *http.Request, action string, max int) bool {
	return a.limit(w, r, action, principalFrom(r).UserID, max)
}
func (a *API) limit(w http.ResponseWriter, r *http.Request, action, key string, max int) bool {
	if a.limiter.allow(action+"\x00"+key, max) {
		return true
	}
	w.Header().Set("Retry-After", "60")
	a.fail(w, r, 429, "rate_limited", "Request rate limit exceeded", nil)
	return false
}
func (a *API) allowWindow(w http.ResponseWriter, r *http.Request, action, key string, max int, window time.Duration) bool {
	if a.limiter.allowWindow(action+"\x00"+key, max, window) {
		return true
	}
	seconds := int(window.Seconds())
	if seconds < 1 {
		seconds = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(seconds))
	a.fail(w, r, 429, "rate_limited", "Request rate limit exceeded", nil)
	return false
}

type errorEnvelope struct {
	Error errorBody `json:"error"`
}
type errorBody struct {
	Code      string         `json:"code"`
	Message   string         `json:"message"`
	RequestID string         `json:"request_id"`
	Details   map[string]any `json:"details,omitempty"`
}

func (a *API) fail(w http.ResponseWriter, r *http.Request, status int, code, message string, details map[string]any) {
	a.writeError(w, requestIDFrom(r), status, code, message, details)
}
func (a *API) writeError(w http.ResponseWriter, id string, status int, code, message string, details map[string]any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(errorEnvelope{Error: errorBody{Code: code, Message: message, RequestID: id, Details: details}})
}
func (a *API) writeDomainError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, useraccount.ErrAuthenticationFailed):
		a.fail(w, r, 401, "authentication_failed", "Authentication failed", nil)
	case errors.Is(err, useraccount.ErrChallengeExpired):
		a.fail(w, r, 409, "challenge_expired", "Challenge expired or unavailable", nil)
	case errors.Is(err, useraccount.ErrRegistrationClosed):
		a.fail(w, r, 403, "registration_closed", "Registration is closed", nil)
	case errors.Is(err, useraccount.ErrUsernameUnavailable):
		a.fail(w, r, 409, "username_unavailable", "Username is unavailable", nil)
	case errors.Is(err, useraccount.ErrAlreadyRegistered):
		a.fail(w, r, 409, "conflict", "Identity is already registered", nil)
	case errors.Is(err, useraccount.ErrProofInvalid):
		a.fail(w, r, 400, "proof_invalid", "Proof is invalid", nil)
	case errors.Is(err, useraccount.ErrAvatarInvalid):
		a.fail(w, r, 415, "unsupported_media_type", "Avatar image is invalid", nil)
	case errors.Is(err, useraccount.ErrNotFound), errors.Is(err, community.ErrNotFound), errors.Is(err, messaging.ErrNotFound):
		a.fail(w, r, 404, "not_found", "Resource not found", nil)
	case errors.Is(err, community.ErrForbidden), errors.Is(err, errForbidden):
		a.fail(w, r, 403, "forbidden", "Permission denied", nil)
	case errors.Is(err, community.ErrConflict), errors.Is(err, messaging.ErrConflict), errors.Is(err, useraccount.ErrUsernameUnavailable):
		a.fail(w, r, 409, "conflict", "Resource conflict", nil)
	case errors.Is(err, useraccount.ErrResourceLimit):
		a.fail(w, r, 503, "resource_limit", "Server resource limit reached", nil)
	default:
		slog.Error("client API operation failed", "request_id", requestIDFrom(r), "error", err)
		a.fail(w, r, 500, "internal_error", "Request could not be completed", nil)
	}
}

func (a *API) writeJSON(w http.ResponseWriter, status int, value any) { writeJSON(w, status, value) }
func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func requestIDFrom(r *http.Request) string {
	if value, ok := r.Context().Value(requestIDKey{}).(string); ok {
		return value
	}
	return ""
}
func b64(value []byte) string { return base64.RawURLEncoding.EncodeToString(value) }
func unb64(value string, size int) ([]byte, error) {
	result, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil || len(result) != size {
		return nil, errors.New("invalid byte string")
	}
	return result, nil
}
func challengeJSON(value useridentity.UserChallenge) map[string]any {
	return map[string]any{
		"version": 1, "server_id": value.ServerID, "user_id": value.UserID, "root_public_key": b64(value.RootPublicKey), "purpose": value.Purpose,
		"challenge_id": b64(value.ChallengeID[:]), "nonce": b64(value.Nonce[:]), "issued_at": value.IssuedAt, "expires_at": value.ExpiresAt,
		"server_root_public_key": b64(value.ServerRootPublicKey), "server_signature": b64(value.ServerSignature),
	}
}
func profileJSON(value useraccount.Account) map[string]any {
	return map[string]any{
		"user_id": value.UserID, "home_server_id": value.HomeServerID, "username": value.Username, "display_name": value.DisplayName, "bio": value.Bio, "avatar_ref": value.AvatarRef,
		"registered_at_ms": value.RegisteredAt * 1000, "profile_updated_at_ms": value.ProfileUpdatedAt * 1000, "account_status": value.Status,
	}
}
func validUUIDv4(value string) bool {
	if len(value) != 36 || value[14] != '4' || value[19] != '8' && value[19] != '9' && value[19] != 'a' && value[19] != 'b' {
		return false
	}
	for i, c := range value {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
			continue
		}
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}
func slicesContains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

type sessionStore struct {
	mu       sync.Mutex
	sessions map[[32]byte]session
	tickets  map[[32]byte]ticket
	random   io.Reader
	now      func() time.Time
}
type ticket struct {
	userID      string
	communityID string
	federated   bool
	expires     time.Time
}

func newSessionStore() *sessionStore {
	return &sessionStore{sessions: map[[32]byte]session{}, tickets: map[[32]byte]ticket{}, random: rand.Reader, now: time.Now}
}
func (s *sessionStore) create(userID string) (string, time.Time, error) {
	return s.createScoped(userID, "", false)
}
func (s *sessionStore) createScoped(userID, communityID string, federated bool) (string, time.Time, error) {
	var token [32]byte
	if _, err := io.ReadFull(s.random, token[:]); err != nil {
		return "", time.Time{}, err
	}
	now := s.now().UTC()
	hash := sha256.Sum256(token[:])
	expires := now.Add(sessionLife)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(now)
	if len(s.sessions) >= 10000 {
		return "", time.Time{}, errors.New("session capacity reached")
	}
	s.sessions[hash] = session{userID: userID, communityID: communityID, federated: federated, created: now, expires: expires, lastSeen: now}
	return b64(token[:]), expires, nil
}
func (s *sessionStore) get(token string) (session, error) {
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(raw) != 32 {
		return session{}, errSession
	}
	hash := sha256.Sum256(raw)
	now := s.now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.sessions[hash]
	if !ok || !now.Before(v.expires) || now.Sub(v.lastSeen) >= sessionIdle {
		delete(s.sessions, hash)
		return session{}, errSession
	}
	v.lastSeen = now
	s.sessions[hash] = v
	return v, nil
}
func (s *sessionStore) revoke(token string) {
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return
	}
	hash := sha256.Sum256(raw)
	s.mu.Lock()
	delete(s.sessions, hash)
	s.mu.Unlock()
}
func (s *sessionStore) newTicket(userID string) (string, time.Time, error) {
	return s.newScopedTicket(userID, "", false)
}
func (s *sessionStore) newScopedTicket(userID, communityID string, federated bool) (string, time.Time, error) {
	var value [32]byte
	if _, err := io.ReadFull(s.random, value[:]); err != nil {
		return "", time.Time{}, err
	}
	now := s.now().UTC()
	hash := sha256.Sum256(value[:])
	expires := now.Add(wsTicketLife)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(now)
	if len(s.tickets) >= 10000 {
		return "", time.Time{}, errors.New("ticket capacity reached")
	}
	s.tickets[hash] = ticket{userID: userID, communityID: communityID, federated: federated, expires: expires}
	return b64(value[:]), expires, nil
}
func (s *sessionStore) consumeTicket(value string) (string, bool) {
	item, ok := s.consumeScopedTicket(value)
	return item.userID, ok
}
func (s *sessionStore) consumeScopedTicket(value string) (ticket, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil || len(raw) != 32 {
		return ticket{}, false
	}
	hash := sha256.Sum256(raw)
	now := s.now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.tickets[hash]
	delete(s.tickets, hash)
	return item, ok && now.Before(item.expires)
}
func (s *sessionStore) pruneLocked(now time.Time) {
	for key, v := range s.sessions {
		if !now.Before(v.expires) || now.Sub(v.lastSeen) >= sessionIdle {
			delete(s.sessions, key)
		}
	}
	for key, v := range s.tickets {
		if !now.Before(v.expires) {
			delete(s.tickets, key)
		}
	}
}

type limiter struct {
	mu     sync.Mutex
	values map[string]limitEntry
	now    func() time.Time
}
type limitEntry struct {
	count   int
	resetAt int64
}

func newLimiter() *limiter { return &limiter{values: map[string]limitEntry{}, now: time.Now} }
func (l *limiter) allow(key string, max int) bool {
	return l.allowWindow(key, max, time.Minute)
}
func (l *limiter) allowWindow(key string, max int, window time.Duration) bool {
	if window <= 0 {
		return false
	}
	now := l.now().UnixNano()
	windowNanos := int64(window)
	if windowNanos <= 0 {
		return false
	}
	windowStart := now - now%windowNanos
	resetAt := windowStart + windowNanos
	l.mu.Lock()
	defer l.mu.Unlock()
	for k, v := range l.values {
		if v.resetAt <= now {
			delete(l.values, k)
		}
	}
	if len(l.values) > 20000 {
		return false
	}
	entry := l.values[key]
	if entry.resetAt != resetAt {
		entry = limitEntry{resetAt: resetAt}
	}
	if entry.count >= max {
		l.values[key] = entry
		return false
	}
	entry.count++
	l.values[key] = entry
	return true
}

func uuid() string {
	var b [16]byte
	if _, err := io.ReadFull(rand.Reader, b[:]); err != nil {
		return fmt.Sprintf("fallback-%d", time.Now().UnixNano())
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
