package identity

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/Lord-Jakub/Acord/internal/securefile"
	"github.com/fxamacker/cbor/v2"
	"golang.org/x/crypto/argon2"
)

var keystoreEncoder cbor.EncMode

func init() {
	m, err := cbor.CanonicalEncOptions().EncMode()
	if err != nil {
		panic(err)
	}
	keystoreEncoder = m
}

// Secrets is the decrypted v1 keystore payload. Callers must avoid logging it
// and retain it only for as long as signing/network initialization requires.
type Secrets struct {
	RootSeed, HostSeed []byte
	SequenceFloor      uint64
}

// ErrUnlock is the generic externally observable unlock or verification error.
var ErrUnlock = errors.New("keystore unlock or verification failed")

// ErrInvalidKeystore identifies malformed or unsafe local keystore files.
var ErrInvalidKeystore = errors.New("invalid v1 keystore file")

// EncryptKeystore encodes the portable v1 keystore using its fixed KDF and AEAD profile.
func EncryptKeystore(s Secrets, passphrase []byte) ([]byte, error) {
	if len(s.RootSeed) != 32 || len(s.HostSeed) != 32 || len(passphrase) == 0 {
		return nil, errors.New("invalid keystore input")
	}
	salt := make([]byte, 16)
	nonce := make([]byte, 12)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, fmt.Errorf("generate keystore salt: %w", err)
	}
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("generate keystore nonce: %w", err)
	}
	payload, err := keystoreEncoder.Marshal([]any{uint64(1), s.RootSeed, s.HostSeed, s.SequenceFloor})
	if err != nil {
		return nil, err
	}
	key := argon2.IDKey(passphrase, salt, 3, 65536, 4, 32)
	defer clear(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	header, err := keystoreEncoder.Marshal([]any{uint64(1), "argon2id", uint64(65536), uint64(3), uint64(4), salt, "aes-256-gcm", nonce})
	if err != nil {
		return nil, err
	}
	aad := append([]byte("Acord server keystore v1\x00"), header...)
	ciphertext := gcm.Seal(nil, nonce, payload, aad)
	clear(payload)
	return keystoreEncoder.Marshal([]any{uint64(1), "argon2id", uint64(65536), uint64(3), uint64(4), salt, "aes-256-gcm", nonce, ciphertext})
}

// DecryptKeystore validates and decrypts one exact v1 keystore file.
func DecryptKeystore(data, passphrase []byte) (Secrets, error) {
	if len(passphrase) == 0 || len(data) > 1024 {
		return Secrets{}, ErrInvalidKeystore
	}
	var f []any
	if err := cbor.Unmarshal(data, &f); err != nil || len(f) != 9 {
		return Secrets{}, ErrInvalidKeystore
	}
	canonical, err := keystoreEncoder.Marshal(f)
	if err != nil || string(canonical) != string(data) {
		return Secrets{}, ErrInvalidKeystore
	}
	ver, o0 := f[0].(uint64)
	kdf, o1 := f[1].(string)
	mem, o2 := f[2].(uint64)
	iters, o3 := f[3].(uint64)
	lanes, o4 := f[4].(uint64)
	salt, o5 := f[5].([]byte)
	cipherName, o6 := f[6].(string)
	nonce, o7 := f[7].([]byte)
	ct, o8 := f[8].([]byte)
	if !(o0 && o1 && o2 && o3 && o4 && o5 && o6 && o7 && o8) || ver != 1 || kdf != "argon2id" || mem != 65536 || iters != 3 || lanes != 4 || len(salt) != 16 || cipherName != "aes-256-gcm" || len(nonce) != 12 || len(ct) < 86 || len(ct) > 94 {
		return Secrets{}, ErrInvalidKeystore
	}
	header, _ := keystoreEncoder.Marshal(f[:8])
	aad := append([]byte("Acord server keystore v1\x00"), header...)
	key := argon2.IDKey(passphrase, salt, 3, 65536, 4, 32)
	defer clear(key)
	block, _ := aes.NewCipher(key)
	gcm, _ := cipher.NewGCM(block)
	plain, err := gcm.Open(nil, nonce, ct, aad)
	if err != nil {
		return Secrets{}, ErrUnlock
	}
	defer clear(plain)
	var p []any
	if err := cbor.Unmarshal(plain, &p); err != nil || len(p) != 4 {
		return Secrets{}, ErrUnlock
	}
	canonical, err = keystoreEncoder.Marshal(p)
	if err != nil || string(canonical) != string(plain) {
		return Secrets{}, ErrUnlock
	}
	pv, a := p[0].(uint64)
	root, b := p[1].([]byte)
	host, c := p[2].([]byte)
	floor, d := p[3].(uint64)
	if !(a && b && c && d) || pv != 1 || len(root) != 32 || len(host) != 32 {
		return Secrets{}, ErrUnlock
	}
	return Secrets{append([]byte(nil), root...), append([]byte(nil), host...), floor}, nil
}

// WriteKeystore atomically writes a new keystore or replaces the existing one.
func WriteKeystore(path string, s Secrets, passphrase []byte, create bool) error {
	data, err := EncryptKeystore(s, passphrase)
	if err != nil {
		return err
	}
	if err := securefile.AtomicWrite(path, data, 0600, create); err != nil {
		return fmt.Errorf("write keystore: %w", err)
	}
	return nil
}

// ReadKeystore opens an owner-only keystore without following a final symlink.
func ReadKeystore(path string, passphrase []byte) (Secrets, error) {
	data, info, err := securefile.ReadRegularNoFollow(path, 1024)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) && !errors.Is(err, os.ErrPermission) {
			if strings.Contains(err.Error(), "regular") || strings.Contains(err.Error(), "exceeds") {
				return Secrets{}, fmt.Errorf("%w: %v", ErrInvalidKeystore, err)
			}
		}
		return Secrets{}, fmt.Errorf("read keystore: %w", err)
	}
	if info.Mode().Perm()&0077 != 0 {
		return Secrets{}, fmt.Errorf("%w: keystore permissions grant group or other access", ErrInvalidKeystore)
	}
	if !securefile.OwnedByProcess(info) {
		return Secrets{}, fmt.Errorf("%w: keystore is not owned by the service user", ErrInvalidKeystore)
	}
	s, err := DecryptKeystore(data, passphrase)
	if err != nil {
		return Secrets{}, err
	}
	rootKey := ed25519.NewKeyFromSeed(s.RootSeed)
	pub := append(ed25519.PublicKey(nil), rootKey.Public().(ed25519.PublicKey)...)
	clear(rootKey)
	if _, err := ServerID(pub); err != nil {
		return Secrets{}, ErrUnlock
	}
	return s, nil
}
