// Package clientvault implements the portable encrypted client identity vault.
// It contains no filesystem or UI dependencies, so the same format is used by
// the desktop app and the browser identity WebAssembly module.
package clientvault

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/fxamacker/cbor/v2"
	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/hkdf"
)

const (
	maxVaultBytes = 1024
	vaultLabel    = "Acord user vault"
	argonMemory   = 65536
	argonTime     = 3
	argonLanes    = 4
)

var encoder cbor.EncMode

func init() {
	mode, err := cbor.CanonicalEncOptions().EncMode()
	if err != nil {
		panic(err)
	}
	encoder = mode
}

// Encrypt serializes the 32-byte v1 BIP-39 entropy inside the passphrase
// protected v1 CBOR envelope described in client-local-storage-v1.md.
func Encrypt(entropy []byte, passphrase string) ([]byte, error) {
	return encrypt(entropy, []byte(passphrase), rand.Reader)
}

func encrypt(entropy, passphrase []byte, random io.Reader) ([]byte, error) {
	if len(entropy) != 32 || len(passphrase) == 0 || !utf8.Valid(passphrase) {
		return nil, errors.New("vault entropy and non-empty UTF-8 passphrase are required")
	}
	var salt [16]byte
	var nonce [12]byte
	if _, err := io.ReadFull(random, salt[:]); err != nil {
		return nil, fmt.Errorf("generate vault salt: %w", err)
	}
	if _, err := io.ReadFull(random, nonce[:]); err != nil {
		return nil, fmt.Errorf("generate vault nonce: %w", err)
	}
	header := []any{uint64(1), vaultLabel, uint64(1), "argon2id", uint64(argonMemory), uint64(argonTime), uint64(argonLanes), salt[:], nonce[:]}
	aad, err := encoder.Marshal(header)
	if err != nil {
		return nil, fmt.Errorf("encode vault header: %w", err)
	}
	plain, err := encoder.Marshal([]any{uint64(1), entropy})
	if err != nil {
		return nil, fmt.Errorf("encode vault plaintext: %w", err)
	}
	defer clear(plain)
	key := argon2.IDKey(passphrase, salt[:], argonTime, argonMemory, argonLanes, 32)
	defer clear(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	ciphertext := gcm.Seal(nil, nonce[:], plain, aad)
	envelope, err := encoder.Marshal(append(header, ciphertext))
	if err != nil {
		return nil, fmt.Errorf("encode vault: %w", err)
	}
	if len(envelope) > maxVaultBytes {
		clear(envelope)
		return nil, errors.New("vault envelope exceeds 1024 bytes")
	}
	return envelope, nil
}

// Decrypt validates and opens one exact v1 vault. All authentication failures
// deliberately return the same error so callers cannot distinguish wrong
// passphrases from modified ciphertext.
func Decrypt(data []byte, passphrase string) ([]byte, error) {
	if len(data) == 0 || len(data) > maxVaultBytes || len(passphrase) == 0 || !utf8.ValidString(passphrase) {
		return nil, errors.New("vault unlock failed")
	}
	var envelope []any
	if err := cbor.Unmarshal(data, &envelope); err != nil || len(envelope) != 10 {
		return nil, errors.New("invalid vault file")
	}
	canonical, err := encoder.Marshal(envelope)
	if err != nil || string(canonical) != string(data) {
		return nil, errors.New("invalid vault file")
	}
	version, ok0 := envelope[0].(uint64)
	label, ok1 := envelope[1].(string)
	vaultVersion, ok2 := envelope[2].(uint64)
	kdf, ok3 := envelope[3].(string)
	memory, ok4 := envelope[4].(uint64)
	iterations, ok5 := envelope[5].(uint64)
	lanes, ok6 := envelope[6].(uint64)
	salt, ok7 := envelope[7].([]byte)
	nonce, ok8 := envelope[8].([]byte)
	ciphertext, ok9 := envelope[9].([]byte)
	if !(ok0 && ok1 && ok2 && ok3 && ok4 && ok5 && ok6 && ok7 && ok8 && ok9) ||
		version != 1 || label != vaultLabel || vaultVersion != 1 || kdf != "argon2id" ||
		memory != argonMemory || iterations != argonTime || lanes != argonLanes || len(salt) != 16 || len(nonce) != 12 || len(ciphertext) < 16 {
		return nil, errors.New("invalid vault file")
	}
	key := argon2.IDKey([]byte(passphrase), salt, argonTime, argonMemory, argonLanes, 32)
	defer clear(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, errors.New("vault unlock failed")
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, errors.New("vault unlock failed")
	}
	head, err := encoder.Marshal(envelope[:9])
	if err != nil {
		return nil, errors.New("invalid vault file")
	}
	plain, err := gcm.Open(nil, nonce, ciphertext, head)
	if err != nil {
		return nil, errors.New("vault unlock failed")
	}
	defer clear(plain)
	var payload []any
	if err := cbor.Unmarshal(plain, &payload); err != nil || len(payload) != 2 {
		return nil, errors.New("vault unlock failed")
	}
	canonical, err = encoder.Marshal(payload)
	if err != nil || string(canonical) != string(plain) {
		return nil, errors.New("vault unlock failed")
	}
	payloadVersion, ok0 := payload[0].(uint64)
	entropy, ok1 := payload[1].([]byte)
	if !ok0 || !ok1 || payloadVersion != 1 || len(entropy) != 32 {
		return nil, errors.New("vault unlock failed")
	}
	return append([]byte(nil), entropy...), nil
}

// EncryptCache protects one local record with an identity-derived key. The
// server ID salt and record AAD prevent reuse across accounts or servers.
func EncryptCache(entropy []byte, serverID, userID, recordType, recordID string, plaintext []byte) (nonce, ciphertext []byte, err error) {
	key, aad, err := cacheKeyAndAAD(entropy, serverID, userID, recordType, recordID)
	if err != nil {
		return nil, nil, err
	}
	defer clear(key)
	nonce = make([]byte, 12)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, nil, fmt.Errorf("generate cache nonce: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, nil, err
	}
	return nonce, gcm.Seal(nil, nonce, plaintext, aad), nil
}

// DecryptCache authenticates one local record against its server/user/type/id
// scope. Moving ciphertext to another scope fails authentication.
func DecryptCache(entropy []byte, serverID, userID, recordType, recordID string, nonce, ciphertext []byte) ([]byte, error) {
	if len(nonce) != 12 || len(ciphertext) < 16 {
		return nil, errors.New("invalid encrypted cache record")
	}
	key, aad, err := cacheKeyAndAAD(entropy, serverID, userID, recordType, recordID)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	plain, err := gcm.Open(nil, nonce, ciphertext, aad)
	if err != nil {
		return nil, errors.New("cache record authentication failed")
	}
	return plain, nil
}

func cacheKeyAndAAD(entropy []byte, serverID, userID, recordType, recordID string) ([]byte, []byte, error) {
	if len(entropy) != 32 || userID == "" || recordType == "" || recordID == "" {
		return nil, nil, errors.New("invalid cache key context")
	}
	const prefix = "acord:srv1:"
	if !strings.HasPrefix(serverID, prefix) {
		return nil, nil, errors.New("invalid server ID")
	}
	digest, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(strings.TrimPrefix(serverID, prefix)))
	if err != nil || len(digest) != sha256.Size {
		return nil, nil, errors.New("invalid server ID digest")
	}
	info := append([]byte("Acord client cache v1\x00"), []byte(userID)...)
	reader := hkdf.New(sha256.New, entropy, digest, info)
	key := make([]byte, 32)
	if _, err := io.ReadFull(reader, key); err != nil {
		clear(key)
		return nil, nil, fmt.Errorf("derive cache key: %w", err)
	}
	aad, err := encoder.Marshal([]any{uint64(1), serverID, userID, recordType, recordID})
	if err != nil {
		clear(key)
		return nil, nil, err
	}
	return key, aad, nil
}
