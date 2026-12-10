//go:build js && wasm

// Package main exposes the existing Go identity and vault logic to the shared
// frontend. Long-lived private key state remains inside this Go WebAssembly
// instance; JavaScript receives only public metadata and signatures.
package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"syscall/js"
	"time"

	"github.com/Lord-Jakub/Acord/internal/clientvault"
	"github.com/Lord-Jakub/Acord/internal/useridentity"
)

var active *useridentity.Identity

func main() {
	api := js.Global().Get("Object").New()
	api.Set("call", js.FuncOf(call))
	js.Global().Set("AcordIdentity", api)
	js.Global().Set("AcordIdentityReady", true)
	select {}
}

func call(_ js.Value, args []js.Value) (result any) {
	defer func() {
		if recovered := recover(); recovered != nil {
			result = encode(map[string]any{"error": "identity operation failed"})
		}
	}()
	if len(args) != 2 {
		return encode(map[string]any{"error": "invalid call"})
	}
	method := args[0].String()
	var payload map[string]json.RawMessage
	if err := json.Unmarshal([]byte(args[1].String()), &payload); err != nil {
		return encode(map[string]any{"error": "invalid operation data"})
	}
	var value any
	var err error
	switch method {
	case "create":
		value, err = createIdentity()
	case "public":
		if active == nil {
			err = errors.New("unlock the identity first")
		} else {
			value = identityInfo(active, "")
		}
	case "restore":
		value, err = restoreIdentity(readString(payload, "phrase"))
	case "unlock":
		value, err = unlock(payload)
	case "encryptVault":
		value, err = encryptVault(payload)
	case "encryptCache":
		value, err = cacheRecord(payload, true)
	case "decryptCache":
		value, err = cacheRecord(payload, false)
	case "signRegistration":
		value, err = signRegistration(payload)
	case "signLogin":
		value, err = signLogin(payload)
	case "signCommunityJoin":
		value, err = signCommunityJoin(payload)
	case "lock":
		if active != nil {
			active.Destroy()
			active = nil
		}
		value = map[string]any{"locked": true}
	default:
		err = errors.New("unsupported identity operation")
	}
	if err != nil {
		return encode(map[string]any{"error": err.Error()})
	}
	return encode(value)
}

type communityJoinChallengeJSON struct {
	CommunityServerID            string `json:"community_server_id"`
	CommunityID                  string `json:"community_id"`
	UserID                       string `json:"user_id"`
	HomeServerID                 string `json:"home_server_id"`
	RootPublicKey                string `json:"root_public_key"`
	CommunityServerRootPublicKey string `json:"community_server_root_public_key"`
	ChallengeID                  string `json:"challenge_id"`
	Nonce                        string `json:"nonce"`
	IssuedAt                     uint64 `json:"issued_at"`
	ExpiresAt                    uint64 `json:"expires_at"`
	ServerSignature              string `json:"server_signature"`
}

func signCommunityJoin(payload map[string]json.RawMessage) (any, error) {
	if active == nil {
		return nil, errors.New("unlock the identity first")
	}
	var value communityJoinChallengeJSON
	if err := json.Unmarshal(payload["challenge"], &value); err != nil {
		return nil, errors.New("invalid community join challenge")
	}
	root, err := decodeFixed(value.RootPublicKey, 32)
	if err != nil {
		return nil, err
	}
	serverRoot, err := decodeFixed(value.CommunityServerRootPublicKey, 32)
	if err != nil {
		return nil, err
	}
	challengeID, err := decodeFixed(value.ChallengeID, 16)
	if err != nil {
		return nil, err
	}
	nonce, err := decodeFixed(value.Nonce, 32)
	if err != nil {
		return nil, err
	}
	signature, err := decodeFixed(value.ServerSignature, 64)
	if err != nil {
		return nil, err
	}
	challenge := useridentity.CommunityJoinChallenge{CommunityServerID: value.CommunityServerID, CommunityID: value.CommunityID, UserID: value.UserID, HomeServerID: value.HomeServerID,
		RootPublicKey: root, CommunityServerRootPublicKey: serverRoot, IssuedAt: value.IssuedAt, ExpiresAt: value.ExpiresAt, ServerSignature: signature}
	copy(challenge.ChallengeID[:], challengeID)
	copy(challenge.Nonce[:], nonce)
	proof, err := active.SignCommunityJoin(challenge, time.Now())
	if err != nil {
		return nil, err
	}
	return map[string]any{"signature": encodeString(proof)}, nil
}

func cacheRecord(payload map[string]json.RawMessage, encrypt bool) (any, error) {
	if active == nil {
		return nil, errors.New("unlock the identity first")
	}
	decode := func(name string) ([]byte, error) { return decodeString(readString(payload, name)) }
	if encrypt {
		plain, err := decode("plaintext")
		if err != nil {
			return nil, err
		}
		defer clear(plain)
		entropy := active.Entropy()
		defer clear(entropy)
		nonce, ciphertext, err := clientvault.EncryptCache(entropy, readString(payload, "server_id"), readString(payload, "user_id"), readString(payload, "record_type"), readString(payload, "record_id"), plain)
		if err != nil {
			return nil, err
		}
		return map[string]any{"nonce": encodeString(nonce), "ciphertext": encodeString(ciphertext)}, nil
	}
	nonce, err := decode("nonce")
	if err != nil {
		return nil, err
	}
	ciphertext, err := decode("ciphertext")
	if err != nil {
		return nil, err
	}
	entropy := active.Entropy()
	defer clear(entropy)
	plain, err := clientvault.DecryptCache(entropy, readString(payload, "server_id"), readString(payload, "user_id"), readString(payload, "record_type"), readString(payload, "record_id"), nonce, ciphertext)
	if err != nil {
		return nil, err
	}
	defer clear(plain)
	return map[string]any{"plaintext": encodeString(plain)}, nil
}

func createIdentity() (any, error) {
	if active != nil {
		active.Destroy()
	}
	user, phrase, err := useridentity.New()
	if err != nil {
		return nil, err
	}
	active = user
	return identityInfo(user, phrase), nil
}

func restoreIdentity(phrase string) (any, error) {
	if active != nil {
		active.Destroy()
	}
	user, err := useridentity.Restore(phrase)
	if err != nil {
		return nil, err
	}
	active = user
	return identityInfo(user, ""), nil
}

func unlock(payload map[string]json.RawMessage) (any, error) {
	data, err := decodeString(readString(payload, "vault"))
	if err != nil {
		return nil, errors.New("invalid vault data")
	}
	entropy, err := clientvault.Decrypt(data, readString(payload, "passphrase"))
	if err != nil {
		return nil, errors.New("vault unlock failed")
	}
	defer clear(entropy)
	if active != nil {
		active.Destroy()
	}
	user, err := useridentity.RestoreEntropy(entropy)
	if err != nil {
		return nil, err
	}
	active = user
	return identityInfo(user, ""), nil
}

func encryptVault(payload map[string]json.RawMessage) (any, error) {
	user, err := useridentity.Restore(readString(payload, "phrase"))
	if err != nil {
		return nil, err
	}
	defer user.Destroy()
	entropy := user.Entropy()
	defer clear(entropy)
	vault, err := clientvault.Encrypt(entropy, readString(payload, "passphrase"))
	if err != nil {
		return nil, err
	}
	return map[string]any{"vault": encodeString(vault)}, nil
}

type challengeJSON struct {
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

type intentJSON struct {
	RootPublicKey string  `json:"root_public_key"`
	Username      string  `json:"username"`
	DisplayName   *string `json:"display_name"`
	Bio           *string `json:"bio"`
	AvatarDigest  *string `json:"avatar_digest"`
}

func signRegistration(payload map[string]json.RawMessage) (any, error) {
	if active == nil {
		return nil, errors.New("unlock the identity first")
	}
	challenge, err := parseChallenge(payload["challenge"])
	if err != nil {
		return nil, err
	}
	var supplied intentJSON
	if err := json.Unmarshal(payload["intent"], &supplied); err != nil {
		return nil, errors.New("invalid registration intent")
	}
	publicKey, err := decodeFixed(supplied.RootPublicKey, 32)
	if err != nil {
		return nil, err
	}
	intent := useridentity.RegistrationIntent{RootPublicKey: publicKey, Username: supplied.Username,
		DisplayName: supplied.DisplayName, Bio: supplied.Bio}
	if supplied.AvatarDigest != nil {
		value, err := decodeFixed(*supplied.AvatarDigest, 32)
		if err != nil {
			return nil, err
		}
		var digest [32]byte
		copy(digest[:], value)
		intent.AvatarDigest = &digest
	}
	signature, err := active.SignRegistration(challenge, intent, readString(payload, "server_id"), time.Now())
	if err != nil {
		return nil, err
	}
	return map[string]any{"signature": encodeString(signature)}, nil
}

func signLogin(payload map[string]json.RawMessage) (any, error) {
	if active == nil {
		return nil, errors.New("unlock the identity first")
	}
	challenge, err := parseChallenge(payload["challenge"])
	if err != nil {
		return nil, err
	}
	signature, err := active.SignLogin(challenge, readString(payload, "server_id"), time.Now())
	if err != nil {
		return nil, err
	}
	return map[string]any{"signature": encodeString(signature)}, nil
}

func parseChallenge(raw json.RawMessage) (useridentity.UserChallenge, error) {
	var value challengeJSON
	if err := json.Unmarshal(raw, &value); err != nil || value.Version != 1 {
		return useridentity.UserChallenge{}, errors.New("invalid signed challenge")
	}
	challengeID, err := decodeFixed(value.ChallengeID, 16)
	if err != nil {
		return useridentity.UserChallenge{}, err
	}
	nonce, err := decodeFixed(value.Nonce, 32)
	if err != nil {
		return useridentity.UserChallenge{}, err
	}
	root, err := decodeFixed(value.RootPublicKey, 32)
	if err != nil {
		return useridentity.UserChallenge{}, err
	}
	serverRoot, err := decodeFixed(value.ServerRootPublicKey, 32)
	if err != nil {
		return useridentity.UserChallenge{}, err
	}
	signature, err := decodeFixed(value.ServerSignature, 64)
	if err != nil {
		return useridentity.UserChallenge{}, err
	}
	challenge := useridentity.UserChallenge{ServerID: value.ServerID, UserID: value.UserID, Purpose: value.Purpose,
		RootPublicKey: root, IssuedAt: value.IssuedAt, ExpiresAt: value.ExpiresAt,
		ServerRootPublicKey: serverRoot, ServerSignature: signature}
	copy(challenge.ChallengeID[:], challengeID)
	copy(challenge.Nonce[:], nonce)
	return challenge, nil
}

func identityInfo(user *useridentity.Identity, phrase string) map[string]any {
	return map[string]any{"user_id": user.UserID(), "root_public_key": encodeString(user.PublicKey()), "recovery_phrase": phrase}
}

func readString(payload map[string]json.RawMessage, key string) string {
	var value string
	_ = json.Unmarshal(payload[key], &value)
	return value
}

func decodeString(value string) ([]byte, error) { return base64.RawURLEncoding.DecodeString(value) }
func decodeFixed(value string, length int) ([]byte, error) {
	data, err := decodeString(value)
	if err != nil || len(data) != length {
		return nil, fmt.Errorf("invalid %d-byte value", length)
	}
	return data, nil
}
func encodeString(value []byte) string { return base64.RawURLEncoding.EncodeToString(value) }
func encode(value any) string          { data, _ := json.Marshal(value); return string(data) }
