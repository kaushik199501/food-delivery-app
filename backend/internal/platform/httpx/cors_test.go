package httpx

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCORS(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	h := CORS([]string{"http://localhost:3000", " https://partner.example.in/ "})(ok)

	do := func(method, origin string, preflight bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/v1/x", nil)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if preflight {
			r.Header.Set("Access-Control-Request-Method", "PUT")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	if w := do("GET", "http://localhost:3000", false); w.Code != http.StatusTeapot || w.Header().Get("Access-Control-Allow-Origin") != "http://localhost:3000" {
		t.Fatalf("allowed GET: %d %q", w.Code, w.Header().Get("Access-Control-Allow-Origin"))
	}
	if w := do("OPTIONS", "https://partner.example.in", true); w.Code != http.StatusNoContent || w.Header().Get("Access-Control-Allow-Headers") == "" {
		t.Fatalf("preflight: %d %v", w.Code, w.Header())
	}
	if w := do("OPTIONS", "https://evil.example", true); w.Header().Get("Access-Control-Allow-Origin") != "" || w.Code != http.StatusTeapot {
		t.Fatalf("other origin got CORS headers: %d %v", w.Code, w.Header())
	}
	if w := do("GET", "", false); w.Header().Get("Vary") != "" {
		t.Fatalf("no-origin request got Vary: %v", w.Header())
	}
	if got := CORS(nil)(ok); got == nil {
		t.Fatal("nil handler")
	}
}

func TestPanicBecomes500(t *testing.T) {
	r := NewRouter(slog.New(slog.NewTextHandler(io.Discard, nil)))
	r.Get("/boom", func(http.ResponseWriter, *http.Request) { panic("boom") })
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/boom", nil))
	if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), `"internal"`) {
		t.Fatalf("panic answered %d %s", w.Code, w.Body)
	}
}
