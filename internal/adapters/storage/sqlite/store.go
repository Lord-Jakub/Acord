// Package sqlite implements the v1 local user-account store.
package sqlite

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Lord-Jakub/Acord/internal/community"
	"github.com/Lord-Jakub/Acord/internal/identity"
	"github.com/Lord-Jakub/Acord/internal/messaging"
	"github.com/Lord-Jakub/Acord/internal/securefile"
	"github.com/Lord-Jakub/Acord/internal/useraccount"
	"github.com/Lord-Jakub/Acord/internal/useridentity"
	"modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

const (
	databaseBusyTimeout = 5 * time.Second
	currentSchema       = 3
)

// ErrBusy indicates that SQLite could not acquire the database within its
// configured busy timeout. Callers may retry with bounded backoff.
var ErrBusy = errors.New("SQLite database busy")

type operationError struct {
	operation string
	cause     error
}

func (e *operationError) Error() string { return "SQLite account " + e.operation + " failed" }
func (e *operationError) Unwrap() error { return e.cause }

// Store owns one SQLite connection pool and an exclusive process lock for a
// database file. Close it during server shutdown.
type Store struct {
	db   *sql.DB
	lock *securefile.Lock
	path string
}

// Open creates or opens a private SQLite database, applies ordered migrations,
// and validates the latest supported schema before returning it.
func Open(ctx context.Context, path string) (*Store, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("database path is required")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve database path: %w", err)
	}
	directory := filepath.Dir(absolute)
	if err := os.MkdirAll(directory, 0700); err != nil {
		return nil, fmt.Errorf("create database directory: %w", err)
	}
	if err := checkPrivateDirectory(directory); err != nil {
		return nil, err
	}
	lock, err := securefile.AcquireLock(absolute + ".lock")
	if err != nil {
		return nil, fmt.Errorf("lock database: %w", err)
	}
	closeLock := true
	defer func() {
		if closeLock {
			_ = lock.Close()
		}
	}()
	if err := prepareDatabaseFile(absolute); err != nil {
		return nil, err
	}
	dsn := sqliteDSN(absolute)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open SQLite database: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)
	closeDB := true
	defer func() {
		if closeDB {
			_ = db.Close()
		}
	}()
	if err := db.PingContext(ctx); err != nil {
		return nil, fmt.Errorf("connect to SQLite database: %w", err)
	}
	if err := migrate(ctx, db); err != nil {
		return nil, err
	}
	if err := validateSchema(ctx, db); err != nil {
		return nil, err
	}
	closeDB = false
	closeLock = false
	return &Store{db: db, lock: lock, path: absolute}, nil
}

// Close closes the connection pool and releases the exclusive process lock.
func (s *Store) Close() error {
	if s == nil {
		return nil
	}
	var dbErr, lockErr error
	if s.db != nil {
		dbErr = s.db.Close()
		s.db = nil
	}
	if s.lock != nil {
		lockErr = s.lock.Close()
		s.lock = nil
	}
	return errors.Join(dbErr, lockErr)
}

// Create atomically inserts one complete active account.
func (s *Store) Create(ctx context.Context, account useraccount.Account) error {
	if account.Status == "" {
		account.Status = useraccount.Active
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return accountOperationError("create", err)
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `INSERT INTO users
		(user_id, root_public_key, username, display_name, bio, avatar_ref, registered_at, profile_updated_at, account_status)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, account.UserID, account.RootPublicKey, account.Username,
		nullableText(account.DisplayName), nullableText(account.Bio), nullableText(account.AvatarRef),
		account.RegisteredAt, account.ProfileUpdatedAt, string(account.Status))
	if err != nil {
		return mapConstraint(err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO memberships (community_id, user_id, role, joined_at_ms)
		SELECT community_id, ?, 'member', ? FROM communities WHERE singleton = 1
		ON CONFLICT (community_id, user_id) DO NOTHING`, account.UserID, unixSecondsToMillis(account.RegisteredAt)); err != nil {
		return accountOperationError("join default community", err)
	}
	if err := tx.Commit(); err != nil {
		return mapConstraint(err)
	}
	return nil
}

// CreateWithAvatar atomically stores a new account, its public normalized
// avatar, and default-community membership.
func (s *Store) CreateWithAvatar(ctx context.Context, account useraccount.Account, avatar useraccount.Avatar) error {
	if account.Status == "" {
		account.Status = useraccount.Active
	}
	if account.AvatarRef == nil || *account.AvatarRef != avatar.Ref {
		return errors.New("account avatar reference does not match image")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return accountOperationError("create", err)
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `INSERT INTO users
		(user_id, root_public_key, username, display_name, bio, avatar_ref, registered_at, profile_updated_at, account_status)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, account.UserID, account.RootPublicKey, account.Username,
		nullableText(account.DisplayName), nullableText(account.Bio), avatar.Ref,
		account.RegisteredAt, account.ProfileUpdatedAt, string(account.Status))
	if err != nil {
		return mapConstraint(err)
	}
	if err := insertAvatar(ctx, tx, account.UserID, avatar, unixSecondsToMillis(account.ProfileUpdatedAt)); err != nil {
		return accountOperationError("create avatar", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO memberships (community_id, user_id, role, joined_at_ms)
		SELECT community_id, ?, 'member', ? FROM communities WHERE singleton = 1`, account.UserID, unixSecondsToMillis(account.RegisteredAt)); err != nil {
		return accountOperationError("join default community", err)
	}
	if err := tx.Commit(); err != nil {
		return mapConstraint(err)
	}
	return nil
}

// ReplaceAvatar atomically switches the profile to a fresh immutable reference
// and replaces the account's sole stored avatar blob.
func (s *Store) ReplaceAvatar(ctx context.Context, userID string, avatar useraccount.Avatar, updatedAt int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return accountOperationError("replace avatar", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO user_avatars
		(user_id, avatar_ref, media_type, width, height, sha256, image_bytes, updated_at_ms)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(user_id) DO UPDATE SET avatar_ref=excluded.avatar_ref, media_type=excluded.media_type,
		width=excluded.width, height=excluded.height, sha256=excluded.sha256,
		image_bytes=excluded.image_bytes, updated_at_ms=excluded.updated_at_ms`,
		userID, avatar.Ref, avatar.MediaType, avatar.Width, avatar.Height, avatar.Digest, avatar.Bytes, updatedAt); err != nil {
		return mapConstraint(err)
	}
	result, err := tx.ExecContext(ctx, `UPDATE users SET avatar_ref=?, profile_updated_at=max(?, profile_updated_at + 1) WHERE user_id=? AND account_status='active'`, avatar.Ref, updatedAt/1000, userID)
	if err != nil {
		return accountOperationError("replace avatar", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return accountOperationError("replace avatar", err)
	}
	if rows == 0 {
		return useraccount.ErrNotFound
	}
	if err := tx.Commit(); err != nil {
		return mapConstraint(err)
	}
	return nil
}

// DeleteAvatar clears the profile reference and blob in one transaction.
func (s *Store) DeleteAvatar(ctx context.Context, userID string, updatedAt int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return accountOperationError("delete avatar", err)
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE users SET avatar_ref=NULL, profile_updated_at=max(?, profile_updated_at + 1) WHERE user_id=? AND account_status='active'`, updatedAt/1000, userID)
	if err != nil {
		return accountOperationError("delete avatar", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return accountOperationError("delete avatar", err)
	}
	if rows == 0 {
		return useraccount.ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM user_avatars WHERE user_id=?`, userID); err != nil {
		return accountOperationError("delete avatar", err)
	}
	return tx.Commit()
}

// GetAvatar retrieves normalized image data by its public immutable reference.
func (s *Store) GetAvatar(ctx context.Context, ref string) (useraccount.Avatar, error) {
	var result useraccount.Avatar
	err := s.db.QueryRowContext(ctx, `SELECT avatar_ref, media_type, width, height, sha256, image_bytes
		FROM user_avatars WHERE avatar_ref=?`, ref).Scan(&result.Ref, &result.MediaType, &result.Width, &result.Height, &result.Digest, &result.Bytes)
	if errors.Is(err, sql.ErrNoRows) {
		return useraccount.Avatar{}, useraccount.ErrNotFound
	}
	if err != nil {
		return useraccount.Avatar{}, accountOperationError("get avatar", err)
	}
	result.Digest = append([]byte(nil), result.Digest...)
	result.Bytes = append([]byte(nil), result.Bytes...)
	return result, nil
}

func insertAvatar(ctx context.Context, tx *sql.Tx, userID string, avatar useraccount.Avatar, updatedAt int64) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO user_avatars
		(user_id, avatar_ref, media_type, width, height, sha256, image_bytes, updated_at_ms)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, userID, avatar.Ref, avatar.MediaType, avatar.Width, avatar.Height, avatar.Digest, avatar.Bytes, updatedAt)
	return err
}

// EnsureCommunity creates the server's one community and its default channel
// if migration 2 has not provisioned them yet. Existing community metadata is
// never overwritten by a config change.
func (s *Store) EnsureCommunity(ctx context.Context, displayName string) error {
	if strings.TrimSpace(displayName) == "" {
		return errors.New("community display name is required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return accountOperationError("initialize community", err)
	}
	defer tx.Rollback()
	var count int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM communities WHERE singleton = 1`).Scan(&count); err != nil {
		return accountOperationError("initialize community", err)
	}
	if count == 0 {
		communityID, err := uuidV4()
		if err != nil {
			return err
		}
		channelID, err := uuidV4()
		if err != nil {
			return err
		}
		now := time.Now().UTC().UnixMilli()
		if _, err := tx.ExecContext(ctx, `INSERT INTO communities(singleton, community_id, display_name, created_at_ms)
			VALUES (1, ?, ?, ?)`, communityID, displayName, now); err != nil {
			return accountOperationError("create community", err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO channels(channel_id, community_id, name, kind, created_at_ms)
			VALUES (?, ?, 'general', 'text', ?)`, channelID, communityID, now); err != nil {
			return accountOperationError("create default channel", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return accountOperationError("initialize community", err)
	}
	return nil
}

func unixSecondsToMillis(value int64) int64 { return value * 1000 }

func uuidV4() (string, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", fmt.Errorf("generate UUID: %w", err)
	}
	id[6] = id[6]&0x0f | 0x40
	id[8] = id[8]&0x3f | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", id[0:4], id[4:6], id[6:8], id[8:10], id[10:16]), nil
}

// GetCommunity returns the singleton community and the requesting member's
// current effective role. A missing membership intentionally maps to not found.
func (s *Store) GetCommunity(ctx context.Context, userID string) (community.Community, error) {
	var result community.Community
	var owner, role sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT c.community_id, c.display_name, c.owner_user_id,
		CASE WHEN c.owner_user_id = ? THEN 'owner' ELSE m.role END
		FROM communities c LEFT JOIN memberships m ON m.community_id = c.community_id AND m.user_id = ?
		WHERE c.singleton = 1`, userID, userID).Scan(&result.ID, &result.DisplayName, &owner, &role)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !role.Valid {
		return community.Community{}, community.ErrNotFound
	}
	if err != nil {
		return community.Community{}, fmt.Errorf("read community: %w", err)
	}
	if owner.Valid {
		result.OwnerUserID = &owner.String
	}
	if role.Valid {
		parsed := community.Role(role.String)
		result.MemberRole = &parsed
	}
	return result, nil
}

// GetPublicCommunity returns the singleton's public name and identifier without membership data.
func (s *Store) GetPublicCommunity(ctx context.Context) (community.Community, error) {
	var result community.Community
	err := s.db.QueryRowContext(ctx, `SELECT community_id,display_name,owner_user_id FROM communities WHERE singleton=1`).Scan(&result.ID, &result.DisplayName, &result.OwnerUserID)
	if errors.Is(err, sql.ErrNoRows) {
		return result, community.ErrNotFound
	}
	if err != nil {
		return result, accountOperationError("read public community", err)
	}
	return result, nil
}

// ListChannels returns active text channels in deterministic creation order.
func (s *Store) ListChannels(ctx context.Context, communityID string) ([]community.Channel, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT channel_id, community_id, name, kind, created_at_ms,
		created_by, last_sequence FROM channels WHERE community_id = ? ORDER BY created_at_ms, channel_id`, communityID)
	if err != nil {
		return nil, fmt.Errorf("list channels: %w", err)
	}
	defer rows.Close()
	channels := make([]community.Channel, 0)
	for rows.Next() {
		var channel community.Channel
		var creator sql.NullString
		if err := rows.Scan(&channel.ID, &channel.CommunityID, &channel.Name, &channel.Kind, &channel.CreatedAtMS,
			&creator, &channel.LastSequence); err != nil {
			return nil, fmt.Errorf("read channel: %w", err)
		}
		if creator.Valid {
			channel.CreatedBy = &creator.String
		}
		channels = append(channels, channel)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list channels: %w", err)
	}
	return channels, nil
}

// CreateChannel persists a channel if the community is below its v1 cap.
func (s *Store) CreateChannel(ctx context.Context, communityID, name, creator string, createdAtMS int64) (community.Channel, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM channels WHERE community_id = ?`, communityID).Scan(&count); err != nil {
		return community.Channel{}, fmt.Errorf("count channels: %w", err)
	}
	if count >= 100 {
		return community.Channel{}, community.ErrConflict
	}
	id, err := uuidV4()
	if err != nil {
		return community.Channel{}, err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO channels(channel_id, community_id, name, kind, created_at_ms, created_by)
		VALUES (?, ?, ?, 'text', ?, ?)`, id, communityID, name, createdAtMS, creator)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique constraint") {
			return community.Channel{}, community.ErrConflict
		}
		return community.Channel{}, fmt.Errorf("create channel: %w", err)
	}
	return community.Channel{ID: id, CommunityID: communityID, Name: name, Kind: "text", CreatedAtMS: createdAtMS, CreatedBy: &creator}, nil
}

// SetMemberRole updates an existing non-owner member's role.
func (s *Store) SetMemberRole(ctx context.Context, communityID, userID string, role community.Role, atMS int64) error {
	result, err := s.db.ExecContext(ctx, `UPDATE memberships SET role = ? WHERE community_id = ? AND user_id = ?
		AND user_id <> (SELECT owner_user_id FROM communities WHERE singleton = 1)`, string(role), communityID, userID)
	if err != nil {
		return fmt.Errorf("update member role: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return community.ErrNotFound
	}
	_ = atMS // role changes do not currently have an audit/history table.
	return nil
}

// ClaimCommunityOwner assigns the initial owner exactly once. Repeating the
// same claim is idempotent; another claimant cannot replace the owner.
func (s *Store) ClaimCommunityOwner(ctx context.Context, userID string) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", accountOperationError("claim community owner", err)
	}
	defer tx.Rollback()
	var communityID string
	var owner sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT community_id, owner_user_id FROM communities WHERE singleton = 1`).Scan(&communityID, &owner); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", community.ErrNotFound
		}
		return "", accountOperationError("read community owner", err)
	}
	if owner.Valid {
		if owner.String == userID {
			return communityID, nil
		}
		return "", community.ErrConflict
	}
	var member int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM memberships WHERE community_id = ? AND user_id = ?`, communityID, userID).Scan(&member); err != nil {
		return "", accountOperationError("verify community member", err)
	}
	if member != 1 {
		return "", community.ErrNotFound
	}
	result, err := tx.ExecContext(ctx, `UPDATE communities SET owner_user_id = ? WHERE singleton = 1 AND owner_user_id IS NULL`, userID)
	if err != nil {
		return "", accountOperationError("claim community owner", err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return "", err
	}
	if changed != 1 {
		return "", community.ErrConflict
	}
	if err := tx.Commit(); err != nil {
		return "", accountOperationError("claim community owner", err)
	}
	return communityID, nil
}

// CanAccessChannel checks active local community membership for API use cases.
func (s *Store) CanAccessChannel(ctx context.Context, userID, channelID string) error {
	var exists int
	err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM channels c JOIN memberships m ON m.community_id = c.community_id
		WHERE c.channel_id = ? AND m.user_id = ?`, channelID, userID).Scan(&exists)
	if err != nil || exists != 1 {
		return community.ErrNotFound
	}
	return nil
}

// GetMessage returns a message including its tombstone fields.
func (s *Store) GetMessage(ctx context.Context, messageID string) (messaging.Message, error) {
	return s.readMessage(ctx, `SELECT message_id, channel_id, sequence, author_user_id, body, created_at_ms,
		edited_at_ms, deleted_at_ms, deleted_by, revision FROM messages WHERE message_id = ?`, messageID)
}

func (s *Store) readMessage(ctx context.Context, query string, args ...any) (messaging.Message, error) {
	var value messaging.Message
	var body, deletedBy sql.NullString
	var editedAt, deletedAt sql.NullInt64
	err := s.db.QueryRowContext(ctx, query, args...).Scan(&value.ID, &value.ChannelID, &value.Sequence,
		&value.AuthorUserID, &body, &value.CreatedAtMS, &editedAt, &deletedAt, &deletedBy, &value.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return messaging.Message{}, messaging.ErrNotFound
	}
	if err != nil {
		return messaging.Message{}, fmt.Errorf("read message: %w", err)
	}
	if body.Valid {
		value.Body = &body.String
	}
	if editedAt.Valid {
		value.EditedAtMS = &editedAt.Int64
	}
	if deletedAt.Valid {
		value.DeletedAtMS = &deletedAt.Int64
	}
	if deletedBy.Valid {
		value.DeletedBy = &deletedBy.String
	}
	return value, nil
}

// CreateMessage allocates a per-channel sequence and inserts the message in a
// single transaction. An identical idempotency retry returns its original row.
func (s *Store) CreateMessage(ctx context.Context, channelID, authorID, key, body string, maxBytes int) (messaging.Message, bool, error) {
	if len(body) > maxBytes {
		return messaging.Message{}, false, errors.New("message body exceeds configured limit")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return messaging.Message{}, false, err
	}
	defer tx.Rollback()
	var oldBody sql.NullString
	var oldID sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT message_id, body FROM messages WHERE author_user_id = ? AND idempotency_key = ?`, authorID, key).Scan(&oldID, &oldBody)
	if err == nil {
		if !oldBody.Valid || oldBody.String != body {
			return messaging.Message{}, false, messaging.ErrConflict
		}
		message, readErr := readMessage(ctx, tx, `SELECT message_id, channel_id, sequence, author_user_id, body, created_at_ms,
			edited_at_ms, deleted_at_ms, deleted_by, revision FROM messages WHERE message_id = ?`, oldID.String)
		return message, false, readErr
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return messaging.Message{}, false, err
	}
	var sequence int64
	if err := tx.QueryRowContext(ctx, `UPDATE channels SET last_sequence = last_sequence + 1 WHERE channel_id = ? RETURNING last_sequence`, channelID).Scan(&sequence); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return messaging.Message{}, false, messaging.ErrNotFound
		}
		return messaging.Message{}, false, err
	}
	id, err := uuidV4()
	if err != nil {
		return messaging.Message{}, false, err
	}
	now := time.Now().UTC().UnixMilli()
	if _, err := tx.ExecContext(ctx, `INSERT INTO messages(message_id, channel_id, sequence, author_user_id, body, created_at_ms, revision, idempotency_key)
		VALUES (?, ?, ?, ?, ?, ?, 1, ?)`, id, channelID, sequence, authorID, body, now, key); err != nil {
		return messaging.Message{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return messaging.Message{}, false, err
	}
	bodyCopy := body
	return messaging.Message{ID: id, ChannelID: channelID, Sequence: sequence, AuthorUserID: authorID,
		Body: &bodyCopy, CreatedAtMS: now, Revision: 1}, true, nil
}

type messageReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func readMessage(ctx context.Context, reader messageReader, query string, args ...any) (messaging.Message, error) {
	var value messaging.Message
	var body, deletedBy sql.NullString
	var editedAt, deletedAt sql.NullInt64
	err := reader.QueryRowContext(ctx, query, args...).Scan(&value.ID, &value.ChannelID, &value.Sequence,
		&value.AuthorUserID, &body, &value.CreatedAtMS, &editedAt, &deletedAt, &deletedBy, &value.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return messaging.Message{}, messaging.ErrNotFound
	}
	if err != nil {
		return messaging.Message{}, fmt.Errorf("read message: %w", err)
	}
	if body.Valid {
		value.Body = &body.String
	}
	if editedAt.Valid {
		value.EditedAtMS = &editedAt.Int64
	}
	if deletedAt.Valid {
		value.DeletedAtMS = &deletedAt.Int64
	}
	if deletedBy.Valid {
		value.DeletedBy = &deletedBy.String
	}
	return value, nil
}

// ListMessages returns bounded messages in ascending sequence order.
func (s *Store) ListMessages(ctx context.Context, channelID string, limit int, before, after *int64) (messaging.Page, error) {
	operator := ""
	var cursor any
	order := "DESC"
	if before != nil {
		operator, cursor, order = "<", *before, "DESC"
	} else if after != nil {
		operator, cursor, order = ">", *after, "ASC"
	}
	query := `SELECT message_id, channel_id, sequence, author_user_id, body, created_at_ms, edited_at_ms, deleted_at_ms, deleted_by, revision FROM messages WHERE channel_id = ?`
	args := []any{channelID}
	if operator != "" {
		query += ` AND sequence ` + operator + ` ?`
		args = append(args, cursor)
	}
	query += ` ORDER BY sequence ` + order + ` LIMIT ?`
	args = append(args, limit+1)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return messaging.Page{}, err
	}
	defer rows.Close()
	items := make([]messaging.Message, 0, limit+1)
	for rows.Next() {
		var m messaging.Message
		var body, deletedBy sql.NullString
		var editedAt, deletedAt sql.NullInt64
		if err := rows.Scan(&m.ID, &m.ChannelID, &m.Sequence, &m.AuthorUserID, &body, &m.CreatedAtMS, &editedAt, &deletedAt, &deletedBy, &m.Revision); err != nil {
			return messaging.Page{}, err
		}
		if body.Valid {
			m.Body = &body.String
		}
		if editedAt.Valid {
			m.EditedAtMS = &editedAt.Int64
		}
		if deletedAt.Valid {
			m.DeletedAtMS = &deletedAt.Int64
		}
		if deletedBy.Valid {
			m.DeletedBy = &deletedBy.String
		}
		items = append(items, m)
	}
	if err := rows.Err(); err != nil {
		return messaging.Page{}, err
	}
	page := messaging.Page{Items: items}
	if len(items) > limit {
		page.HasMore = true
		items = items[:limit]
		page.Items = items
	}
	if before != nil || after == nil {
		for i, j := 0, len(page.Items)-1; i < j; i, j = i+1, j-1 {
			page.Items[i], page.Items[j] = page.Items[j], page.Items[i]
		}
	}
	if len(page.Items) > 0 {
		page.NextSequence = page.Items[len(page.Items)-1].Sequence
	} else if before != nil {
		page.NextSequence = *before
	} else if after != nil {
		page.NextSequence = *after
	}
	if before == nil && after == nil && len(page.Items) > 0 && !page.HasMore {
		var older int
		if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM messages WHERE channel_id = ? AND sequence < ?`, channelID, page.Items[0].Sequence).Scan(&older); err != nil {
			return messaging.Page{}, err
		}
		page.HasMore = older > 0
	}
	return page, nil
}

// EditMessage applies a revision compare-and-swap for the original author.
func (s *Store) EditMessage(ctx context.Context, userID, messageID string, expected int64, body string, maxBytes int) (messaging.Message, error) {
	if len(body) > maxBytes {
		return messaging.Message{}, errors.New("message body exceeds configured limit")
	}
	now := time.Now().UTC().UnixMilli()
	result, err := s.db.ExecContext(ctx, `UPDATE messages SET body = ?, edited_at_ms = ?, revision = revision + 1
		WHERE message_id = ? AND author_user_id = ? AND revision = ? AND deleted_at_ms IS NULL`, body, now, messageID, userID, expected)
	if err != nil {
		return messaging.Message{}, err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return messaging.Message{}, err
	}
	if rows != 1 {
		return messaging.Message{}, messaging.ErrConflict
	}
	return s.GetMessage(ctx, messageID)
}

// DeleteMessage clears message content once and leaves an idempotent tombstone.
func (s *Store) DeleteMessage(ctx context.Context, userID, messageID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var deleted sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT deleted_at_ms FROM messages WHERE message_id = ?`, messageID).Scan(&deleted); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return messaging.ErrNotFound
		}
		return err
	}
	if deleted.Valid {
		return nil
	}
	result, err := tx.ExecContext(ctx, `UPDATE messages SET body = NULL, deleted_at_ms = ?, deleted_by = ?, revision = revision + 1
		WHERE message_id = ? AND deleted_at_ms IS NULL`, time.Now().UTC().UnixMilli(), userID, messageID)
	if err != nil {
		return err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows != 1 {
		return messaging.ErrConflict
	}
	return tx.Commit()
}

// GetByUserID returns an account by its canonical stable ID.
func (s *Store) GetByUserID(ctx context.Context, userID string) (useraccount.Account, error) {
	return s.get(ctx, `SELECT user_id, root_public_key, username, display_name, bio, avatar_ref,
		registered_at, profile_updated_at, account_status FROM users WHERE user_id = ?`, userID)
}

// GetByPublicKey returns an account by its exact raw Ed25519 public key.
func (s *Store) GetByPublicKey(ctx context.Context, publicKey []byte) (useraccount.Account, error) {
	return s.get(ctx, `SELECT user_id, root_public_key, username, display_name, bio, avatar_ref,
		registered_at, profile_updated_at, account_status FROM users WHERE root_public_key = ?`, publicKey)
}

// GetByUsername returns an account by exact server-local username.
func (s *Store) GetByUsername(ctx context.Context, username string) (useraccount.Account, error) {
	return s.get(ctx, `SELECT user_id, root_public_key, username, display_name, bio, avatar_ref,
		registered_at, profile_updated_at, account_status FROM users WHERE username = ? COLLATE BINARY`, username)
}

// JoinFederated atomically activates community membership and stores the
// already verified home profile snapshot. Existing membership keeps its role
// and join timestamp while its verified profile may be refreshed.
func (s *Store) JoinFederated(ctx context.Context, profile useraccount.RemoteProfile, joinedAtMS int64) (bool, error) {
	if joinedAtMS < 0 || profile.ProfileObservedAtMS < 0 || profile.RegisteredAtMS < 0 || profile.ProfileUpdatedAtMS < profile.RegisteredAtMS {
		return false, errors.New("remote profile timestamps are invalid")
	}
	if len(profile.HomeRootPublicKey) != 32 || len(profile.UserRootPublicKey) != 32 {
		return false, errors.New("remote profile keys are invalid")
	}
	if len(profile.HomeDescriptorPayload) == 0 || len(profile.HomeDescriptorPayload) > 16<<10 || len(profile.HomeDescriptorSignature) != 64 {
		return false, errors.New("remote profile home descriptor is invalid")
	}
	homeID, err := identity.ServerID(profile.HomeRootPublicKey)
	if err != nil || homeID != profile.HomeServerID {
		return false, errors.New("remote profile home identity mismatch")
	}
	userID, err := useridentity.UserID(profile.UserRootPublicKey)
	if err != nil || userID != profile.UserID {
		return false, errors.New("remote profile user identity mismatch")
	}
	if err := useridentity.ValidateProfile(profile.Username, profile.DisplayName, profile.Bio); err != nil {
		return false, err
	}
	if profile.AvatarRef == nil {
		if profile.AvatarMediaType != nil || profile.AvatarSHA256 != nil || profile.AvatarBytes != nil {
			return false, errors.New("remote avatar fields are incomplete")
		}
	} else {
		if profile.AvatarMediaType == nil || (*profile.AvatarMediaType != "image/png" && *profile.AvatarMediaType != "image/jpeg") || len(profile.AvatarSHA256) != sha256.Size || len(profile.AvatarBytes) == 0 || len(profile.AvatarBytes) > 1<<20 {
			return false, errors.New("remote avatar fields are invalid")
		}
		digest := sha256.Sum256(profile.AvatarBytes)
		if string(digest[:]) != string(profile.AvatarSHA256) {
			return false, errors.New("remote avatar digest mismatch")
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, accountOperationError("federated join", err)
	}
	defer tx.Rollback()
	var communityID string
	if err := tx.QueryRowContext(ctx, `SELECT community_id FROM communities WHERE singleton = 1`).Scan(&communityID); err != nil {
		return false, accountOperationError("load community for federated join", err)
	}
	inserted, err := tx.ExecContext(ctx, `INSERT INTO memberships (community_id,user_id,role,joined_at_ms) VALUES (?,?,'member',?) ON CONFLICT (community_id,user_id) DO NOTHING`, communityID, profile.UserID, joinedAtMS)
	if err != nil {
		return false, mapConstraint(err)
	}
	rows, err := inserted.RowsAffected()
	if err != nil {
		return false, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO remote_profiles
		(user_id,home_server_id,home_root_public_key,home_descriptor_payload,home_descriptor_signature,user_root_public_key,username,display_name,bio,registered_at_ms,profile_updated_at_ms,avatar_ref,avatar_media_type,avatar_sha256,avatar_bytes,profile_observed_at_ms)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(user_id) DO UPDATE SET
		home_server_id=excluded.home_server_id,home_root_public_key=excluded.home_root_public_key,home_descriptor_payload=excluded.home_descriptor_payload,home_descriptor_signature=excluded.home_descriptor_signature,user_root_public_key=excluded.user_root_public_key,
		username=excluded.username,display_name=excluded.display_name,bio=excluded.bio,registered_at_ms=excluded.registered_at_ms,
		profile_updated_at_ms=excluded.profile_updated_at_ms,avatar_ref=excluded.avatar_ref,avatar_media_type=excluded.avatar_media_type,
		avatar_sha256=excluded.avatar_sha256,avatar_bytes=excluded.avatar_bytes,profile_observed_at_ms=excluded.profile_observed_at_ms`,
		profile.UserID, profile.HomeServerID, profile.HomeRootPublicKey, profile.HomeDescriptorPayload, profile.HomeDescriptorSignature, profile.UserRootPublicKey, profile.Username, nullableText(profile.DisplayName), nullableText(profile.Bio),
		profile.RegisteredAtMS, profile.ProfileUpdatedAtMS, nullableText(profile.AvatarRef), nullableText(profile.AvatarMediaType), nullableBytes(profile.AvatarSHA256), nullableBytes(profile.AvatarBytes), profile.ProfileObservedAtMS)
	if err != nil {
		return false, accountOperationError("store remote profile", err)
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return rows == 1, nil
}

// LeaveFederated removes the active community membership and its cached profile atomically.
func (s *Store) LeaveFederated(ctx context.Context, communityID, userID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM memberships WHERE community_id=? AND user_id=?`, communityID, userID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM remote_profiles WHERE user_id=?`, userID); err != nil {
		return err
	}
	return tx.Commit()
}

// GetRemoteProfile returns the community's currently verified profile snapshot.
func (s *Store) GetRemoteProfile(ctx context.Context, userID string) (useraccount.RemoteProfile, error) {
	var p useraccount.RemoteProfile
	var displayName, bio, avatarRef, media sql.NullString
	var digest, avatar []byte
	err := s.db.QueryRowContext(ctx, `SELECT user_id,home_server_id,home_root_public_key,home_descriptor_payload,home_descriptor_signature,user_root_public_key,username,display_name,bio,registered_at_ms,profile_updated_at_ms,avatar_ref,avatar_media_type,avatar_sha256,avatar_bytes,profile_observed_at_ms FROM remote_profiles WHERE user_id=?`, userID).Scan(
		&p.UserID, &p.HomeServerID, &p.HomeRootPublicKey, &p.HomeDescriptorPayload, &p.HomeDescriptorSignature, &p.UserRootPublicKey, &p.Username, &displayName, &bio, &p.RegisteredAtMS, &p.ProfileUpdatedAtMS, &avatarRef, &media, &digest, &avatar, &p.ProfileObservedAtMS)
	if errors.Is(err, sql.ErrNoRows) {
		return p, useraccount.ErrNotFound
	}
	if err != nil {
		return p, accountOperationError("read remote profile", err)
	}
	if displayName.Valid {
		p.DisplayName = &displayName.String
	}
	if bio.Valid {
		p.Bio = &bio.String
	}
	if avatarRef.Valid {
		p.AvatarRef = &avatarRef.String
	}
	if media.Valid {
		p.AvatarMediaType = &media.String
	}
	p.AvatarSHA256 = append([]byte(nil), digest...)
	p.AvatarBytes = append([]byte(nil), avatar...)
	return p, nil
}

// GetFederatedMembership returns the durable join timestamp and effective stored role.
func (s *Store) GetFederatedMembership(ctx context.Context, communityID, userID string) (int64, community.Role, error) {
	var joined int64
	var role string
	err := s.db.QueryRowContext(ctx, `SELECT joined_at_ms,role FROM memberships WHERE community_id=? AND user_id=?`, communityID, userID).Scan(&joined, &role)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", community.ErrNotFound
	}
	if err != nil {
		return 0, "", accountOperationError("read federated membership", err)
	}
	return joined, community.Role(role), nil
}

func nullableBytes(value []byte) any {
	if value == nil {
		return nil
	}
	return value
}

// UpdateProfile updates all user-editable profile fields in one SQL statement.
func (s *Store) UpdateProfile(ctx context.Context, userID string, patch useraccount.ProfilePatch, updatedAt int64) error {
	if patch.Username == nil && !patch.DisplayName.Present && !patch.Bio.Present {
		return errors.New("profile patch is empty")
	}
	var username any
	if patch.Username != nil {
		username = *patch.Username
	}
	var displayName, bio any
	if patch.DisplayName.Present {
		displayName = nullableText(patch.DisplayName.Value)
	}
	if patch.Bio.Present {
		bio = nullableText(patch.Bio.Value)
	}
	result, err := s.db.ExecContext(ctx, `UPDATE users SET
		username = CASE WHEN ? THEN ? ELSE username END,
		display_name = CASE WHEN ? THEN ? ELSE display_name END,
		bio = CASE WHEN ? THEN ? ELSE bio END,
		profile_updated_at = max(?, profile_updated_at + 1)
		WHERE user_id = ?`,
		patch.Username != nil, username,
		patch.DisplayName.Present, displayName,
		patch.Bio.Present, bio,
		updatedAt, userID)
	if err != nil {
		return mapConstraint(err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return accountOperationError("update", err)
	}
	if rows == 0 {
		return useraccount.ErrNotFound
	}
	return nil
}

// SetStatus stores the operator/application account status.
func (s *Store) SetStatus(ctx context.Context, userID string, status useraccount.Status) error {
	if status != useraccount.Active && status != useraccount.Disabled {
		return errors.New("invalid account status")
	}
	result, err := s.db.ExecContext(ctx, `UPDATE users SET account_status = ? WHERE user_id = ?`, string(status), userID)
	if err != nil {
		return accountOperationError("status update", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return accountOperationError("status update", err)
	}
	if rows == 0 {
		return useraccount.ErrNotFound
	}
	return nil
}

// Backup creates a new, owner-only, SQLite-consistent snapshot at destination.
// The destination must not already exist. VACUUM INTO serializes through the
// single database connection and does not copy an active WAL file by hand.
func (s *Store) Backup(ctx context.Context, destination string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	absolute, err := filepath.Abs(destination)
	if err != nil {
		return fmt.Errorf("resolve backup path: %w", err)
	}
	directory := filepath.Dir(absolute)
	if err := os.MkdirAll(directory, 0700); err != nil {
		return fmt.Errorf("create backup directory: %w", err)
	}
	if err := checkPrivateDirectory(directory); err != nil {
		return err
	}
	sourcePath, err := filepath.EvalSymlinks(s.path)
	if err != nil {
		return fmt.Errorf("resolve source database: %w", err)
	}
	backupDirectory, err := filepath.EvalSymlinks(directory)
	if err != nil {
		return fmt.Errorf("resolve backup directory: %w", err)
	}
	if filepath.Clean(sourcePath) == filepath.Join(backupDirectory, filepath.Base(absolute)) {
		return errors.New("backup destination must differ from the source database")
	}
	if _, err := os.Lstat(absolute); err == nil {
		return os.ErrExist
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect backup destination: %w", err)
	}
	temp, err := os.CreateTemp(directory, ".acord-backup-*")
	if err != nil {
		return fmt.Errorf("create temporary backup: %w", err)
	}
	tempPath := temp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tempPath)
		}
	}()
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close temporary backup: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, `VACUUM INTO ?`, tempPath); err != nil {
		return accountOperationError("backup", err)
	}
	if err := os.Chmod(tempPath, 0600); err != nil {
		return fmt.Errorf("secure backup file: %w", err)
	}
	backup, err := os.Open(tempPath)
	if err != nil {
		return fmt.Errorf("open completed backup: %w", err)
	}
	if err := backup.Sync(); err != nil {
		_ = backup.Close()
		return fmt.Errorf("sync completed backup: %w", err)
	}
	if err := backup.Close(); err != nil {
		return fmt.Errorf("close completed backup: %w", err)
	}
	if err := os.Link(tempPath, absolute); err != nil {
		if errors.Is(err, os.ErrExist) {
			return os.ErrExist
		}
		return fmt.Errorf("publish backup: %w", err)
	}
	if err := os.Remove(tempPath); err != nil {
		return fmt.Errorf("remove temporary backup link: %w", err)
	}
	cleanup = false
	dir, err := os.Open(directory)
	if err != nil {
		return fmt.Errorf("open backup directory: %w", err)
	}
	defer dir.Close()
	if err := dir.Sync(); err != nil {
		return fmt.Errorf("sync backup directory: %w", err)
	}
	return nil
}

func (s *Store) get(ctx context.Context, query string, arg any) (useraccount.Account, error) {
	var account useraccount.Account
	var displayName, bio, avatarRef sql.NullString
	err := s.db.QueryRowContext(ctx, query, arg).Scan(&account.UserID, &account.RootPublicKey,
		&account.Username, &displayName, &bio, &avatarRef, &account.RegisteredAt,
		&account.ProfileUpdatedAt, &account.Status)
	if errors.Is(err, sql.ErrNoRows) {
		return useraccount.Account{}, useraccount.ErrNotFound
	}
	if err != nil {
		return useraccount.Account{}, accountOperationError("read", err)
	}
	if displayName.Valid {
		account.DisplayName = &displayName.String
	}
	if bio.Valid {
		account.Bio = &bio.String
	}
	if avatarRef.Valid {
		account.AvatarRef = &avatarRef.String
	}
	return account, nil
}

func migrate(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL)`); err != nil {
		return fmt.Errorf("initialize migration history: %w", err)
	}
	rows, err := db.QueryContext(ctx, `SELECT version FROM schema_migrations ORDER BY version`)
	if err != nil {
		return fmt.Errorf("read migration history: %w", err)
	}
	var versions []int
	for rows.Next() {
		var version int
		if err := rows.Scan(&version); err != nil {
			rows.Close()
			return fmt.Errorf("read migration version: %w", err)
		}
		versions = append(versions, version)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("read migration history: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close migration history: %w", err)
	}
	for i, version := range versions {
		if version != i+1 {
			return fmt.Errorf("unsupported migration history at version %d", version)
		}
	}
	if len(versions) > currentSchema {
		return fmt.Errorf("database schema version %d is newer than supported version %d", len(versions), currentSchema)
	}
	for version := len(versions) + 1; version <= currentSchema; version++ {
		migration, err := migrationFiles.ReadFile(fmt.Sprintf("migrations/%03d_users.sql", version))
		if err != nil {
			return fmt.Errorf("read migration %d: %w", version, err)
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin migration %d: %w", version, err)
		}
		if _, err = tx.ExecContext(ctx, string(migration)); err == nil {
			_, err = tx.ExecContext(ctx, `INSERT INTO schema_migrations(version, applied_at) VALUES (?, ?)`, version, time.Now().UTC().Unix())
		}
		if err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("apply migration %d: %w", version, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %d: %w", version, err)
		}
	}
	return nil
}

func validateSchema(ctx context.Context, db *sql.DB) error {
	var count int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&count); err != nil {
		return fmt.Errorf("validate migration history: %w", err)
	}
	if count != currentSchema {
		return fmt.Errorf("unsupported database schema version %d", count)
	}
	for _, table := range []string{"communities", "channels", "memberships", "user_avatars", "messages", "remote_profiles"} {
		var exists int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_schema WHERE type = 'table' AND name = ?`, table).Scan(&exists); err != nil {
			return fmt.Errorf("validate %s table: %w", table, err)
		}
		if exists != 1 {
			return fmt.Errorf("unsupported schema: missing %s table", table)
		}
	}
	expectedDDL, err := migrationFiles.ReadFile("migrations/001_users.sql")
	if err != nil {
		return fmt.Errorf("read current schema definition: %w", err)
	}
	var actualDDL string
	if err := db.QueryRowContext(ctx, `SELECT sql FROM sqlite_schema WHERE type = 'table' AND name = 'users'`).Scan(&actualDDL); err != nil {
		return fmt.Errorf("read users table schema: %w", err)
	}
	expectedSQL := strings.TrimSuffix(strings.TrimSpace(string(expectedDDL)), ";")
	if strings.TrimSpace(actualDDL) != expectedSQL {
		return errors.New("unsupported users table schema")
	}
	rows, err := db.QueryContext(ctx, `PRAGMA table_info(users)`)
	if err != nil {
		return fmt.Errorf("validate users table: %w", err)
	}
	type columnDefinition struct {
		name, dataType   string
		notNull, primary int
		defaultValue     sql.NullString
	}
	columns := make([]columnDefinition, 0, 9)
	for rows.Next() {
		var cid, notNull, primary int
		var name, dataType string
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &dataType, &notNull, &defaultValue, &primary); err != nil {
			rows.Close()
			return fmt.Errorf("read users table definition: %w", err)
		}
		columns = append(columns, columnDefinition{name: name, dataType: dataType, notNull: notNull, primary: primary, defaultValue: defaultValue})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("read users table definition: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close users table definition: %w", err)
	}
	expected := []columnDefinition{
		{name: "user_id", dataType: "TEXT", primary: 1},
		{name: "root_public_key", dataType: "BLOB", notNull: 1},
		{name: "username", dataType: "TEXT", notNull: 1},
		{name: "display_name", dataType: "TEXT"},
		{name: "bio", dataType: "TEXT"},
		{name: "avatar_ref", dataType: "TEXT"},
		{name: "registered_at", dataType: "INTEGER", notNull: 1},
		{name: "profile_updated_at", dataType: "INTEGER", notNull: 1},
		{name: "account_status", dataType: "TEXT", notNull: 1, defaultValue: sql.NullString{String: "'active'", Valid: true}},
	}
	if len(columns) != len(expected) {
		return errors.New("unsupported users table schema")
	}
	for i, column := range columns {
		want := expected[i]
		if column.name != want.name || column.dataType != want.dataType || column.notNull != want.notNull || column.primary != want.primary || column.defaultValue != want.defaultValue {
			return errors.New("unsupported users table schema")
		}
	}
	return nil
}

func sqliteDSN(path string) string {
	u := url.URL{Scheme: "file", Path: path}
	query := url.Values{}
	query.Add("_pragma", "journal_mode(WAL)")
	query.Add("_pragma", "synchronous(FULL)")
	query.Add("_pragma", "foreign_keys(1)")
	query.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", databaseBusyTimeout.Milliseconds()))
	u.RawQuery = query.Encode()
	return u.String()
}

func prepareDatabaseFile(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		file, createErr := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
		if createErr != nil {
			return fmt.Errorf("create private database file: %w", createErr)
		}
		if closeErr := file.Close(); closeErr != nil {
			return fmt.Errorf("close new database file: %w", closeErr)
		}
		info, err = os.Lstat(path)
	}
	if err != nil {
		return fmt.Errorf("inspect database file: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return errors.New("database path must be a regular file, not a symlink")
	}
	if err := checkOwnerAndPermissions(info, "database file"); err != nil {
		return err
	}
	return nil
}

func checkPrivateDirectory(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("inspect database directory: %w", err)
	}
	if !info.IsDir() {
		return errors.New("database parent path is not a directory")
	}
	return checkOwnerAndPermissions(info, "database directory")
}

func checkOwnerAndPermissions(info os.FileInfo, description string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	if info.Mode().Perm()&0077 != 0 {
		return fmt.Errorf("%s grants group or other access; use owner-only permissions", description)
	}
	if !securefile.OwnedByProcess(info) {
		return fmt.Errorf("%s is not owned by the service user", description)
	}
	return nil
}

func nullableText(value *string) any {
	if value == nil {
		return nil
	}
	return *value
}

func mapConstraint(err error) error {
	if err == nil {
		return nil
	}
	var sqliteErr *sqlite.Error
	if errors.As(err, &sqliteErr) && (sqliteErr.Code() == 1555 || sqliteErr.Code() == 2067) {
		message := sqliteErr.Error()
		switch {
		case strings.Contains(message, "users.username"):
			return useraccount.ErrUsernameUnavailable
		case strings.Contains(message, "users.user_id"), strings.Contains(message, "users.root_public_key"):
			return useraccount.ErrAlreadyRegistered
		}
	}
	return accountOperationError("write", err)
}

func accountOperationError(operation string, err error) error {
	var sqliteErr *sqlite.Error
	if errors.As(err, &sqliteErr) {
		code := sqliteErr.Code() & 0xff
		if code == 5 || code == 6 {
			return ErrBusy
		}
	}
	return &operationError{operation: operation, cause: err}
}
