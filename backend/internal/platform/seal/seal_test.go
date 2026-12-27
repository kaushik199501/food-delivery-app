package seal

import (
	"crypto/rand"
	"encoding/base64"
	"testing"
)

func TestSealOpen(t *testing.T) {
	k := make([]byte, 32)
	_, _ = rand.Read(k)
	b, err := New(base64.StdEncoding.EncodeToString(k))
	if err != nil {
		t.Fatal(err)
	}
	s, err := b.Seal([]byte("123456789012"), []byte("row-1"))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := b.Open(s, []byte("row-1")); err != nil || string(got) != "123456789012" {
		t.Fatalf("open: %q %v", got, err)
	}
	if _, err := b.Open(s, []byte("row-2")); err == nil {
		t.Fatal("a value moved to another row must not open")
	}
	if _, err := New("c2hvcnQ="); err == nil {
		t.Fatal("short key accepted")
	}
}
