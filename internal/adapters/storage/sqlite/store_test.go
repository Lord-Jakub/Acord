package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Lord-Jakub/Acord/internal/useraccount"
)

func TestOpenMigratesPersistsAndUsesWAL(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "private", "accounts.sqlite")
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	var mode string
	if err := store.db.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil || mode != "wal" {
		t.Fatalf("journal_mode = %q, err=%v", mode, err)
	}
	var synchronous, foreignKeys, busyTimeout int
	if err := store.db.QueryRow(`PRAGMA synchronous`).Scan(&synchronous); err != nil || synchronous != 2 {
		t.Fatalf("synchronous = %d, err=%v", synchronous, err)
	}
	if err := store.db.QueryRow(`PRAGMA foreign_keys`).Scan(&foreignKeys); err != nil || foreignKeys != 1 {
		t.Fatalf("foreign_keys = %d, err=%v", foreignKeys, err)
	}
	if err := store.db.QueryRow(`PRAGMA busy_timeout`).Scan(&busyTimeout); err != nil || busyTimeout != 5000 {
		t.Fatalf("busy_timeout = %d, err=%v", busyTimeout, err)
	}
	account := testAccount("alice", 1)
	if err := store.Create(ctx, account); err != nil {
		t.Fatal(err)
	}
	backupPath := filepath.Join(t.TempDir(), "private", "accounts-backup.sqlite")
	if err := store.Backup(ctx, backupPath); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(backupPath); err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("backup file mode/stat = %v, %v", info, err)
	}
	if err := store.Backup(ctx, backupPath); !errors.Is(err, os.ErrExist) {
		t.Fatalf("backup overwrote existing destination: %v", err)
	}
	if err := store.Backup(ctx, path); err == nil {
		t.Fatal("accepted the database itself as a backup destination")
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	backupStore, err := Open(ctx, backupPath)
	if err != nil {
		t.Fatal(err)
	}
	backedUp, err := backupStore.GetByUserID(ctx, account.UserID)
	if err != nil || backedUp.Username != account.Username {
		t.Fatalf("backup account = %#v, err=%v", backedUp, err)
	}
	if err := backupStore.Close(); err != nil {
		t.Fatal(err)
	}

	store, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	loaded, err := store.GetByUserID(ctx, account.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Username != account.Username || loaded.RegisteredAt != account.RegisteredAt || string(loaded.RootPublicKey) != string(account.RootPublicKey) {
		t.Fatalf("persisted account mismatch: %#v", loaded)
	}
	if loaded.Status != useraccount.Active {
		t.Fatalf("default status = %q", loaded.Status)
	}
}

func TestUniqueConflictsAndAtomicProfileUpdate(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "private", "accounts.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	first := testAccount("alice", 1)
	second := testAccount("bob", 2)
	if err := store.Create(ctx, first); err != nil {
		t.Fatal(err)
	}
	if err := store.Create(ctx, second); err != nil {
		t.Fatal(err)
	}
	duplicateUsername := testAccount("alice", 3)
	if err := store.Create(ctx, duplicateUsername); !errors.Is(err, useraccount.ErrUsernameUnavailable) {
		t.Fatalf("duplicate username error = %v", err)
	}
	duplicateKey := testAccount("charlie", 1)
	if err := store.Create(ctx, duplicateKey); !errors.Is(err, useraccount.ErrAlreadyRegistered) {
		t.Fatalf("duplicate key error = %v", err)
	}
	newName := "bob"
	if err := store.UpdateProfile(ctx, first.UserID, useraccount.ProfilePatch{Username: &newName}, 10); !errors.Is(err, useraccount.ErrUsernameUnavailable) {
		t.Fatalf("conflicting profile update error = %v", err)
	}
	unchanged, err := store.GetByUserID(ctx, first.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if unchanged.Username != "alice" || unchanged.ProfileUpdatedAt != first.ProfileUpdatedAt {
		t.Fatalf("failed profile update changed row: %#v", unchanged)
	}
	emptyBio := ""
	updatedName := "alice_2"
	if err := store.UpdateProfile(ctx, first.UserID, useraccount.ProfilePatch{Username: &updatedName,
		Bio: useraccount.NullableText{Present: true, Value: &emptyBio}}, 11); err != nil {
		t.Fatal(err)
	}
	updated, err := store.GetByUserID(ctx, first.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Username != "alice_2" || updated.Bio == nil || *updated.Bio != "" || updated.ProfileUpdatedAt != 11 {
		t.Fatalf("profile update = %#v", updated)
	}
	updatedName = "alice_3"
	if err := store.UpdateProfile(ctx, first.UserID, useraccount.ProfilePatch{Username: &updatedName}, 5); err != nil {
		t.Fatal(err)
	}
	updated, err = store.GetByUserID(ctx, first.UserID)
	if err != nil || updated.ProfileUpdatedAt != 12 {
		t.Fatalf("profile timestamp did not advance monotonically: %#v, err=%v", updated, err)
	}
	if err := store.UpdateProfile(ctx, first.UserID, useraccount.ProfilePatch{Bio: useraccount.NullableText{Present: true}}, 13); err != nil {
		t.Fatal(err)
	}
	updated, err = store.GetByUserID(ctx, first.UserID)
	if err != nil || updated.Bio != nil || updated.Username != "alice_3" {
		t.Fatalf("explicit clear or omitted-field retention failed: %#v, err=%v", updated, err)
	}
	if err := store.SetStatus(ctx, first.UserID, useraccount.Disabled); err != nil {
		t.Fatal(err)
	}
	updated, err = store.GetByUserID(ctx, first.UserID)
	if err != nil || updated.Status != useraccount.Disabled {
		t.Fatalf("disabled status = %q, err=%v", updated.Status, err)
	}
}

func TestConcurrentRegistrationsEnforceUsernameUniqueness(t *testing.T) {
	store, err := Open(context.Background(), filepath.Join(t.TempDir(), "private", "accounts.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	const contenders = 8
	type result struct{ err error }
	results := make(chan result, contenders)
	for i := 1; i <= contenders; i++ {
		go func(keyByte byte) {
			results <- result{store.Create(context.Background(), testAccount("shared", keyByte))}
		}(byte(i))
	}
	successes, conflicts := 0, 0
	for i := 0; i < contenders; i++ {
		res := <-results
		switch {
		case res.err == nil:
			successes++
		case errors.Is(res.err, useraccount.ErrUsernameUnavailable):
			conflicts++
		default:
			t.Fatalf("concurrent registration error = %v", res.err)
		}
	}
	if successes != 1 || conflicts != contenders-1 {
		t.Fatalf("successes=%d conflicts=%d", successes, conflicts)
	}
}

func TestNewerMigrationVersionAndExclusiveLock(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "private", "accounts.sqlite")
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Open(ctx, path); err == nil {
		t.Fatal("opened database twice in one process")
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	newer := filepath.Join(t.TempDir(), "private", "newer.sqlite")
	if err := os.MkdirAll(filepath.Dir(newer), 0700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", newer)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE schema_migrations(version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL);
		INSERT INTO schema_migrations(version, applied_at) VALUES (2, 1)`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(newer, 0600); err != nil {
		t.Fatal(err)
	}
	_, err = Open(ctx, newer)
	if err == nil || !strings.Contains(err.Error(), "unsupported migration history") {
		t.Fatalf("newer schema error = %v", err)
	}
}

func testAccount(username string, keyByte byte) useraccount.Account {
	userID := "acord:usr1:" + strings.Repeat(string(rune('a'+keyByte)), 52)
	return useraccount.Account{UserID: userID, RootPublicKey: bytesOf(keyByte, 32), Username: username,
		RegisteredAt: 1, ProfileUpdatedAt: 1, Status: useraccount.Active}
}

func bytesOf(value byte, size int) []byte {
	data := make([]byte, size)
	for i := range data {
		data[i] = value
	}
	return data
}
