package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
)

// PushMessage is one notification to one device.
type PushMessage struct {
	Token string
	Title string
	Body  string
	Data  map[string]string
}

// PushResult says what happened to one PushMessage. Gone means the app was
// uninstalled or logged out: forget the token.
type PushResult struct {
	Err  error
	Gone bool
}

// Pusher delivers push notifications.
type Pusher interface {
	Push(ctx context.Context, msgs []PushMessage) ([]PushResult, error)
	Simulated() bool
}

// SimPush records pushes without sending them (no provider in dev).
type SimPush struct{}

func (SimPush) Push(_ context.Context, msgs []PushMessage) ([]PushResult, error) {
	return make([]PushResult, len(msgs)), nil
}
func (SimPush) Simulated() bool { return true }

// ExpoPush sends through Expo's push service (FCM on Android, APNs on iOS).
type ExpoPush struct {
	URL         string // default https://exp.host/--/api/v2/push/send
	AccessToken string // optional "enhanced security" token
	Client      *http.Client
}

func (e ExpoPush) Simulated() bool { return false }

func (e ExpoPush) Push(ctx context.Context, msgs []PushMessage) ([]PushResult, error) {
	url := e.URL
	if url == "" {
		url = "https://exp.host/--/api/v2/push/send"
	}
	hc := e.Client
	if hc == nil {
		hc = &http.Client{Timeout: 15 * time.Second}
	}
	out := make([]PushResult, 0, len(msgs))
	for start := 0; start < len(msgs); start += 100 { // Expo takes 100 per request
		batch := msgs[start:min(start+100, len(msgs))]
		body := make([]map[string]any, len(batch))
		for i, m := range batch {
			body[i] = map[string]any{"to": m.Token, "title": m.Title, "body": m.Body, "data": m.Data, "sound": "default", "priority": "high", "channelId": "default"}
		}
		b, _ := json.Marshal(body)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(b))
		if err != nil {
			return out, err
		}
		req.Header.Set("Content-Type", "application/json")
		if e.AccessToken != "" {
			req.Header.Set("Authorization", "Bearer "+e.AccessToken)
		}
		res, err := hc.Do(req)
		if err != nil {
			return out, err
		}
		var got struct {
			Data []struct {
				Status  string `json:"status"`
				Message string `json:"message"`
				Details struct {
					Error string `json:"error"`
				} `json:"details"`
			} `json:"data"`
		}
		err = json.NewDecoder(res.Body).Decode(&got)
		res.Body.Close()
		if err != nil || res.StatusCode != http.StatusOK || len(got.Data) != len(batch) {
			return out, fmt.Errorf("expo push: status %d: %v", res.StatusCode, err)
		}
		for _, t := range got.Data {
			r := PushResult{}
			if t.Status != "ok" {
				r.Err = errors.New(t.Message)
				r.Gone = t.Details.Error == "DeviceNotRegistered"
			}
			out = append(out, r)
		}
	}
	return out, nil
}

// Texter sends SMS, WhatsApp or email. All are simulated until providers
// are chosen: the message log shows what would have gone out.
type Texter interface {
	Send(ctx context.Context, channel string, c Contact, title, body string) error
	Simulated() bool
}

// SimText records without sending.
type SimText struct{}

func (SimText) Send(context.Context, string, Contact, string, string) error { return nil }
func (SimText) Simulated() bool                                             { return true }

// Contact is where a user can be reached (from identity).
type Contact struct {
	ID    uuid.UUID `json:"id"`
	Phone string    `json:"phone"`
	Email string    `json:"email"`
	Name  string    `json:"name"`
}

// Contacts looks users up in identity.
type Contacts interface {
	Contacts(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Contact, error)
}

// HTTPContacts calls identity's internal API.
type HTTPContacts struct {
	BaseURL     string
	InternalKey string
	Client      *http.Client
}

func (h HTTPContacts) Contacts(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Contact, error) {
	out := map[uuid.UUID]Contact{}
	for start := 0; start < len(ids); start += 1000 {
		b, _ := json.Marshal(map[string]any{"ids": ids[start:min(start+1000, len(ids))]})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(h.BaseURL, "/")+"/internal/v1/users/contacts", bytes.NewReader(b))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(auth.InternalKeyHeader, h.InternalKey)
		hc := h.Client
		if hc == nil {
			hc = &http.Client{Timeout: 10 * time.Second}
		}
		res, err := hc.Do(req)
		if err != nil {
			return nil, err
		}
		var got struct {
			Users []Contact `json:"users"`
		}
		err = json.NewDecoder(res.Body).Decode(&got)
		res.Body.Close()
		if err != nil || res.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("identity contacts: status %d: %v", res.StatusCode, err)
		}
		for _, c := range got.Users {
			out[c.ID] = c
		}
	}
	return out, nil
}
