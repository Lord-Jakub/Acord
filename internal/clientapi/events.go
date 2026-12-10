package clientapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Lord-Jakub/Acord/internal/jsonstrict"
	"github.com/Lord-Jakub/Acord/internal/messaging"
	"github.com/gorilla/websocket"
)

type liveEvent struct {
	EventID      string            `json:"event_id"`
	Type         string            `json:"type"`
	ChannelID    string            `json:"channel_id"`
	Sequence     int64             `json:"sequence"`
	OccurredAtMS int64             `json:"occurred_at_ms"`
	Message      messaging.Message `json:"message"`
}

type eventHub struct {
	mu     sync.Mutex
	nextID uint64
	items  map[uint64]chan []byte
}

func newEventHub() *eventHub { return &eventHub{items: make(map[uint64]chan []byte)} }

func (h *eventHub) subscribe() (uint64, <-chan []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.nextID++
	queue := make(chan []byte, 64)
	h.items[h.nextID] = queue
	return h.nextID, queue
}

func (h *eventHub) unsubscribe(id uint64) {
	h.mu.Lock()
	delete(h.items, id)
	h.mu.Unlock()
}

func (h *eventHub) publish(kind string, message messaging.Message) {
	now := time.Now().UTC().UnixMilli()
	value := liveEvent{EventID: uuid(), Type: kind, ChannelID: message.ChannelID,
		Sequence: message.Sequence, OccurredAtMS: now, Message: message}
	encoded, err := json.Marshal(value)
	if err != nil {
		return
	}
	h.mu.Lock()
	for id, queue := range h.items {
		select {
		case queue <- encoded:
		default:
			// A slow client is disconnected by closing its queue. The client
			// repairs any event gap from the durable history endpoint.
			close(queue)
			delete(h.items, id)
		}
	}
	h.mu.Unlock()
}

func (a *API) events(w http.ResponseWriter, r *http.Request) {
	upgrader := websocket.Upgrader{ReadBufferSize: 1024, WriteBufferSize: 4096,
		CheckOrigin: func(request *http.Request) bool {
			origin := request.Header.Get("Origin")
			return origin == "" || a.originAllowed(origin)
		}}
	connection, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer connection.Close()
	connection.SetReadLimit(1024)
	_ = connection.SetReadDeadline(time.Now().Add(5 * time.Second))
	frameType, frame, err := connection.ReadMessage()
	if err != nil || frameType != websocket.TextMessage {
		_ = connection.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(4401, "authenticate first"), time.Now().Add(time.Second))
		return
	}
	var auth struct {
		Type   string `json:"type"`
		Ticket string `json:"ticket"`
	}
	if err := jsonstrict.Validate(frame); err != nil {
		_ = connection.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(4401, "invalid ticket"), time.Now().Add(time.Second))
		return
	}
	decoder := json.NewDecoder(bytes.NewReader(frame))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&auth); err != nil || auth.Type != "authenticate" {
		_ = connection.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(4401, "invalid ticket"), time.Now().Add(time.Second))
		return
	}
	issued, ok := a.sessions.consumeScopedTicket(auth.Ticket)
	federatedPath := strings.HasPrefix(r.URL.Path, "/api/v2/")
	if !ok || issued.userID == "" || federatedPath != issued.federated || federatedPath && issued.communityID != r.PathValue("community_id") {
		_ = connection.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(4401, "invalid ticket"), time.Now().Add(time.Second))
		return
	}
	allowedChannels := map[string]bool{}
	if federatedPath {
		membership, err := a.opts.Communities.Get(r.Context(), issued.userID)
		if err != nil || membership.ID != issued.communityID {
			_ = connection.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(4403, "membership removed"), time.Now().Add(time.Second))
			return
		}
		channels, err := a.opts.Communities.Channels(r.Context(), issued.userID)
		if err != nil {
			return
		}
		for _, channel := range channels {
			allowedChannels[channel.ID] = true
		}
	}
	apiVersion := 1
	if federatedPath {
		apiVersion = 2
	}
	if err := connection.WriteJSON(map[string]any{"type": "ready", "api_version": apiVersion}); err != nil {
		return
	}
	_ = issued.userID // The v1 community has one public channel; v2 filters to the scoped community's channels.
	id, queue := a.hub.subscribe()
	defer a.hub.unsubscribe(id)
	_ = connection.SetReadDeadline(time.Now().Add(90 * time.Second))
	connection.SetPongHandler(func(string) error { return connection.SetReadDeadline(time.Now().Add(90 * time.Second)) })
	readErrors := make(chan error, 1)
	go func() {
		for {
			if _, _, err := connection.ReadMessage(); err != nil {
				readErrors <- err
				return
			}
		}
	}()
	ping := time.NewTicker(45 * time.Second)
	defer ping.Stop()
	for {
		select {
		case encoded, open := <-queue:
			if !open {
				_ = connection.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(1013, "client is too slow"), time.Now().Add(time.Second))
				return
			}
			if federatedPath {
				var event liveEvent
				if json.Unmarshal(encoded, &event) != nil || !allowedChannels[event.ChannelID] {
					continue
				}
				membership, err := a.opts.Communities.Get(r.Context(), issued.userID)
				if err != nil || membership.ID != issued.communityID {
					_ = connection.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(4403, "membership removed"), time.Now().Add(time.Second))
					return
				}
			}
			if err := connection.WriteMessage(websocket.TextMessage, encoded); err != nil {
				return
			}
		case <-ping.C:
			if err := connection.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)); err != nil {
				return
			}
		case <-readErrors:
			return
		case <-r.Context().Done():
			return
		}
	}
}

func (a *API) originAllowed(origin string) bool {
	for _, allowed := range a.opts.AllowedOrigins {
		if allowed == "*" || allowed == origin {
			return true
		}
	}
	return false
}
