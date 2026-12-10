package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/Lord-Jakub/Acord/internal/identity"
	"github.com/Lord-Jakub/Acord/internal/useridentity"
	libcrypto "github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
)

type processNode struct {
	config, passfile, statePath, serverID, addr, apiAddr string
	cmd                                                  *exec.Cmd
}

type processChallengeJSON struct {
	Version             uint64 `json:"version"`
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

func TestThreeIndependentServerProcessesExchangeAndPersistDescriptors(t *testing.T) {
	root := t.TempDir()
	a := newProcessNode(t, root, "a", nil)
	startProcessNode(t, a)
	b := newProcessNode(t, root, "b", []string{a.addr})
	startProcessNode(t, b)
	c := newProcessNode(t, root, "c", []string{b.addr})
	startProcessNode(t, c)
	waitForDescriptors(t, c.statePath, a.serverID, b.serverID)
	waitForBinding(t, a.statePath, c.serverID)
	verifyFederatedJourney(t, a, b)
	verifyFederatedJourney(t, b, a)
	d := newProcessNodeWithDeny(t, root, "d", []string{b.addr}, []string{a.serverID})
	startProcessNode(t, d)
	waitForDescriptors(t, d.statePath, a.serverID, b.serverID)
	time.Sleep(500 * time.Millisecond)
	if processStateHasBinding(t, a.statePath, d.serverID) {
		t.Fatalf("denied introduced server %s established a connection to A", d.serverID)
	}
	stopProcessNode(t, d)
	stopProcessNode(t, c)
	startProcessNode(t, c)
	waitForDescriptors(t, c.statePath, a.serverID, b.serverID)
	stopProcessNode(t, c)
	stopProcessNode(t, b)
	stopProcessNode(t, a)
}

func TestFederatedJoinDialsUnconnectedHomeServerInBothDirections(t *testing.T) {
	root := t.TempDir()
	a := newProcessNode(t, root, "home-a", nil)
	b := newProcessNode(t, root, "community-b", nil)
	t.Cleanup(func() {
		for _, node := range []*processNode{a, b} {
			if node.cmd != nil && node.cmd.Process != nil {
				_ = node.cmd.Process.Kill()
				_ = node.cmd.Wait()
			}
		}
	})
	startProcessNode(t, a)
	startProcessNode(t, b)
	verifyFederatedJourney(t, a, b)
	stopProcessNode(t, b)
	stopProcessNode(t, a)

	c := newProcessNode(t, root, "home-b", nil)
	d := newProcessNode(t, root, "community-a", nil)
	t.Cleanup(func() {
		for _, node := range []*processNode{c, d} {
			if node.cmd != nil && node.cmd.Process != nil {
				_ = node.cmd.Process.Kill()
				_ = node.cmd.Wait()
			}
		}
	})
	startProcessNode(t, c)
	startProcessNode(t, d)
	verifyFederatedJourney(t, c, d)
	stopProcessNode(t, d)
	stopProcessNode(t, c)
}

func newProcessNode(t *testing.T, root, name string, seeds []string) *processNode {
	return newProcessNodeWithDeny(t, root, name, seeds, nil)
}

func newProcessNodeWithDeny(t *testing.T, root, name string, seeds, deny []string) *processNode {
	t.Helper()
	if seeds == nil {
		seeds = []string{}
	}
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	rootSeed, hostSeed := make([]byte, 32), make([]byte, 32)
	if _, err := rand.Read(rootSeed); err != nil {
		t.Fatal(err)
	}
	if _, err := rand.Read(hostSeed); err != nil {
		t.Fatal(err)
	}
	rootKey := ed25519.NewKeyFromSeed(rootSeed)
	serverID, err := identity.ServerID(rootKey[32:])
	if err != nil {
		t.Fatal(err)
	}
	hostKey, err := libcrypto.UnmarshalEd25519PrivateKey(ed25519.NewKeyFromSeed(hostSeed))
	if err != nil {
		t.Fatal(err)
	}
	peerID, err := peer.IDFromPrivateKey(hostKey)
	if err != nil {
		t.Fatal(err)
	}
	peerPort := freePort(t)
	healthPort := freePort(t)
	apiPort := freePort(t)
	keyPath := filepath.Join(dir, "identity.key")
	passfile := filepath.Join(dir, "identity.pass")
	statePath := keyPath + ".peers.json"
	pass := []byte("milestone-four-process-test")
	if err := identity.WriteKeystore(keyPath, identity.Secrets{RootSeed: rootSeed, HostSeed: hostSeed}, pass, true); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(passfile, pass, 0600); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(dir, "server.json")
	network := map[string]any{"listen_multiaddrs": []string{fmt.Sprintf("/ip4/127.0.0.1/tcp/%d", peerPort)}, "bootstrap_peers": seeds, "peer_state_path": statePath, "allow_private_peer_routes": true, "peer_exchange_enabled": true, "auto_connect_discovered_peers": true}
	if len(deny) > 0 {
		network["peer_policy"] = map[string]any{"denylist_server_ids": deny, "allowlist_server_ids": []string{}, "pinned_peers": []any{}}
	}
	cfg := map[string]any{"config_version": 4, "identity": map[string]any{"keystore_path": keyPath}, "storage": map[string]any{"database_path": filepath.Join(dir, "private", "accounts.sqlite")},
		"registration": map[string]any{"mode": "open"}, "client_api": map[string]any{"listen_address": fmt.Sprintf("127.0.0.1:%d", apiPort)},
		"community": map[string]any{"display_name": name, "federated_membership": "open"}, "network": network,
		"health": map[string]any{"listen_address": fmt.Sprintf("127.0.0.1:%d", healthPort)}}
	encoded, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, encoded, 0600); err != nil {
		t.Fatal(err)
	}
	return &processNode{config: configPath, passfile: passfile, statePath: statePath, serverID: serverID, addr: fmt.Sprintf("/ip4/127.0.0.1/tcp/%d/p2p/%s", peerPort, peerID), apiAddr: fmt.Sprintf("http://127.0.0.1:%d", apiPort)}
}

func verifyFederatedJourney(t *testing.T, home, communityNode *processNode) {
	t.Helper()
	homeURL, communityURL := home.apiAddr, communityNode.apiAddr
	user, _, err := useridentity.New()
	if err != nil {
		t.Fatal(err)
	}
	defer user.Destroy()
	onlyStoredMessage := "only stored at the community host for " + user.UserID()
	intent := useridentity.RegistrationIntent{RootPublicKey: user.PublicKey(), Username: "federated_tester"}
	var registrationChallenge processChallengeJSON
	responseJSON(t, homeURL, "POST", "/api/v1/auth/registration-challenges", map[string]any{"root_public_key": rawURL(user.PublicKey()), "username": intent.Username}, "", &registrationChallenge)
	challenge := decodeProcessUserChallenge(t, registrationChallenge)
	regSig, err := user.SignRegistration(challenge, intent, home.serverID, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var account any
	responseJSON(t, homeURL, "POST", "/api/v1/auth/registrations", map[string]any{"challenge_id": registrationChallenge.ChallengeID, "signature": rawURL(regSig)}, "", &account)
	var loginChallenge processChallengeJSON
	responseJSON(t, homeURL, "POST", "/api/v1/auth/login-challenges", map[string]any{"root_public_key": rawURL(user.PublicKey())}, "", &loginChallenge)
	login := decodeProcessUserChallenge(t, loginChallenge)
	loginSig, err := user.SignLogin(login, home.serverID, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var homeSession struct {
		Token string `json:"token"`
	}
	responseJSON(t, homeURL, "POST", "/api/v1/auth/sessions", map[string]any{"challenge_id": loginChallenge.ChallengeID, "signature": rawURL(loginSig)}, "", &homeSession)
	var descriptor struct {
		Payload   string `json:"payload_cbor"`
		Signature string `json:"signature"`
	}
	responseJSON(t, homeURL, "GET", "/api/v2/server/descriptor", nil, "", &descriptor)
	var communityInfo struct {
		CommunityID string `json:"community_id"`
		ServerID    string `json:"community_server_id"`
	}
	responseJSON(t, communityURL, "GET", "/api/v2/community", nil, "", &communityInfo)
	var joinChallenge map[string]any
	responseJSON(t, communityURL, "POST", "/api/v2/communities/"+communityInfo.CommunityID+"/join-challenges", map[string]any{"root_public_key": rawURL(user.PublicKey()), "home_server_descriptor": map[string]any{"payload_cbor": descriptor.Payload, "signature": descriptor.Signature}}, "", &joinChallenge)
	challengeValue := func(key string) string { v, _ := joinChallenge[key].(string); return v }
	number := func(key string) uint64 { v, _ := joinChallenge[key].(float64); return uint64(v) }
	join := useridentity.CommunityJoinChallenge{CommunityServerID: challengeValue("community_server_id"), CommunityID: challengeValue("community_id"), UserID: challengeValue("user_id"), HomeServerID: challengeValue("home_server_id"), RootPublicKey: decodeProcessURL(t, challengeValue("root_public_key")), CommunityServerRootPublicKey: decodeProcessURL(t, challengeValue("community_server_root_public_key")), IssuedAt: number("issued_at"), ExpiresAt: number("expires_at"), ServerSignature: decodeProcessURL(t, challengeValue("server_signature"))}
	copy(join.ChallengeID[:], decodeProcessURL(t, challengeValue("challenge_id")))
	copy(join.Nonce[:], decodeProcessURL(t, challengeValue("nonce")))
	proof, err := user.SignCommunityJoin(join, time.Now())
	if err != nil {
		derived, _ := identity.ServerID(join.CommunityServerRootPublicKey)
		valid := ed25519.Verify(join.CommunityServerRootPublicKey, append([]byte(useridentity.CommunityJoinChallengeDomain), useridentity.CommunityJoinChallengePayload(join)...), join.ServerSignature)
		t.Fatalf("join challenge verification: %v; signature_valid=%t; server=%s root-derived=%s; user=%s identity=%s; root_matches=%t; issued=%d expires=%d", err, valid, join.CommunityServerID, derived, join.UserID, user.UserID(), bytes.Equal(join.RootPublicKey, user.PublicKey()), join.IssuedAt, join.ExpiresAt)
	}
	var joined struct {
		Session struct {
			Token string `json:"token"`
		} `json:"session"`
	}
	responseJSON(t, communityURL, "POST", "/api/v2/communities/"+communityInfo.CommunityID+"/memberships", map[string]any{"challenge_id": challengeValue("challenge_id"), "signature": rawURL(proof)}, "", &joined)
	var channels []struct {
		ID string `json:"channel_id"`
	}
	responseJSON(t, communityURL, "GET", "/api/v2/communities/"+communityInfo.CommunityID+"/channels", nil, joined.Session.Token, &channels)
	if len(channels) == 0 {
		t.Fatal("community server returned no channel")
	}
	var sent map[string]any
	messagePath := fmt.Sprintf("/api/v2/communities/%s/channels/%s/messages", communityInfo.CommunityID, channels[0].ID)
	responseJSONWithHeader(t, communityURL, "POST", messagePath, map[string]any{"body": onlyStoredMessage}, joined.Session.Token, "Idempotency-Key", "d5318a6e-0e19-4e15-8d7f-7d501e820a7a", &sent)
	var history struct {
		Items []struct {
			Body *string `json:"body"`
		} `json:"items"`
	}
	responseJSON(t, communityURL, "GET", messagePath+"?limit=100", nil, joined.Session.Token, &history)
	found := false
	for _, m := range history.Items {
		if m.Body != nil && *m.Body == onlyStoredMessage {
			found = true
		}
	}
	if !found {
		t.Fatal("community did not return federated message")
	}
	var homeChannels []struct {
		ID string `json:"channel_id"`
	}
	responseJSON(t, homeURL, "GET", "/api/v1/channels", nil, homeSession.Token, &homeChannels)
	var homeHistory struct {
		Items []struct {
			Body *string `json:"body"`
		} `json:"items"`
	}
	responseJSON(t, homeURL, "GET", fmt.Sprintf("/api/v1/channels/%s/messages?limit=100", homeChannels[0].ID), nil, homeSession.Token, &homeHistory)
	for _, m := range homeHistory.Items {
		if m.Body != nil && *m.Body == onlyStoredMessage {
			t.Fatal("home server received the remote community message")
		}
	}
	stopProcessNode(t, communityNode)
	startProcessNode(t, communityNode)
	var restartedCommunity struct {
		CommunityID string `json:"community_id"`
	}
	responseJSON(t, communityURL, "GET", "/api/v2/community", nil, "", &restartedCommunity)
	var renewedChallenge map[string]any
	responseJSON(t, communityURL, "POST", "/api/v2/communities/"+restartedCommunity.CommunityID+"/join-challenges", map[string]any{"root_public_key": rawURL(user.PublicKey()), "home_server_descriptor": map[string]any{"payload_cbor": descriptor.Payload, "signature": descriptor.Signature}}, "", &renewedChallenge)
	field := func(key string) string { v, _ := renewedChallenge[key].(string); return v }
	renewedNumber := func(key string) uint64 { v, _ := renewedChallenge[key].(float64); return uint64(v) }
	renewal := useridentity.CommunityJoinChallenge{CommunityServerID: field("community_server_id"), CommunityID: field("community_id"), UserID: field("user_id"), HomeServerID: field("home_server_id"), RootPublicKey: decodeProcessURL(t, field("root_public_key")), CommunityServerRootPublicKey: decodeProcessURL(t, field("community_server_root_public_key")), IssuedAt: renewedNumber("issued_at"), ExpiresAt: renewedNumber("expires_at"), ServerSignature: decodeProcessURL(t, field("server_signature"))}
	copy(renewal.ChallengeID[:], decodeProcessURL(t, field("challenge_id")))
	copy(renewal.Nonce[:], decodeProcessURL(t, field("nonce")))
	renewedProof, err := user.SignCommunityJoin(renewal, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var renewedSession struct {
		Session struct {
			Token string `json:"token"`
		} `json:"session"`
	}
	responseJSON(t, communityURL, "POST", "/api/v2/communities/"+restartedCommunity.CommunityID+"/memberships", map[string]any{"challenge_id": field("challenge_id"), "signature": rawURL(renewedProof)}, "", &renewedSession)
	var afterRestart struct {
		Items []struct {
			Body *string `json:"body"`
		} `json:"items"`
	}
	responseJSON(t, communityURL, "GET", messagePath+"?limit=100", nil, renewedSession.Session.Token, &afterRestart)
	foundAfterRestart := false
	for _, m := range afterRestart.Items {
		if m.Body != nil && *m.Body == onlyStoredMessage {
			foundAfterRestart = true
		}
	}
	if !foundAfterRestart {
		t.Fatal("community message history did not survive server restart")
	}
}

func processStateHasBinding(t *testing.T, path, serverID string) bool {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var state struct {
		Bindings []struct {
			ServerID string `json:"server_id"`
		} `json:"bindings"`
	}
	if err := json.Unmarshal(data, &state); err != nil {
		t.Fatal(err)
	}
	for _, binding := range state.Bindings {
		if binding.ServerID == serverID {
			return true
		}
	}
	return false
}

func waitForBinding(t *testing.T, path, serverID string) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if processStateHasBinding(t, path, serverID) {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("server %s never authenticated a connection from %s", path, serverID)
}

func startProcessNode(t *testing.T, n *processNode) {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(executable, "-test.run=^TestServerProcessHelper$")
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	cmd.Env = append(os.Environ(), "ACORD_SERVER_HELPER=1", "ACORD_TEST_CONFIG="+n.config, "ACORD_TEST_PASSFILE="+n.passfile)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	n.cmd = cmd
	var healthAddr string
	var cfg struct {
		Health struct {
			ListenAddress string `json:"listen_address"`
		} `json:"health"`
	}
	data, err := os.ReadFile(n.config)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	healthAddr = cfg.Health.ListenAddress
	deadline := time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		response, e := http.Get("http://" + healthAddr + "/readyz")
		if e == nil {
			response.Body.Close()
			if response.StatusCode == 200 {
				return
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	t.Fatalf("server %s never became ready: %s", n.serverID, output.String())
}

func stopProcessNode(t *testing.T, n *processNode) {
	t.Helper()
	if n.cmd == nil {
		return
	}
	_ = n.cmd.Process.Signal(syscall.SIGTERM)
	done := make(chan error, 1)
	go func() { done <- n.cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("server process shutdown: %v", err)
		}
	case <-time.After(10 * time.Second):
		_ = n.cmd.Process.Kill()
		t.Fatal("server process did not stop")
	}
	n.cmd = nil
}

func waitForDescriptors(t *testing.T, path string, expected ...string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(path)
		if err == nil {
			var state struct {
				Descriptors []struct {
					ServerID string `json:"server_id"`
				} `json:"descriptors"`
			}
			if json.Unmarshal(data, &state) == nil {
				found := map[string]bool{}
				for _, entry := range state.Descriptors {
					found[entry.ServerID] = true
				}
				ok := true
				for _, id := range expected {
					if !found[id] {
						ok = false
					}
				}
				if ok {
					return
				}
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	data, _ := os.ReadFile(path)
	t.Fatalf("peer state %s did not retain descriptors %v: %s", path, expected, data)
}

func freePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()
	return port
}

func responseJSON(t *testing.T, origin, method, path string, body any, token string, dest any) {
	responseJSONWithHeader(t, origin, method, path, body, token, "", "", dest)
}

func responseJSONWithHeader(t *testing.T, origin, method, path string, body any, token, header, value string, dest any) {
	t.Helper()
	var requestBody []byte
	if body != nil {
		var err error
		requestBody, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	request, err := http.NewRequest(method, origin+path, bytes.NewReader(requestBody))
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	if header != "" {
		request.Header.Set(header, value)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, 2<<20))
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		t.Fatalf("%s %s status=%d body=%s", method, path, response.StatusCode, data)
	}
	if dest != nil {
		if err := json.Unmarshal(data, dest); err != nil {
			t.Fatalf("decode %s %s response: %v (%s)", method, path, err, data)
		}
	}
}

func decodeProcessUserChallenge(t *testing.T, value processChallengeJSON) useridentity.UserChallenge {
	t.Helper()
	challengeID := decodeProcessURL(t, value.ChallengeID)
	nonce := decodeProcessURL(t, value.Nonce)
	root := decodeProcessURL(t, value.RootPublicKey)
	serverRoot := decodeProcessURL(t, value.ServerRootPublicKey)
	signature := decodeProcessURL(t, value.ServerSignature)
	if len(challengeID) != 16 || len(nonce) != 32 || len(root) != 32 || len(serverRoot) != 32 || len(signature) != 64 {
		t.Fatal("server returned wrong-sized identity challenge fields")
	}
	var id [16]byte
	var n [32]byte
	copy(id[:], challengeID)
	copy(n[:], nonce)
	return useridentity.UserChallenge{ChallengeID: id, Nonce: n, RootPublicKey: root, ServerID: value.ServerID, UserID: value.UserID, Purpose: value.Purpose, IssuedAt: value.IssuedAt, ExpiresAt: value.ExpiresAt, ServerRootPublicKey: serverRoot, ServerSignature: signature}
}

func rawURL(data []byte) string { return base64.RawURLEncoding.EncodeToString(data) }
func decodeProcessURL(t *testing.T, value string) []byte {
	t.Helper()
	data, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
