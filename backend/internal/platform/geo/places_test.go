package geo

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMapplsReverse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search/address/rev-geocode" || r.URL.Query().Get("access_token") != "k" || r.URL.Query().Get("lat") != "22.553500" {
			t.Errorf("unexpected request %s", r.URL)
		}
		_, _ = w.Write([]byte(`{"responseCode":200,"results":[{"subLocality":"Park Street","locality":"Mullick Bazar","city":"Kolkata","pincode":"700016"}]}`))
	}))
	defer srv.Close()
	p, ok, err := Mappls{Key: "k", Base: srv.URL}.Reverse(context.Background(), 22.5535, 88.352)
	if err != nil || !ok {
		t.Fatalf("%v %v", ok, err)
	}
	if p.Area != "Park Street, Mullick Bazar, Kolkata 700016" {
		t.Fatalf("area %q", p.Area)
	}
	if n := p.Names(); len(n) != 3 || n[2] != "700016" {
		t.Fatalf("names %v", n)
	}
}

func TestMapplsReverseNothing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"responseCode":200,"results":[]}`))
	}))
	defer srv.Close()
	if _, ok, err := (Mappls{Key: "k", Base: srv.URL}).Reverse(context.Background(), 1, 1); ok || err != nil {
		t.Fatalf("%v %v", ok, err)
	}
}
