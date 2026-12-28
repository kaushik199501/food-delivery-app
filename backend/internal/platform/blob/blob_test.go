package blob

import (
	"context"
	"errors"
	"testing"
)

func TestDisk(t *testing.T) {
	d := Disk{Dir: t.TempDir()}
	ctx := context.Background()
	if err := d.Put(ctx, "applications/a/pan.pdf", "application/pdf", []byte("%PDF")); err != nil {
		t.Fatal(err)
	}
	if b, err := d.Get(ctx, "applications/a/pan.pdf"); err != nil || string(b) != "%PDF" {
		t.Fatalf("get: %q %v", b, err)
	}
	if err := d.Delete(ctx, "applications/a/pan.pdf"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Get(ctx, "applications/a/pan.pdf"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want not found, got %v", err)
	}
	if err := d.Put(ctx, "../escape", "text/plain", nil); err == nil {
		t.Fatal("key with .. accepted")
	}
}
