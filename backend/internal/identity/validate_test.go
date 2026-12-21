package identity

import (
	"testing"
	"time"
)

func TestNormalizePhone(t *testing.T) {
	ok := map[string]string{
		"9830012345":      "+919830012345",
		"98300 12345":     "+919830012345",
		"+91 98300-12345": "+919830012345",
		"919830012345":    "+919830012345",
		"09830012345":     "+919830012345",
	}
	for in, want := range ok {
		got, err := NormalizePhone(in)
		if err != nil || got != want {
			t.Errorf("%q: got %q, %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "12345", "5830012345", "+1 4155550100", "98300123456", "abcdefghij"} {
		if _, err := NormalizePhone(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestParseDOBAgeLimit(t *testing.T) {
	// 10:00 IST on 21 Dec 2026.
	now := time.Date(2026, 12, 21, 4, 30, 0, 0, time.UTC)
	if _, err := ParseDOB("2008-12-21", now); err != nil {
		t.Errorf("18th birthday today should pass: %v", err)
	}
	if _, err := ParseDOB("2008-12-22", now); err != ErrUnderage {
		t.Errorf("one day short of 18 should be underage, got %v", err)
	}
	// 23:00 IST on 20 Dec is still 20 Dec in Kolkata even though UTC says otherwise elsewhere.
	late := time.Date(2026, 12, 20, 17, 30, 0, 0, time.UTC)
	if _, err := ParseDOB("2008-12-21", late); err != ErrUnderage {
		t.Errorf("birthday is tomorrow in IST, got %v", err)
	}
	for _, bad := range []string{"21-12-2000", "2030-01-01", "1850-01-01", ""} {
		if _, err := ParseDOB(bad, now); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestPasswordHash(t *testing.T) {
	h, err := HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !CheckPassword(h, "correct horse battery") || CheckPassword(h, "correct horse batterz") {
		t.Fatal("password check wrong")
	}
	if CheckPassword("garbage", "x") {
		t.Fatal("garbage hash accepted")
	}
}

func TestSealer(t *testing.T) {
	s, err := newSealer("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	if err != nil {
		t.Fatal(err)
	}
	box, _ := s.seal([]byte("JBSWY3DPEHPK3PXP"))
	plain, err := s.open(box)
	if err != nil || string(plain) != "JBSWY3DPEHPK3PXP" {
		t.Fatalf("round trip failed: %q %v", plain, err)
	}
	box[len(box)-1] ^= 1
	if _, err := s.open(box); err == nil {
		t.Fatal("tampered ciphertext accepted")
	}
}
