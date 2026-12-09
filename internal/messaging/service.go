// Package messaging contains validated message use cases and persistence ports.
package messaging

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

var (
	ErrNotFound = errors.New("message not found")
	ErrConflict = errors.New("message conflict")
)

type Message struct {
	ID           string  `json:"message_id"`
	ChannelID    string  `json:"channel_id"`
	Sequence     int64   `json:"sequence"`
	AuthorUserID string  `json:"author_user_id"`
	Body         *string `json:"body"`
	CreatedAtMS  int64   `json:"created_at_ms"`
	EditedAtMS   *int64  `json:"edited_at_ms"`
	DeletedAtMS  *int64  `json:"deleted_at_ms"`
	DeletedBy    *string `json:"deleted_by"`
	Revision     int64   `json:"revision"`
}

type Page struct {
	Items        []Message `json:"items"`
	HasMore      bool      `json:"has_more"`
	NextSequence int64     `json:"next_sequence"`
}

type Store interface {
	CreateMessage(context.Context, string, string, string, string, int) (Message, bool, error)
	ListMessages(context.Context, string, int, *int64, *int64) (Page, error)
	GetMessage(context.Context, string) (Message, error)
	EditMessage(context.Context, string, string, int64, string, int) (Message, error)
	DeleteMessage(context.Context, string, string) error
}

// Authorizer resolves current membership and message permissions.
type Authorizer interface {
	CanReadChannel(context.Context, string, string) error
	CanCreateMessage(context.Context, string, string) error
	CanEditMessage(context.Context, string, string) error
	CanDeleteMessage(context.Context, string, string, string) error
}

// Service validates message bodies and uses the storage boundary for ordered
// message creation, compare-and-swap edits and tombstone deletion.
type Service struct {
	store Store
	auth  Authorizer
	limit int
}

func NewService(store Store, auth Authorizer, maxBytes int) (*Service, error) {
	if store == nil || auth == nil {
		return nil, errors.New("message store and authorizer are required")
	}
	if maxBytes < 1 || maxBytes > 16<<20 {
		return nil, errors.New("message limit must be between 1 and 16 MiB")
	}
	return &Service{store: store, auth: auth, limit: maxBytes}, nil
}

func (s *Service) Create(ctx context.Context, userID, channelID, idempotencyKey, body string) (Message, bool, error) {
	if err := validateBody(body, s.limit); err != nil {
		return Message{}, false, err
	}
	if err := s.auth.CanCreateMessage(ctx, userID, channelID); err != nil {
		return Message{}, false, err
	}
	return s.store.CreateMessage(ctx, channelID, userID, idempotencyKey, body, s.limit)
}

func (s *Service) List(ctx context.Context, userID, channelID string, limit int, before, after *int64) (Page, error) {
	if limit == 0 {
		limit = 50
	}
	if limit < 1 || limit > 100 || before != nil && after != nil || before != nil && *before < 1 || after != nil && *after < 0 {
		return Page{}, errors.New("invalid message history query")
	}
	if err := s.auth.CanReadChannel(ctx, userID, channelID); err != nil {
		return Page{}, err
	}
	return s.store.ListMessages(ctx, channelID, limit, before, after)
}

func (s *Service) Get(ctx context.Context, userID, messageID string) (Message, error) {
	message, err := s.store.GetMessage(ctx, messageID)
	if err != nil {
		return Message{}, err
	}
	if err := s.auth.CanReadChannel(ctx, userID, message.ChannelID); err != nil {
		return Message{}, err
	}
	return message, nil
}

func (s *Service) Edit(ctx context.Context, userID, messageID string, revision int64, body string) (Message, error) {
	if err := validateBody(body, s.limit); err != nil {
		return Message{}, err
	}
	if err := s.auth.CanEditMessage(ctx, userID, messageID); err != nil {
		return Message{}, err
	}
	return s.store.EditMessage(ctx, userID, messageID, revision, body, s.limit)
}

func (s *Service) Delete(ctx context.Context, userID, messageID string) error {
	message, err := s.store.GetMessage(ctx, messageID)
	if err != nil {
		return err
	}
	if err := s.auth.CanDeleteMessage(ctx, userID, messageID, message.AuthorUserID); err != nil {
		return err
	}
	return s.store.DeleteMessage(ctx, userID, messageID)
}

func validateBody(body string, limit int) error {
	if !utf8.ValidString(body) || len(body) == 0 || len(body) > limit || strings.TrimSpace(body) == "" {
		return fmt.Errorf("message body must contain non-whitespace UTF-8 text no larger than %d bytes", limit)
	}
	for _, r := range body {
		if r == 0 || r < 0x20 && r != '\n' && r != '\t' || r == 0x7f {
			return errors.New("message contains a forbidden control character")
		}
	}
	return nil
}
