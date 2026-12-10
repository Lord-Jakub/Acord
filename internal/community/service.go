// Package community contains server-owned community and channel use cases.
package community

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"
)

var (
	ErrNotFound        = errors.New("community resource not found")
	ErrConflict        = errors.New("community resource conflict")
	ErrForbidden       = errors.New("community permission denied")
	channelNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
)

type Role string

const (
	RoleOwner  Role = "owner"
	RoleAdmin  Role = "admin"
	RoleMember Role = "member"
)

type Community struct {
	ID          string  `json:"community_id"`
	DisplayName string  `json:"display_name"`
	OwnerUserID *string `json:"owner_user_id"`
	MemberRole  *Role   `json:"member_role"`
}

type Channel struct {
	ID           string  `json:"channel_id"`
	CommunityID  string  `json:"community_id"`
	Name         string  `json:"name"`
	Kind         string  `json:"kind"`
	CreatedAtMS  int64   `json:"created_at_ms"`
	CreatedBy    *string `json:"created_by"`
	LastSequence int64   `json:"last_sequence"`
}

// Store is the persistence boundary used by community use cases.
type Store interface {
	GetCommunity(context.Context, string) (Community, error)
	GetPublicCommunity(context.Context) (Community, error)
	ListChannels(context.Context, string) ([]Channel, error)
	CreateChannel(context.Context, string, string, string, int64) (Channel, error)
	SetMemberRole(context.Context, string, string, Role, int64) error
}

// Service applies community and channel validation before persistence.
type Service struct{ store Store }

func NewService(store Store) (*Service, error) {
	if store == nil {
		return nil, errors.New("community store is required")
	}
	return &Service{store: store}, nil
}

func (s *Service) Get(ctx context.Context, userID string) (Community, error) {
	return s.store.GetCommunity(ctx, userID)
}

// Public returns the singleton community descriptor without requiring membership.
func (s *Service) Public(ctx context.Context) (Community, error) {
	return s.store.GetPublicCommunity(ctx)
}

func (s *Service) Channels(ctx context.Context, userID string) ([]Channel, error) {
	community, err := s.store.GetCommunity(ctx, userID)
	if err != nil {
		return nil, err
	}
	return s.store.ListChannels(ctx, community.ID)
}

func (s *Service) CreateChannel(ctx context.Context, userID, name string) (Channel, error) {
	if !channelNamePattern.MatchString(name) {
		return Channel{}, errors.New("channel name must match [a-z0-9][a-z0-9_-]{0,63}")
	}
	community, err := s.store.GetCommunity(ctx, userID)
	if err != nil {
		return Channel{}, err
	}
	if community.MemberRole == nil || (*community.MemberRole != RoleOwner && *community.MemberRole != RoleAdmin) {
		return Channel{}, fmt.Errorf("create channel: %w", ErrForbidden)
	}
	return s.store.CreateChannel(ctx, community.ID, name, userID, time.Now().UTC().UnixMilli())
}

func (s *Service) SetMemberRole(ctx context.Context, actor, target string, role Role) error {
	if role != RoleAdmin && role != RoleMember {
		return errors.New("role must be admin or member")
	}
	community, err := s.store.GetCommunity(ctx, actor)
	if err != nil {
		return err
	}
	if community.MemberRole == nil || *community.MemberRole != RoleOwner || actor == target {
		return fmt.Errorf("set member role: %w", ErrForbidden)
	}
	return s.store.SetMemberRole(ctx, community.ID, target, role, time.Now().UTC().UnixMilli())
}

func IsActiveRole(role Role) bool {
	return role == RoleOwner || role == RoleAdmin || role == RoleMember
}
