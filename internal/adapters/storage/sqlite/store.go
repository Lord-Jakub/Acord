// Package sqlite implements the v1 local user-account store.
package sqlite

import (
	"context"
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

	"github.com/Lord-Jakub/Acord/internal/securefile"
	"github.com/Lord-Jakub/Acord/internal/useraccount"
	"modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

const (
	databaseBusyTimeout = 5 * time.Second
	currentSchema       = 1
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
// and validates the resulting v1 schema before returning it.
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
	_, err := s.db.ExecContext(ctx, `INSERT INTO users
		(user_id, root_public_key, username, display_name, bio, avatar_ref, registered_at, profile_updated_at, account_status)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, account.UserID, account.RootPublicKey, account.Username,
		nullableText(account.DisplayName), nullableText(account.Bio), nullableText(account.AvatarRef),
		account.RegisteredAt, account.ProfileUpdatedAt, string(account.Status))
	return mapConstraint(err)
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
