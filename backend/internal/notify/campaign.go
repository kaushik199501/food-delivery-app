package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/notify/notifydb"
)

// CampaignInput is a marketing message staff write in up to three languages.
type CampaignInput struct {
	Name    string          `json:"name"`
	Channel string          `json:"channel"`
	Content map[string]text `json:"content"`
}

// Campaign is a sent (or sending) marketing message.
type Campaign struct {
	ID         uuid.UUID       `json:"id"`
	Name       string          `json:"name"`
	Channel    string          `json:"channel"`
	Content    map[string]text `json:"content"`
	Status     string          `json:"status"`
	Recipients int32           `json:"recipients"`
	CreatedAt  time.Time       `json:"created_at"`
	SentAt     *time.Time      `json:"sent_at,omitempty"`
}

func (t text) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]string{"title": t.Title, "body": t.Body})
}

func (t *text) UnmarshalJSON(b []byte) error {
	var v struct{ Title, Body string }
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	t.Title, t.Body = v.Title, v.Body
	return nil
}

func campaignProblem(in CampaignInput) string {
	switch {
	case strings.TrimSpace(in.Name) == "" || len(in.Name) > 80:
		return "give the campaign a name (up to 80 characters)"
	case in.Channel != "push" && in.Channel != "sms" && in.Channel != "whatsapp" && in.Channel != "email":
		return "channel is push, sms, whatsapp or email"
	case strings.TrimSpace(in.Content["en"].Body) == "":
		return "write the English message; Bengali and Hindi are optional"
	}
	for l, t := range in.Content {
		if !validLocale(l) {
			return "languages are en, bn and hi"
		}
		limit := 500
		if in.Channel == "sms" {
			limit = 300 // the unsubscribe link is added after
		}
		if len([]rune(t.Body)) > limit || len([]rune(t.Title)) > 80 {
			return "keep the title under 80 characters and the message under " + itoa(int64(limit))
		}
	}
	return ""
}

// AudienceSize counts who has opted in to a channel.
func (s *Service) AudienceSize(ctx context.Context, channel string) (int64, error) {
	return s.q.CountAudience(ctx, channel)
}

// StartCampaign records a campaign and sends it in the background to
// everyone who opted in to its channel, each with an unsubscribe link.
func (s *Service) StartCampaign(ctx context.Context, in CampaignInput, by uuid.UUID) (*Campaign, error) {
	if p := campaignProblem(in); p != "" {
		return nil, &Error{http.StatusBadRequest, "invalid_request", p}
	}
	content, _ := json.Marshal(in.Content)
	row, err := s.q.CreateCampaign(ctx, notifydb.CreateCampaignParams{Name: strings.TrimSpace(in.Name), Channel: in.Channel, Content: content, CreatedBy: by})
	if err != nil {
		return nil, err
	}
	go s.runCampaign(context.WithoutCancel(ctx), row.ID, in) //nolint:gosec // outlives the request on purpose
	c := toCampaign(row)
	return &c, nil
}

func (s *Service) runCampaign(ctx context.Context, id uuid.UUID, in CampaignInput) {
	sent := 0
	after := uuid.Nil
	for {
		page, err := s.q.MarketingAudience(ctx, notifydb.MarketingAudienceParams{Channel: in.Channel, After: after})
		if err != nil {
			s.log.Error("notify: campaign audience", "campaign", id, "err", err)
			break
		}
		if len(page) == 0 {
			break
		}
		var contacts map[uuid.UUID]Contact
		if in.Channel != "push" {
			ids := make([]uuid.UUID, len(page))
			for i, p := range page {
				ids[i] = p.UserID
			}
			if contacts, err = s.contacts.Contacts(ctx, ids); err != nil {
				s.log.Error("notify: campaign contacts", "campaign", id, "err", err)
				break
			}
		}
		for _, p := range page {
			o := outgoing{user: p.UserID, app: "customer", channel: in.Channel, kind: "marketing", template: "campaign", content: in.Content,
				campaignID: &id, locale: p.Locale, dedupe: "campaign:" + id.String() + ":" + p.UserID.String(),
				data: map[string]string{"type": "marketing", "unsubscribe": s.UnsubscribeURL(p.UserID, in.Channel)}}
			if in.Channel != "push" {
				c, ok := contacts[p.UserID]
				if !ok {
					continue
				}
				o.contact = &c
			}
			ok, err := s.send(ctx, o)
			if err != nil {
				s.log.Warn("notify: campaign message", "campaign", id, "err", err)
			}
			if ok {
				sent++
			}
		}
		after = page[len(page)-1].UserID
	}
	if err := s.q.FinishCampaign(ctx, notifydb.FinishCampaignParams{ID: id, Recipients: int32(sent)}); err != nil {
		s.log.Error("notify: finish campaign", "campaign", id, "err", err)
	}
}

func toCampaign(r notifydb.NotifyCampaign) Campaign {
	c := Campaign{ID: r.ID, Name: r.Name, Channel: r.Channel, Status: r.Status, Recipients: r.Recipients, CreatedAt: r.CreatedAt, SentAt: r.SentAt}
	_ = json.Unmarshal(r.Content, &c.Content)
	return c
}

// Campaigns lists the latest 50.
func (s *Service) Campaigns(ctx context.Context) ([]Campaign, error) {
	rows, err := s.q.ListCampaigns(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Campaign, len(rows))
	for i, r := range rows {
		out[i] = toCampaign(r)
	}
	return out, nil
}

// LogEntry is one message from the log (admin).
type LogEntry struct {
	ID        int64      `json:"id"`
	UserID    uuid.UUID  `json:"user_id"`
	Channel   string     `json:"channel"`
	Kind      string     `json:"kind"`
	Template  string     `json:"template"`
	Title     string     `json:"title"`
	Body      string     `json:"body"`
	Status    string     `json:"status"`
	Error     string     `json:"error,omitempty"`
	OrderID   *uuid.UUID `json:"order_id,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
}

// Log lists messages, newest first, 100 a page.
func (s *Service) Log(ctx context.Context, user *uuid.UUID, before *int64) ([]LogEntry, error) {
	p := notifydb.ListMessagesParams{}
	if user != nil {
		p.UserID = uuid.NullUUID{UUID: *user, Valid: true}
	}
	if before != nil {
		p.BeforeID.Int64, p.BeforeID.Valid = *before, true
	}
	rows, err := s.q.ListMessages(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]LogEntry, len(rows))
	for i, r := range rows {
		e := LogEntry{ID: r.ID, UserID: r.UserID, Channel: r.Channel, Kind: r.Kind, Template: r.Template, Title: r.Title, Body: r.Body, Status: r.Status, Error: r.Error, CreatedAt: r.CreatedAt}
		if r.OrderID.Valid {
			id := r.OrderID.UUID
			e.OrderID = &id
		}
		out[i] = e
	}
	return out, nil
}
