package sqlite

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Lord-Jakub/Acord/internal/community"
	"github.com/Lord-Jakub/Acord/internal/identity"
	"github.com/Lord-Jakub/Acord/internal/messaging"
	"github.com/Lord-Jakub/Acord/internal/useraccount"
	"github.com/Lord-Jakub/Acord/internal/useridentity"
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

func TestMigrationThreePreservesVersionTwoMembersAndMessages(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "private", "accounts.sqlite")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", sqliteDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE schema_migrations(version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for version := 1; version <= 2; version++ {
		sqlBytes, err := migrationFiles.ReadFile(fmt.Sprintf("migrations/%03d_users.sql", version))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(string(sqlBytes)); err != nil {
			t.Fatalf("apply old migration %d: %v", version, err)
		}
		if _, err := db.Exec(`INSERT INTO schema_migrations VALUES (?,1)`, version); err != nil {
			t.Fatal(err)
		}
	}
	_, err = db.Exec(`INSERT INTO users(user_id,root_public_key,username,registered_at,profile_updated_at) VALUES ('acord:usr1:old',zeroblob(32),'olduser',1,1);
		INSERT INTO communities(singleton,community_id,display_name,created_at_ms) VALUES (1,'community-old','Old',1);
		INSERT INTO channels(channel_id,community_id,name,kind,created_at_ms,last_sequence) VALUES ('channel-old','community-old','general','text',1,1);
		INSERT INTO memberships(community_id,user_id,role,joined_at_ms) VALUES ('community-old','acord:usr1:old','member',1);
		INSERT INTO messages(message_id,channel_id,sequence,author_user_id,body,created_at_ms,revision,idempotency_key) VALUES ('message-old','channel-old',1,'acord:usr1:old','kept',1,1,'key-old')`)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	var count int
	if err := store.db.QueryRow(`SELECT count(*) FROM memberships WHERE user_id='acord:usr1:old'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("membership migration count=%d err=%v", count, err)
	}
	message, err := store.GetMessage(ctx, "message-old")
	if err != nil || message.Body == nil || *message.Body != "kept" {
		t.Fatalf("message migration=%+v err=%v", message, err)
	}
}

func TestFederatedJoinPersistsVerifiedProjectionAndLeaveRemovesIt(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "private", "accounts.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.EnsureCommunity(ctx, "Federated"); err != nil {
		t.Fatal(err)
	}
	homeSeed, userSeed := bytes.Repeat([]byte{41}, 32), bytes.Repeat([]byte{42}, 32)
	homeKey, userKey := ed25519.NewKeyFromSeed(homeSeed), ed25519.NewKeyFromSeed(userSeed)
	homeID, _ := identity.ServerID(homeKey[32:])
	userID, _ := useridentity.UserID(userKey[32:])
	avatar := []byte{1, 2, 3}
	digest := sha256.Sum256(avatar)
	media, ref, name := "image/png", "avatar-ref", "remoteguy"
	profile := useraccount.RemoteProfile{UserID: userID, HomeServerID: homeID, Username: name, HomeRootPublicKey: homeKey[32:], UserRootPublicKey: userKey[32:],
		HomeDescriptorPayload: []byte{1}, HomeDescriptorSignature: bytes.Repeat([]byte{1}, 64), RegisteredAtMS: 1000, ProfileUpdatedAtMS: 2000, ProfileObservedAtMS: 3000, AvatarRef: &ref, AvatarMediaType: &media, AvatarSHA256: digest[:], AvatarBytes: avatar}
	created, err := store.JoinFederated(ctx, profile, 4000)
	if err != nil {
		t.Fatal(err)
	}
	if !created {
		t.Fatal("first remote join not marked created")
	}
	loaded, err := store.GetRemoteProfile(ctx, userID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.HomeServerID != homeID || loaded.Username != name || !bytes.Equal(loaded.AvatarBytes, avatar) {
		t.Fatalf("stored profile mismatch: %+v", loaded)
	}
	view, err := store.GetCommunity(ctx, userID)
	if err != nil || view.MemberRole == nil || *view.MemberRole != community.RoleMember {
		t.Fatalf("federated membership view=%+v err=%v", view, err)
	}
	profile.Username = "newname"
	created, err = store.JoinFederated(ctx, profile, 5000)
	if err != nil {
		t.Fatal(err)
	}
	if created {
		t.Fatal("duplicate remote join reported a new membership")
	}
	view, err = store.GetCommunity(ctx, userID)
	if err != nil || view.MemberRole == nil || *view.MemberRole != community.RoleMember {
		t.Fatalf("duplicate join changed membership: %+v %v", view, err)
	}
	channels, err := store.ListChannels(ctx, view.ID)
	if err != nil || len(channels) == 0 {
		t.Fatalf("default channel not available: %v", err)
	}
	message, created, err := store.CreateMessage(ctx, channels[0].ID, userID, "remote-idempotency", "hello from home", 100)
	if err != nil || !created || message.AuthorUserID != userID {
		t.Fatalf("remote authored message=%+v created=%v err=%v", message, created, err)
	}
	communityID := view.ID
	if err := store.LeaveFederated(ctx, communityID, userID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetRemoteProfile(ctx, userID); !errors.Is(err, useraccount.ErrNotFound) {
		t.Fatalf("remote snapshot survived leave: %v", err)
	}
	if _, err := store.GetCommunity(ctx, userID); !errors.Is(err, community.ErrNotFound) {
		t.Fatalf("membership survived leave: %v", err)
	}
}

func TestClaimCommunityOwnerIsFirstWriterOnly(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "private", "accounts.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.EnsureCommunity(ctx, "Acord"); err != nil {
		t.Fatal(err)
	}
	alice, bob := testAccount("alice", 31), testAccount("bob", 32)
	if err := store.Create(ctx, alice); err != nil {
		t.Fatal(err)
	}
	if err := store.Create(ctx, bob); err != nil {
		t.Fatal(err)
	}
	communityID, err := store.ClaimCommunityOwner(ctx, alice.UserID)
	if err != nil || communityID == "" {
		t.Fatalf("claim owner = %q, %v", communityID, err)
	}
	if _, err := store.ClaimCommunityOwner(ctx, alice.UserID); err != nil {
		t.Fatalf("repeat same claim: %v", err)
	}
	if _, err := store.ClaimCommunityOwner(ctx, bob.UserID); !errors.Is(err, community.ErrConflict) {
		t.Fatalf("second owner claim = %v", err)
	}
	value, err := store.GetCommunity(ctx, alice.UserID)
	if err != nil || value.MemberRole == nil || *value.MemberRole != community.RoleOwner {
		t.Fatalf("owner role = %#v, %v", value.MemberRole, err)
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

func TestCommunityMembershipAndMessageLifecycle(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "private", "accounts.sqlite")
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.EnsureCommunity(ctx, "Test Community"); err != nil {
		t.Fatal(err)
	}
	first := testAccount("alice", 1)
	second := testAccount("bob", 2)
	if err := store.Create(ctx, first); err != nil {
		t.Fatal(err)
	}
	if err := store.Create(ctx, second); err != nil {
		t.Fatal(err)
	}
	communityView, err := store.GetCommunity(ctx, first.UserID)
	if err != nil || communityView.DisplayName != "Test Community" || communityView.MemberRole == nil || *communityView.MemberRole != community.RoleMember {
		t.Fatalf("community = %#v, err=%v", communityView, err)
	}
	channels, err := store.ListChannels(ctx, communityView.ID)
	if err != nil || len(channels) != 1 || channels[0].Name != "general" {
		t.Fatalf("channels = %#v, err=%v", channels, err)
	}
	created, firstTry, err := store.CreateMessage(ctx, channels[0].ID, first.UserID, "10000000-0000-4000-8000-000000000001", "hello", 1024)
	if err != nil || !firstTry || created.Sequence != 1 {
		t.Fatalf("created = %#v, first=%v, err=%v", created, firstTry, err)
	}
	retry, firstTry, err := store.CreateMessage(ctx, channels[0].ID, first.UserID, "10000000-0000-4000-8000-000000000001", "hello", 1024)
	if err != nil || firstTry || retry.ID != created.ID || retry.Sequence != created.Sequence {
		t.Fatalf("retry = %#v, first=%v, err=%v", retry, firstTry, err)
	}
	if _, _, err := store.CreateMessage(ctx, channels[0].ID, first.UserID, "10000000-0000-4000-8000-000000000001", "different", 1024); !errors.Is(err, messaging.ErrConflict) {
		t.Fatalf("idempotency body mismatch = %v", err)
	}
	secondMessage, _, err := store.CreateMessage(ctx, channels[0].ID, second.UserID, "10000000-0000-4000-8000-000000000002", "second", 1024)
	if err != nil || secondMessage.Sequence != 2 {
		t.Fatalf("second message = %#v, err=%v", secondMessage, err)
	}
	page, err := store.ListMessages(ctx, channels[0].ID, 1, nil, nil)
	if err != nil || len(page.Items) != 1 || page.Items[0].Sequence != 2 || !page.HasMore {
		t.Fatalf("latest page = %#v, err=%v", page, err)
	}
	after := int64(1)
	page, err = store.ListMessages(ctx, channels[0].ID, 10, nil, &after)
	if err != nil || len(page.Items) != 1 || page.Items[0].Sequence != 2 || page.HasMore || page.NextSequence != 2 {
		t.Fatalf("after page = %#v, err=%v", page, err)
	}
	edited, err := store.EditMessage(ctx, first.UserID, created.ID, 1, "updated", 1024)
	if err != nil || edited.Revision != 2 || edited.EditedAtMS == nil || edited.Body == nil || *edited.Body != "updated" {
		t.Fatalf("edited = %#v, err=%v", edited, err)
	}
	if _, err := store.EditMessage(ctx, first.UserID, created.ID, 1, "stale", 1024); !errors.Is(err, messaging.ErrConflict) {
		t.Fatalf("stale edit = %v", err)
	}
	if err := store.DeleteMessage(ctx, first.UserID, created.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteMessage(ctx, first.UserID, created.ID); err != nil {
		t.Fatalf("repeat delete = %v", err)
	}
	deleted, err := store.GetMessage(ctx, created.ID)
	if err != nil || deleted.Body != nil || deleted.DeletedAtMS == nil || deleted.Revision != 3 {
		t.Fatalf("deleted = %#v, err=%v", deleted, err)
	}
	var rawBody sql.NullString
	if err := store.db.QueryRowContext(ctx, `SELECT body FROM messages WHERE message_id = ?`, created.ID).Scan(&rawBody); err != nil || rawBody.Valid {
		t.Fatalf("deleted message body remains stored: %q, err=%v", rawBody.String, err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	page, err = store.ListMessages(ctx, channels[0].ID, 10, nil, nil)
	if err != nil || len(page.Items) != 2 || page.Items[0].Body != nil || page.Items[0].ID != created.ID || page.Items[1].ID != secondMessage.ID {
		t.Fatalf("messages after database restart = %#v, err=%v", page, err)
	}
}

func TestAvatarStorageReplacementDeleteAndBackup(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "private", "accounts.sqlite")
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.EnsureCommunity(ctx, "Avatar Community"); err != nil {
		t.Fatal(err)
	}
	account := testAccount("avatar_user", 88)
	first := useraccount.Avatar{Ref: "10000000-0000-4000-8000-000000000001", MediaType: "image/png", Width: 1, Height: 1, Digest: make([]byte, 32), Bytes: []byte("normalized-png")}
	account.AvatarRef = &first.Ref
	if err := store.CreateWithAvatar(ctx, account, first); err != nil {
		t.Fatal(err)
	}
	if got, err := store.GetAvatar(ctx, first.Ref); err != nil || string(got.Bytes) != string(first.Bytes) {
		t.Fatalf("stored avatar = %#v, %v", got, err)
	}
	backupPath := filepath.Join(t.TempDir(), "backup", "accounts.sqlite")
	if err := os.MkdirAll(filepath.Dir(backupPath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := store.Backup(ctx, backupPath); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	backup, err := Open(ctx, backupPath)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := backup.GetAvatar(ctx, first.Ref); err != nil || string(got.Bytes) != string(first.Bytes) {
		t.Fatalf("backed-up avatar = %#v, %v", got, err)
	}
	if err := backup.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	second := useraccount.Avatar{Ref: "20000000-0000-4000-8000-000000000002", MediaType: "image/jpeg", Width: 2, Height: 1, Digest: bytes.Repeat([]byte{1}, 32), Bytes: []byte("normalized-jpeg")}
	if err := store.ReplaceAvatar(ctx, account.UserID, second, 1_800_000_000_000); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetAvatar(ctx, first.Ref); !errors.Is(err, useraccount.ErrNotFound) {
		t.Fatalf("old avatar remained after replacement: %v", err)
	}
	updated, err := store.GetByUserID(ctx, account.UserID)
	if err != nil || updated.AvatarRef == nil || *updated.AvatarRef != second.Ref {
		t.Fatalf("account avatar after replacement = %#v, %v", updated.AvatarRef, err)
	}
	if err := store.DeleteAvatar(ctx, account.UserID, 1_800_000_001_000); err != nil {
		t.Fatal(err)
	}
	updated, err = store.GetByUserID(ctx, account.UserID)
	if err != nil || updated.AvatarRef != nil {
		t.Fatalf("account avatar after delete = %#v, %v", updated.AvatarRef, err)
	}
	if _, err := store.GetAvatar(ctx, second.Ref); !errors.Is(err, useraccount.ErrNotFound) {
		t.Fatalf("avatar remained after delete: %v", err)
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
