package notify

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kaushik199501/food-delivery-app/backend/internal/notify/notifydb"
)

// Chat threads are "order:<order id>" (the customer and the rider, while the
// order is on and for two hours after) and "support:<user id>" (a customer
// or rider and our support team).

// Caller is who is asking, from their token.
type Caller struct {
	ID      uuid.UUID
	IsRider bool
	IsAdmin bool
}

// ChatMessage is one message in a thread.
type ChatMessage struct {
	ID         int64     `json:"id"`
	SenderRole string    `json:"sender_role"`
	Mine       bool      `json:"mine"`
	Body       string    `json:"body"`
	At         time.Time `json:"at"`
}

// Thread is a conversation and what the caller can do in it.
type Thread struct {
	Thread   string        `json:"thread"`
	Kind     string        `json:"kind"`
	CanWrite bool          `json:"can_write"`
	Messages []ChatMessage `json:"messages"`
}

var (
	errBadThread  = &Error{http.StatusBadRequest, "invalid_request", "thread is order:<id> or support:<id>"}
	errChatClosed = &Error{http.StatusConflict, "chat_closed", "this order's chat has closed"}
	errBadMessage = &Error{http.StatusBadRequest, "invalid_request", "write a message of up to 1000 characters"}
	errTooFast    = &Error{http.StatusTooManyRequests, "too_many", "slow down a little and try again in a minute"}
)

// access works out the caller's role in a thread: customer, rider or
// support; write says whether they can still send.
type access struct {
	kind      string
	role      string
	write     bool
	owner     uuid.UUID // customer (order) or the person asking (support)
	ownerRole string
	orderID   *uuid.UUID
	other     []uuid.UUID // who to notify besides the sender
	otherApp  string
}

func (s *Service) access(ctx context.Context, c Caller, thread string) (*access, error) {
	kind, rawID, ok := strings.Cut(thread, ":")
	id, err := uuid.Parse(rawID)
	if !ok || err != nil {
		return nil, errBadThread
	}
	switch kind {
	case "order":
		o, err := s.q.GetOrder(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, errNotFound
		}
		if err != nil {
			return nil, err
		}
		a := &access{kind: "order", owner: o.CustomerID, ownerRole: "customer", orderID: &o.OrderID}
		switch {
		case c.ID == o.CustomerID:
			a.role = "customer"
			if o.RiderID.Valid {
				a.other, a.otherApp = []uuid.UUID{o.RiderID.UUID}, "rider"
			}
		case c.IsRider && o.RiderID.Valid && o.RiderID.UUID == c.ID:
			a.role, a.other, a.otherApp = "rider", []uuid.UUID{o.CustomerID}, "customer"
		case c.IsAdmin:
			a.role = "support"
		default:
			return nil, errForbidden
		}
		final := o.Status == "delivered" || o.Status == "cancelled" || o.Status == "rejected"
		a.write = o.RiderID.Valid && (!final || s.now().Sub(o.UpdatedAt) < 2*time.Hour)
		return a, nil
	case "support":
		a := &access{kind: "support", owner: id, write: true}
		switch {
		case c.ID == id:
			a.role = "customer"
			if c.IsRider {
				a.role = "rider"
			}
		case c.IsAdmin:
			a.role = "support"
			t, err := s.q.GetThread(ctx, thread)
			if err == nil {
				a.ownerRole = t.UserRole
			}
			a.other, a.otherApp = []uuid.UUID{id}, a.ownerRole
		default:
			return nil, errForbidden
		}
		if a.ownerRole == "" {
			a.ownerRole = a.role
		}
		return a, nil
	}
	return nil, errBadThread
}

// ReadThread returns messages after an id (0 for the start), up to 200.
func (s *Service) ReadThread(ctx context.Context, c Caller, thread string, after int64) (*Thread, error) {
	thread = mine(c, thread)
	a, err := s.access(ctx, c, thread)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ListChatMessages(ctx, notifydb.ListChatMessagesParams{Thread: thread, After: after})
	if err != nil {
		return nil, err
	}
	out := &Thread{Thread: thread, Kind: a.kind, CanWrite: a.write, Messages: make([]ChatMessage, len(rows))}
	for i, r := range rows {
		out.Messages[i] = ChatMessage{ID: r.ID, SenderRole: r.SenderRole, Mine: r.SenderID == c.ID, Body: r.Body, At: r.CreatedAt}
	}
	return out, nil
}

// mine turns "support:me" into the caller's own support thread, so apps
// need not know their user id.
func mine(c Caller, thread string) string {
	if thread == "support:me" && !c.IsAdmin {
		return "support:" + c.ID.String()
	}
	return thread
}

// Phone numbers are hidden in order chats: calls go through the masked line.
var phoneLike = regexp.MustCompile(`(\+?\d[\d\s\-]{8,}\d)`)

func hideNumbers(s string) string {
	return phoneLike.ReplaceAllStringFunc(s, func(m string) string {
		digits := 0
		for _, r := range m {
			if r >= '0' && r <= '9' {
				digits++
			}
		}
		if digits < 10 {
			return m
		}
		return "[number hidden]"
	})
}

// PostMessage adds a message and tells the other side (live, and by push).
func (s *Service) PostMessage(ctx context.Context, c Caller, thread, body string) (*ChatMessage, error) {
	thread = mine(c, thread)
	a, err := s.access(ctx, c, thread)
	if err != nil {
		return nil, err
	}
	if !a.write {
		return nil, errChatClosed
	}
	body = strings.TrimSpace(body)
	if body == "" || len([]rune(body)) > 1000 {
		return nil, errBadMessage
	}
	if a.kind == "order" {
		body = hideNumbers(body)
	}
	if n, err := s.q.CountRecentChat(ctx, c.ID); err != nil {
		return nil, err
	} else if n >= 20 {
		return nil, errTooFast
	}
	var msg notifydb.NotifyChatMessage
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		order := uuid.NullUUID{}
		if a.orderID != nil {
			order = uuid.NullUUID{UUID: *a.orderID, Valid: true}
		}
		if err := q.UpsertThread(ctx, notifydb.UpsertThreadParams{Thread: thread, Kind: a.kind, UserID: a.owner, UserRole: a.ownerRole, OrderID: order,
			LastSender: a.role, LastPreview: trim(body, 120)}); err != nil {
			return err
		}
		var err error
		msg, err = q.InsertChatMessage(ctx, notifydb.InsertChatMessageParams{Thread: thread, SenderID: c.ID, SenderRole: a.role, Body: body})
		return err
	})
	if err != nil {
		return nil, err
	}
	// Live update through the realtime gateway (best effort; apps also poll).
	if s.pub != nil {
		to := append([]string{c.ID.String()}, idStrings(a.other)...)
		ev := map[string]any{"thread": thread, "id": msg.ID, "to": to, "support": a.kind == "support", "at": msg.CreatedAt}
		if err := s.pub.Publish(ctx, TopicChat, thread, ev); err != nil {
			s.log.Warn("notify: chat publish", "err", err)
		}
	}
	// A push for the other side, in case the app is closed.
	tmpl := map[string]string{"customer": "chat.from_customer", "rider": "chat.from_rider", "support": "chat.from_support"}[a.role]
	for _, u := range a.other {
		o := outgoing{user: u, app: a.otherApp, channel: "push", kind: "chat", template: tmpl, orderID: a.orderID,
			vars: func(string) map[string]string { return map[string]string{"text": trim(body, 140)} },
			data: map[string]string{"type": "chat", "thread": thread}}
		if _, err := s.send(ctx, o); err != nil {
			s.log.Warn("notify: chat push", "err", err)
		}
	}
	return &ChatMessage{ID: msg.ID, SenderRole: msg.SenderRole, Mine: true, Body: msg.Body, At: msg.CreatedAt}, nil
}

func idStrings(ids []uuid.UUID) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = id.String()
	}
	return out
}

// InboxThread is a support conversation in the team's inbox.
type InboxThread struct {
	Thread        string    `json:"thread"`
	UserID        uuid.UUID `json:"user_id"`
	UserRole      string    `json:"user_role"`
	Status        string    `json:"status"`
	LastMessageAt time.Time `json:"last_message_at"`
	LastSender    string    `json:"last_sender"`
	LastPreview   string    `json:"last_preview"`
	// True when the person wrote last: waiting for us.
	Waiting bool `json:"waiting"`
}

// SupportInbox lists open (or closed) support threads, newest first.
func (s *Service) SupportInbox(ctx context.Context, status string) ([]InboxThread, error) {
	rows, err := s.q.SupportInbox(ctx, status)
	if err != nil {
		return nil, err
	}
	out := make([]InboxThread, len(rows))
	for i, r := range rows {
		out[i] = InboxThread{Thread: r.Thread, UserID: r.UserID, UserRole: r.UserRole, Status: r.Status, LastMessageAt: r.LastMessageAt,
			LastSender: r.LastSender, LastPreview: r.LastPreview, Waiting: r.LastSender != "support"}
	}
	return out, nil
}

// CloseSupport marks a support thread done (it reopens when anyone writes).
func (s *Service) CloseSupport(ctx context.Context, thread string) error {
	n, err := s.q.CloseThread(ctx, thread)
	if err == nil && n == 0 {
		return errNotFound
	}
	return err
}
