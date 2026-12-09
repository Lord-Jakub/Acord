package main

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
)

func TestVaultServiceStoresEncryptedEnvelopePrivatelyPerServer(t *testing.T) {
	root := filepath.Join(t.TempDir(), "vaults")
	service := &VaultService{root: root}
	if value, err := service.Load("server-a"); err != nil || value != "" {
		t.Fatalf("empty vault load = %q, %v", value, err)
	}
	value := base64.RawURLEncoding.EncodeToString([]byte("encrypted envelope"))
	if err := service.Save("server-a", value); err != nil {
		t.Fatal(err)
	}
	if got, err := service.Load("server-a"); err != nil || got != value {
		t.Fatalf("vault load = %q, %v", got, err)
	}
	if got, err := service.Load("server-b"); err != nil || got != "" {
		t.Fatalf("separate server vault = %q, %v", got, err)
	}
	info, err := os.Stat(root)
	if err != nil || info.Mode().Perm() != 0700 {
		t.Fatalf("vault directory mode = %v, %v", info, err)
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 1 {
		t.Fatalf("vault file count = %d, %v", len(entries), err)
	}
	fileInfo, err := entries[0].Info()
	if err != nil || fileInfo.Mode().Perm() != 0600 {
		t.Fatalf("vault file mode = %v, %v", fileInfo, err)
	}
}

func TestVaultServiceRejectsInvalidInputAndSymlink(t *testing.T) {
	root := filepath.Join(t.TempDir(), "vaults")
	service := &VaultService{root: root}
	if err := service.Save("", base64.RawURLEncoding.EncodeToString([]byte("encrypted"))); err == nil {
		t.Fatal("accepted empty server ID")
	}
	if err := service.Save("server", "%%%"); err == nil {
		t.Fatal("accepted malformed vault encoding")
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	path, err := service.path("server")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(t.TempDir(), "target"), path); err != nil {
		t.Fatal(err)
	}
	if err := service.Save("server", base64.RawURLEncoding.EncodeToString([]byte("encrypted"))); err == nil {
		t.Fatal("overwrote symlink vault destination")
	}
}
