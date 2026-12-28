package notify

import (
	"context"
	"net/http"
	"regexp"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/notify/notifydb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/privacy"
)

var expoToken = regexp.MustCompile(`^(ExponentPushToken|ExpoPushToken)\[[A-Za-z0-9_\-]{10,100}\]$`)

var errBadDevice = &Error{http.StatusBadRequest, "invalid_request", "token must be an Expo push token, app customer or rider, locale en, bn or hi"}

// Device is a phone that can receive push notifications.
type Device struct {
	Token    string `json:"token"`
	App      string `json:"app"`
	Platform string `json:"platform"`
	Locale   string `json:"locale"`
}

func validLocale(l string) bool { return l == "en" || l == "bn" || l == "hi" }

// RegisterDevice remembers a phone's push token for a user (and moves it
// from whoever used the phone before).
func (s *Service) RegisterDevice(ctx context.Context, user uuid.UUID, d Device) error {
	if !expoToken.MatchString(d.Token) || (d.App != "customer" && d.App != "rider") || !validLocale(d.Locale) ||
		(d.Platform != "" && d.Platform != "android" && d.Platform != "ios" && d.Platform != "web") {
		return errBadDevice
	}
	return s.q.UpsertDevice(ctx, notifydb.UpsertDeviceParams{Token: d.Token, UserID: user, App: d.App, Platform: d.Platform, Locale: d.Locale})
}

// ForgetDevice stops pushes to a phone (on log out).
func (s *Service) ForgetDevice(ctx context.Context, user uuid.UUID, token string) error {
	return s.q.DeleteDevice(ctx, notifydb.DeleteDeviceParams{Token: token, UserID: user})
}

// Preferences is what a person chose to receive.
type Preferences struct {
	Locale            string `json:"locale"`
	OrderPush         bool   `json:"order_push"`
	OrderSMS          bool   `json:"order_sms"`
	MarketingPush     bool   `json:"marketing_push"`
	MarketingSMS      bool   `json:"marketing_sms"`
	MarketingWhatsApp bool   `json:"marketing_whatsapp"`
	MarketingEmail    bool   `json:"marketing_email"`
	ConsentAt         string `json:"consent_at,omitempty"`
}

func toPrefs(p notifydb.NotifyPreference) Preferences {
	out := Preferences{Locale: p.Locale, OrderPush: p.OrderPush, OrderSMS: p.OrderSms, MarketingPush: p.MarketingPush,
		MarketingSMS: p.MarketingSms, MarketingWhatsApp: p.MarketingWhatsapp, MarketingEmail: p.MarketingEmail}
	if p.ConsentAt != nil {
		out.ConsentAt = p.ConsentAt.UTC().Format("2006-01-02T15:04:05Z")
	}
	return out
}

// GetPreferences returns a user's choices (defaults: order updates on, offers off).
func (s *Service) GetPreferences(ctx context.Context, user uuid.UUID) Preferences {
	return toPrefs(s.prefs(ctx, user))
}

var errBadLocale = &Error{http.StatusBadRequest, "invalid_request", "locale must be en, bn or hi"}

// SavePreferences stores a user's choices; switching a marketing channel on
// records when they agreed.
func (s *Service) SavePreferences(ctx context.Context, user uuid.UUID, p Preferences) (Preferences, error) {
	if !validLocale(p.Locale) {
		return Preferences{}, errBadLocale
	}
	before := s.GetPreferences(ctx, user)
	row, err := s.q.SavePreferences(ctx, notifydb.SavePreferencesParams{UserID: user, Locale: p.Locale, OrderPush: p.OrderPush, OrderSms: p.OrderSMS,
		MarketingPush: p.MarketingPush, MarketingSms: p.MarketingSMS, MarketingWhatsapp: p.MarketingWhatsApp, MarketingEmail: p.MarketingEmail})
	if err != nil {
		return Preferences{}, err
	}
	after := toPrefs(row)
	return after, s.recordConsent(ctx, user, before, after, "app")
}

// recordConsent adds each marketing channel switched on or off to the
// consent history (#31, DPDP Act).
func (s *Service) recordConsent(ctx context.Context, user uuid.UUID, before, after Preferences, source string) error {
	for _, c := range []struct {
		purpose string
		was, is bool
	}{
		{privacy.MarketingPush, before.MarketingPush, after.MarketingPush},
		{privacy.MarketingSMS, before.MarketingSMS, after.MarketingSMS},
		{privacy.MarketingWhatsApp, before.MarketingWhatsApp, after.MarketingWhatsApp},
		{privacy.MarketingEmail, before.MarketingEmail, after.MarketingEmail},
	} {
		if c.was != c.is {
			if err := privacy.Record(ctx, s.pool, user, c.purpose, c.is, "", source); err != nil {
				return err
			}
		}
	}
	return nil
}

func devicesFor(user uuid.UUID, app string) notifydb.DevicesForParams {
	return notifydb.DevicesForParams{UserIds: []uuid.UUID{user}, App: app}
}
