// Package useraccount contains server-local account records and registration
// orchestration for the user identity v1 contract.
package useraccount

import "context"

// Account is the durable local account record. It contains a public key only;
// the corresponding private key and recovery phrase remain client-held.
type Account struct {
	UserID           string
	RootPublicKey    []byte
	HomeServerID     string
	Username         string
	DisplayName      *string
	Bio              *string
	AvatarRef        *string
	RegisteredAt     int64
	ProfileUpdatedAt int64
	Status           Status
}

// Status describes whether an account may authenticate.
type Status string

const (
	// Active accounts may authenticate.
	Active Status = "active"
	// Disabled accounts remain stored but may not authenticate.
	Disabled Status = "disabled"
)

// Profile contains the mutable user-editable fields supported by identity v1.
type Profile struct {
	Username    string
	DisplayName *string
	Bio         *string
}

// NullableText distinguishes an omitted optional field from an explicit null
// that clears its stored value during a profile update.
type NullableText struct {
	Present bool
	Value   *string
}

// ProfilePatch contains only fields supplied for a profile update. Username
// is optional but cannot be cleared; nullable text fields can be explicitly
// cleared by setting Present=true and Value=nil.
type ProfilePatch struct {
	Username    *string
	DisplayName NullableText
	Bio         NullableText
}

// Avatar stores normalized, public image data. Digest is SHA-256 of Bytes.
type Avatar struct {
	Ref       string
	MediaType string
	Width     int
	Height    int
	Digest    []byte
	Bytes     []byte
}

// RemoteProfile is a verified, community-local projection of a home account.
// Avatar bytes are normalized and are replaced only after attestation checks.
type RemoteProfile struct {
	UserID, HomeServerID, Username                          string
	HomeRootPublicKey, UserRootPublicKey                    []byte
	HomeDescriptorPayload, HomeDescriptorSignature          []byte
	DisplayName, Bio, AvatarRef, AvatarMediaType            *string
	AvatarSHA256, AvatarBytes                               []byte
	RegisteredAtMS, ProfileUpdatedAtMS, ProfileObservedAtMS int64
}

// AvatarStore provides transactional avatar persistence alongside accounts.
type AvatarStore interface {
	// CreateWithAvatar atomically creates the account, membership, and avatar.
	CreateWithAvatar(context.Context, Account, Avatar) error
	// ReplaceAvatar atomically replaces an account's current avatar.
	ReplaceAvatar(context.Context, string, Avatar, int64) error
	// DeleteAvatar clears an account's avatar reference and blob.
	DeleteAvatar(context.Context, string, int64) error
	// GetAvatar loads normalized avatar data by immutable public reference.
	GetAvatar(context.Context, string) (Avatar, error)
}

// Principal represents proof of control accepted by the home server. It is an
// in-process application value, not a bearer session or network credential.
type Principal struct {
	UserID       string
	HomeServerID string
}

// Store is the persistence boundary required by the registration service.
type Store interface {
	Create(context.Context, Account) error
	GetByUserID(context.Context, string) (Account, error)
	GetByPublicKey(context.Context, []byte) (Account, error)
	GetByUsername(context.Context, string) (Account, error)
	UpdateProfile(context.Context, string, ProfilePatch, int64) error
	SetStatus(context.Context, string, Status) error
}
