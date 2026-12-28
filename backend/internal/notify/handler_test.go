package notify

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
)

func TestThreadParamDecodesColon(t *testing.T) {
	r := chi.NewRouter()
	var got string
	r.Get("/v1/notify/chat/{thread}", func(_ http.ResponseWriter, r *http.Request) { got = threadParam(r) })
	for _, path := range []string{"/v1/notify/chat/support%3Ame", "/v1/notify/chat/support:me"} {
		r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", path, nil))
		if got != "support:me" {
			t.Fatalf("%s gave %q", path, got)
		}
	}
}
