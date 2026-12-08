package identity

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/tyler-smith/go-bip39"
	"golang.org/x/crypto/argon2"
)

func TestIdentityAndBindingFixture(t *testing.T) {
	b, err := os.ReadFile("../../docs/protocols/test-vectors/server-identity-handshake-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	// Use a map for fixture fields so the JSON contract remains visibly exact.
	var raw map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	identityMap := raw["identity"].(map[string]any)
	phrase := identityMap["mnemonic"].(string)
	zeroEntropyPhrase, err := bip39.NewMnemonic(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	if zeroEntropyPhrase != phrase {
		t.Fatal("BIP-39 entropy-to-mnemonic fixture mismatch")
	}
	bip39Seed := bip39.NewSeed(phrase, "")
	if hex.EncodeToString(bip39Seed) != identityMap["bip39_seed_hex"].(string) {
		t.Fatal("BIP-39 seed fixture mismatch")
	}
	seed, err := DeriveRootSeed(phrase)
	if err != nil {
		t.Fatal(err)
	}
	if hex.EncodeToString(seed) != identityMap["ed25519_seed_hex"].(string) {
		t.Fatal("root seed fixture mismatch")
	}
	pub := ed25519.NewKeyFromSeed(seed).Public().(ed25519.PublicKey)
	if hex.EncodeToString(pub) != identityMap["root_public_key_hex"].(string) {
		t.Fatal("root public key fixture mismatch")
	}
	sid, _ := ServerID(pub)
	if sid != identityMap["server_id"].(string) {
		t.Fatalf("server ID = %s", sid)
	}
	transport := raw["transport"].(map[string]any)
	peerBytes, _ := hex.DecodeString(transport["peer_id_bytes_hex"].(string))
	bindingMap := raw["binding"].(map[string]any)
	payload, _ := hex.DecodeString(bindingMap["payload_cbor_hex"].(string))
	signature, _ := hex.DecodeString(bindingMap["signature_hex"].(string))
	verified, err := VerifyBinding(payload, signature, peerBytes, uint64(raw["handshake"].(map[string]any)["reference_now"].(float64)))
	if err != nil {
		t.Fatal(err)
	}
	if verified.ServerID != sid {
		t.Fatalf("verified ID = %s", verified.ServerID)
	}
	badSignature := append([]byte(nil), signature...)
	badSignature[0] ^= 1
	if _, err := VerifyBinding(payload, badSignature, peerBytes, 1700000001); !hasCode(err, 2) {
		t.Fatalf("invalid signature error = %v", err)
	}
	if _, err := VerifyBinding(payload, signature, peerBytes, 1800000000); !hasCode(err, 3) {
		t.Fatalf("expired binding error = %v", err)
	}
	if _, err := VerifyBinding(payload, signature, []byte("wrong peer"), 1700000001); !hasCode(err, 2) {
		t.Fatalf("transport binding error = %v", err)
	}
	created, err := CreateBinding(seed, peerBytes, uint64(bindingMap["sequence"].(float64)), uint64(bindingMap["expires_at"].(float64)))
	if err != nil {
		t.Fatal(err)
	}
	if hex.EncodeToString(created.Payload) != bindingMap["payload_cbor_hex"].(string) {
		t.Fatal("binding payload fixture mismatch")
	}
	if hex.EncodeToString(created.Signature) != bindingMap["signature_hex"].(string) {
		t.Fatal("binding signature fixture mismatch")
	}
}

func hasCode(err error, code uint64) bool {
	var validation *ValidationError
	return errors.As(err, &validation) && validation.Code == code
}

func TestKeystoreInteroperabilityFixture(t *testing.T) {
	b, err := os.ReadFile("../../docs/architecture/test-vectors/server-keystore-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Passphrase    string `json:"passphrase_utf8"`
		PassphraseHex string `json:"passphrase_hex"`
		SaltHex       string `json:"salt_hex"`
		NonceHex      string `json:"nonce_hex"`
		RootSeedHex   string `json:"root_seed_hex"`
		HostSeedHex   string `json:"host_seed_hex"`
		SequenceFloor uint64 `json:"binding_sequence_floor"`
		DerivedKeyHex string `json:"argon2id_output_hex"`
		AADHex        string `json:"aad_hex"`
		CiphertextHex string `json:"ciphertext_and_tag_hex"`
		ServerID      string `json:"server_id"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	pass := []byte(f.Passphrase)
	if hex.EncodeToString(pass) != f.PassphraseHex {
		t.Fatal("passphrase bytes mismatch")
	}
	salt, _ := hex.DecodeString(f.SaltHex)
	nonce, _ := hex.DecodeString(f.NonceHex)
	root, _ := hex.DecodeString(f.RootSeedHex)
	host, _ := hex.DecodeString(f.HostSeedHex)
	payload, _ := keystoreEncoder.Marshal([]any{uint64(1), root, host, f.SequenceFloor})
	key := argon2.IDKey(pass, salt, 3, 65536, 4, 32)
	if hex.EncodeToString(key) != f.DerivedKeyHex {
		t.Fatal("Argon2id fixture mismatch")
	}
	block, _ := aes.NewCipher(key)
	gcm, _ := cipher.NewGCM(block)
	header, _ := keystoreEncoder.Marshal([]any{uint64(1), "argon2id", uint64(65536), uint64(3), uint64(4), salt, "aes-256-gcm", nonce})
	aad := append([]byte("Acord server keystore v1\x00"), header...)
	if hex.EncodeToString(aad) != f.AADHex {
		t.Fatal("keystore AAD fixture mismatch")
	}
	ct := gcm.Seal(nil, nonce, payload, aad)
	if hex.EncodeToString(ct) != f.CiphertextHex {
		t.Fatal("AES-GCM fixture mismatch")
	}
	file, _ := keystoreEncoder.Marshal([]any{uint64(1), "argon2id", uint64(65536), uint64(3), uint64(4), salt, "aes-256-gcm", nonce, ct})
	server, _ := ServerID(ed25519.NewKeyFromSeed(root).Public().(ed25519.PublicKey))
	if server != f.ServerID {
		t.Fatal("fixture server ID mismatch")
	}
	decoded, err := DecryptKeystore(file, pass)
	if err != nil || decoded.SequenceFloor != f.SequenceFloor {
		t.Fatalf("fixture decrypt failed: %v", err)
	}
}

func TestKeystoreRoundTripAndGenericUnlockFailure(t *testing.T) {
	s := Secrets{RootSeed: make([]byte, 32), HostSeed: bytesOf(1, 32), SequenceFloor: 42}
	pass := []byte("fixture-passphrase")
	encoded, err := EncryptKeystore(s, pass)
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecryptKeystore(encoded, pass)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.RootSeed, s.RootSeed) || !bytes.Equal(got.HostSeed, s.HostSeed) || got.SequenceFloor != s.SequenceFloor {
		t.Fatal("keystore round trip mismatch")
	}
	if _, err := DecryptKeystore(encoded, []byte("wrong")); !errors.Is(err, ErrUnlock) {
		t.Fatalf("wrong passphrase error = %v", err)
	}
}

func TestAES256GCMNISTEmptyPlaintextVector(t *testing.T) {
	key := make([]byte, 32)
	nonce := make([]byte, 12)
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	got := gcm.Seal(nil, nonce, nil, nil)
	if hex.EncodeToString(got) != "530f8afbc74536b9a963b4f1c4cb738b" {
		t.Fatalf("AES-256-GCM output = %x", got)
	}
}

func TestServerIDSyntaxIsCanonical(t *testing.T) {
	valid := "acord:srv1:" + strings.Repeat("a", 52)
	if err := ValidateServerID(valid); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{strings.ToUpper(valid), valid[:len(valid)-1] + "b", "acord:srv1:" + strings.Repeat("a", 51), "acord:srv2:" + strings.Repeat("a", 52)} {
		if err := ValidateServerID(bad); err == nil {
			t.Fatalf("accepted invalid ID %q", bad)
		}
	}
}

func bytesOf(b byte, n int) []byte {
	v := make([]byte, n)
	for i := range v {
		v[i] = b
	}
	return v
}
