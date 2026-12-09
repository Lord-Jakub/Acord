package clientapi

import (
	"context"

	"github.com/Lord-Jakub/Acord/internal/community"
	"github.com/Lord-Jakub/Acord/internal/messaging"
)

type authorizationStore interface {
	CanAccessChannel(context.Context, string, string) error
	GetMessage(context.Context, string) (messaging.Message, error)
}

type authorizer struct {
	store       authorizationStore
	communities Communities
}

// NewAuthorizer binds message permission checks to the authoritative local
// membership, ownership and message records.
func NewAuthorizer(store authorizationStore, communities Communities) (messaging.Authorizer, error) {
	if store == nil || communities == nil {
		return nil, errForbidden
	}
	return &authorizer{store: store, communities: communities}, nil
}

func (a *authorizer) CanReadChannel(ctx context.Context, userID, channelID string) error {
	return a.store.CanAccessChannel(ctx, userID, channelID)
}

func (a *authorizer) CanCreateMessage(ctx context.Context, userID, channelID string) error {
	return a.store.CanAccessChannel(ctx, userID, channelID)
}

func (a *authorizer) CanEditMessage(ctx context.Context, userID, messageID string) error {
	message, err := a.store.GetMessage(ctx, messageID)
	if err != nil {
		return err
	}
	if message.AuthorUserID != userID {
		return errForbidden
	}
	if err := a.store.CanAccessChannel(ctx, userID, message.ChannelID); err != nil {
		return err
	}
	if message.DeletedAtMS != nil {
		return messaging.ErrConflict
	}
	return nil
}

func (a *authorizer) CanDeleteMessage(ctx context.Context, userID, messageID, _ string) error {
	message, err := a.store.GetMessage(ctx, messageID)
	if err != nil {
		return err
	}
	if err := a.store.CanAccessChannel(ctx, userID, message.ChannelID); err != nil {
		return err
	}
	if message.AuthorUserID == userID {
		return nil
	}
	communityView, err := a.communities.Get(ctx, userID)
	if err != nil {
		return err
	}
	if communityView.MemberRole != nil && (*communityView.MemberRole == community.RoleOwner || *communityView.MemberRole == community.RoleAdmin) {
		return nil
	}
	return errForbidden
}
