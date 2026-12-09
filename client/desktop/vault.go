package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Lord-Jakub/Acord/internal/securefile"
)

// VaultService stores only already-encrypted client vault envelopes in the
// operating system's private application configuration directory.
type VaultService struct{ root string }

// Load returns the encrypted vault associated with a server, or an empty value
// when no vault has been saved for that server.
func (s *VaultService) Load(serverID string) (string, error) {
	path, err := s.path(serverID)
	if err != nil {
		return "", err
	}
	data, _, err := securefile.ReadRegularNoFollow(path, 1024)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read encrypted identity vault: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(data), nil
}

// Save atomically replaces the encrypted vault associated with a server.
func (s *VaultService) Save(serverID, value string) error {
	path, err := s.path(serverID)
	if err != nil {
		return err
	}
	data, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil || len(data) == 0 || len(data) > 1024 {
		return errors.New("invalid encrypted identity vault")
	}
	if err := securefile.AtomicWrite(path, data, 0600, false); err != nil {
		return fmt.Errorf("write encrypted identity vault: %w", err)
	}
	return nil
}

func (s *VaultService) path(serverID string) (string, error) {
	if strings.TrimSpace(serverID) == "" {
		return "", errors.New("server identity is required")
	}
	root := s.root
	if root == "" {
		configDir, err := os.UserConfigDir()
		if err != nil {
			return "", fmt.Errorf("find user configuration directory: %w", err)
		}
		root = filepath.Join(configDir, "acord", "vaults")
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return "", fmt.Errorf("create private vault directory: %w", err)
	}
	info, err := os.Lstat(root)
	if err != nil {
		return "", fmt.Errorf("inspect private vault directory: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return "", errors.New("private vault path is not a directory")
	}
	if err := os.Chmod(root, 0700); err != nil {
		return "", fmt.Errorf("secure private vault directory: %w", err)
	}
	digest := sha256.Sum256([]byte(serverID))
	return filepath.Join(root, hex.EncodeToString(digest[:])+".cbor"), nil
}
