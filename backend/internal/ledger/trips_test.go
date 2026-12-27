package ledger

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
)

func TestHTTPTripsMissingTripIsPermanent(t *testing.T) {
	status := http.StatusNotFound
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
	defer srv.Close()
	c := &HTTPTrips{BaseURL: srv.URL, InternalKey: "k"}

	_, _, err := c.Payout(context.Background(), uuid.New())
	if !errors.Is(err, ErrNoRider) || !permanent(err) {
		t.Fatalf("404 should park the event, got %v", err)
	}
	status = http.StatusBadGateway
	_, _, err = c.Payout(context.Background(), uuid.New())
	if err == nil || permanent(err) {
		t.Fatalf("502 should be retried, got %v", err)
	}
}
