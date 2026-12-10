package clientapi

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/Lord-Jakub/Acord/internal/community"
	"github.com/Lord-Jakub/Acord/internal/federation"
	"github.com/Lord-Jakub/Acord/internal/serverdescriptor"
	"github.com/Lord-Jakub/Acord/internal/useraccount"
	"github.com/Lord-Jakub/Acord/internal/useridentity"
)

// RemoteMembers is the transactional storage boundary for federated membership.
type RemoteMembers interface {
	JoinFederated(context.Context, useraccount.RemoteProfile, int64) (bool, error)
	GetRemoteProfile(context.Context, string) (useraccount.RemoteProfile, error)
	GetFederatedMembership(context.Context, string, string) (int64, community.Role, error)
	LeaveFederated(context.Context, string, string) error
}

// HomeProfileFetcher must enforce local route policy, authenticate the exact
// home server and verify the signed profile response against nonce and keys.
type HomeProfileFetcher func(context.Context, serverdescriptor.Descriptor, string, []byte) (useraccount.RemoteProfile, error)

// HomeProfileInvalidError indicates an authenticated home response that failed
// signature, nonce, identity, status, timestamp, or avatar validation.
type HomeProfileInvalidError struct{ Cause error }

func (e *HomeProfileInvalidError) Error() string { return "invalid home profile response" }
func (e *HomeProfileInvalidError) Unwrap() error { return e.Cause }

type pendingJoin struct {
	challenge  useridentity.CommunityJoinChallenge
	descriptor serverdescriptor.Descriptor
}

type descriptorRequest struct {
	PayloadCBOR string `json:"payload_cbor"`
	Signature   string `json:"signature"`
}
type joinChallengeRequest struct {
	RootPublicKey        string            `json:"root_public_key"`
	HomeServerDescriptor descriptorRequest `json:"home_server_descriptor"`
}
type joinCompleteRequest struct {
	ChallengeID string `json:"challenge_id"`
	Signature   string `json:"signature"`
}

func (a *API) getFederationDescriptor(w http.ResponseWriter, r *http.Request) {
	if a.opts.CurrentDescriptor == nil {
		a.fail(w, r, 503, "unavailable", "Server descriptor is unavailable", nil)
		return
	}
	payload, sig := a.opts.CurrentDescriptor()
	if len(payload) == 0 || len(sig) != 64 {
		a.fail(w, r, 503, "unavailable", "Server descriptor is unavailable", nil)
		return
	}
	writeJSON(w, 200, map[string]any{"payload_cbor": base64.RawURLEncoding.EncodeToString(payload), "signature": base64.RawURLEncoding.EncodeToString(sig)})
}

func (a *API) getFederatedCommunity(w http.ResponseWriter, r *http.Request) {
	value, err := a.opts.Communities.Public(r.Context())
	if err != nil {
		a.writeDomainError(w, r, err)
		return
	}
	if value.ID != r.PathValue("community_id") {
		a.fail(w, r, 404, "not_found", "Community not found", nil)
		return
	}
	writeJSON(w, 200, map[string]any{"community_id": value.ID, "community_server_id": a.opts.ServerID, "display_name": value.DisplayName, "channels_public": false, "federated_membership": a.opts.FederatedMembership})
}

func (a *API) getFederatedCommunityRoot(w http.ResponseWriter, r *http.Request) {
	value, err := a.opts.Communities.Public(r.Context())
	if err != nil {
		a.writeDomainError(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"community_id": value.ID, "community_server_id": a.opts.ServerID, "display_name": value.DisplayName, "channels_public": false, "federated_membership": a.opts.FederatedMembership})
}

func (a *API) newJoinChallenge(w http.ResponseWriter, r *http.Request) {
	if !a.limitRequest(w, r, "federated-join", 20) {
		return
	}
	var req joinChallengeRequest
	if !a.decode(w, r, &req) {
		return
	}
	if a.opts.RemoteMembers == nil || a.opts.FetchHomeProfile == nil || a.opts.CommitHomeDescriptor == nil || a.opts.SignCommunityChallenge == nil {
		a.fail(w, r, 503, "unavailable", "Federated membership is unavailable", nil)
		return
	}
	communityView, err := a.opts.Communities.Public(r.Context())
	if err != nil || communityView.ID != r.PathValue("community_id") {
		a.fail(w, r, 404, "not_found", "Community not found", nil)
		return
	}
	root, err := base64.RawURLEncoding.DecodeString(req.RootPublicKey)
	if err != nil || len(root) != 32 {
		a.fail(w, r, 400, "malformed_request", "Invalid root public key", nil)
		return
	}
	userID, err := useridentity.UserID(root)
	if err != nil {
		a.fail(w, r, 400, "malformed_request", "Invalid root public key", nil)
		return
	}
	if a.opts.FederatedMembership == "closed" && !a.hasMembership(r.Context(), userID) {
		a.fail(w, r, 403, "membership_closed", "Federated membership is closed", nil)
		return
	}
	payload, err := base64.RawURLEncoding.DecodeString(req.HomeServerDescriptor.PayloadCBOR)
	if err != nil || len(payload) == 0 || len(payload) > 16<<10 {
		a.fail(w, r, 400, "malformed_request", "Invalid home server descriptor", nil)
		return
	}
	signature, err := base64.RawURLEncoding.DecodeString(req.HomeServerDescriptor.Signature)
	if err != nil || len(signature) != 64 {
		a.fail(w, r, 400, "malformed_request", "Invalid home server descriptor", nil)
		return
	}
	descriptor, err := serverdescriptor.Verify(payload, signature, uint64(time.Now().Unix()))
	if err != nil {
		a.fail(w, r, 400, "home_profile_invalid", "Home server descriptor is invalid", nil)
		return
	}
	if !a.allowWindow(w, r, "federated-home-lookup", descriptor.ServerID, 120, time.Minute) {
		return
	}
	if err := a.opts.CommitHomeDescriptor(payload, signature, uint64(time.Now().Unix())); err != nil {
		a.fail(w, r, 503, "home_server_unavailable", "Home server descriptor could not be stored", nil)
		return
	}
	var challengeID [16]byte
	var nonce [32]byte
	if _, err := rand.Read(challengeID[:]); err != nil {
		a.fail(w, r, 503, "resource_limit", "Could not create join challenge", nil)
		return
	}
	if _, err := rand.Read(nonce[:]); err != nil {
		a.fail(w, r, 503, "resource_limit", "Could not create join challenge", nil)
		return
	}
	now := uint64(time.Now().Unix())
	challenge := useridentity.CommunityJoinChallenge{CommunityServerID: a.opts.ServerID, CommunityID: communityView.ID, UserID: userID, HomeServerID: descriptor.ServerID,
		RootPublicKey: root, CommunityServerRootPublicKey: a.opts.ServerRootPublic, ChallengeID: challengeID, Nonce: nonce, IssuedAt: now, ExpiresAt: now + 120}
	signedBytes := append([]byte(useridentity.CommunityJoinChallengeDomain), useridentity.CommunityJoinChallengePayload(challenge)...)
	challenge.ServerSignature = a.opts.SignCommunityChallenge(signedBytes)
	if len(challenge.ServerSignature) != 64 {
		a.fail(w, r, 500, "internal_error", "Could not sign join challenge", nil)
		return
	}
	a.joinMu.Lock()
	a.pruneJoinChallengesLocked(now)
	active := 0
	for _, entry := range a.joinChallenges {
		if entry.challenge.UserID == userID {
			active++
		}
	}
	if len(a.joinChallenges) >= 10000 || active >= 5 {
		a.joinMu.Unlock()
		a.fail(w, r, 429, "resource_limit", "Too many active join challenges", nil)
		return
	}
	a.joinChallenges[string(challengeID[:])] = pendingJoin{challenge: challenge, descriptor: descriptor}
	a.joinMu.Unlock()
	writeJSON(w, 200, map[string]any{"version": 1, "community_server_id": challenge.CommunityServerID, "community_id": challenge.CommunityID, "user_id": challenge.UserID, "root_public_key": b64(root), "home_server_id": challenge.HomeServerID,
		"challenge_id": b64(challengeID[:]), "nonce": b64(nonce[:]), "issued_at": now, "expires_at": now + 120, "community_server_root_public_key": b64(a.opts.ServerRootPublic), "server_signature": b64(challenge.ServerSignature)})
}

func (a *API) completeJoin(w http.ResponseWriter, r *http.Request) {
	var req joinCompleteRequest
	if !a.decode(w, r, &req) {
		return
	}
	id, err := base64.RawURLEncoding.DecodeString(req.ChallengeID)
	if err != nil || len(id) != 16 {
		a.fail(w, r, 409, "challenge_expired", "Challenge is unavailable", nil)
		return
	}
	a.joinMu.Lock()
	pending, ok := a.joinChallenges[string(id)]
	delete(a.joinChallenges, string(id))
	a.joinMu.Unlock()
	if !ok || pending.challenge.CommunityID != r.PathValue("community_id") || uint64(time.Now().Unix()) >= pending.challenge.ExpiresAt {
		a.fail(w, r, 409, "challenge_expired", "Challenge is unavailable", nil)
		return
	}
	sig, err := base64.RawURLEncoding.DecodeString(req.Signature)
	if err != nil || useridentity.VerifyCommunityJoin(pending.challenge.RootPublicKey, pending.challenge, sig) != nil {
		a.fail(w, r, 400, "proof_invalid", "Join proof is invalid", nil)
		return
	}
	if a.opts.FederatedMembership == "closed" && !a.hasMembership(r.Context(), pending.challenge.UserID) {
		a.fail(w, r, 403, "membership_closed", "Federated membership is closed", nil)
		return
	}
	profile, err := a.opts.FetchHomeProfile(r.Context(), pending.descriptor, pending.challenge.UserID, pending.challenge.Nonce[:])
	if err != nil {
		var invalid *HomeProfileInvalidError
		if errors.As(err, &invalid) {
			a.fail(w, r, 403, "home_profile_invalid", "Home profile does not satisfy the protocol", nil)
			return
		}
		var remote federation.RemoteError
		if errors.As(err, &remote) && remote.Code == 4 {
			a.fail(w, r, 403, "home_profile_invalid", "Home account is unavailable or disabled", nil)
			return
		}
		slog.Warn("home profile lookup failed during federated join", "home_server_id", pending.challenge.HomeServerID, "error", err)
		a.fail(w, r, 503, "home_server_unavailable", "Home server could not verify the account", nil)
		return
	}
	if profile.UserID != pending.challenge.UserID || profile.HomeServerID != pending.challenge.HomeServerID || !bytesEqual(profile.HomeRootPublicKey, pending.descriptor.RootPublicKey) || !bytesEqual(profile.UserRootPublicKey, pending.challenge.RootPublicKey) {
		a.fail(w, r, 403, "home_profile_invalid", "Home profile does not match the join proof", nil)
		return
	}
	profile.ProfileObservedAtMS = time.Now().UTC().UnixMilli()
	profile.HomeDescriptorPayload = append([]byte(nil), pending.descriptor.Payload...)
	profile.HomeDescriptorSignature = append([]byte(nil), pending.descriptor.Signature...)
	created, err := a.opts.RemoteMembers.JoinFederated(r.Context(), profile, profile.ProfileObservedAtMS)
	if err != nil {
		a.fail(w, r, 500, "internal_error", "Could not store membership", nil)
		return
	}
	token, expires, err := a.sessions.createScoped(profile.UserID, pending.challenge.CommunityID, true)
	if err != nil {
		a.fail(w, r, 503, "resource_limit", "Could not create community session", nil)
		return
	}
	status := http.StatusCreated
	if !created {
		status = http.StatusOK
	}
	joinedAt, role, joinErr := a.opts.RemoteMembers.GetFederatedMembership(r.Context(), pending.challenge.CommunityID, profile.UserID)
	if joinErr != nil {
		a.fail(w, r, 500, "internal_error", "Could not read membership", nil)
		return
	}
	if current, e := a.opts.Communities.Get(r.Context(), profile.UserID); e == nil && current.MemberRole != nil {
		role = *current.MemberRole
	}
	writeJSON(w, status, map[string]any{"membership": membershipJSONAt(pending.challenge.CommunityID, profile, role, joinedAt), "session": map[string]any{"token": token, "created_at_ms": time.Now().UTC().UnixMilli(), "expires_at_ms": expires.UnixMilli()}})
}

func (a *API) hasMembership(ctx context.Context, userID string) bool {
	_, err := a.opts.Communities.Get(ctx, userID)
	return err == nil
}
func (a *API) pruneJoinChallengesLocked(now uint64) {
	for key, value := range a.joinChallenges {
		if now >= value.challenge.ExpiresAt {
			delete(a.joinChallenges, key)
		}
	}
}
func bytesEqual(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	var d byte
	for i := range a {
		d |= a[i] ^ b[i]
	}
	return d == 0
}
func membershipJSON(communityID string, p useraccount.RemoteProfile, role community.Role) map[string]any {
	return membershipJSONAt(communityID, p, role, p.ProfileObservedAtMS)
}
func membershipJSONAt(communityID string, p useraccount.RemoteProfile, role community.Role, joinedAt int64) map[string]any {
	return map[string]any{"community_id": communityID, "user_id": p.UserID, "home_server_id": p.HomeServerID, "role": role, "joined_at_ms": joinedAt, "profile": remoteProfileJSON(p)}
}
func remoteProfileJSON(p useraccount.RemoteProfile) map[string]any {
	return map[string]any{"user_id": p.UserID, "home_server_id": p.HomeServerID, "username": p.Username, "display_name": p.DisplayName, "bio": p.Bio, "registered_at_ms": p.RegisteredAtMS, "profile_updated_at_ms": p.ProfileUpdatedAtMS, "account_status": "active", "avatar_available": p.AvatarRef != nil, "profile_observed_at_ms": p.ProfileObservedAtMS}
}

func (a *API) getFederatedMembership(w http.ResponseWriter, r *http.Request) {
	profile, err := a.opts.RemoteMembers.GetRemoteProfile(r.Context(), principalFrom(r).UserID)
	if err != nil {
		a.fail(w, r, 404, "membership_removed", "Membership is unavailable", nil)
		return
	}
	joinedAt, role, err := a.opts.RemoteMembers.GetFederatedMembership(r.Context(), r.PathValue("community_id"), principalFrom(r).UserID)
	if err != nil {
		a.fail(w, r, 404, "membership_removed", "Membership is unavailable", nil)
		return
	}
	writeJSON(w, 200, membershipJSONAt(r.PathValue("community_id"), profile, role, joinedAt))
}

func (a *API) getFederatedMember(w http.ResponseWriter, r *http.Request) {
	userID := r.PathValue("user_id")
	if _, err := a.opts.Communities.Get(r.Context(), userID); err != nil {
		a.fail(w, r, 404, "profile_unavailable", "Member profile is unavailable", nil)
		return
	}
	profile, err := a.opts.RemoteMembers.GetRemoteProfile(r.Context(), userID)
	if err == nil {
		writeJSON(w, 200, remoteProfileJSON(profile))
		return
	}
	account, localErr := a.opts.Accounts.GetProfile(r.Context(), userID)
	if localErr != nil {
		a.fail(w, r, 404, "profile_unavailable", "Member profile is unavailable", nil)
		return
	}
	writeJSON(w, 200, map[string]any{"user_id": account.UserID, "home_server_id": account.HomeServerID, "username": account.Username, "display_name": account.DisplayName, "bio": account.Bio, "registered_at_ms": account.RegisteredAt * 1000, "profile_updated_at_ms": account.ProfileUpdatedAt * 1000, "account_status": account.Status, "avatar_available": account.AvatarRef != nil, "profile_observed_at_ms": time.Now().UTC().UnixMilli()})
}

func (a *API) refreshFederatedMember(w http.ResponseWriter, r *http.Request) {
	if !a.allowWindow(w, r, "federated-profile-refresh", principalFrom(r).UserID, 30, time.Minute) {
		return
	}
	var req struct{}
	if !a.decode(w, r, &req) {
		return
	}
	if a.opts.RemoteMembers == nil || a.opts.FetchHomeProfile == nil {
		a.fail(w, r, 503, "home_server_unavailable", "Profile refresh is unavailable", nil)
		return
	}
	userID := r.PathValue("user_id")
	if _, err := a.opts.Communities.Get(r.Context(), userID); err != nil {
		a.fail(w, r, 404, "profile_unavailable", "Member profile is unavailable", nil)
		return
	}
	old, err := a.opts.RemoteMembers.GetRemoteProfile(r.Context(), userID)
	if err != nil {
		a.fail(w, r, 404, "profile_unavailable", "Member profile is unavailable", nil)
		return
	}
	d, err := serverdescriptor.Verify(old.HomeDescriptorPayload, old.HomeDescriptorSignature, uint64(time.Now().Unix()))
	if err != nil || d.ServerID != old.HomeServerID || !bytesEqual(d.RootPublicKey, old.HomeRootPublicKey) {
		a.fail(w, r, 503, "home_server_unavailable", "Verified home route is unavailable", nil)
		return
	}
	if !a.allowWindow(w, r, "federated-home-lookup", d.ServerID, 120, time.Minute) {
		return
	}
	nonce := make([]byte, 32)
	if _, err := rand.Read(nonce); err != nil {
		a.fail(w, r, 503, "resource_limit", "Could not create profile request", nil)
		return
	}
	updated, err := a.opts.FetchHomeProfile(r.Context(), d, userID, nonce)
	if err != nil {
		var invalid *HomeProfileInvalidError
		if errors.As(err, &invalid) {
			a.fail(w, r, 502, "home_profile_invalid", "Home profile does not satisfy the protocol", nil)
			return
		}
		var remote federation.RemoteError
		if errors.As(err, &remote) && remote.Code == 4 {
			a.fail(w, r, 502, "home_profile_invalid", "Home profile is no longer available", nil)
		} else {
			a.fail(w, r, 503, "home_server_unavailable", "Home server could not refresh this profile", nil)
		}
		return
	}
	if updated.UserID != old.UserID || updated.HomeServerID != old.HomeServerID || !bytesEqual(updated.UserRootPublicKey, old.UserRootPublicKey) || !bytesEqual(updated.HomeRootPublicKey, old.HomeRootPublicKey) {
		a.fail(w, r, 502, "home_profile_invalid", "Home profile identity changed", nil)
		return
	}
	updated.HomeDescriptorPayload = old.HomeDescriptorPayload
	updated.HomeDescriptorSignature = old.HomeDescriptorSignature
	updated.ProfileObservedAtMS = time.Now().UTC().UnixMilli()
	communityView, _ := a.opts.Communities.Public(r.Context())
	if _, err := a.opts.RemoteMembers.JoinFederated(r.Context(), updated, updated.ProfileObservedAtMS); err != nil {
		a.fail(w, r, 500, "internal_error", "Could not update profile snapshot", nil)
		return
	}
	_ = communityView
	writeJSON(w, 200, remoteProfileJSON(updated))
}

func (a *API) getFederatedAvatar(w http.ResponseWriter, r *http.Request) {
	userID := r.PathValue("user_id")
	if _, err := a.opts.Communities.Get(r.Context(), userID); err != nil {
		a.fail(w, r, 404, "profile_unavailable", "Member avatar is unavailable", nil)
		return
	}
	profile, err := a.opts.RemoteMembers.GetRemoteProfile(r.Context(), userID)
	if err == nil && profile.AvatarRef != nil && profile.AvatarMediaType != nil {
		etag := `"` + base64.RawURLEncoding.EncodeToString(profile.AvatarSHA256) + `"`
		w.Header().Set("ETag", etag)
		w.Header().Set("Content-Type", *profile.AvatarMediaType)
		w.Header().Set("Cache-Control", "private, max-age=300")
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(profile.AvatarBytes)
		return
	}
	account, err := a.opts.Accounts.GetProfile(r.Context(), userID)
	if err != nil || account.AvatarRef == nil {
		a.fail(w, r, 404, "profile_unavailable", "Member avatar is unavailable", nil)
		return
	}
	image, err := a.opts.Accounts.GetAvatar(r.Context(), *account.AvatarRef)
	if err != nil {
		a.fail(w, r, 404, "profile_unavailable", "Member avatar is unavailable", nil)
		return
	}
	w.Header().Set("Content-Type", image.MediaType)
	w.Header().Set("ETag", `"`+base64.RawURLEncoding.EncodeToString(image.Digest)+`"`)
	w.Header().Set("Cache-Control", "private, max-age=300")
	w.WriteHeader(200)
	_, _ = w.Write(image.Bytes)
}
func (a *API) leaveFederatedMembership(w http.ResponseWriter, r *http.Request) {
	err := a.opts.RemoteMembers.LeaveFederated(r.Context(), r.PathValue("community_id"), principalFrom(r).UserID)
	if err != nil {
		a.fail(w, r, 500, "internal_error", "Could not leave community", nil)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) newCommunityWSTicket(w http.ResponseWriter, r *http.Request) {
	value, expires, err := a.sessions.newScopedTicket(principalFrom(r).UserID, r.PathValue("community_id"), true)
	if err != nil {
		a.fail(w, r, 503, "resource_limit", "Cannot allocate a WebSocket ticket", nil)
		return
	}
	writeJSON(w, 200, map[string]any{"ticket": value, "expires_at_ms": expires.UnixMilli()})
}

func (a *API) logoutCommunity(w http.ResponseWriter, r *http.Request) {
	value := strings.TrimPrefix(strings.TrimSpace(r.Header.Get("Authorization")), "Bearer ")
	a.sessions.revoke(value)
	w.WriteHeader(http.StatusNoContent)
}
