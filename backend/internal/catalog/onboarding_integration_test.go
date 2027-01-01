package catalog

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/catalog/catalogdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/blob"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/cache"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/db"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/seal"
)

type fakeGranter struct {
	fail  bool
	calls int
	user  uuid.UUID
	rest  uuid.UUID
}

func (f *fakeGranter) GrantOwner(_ context.Context, u, r uuid.UUID) error {
	f.calls++
	if f.fail {
		return errors.New("identity down")
	}
	f.user, f.rest = u, r
	return nil
}

func wantFields(t *testing.T, err error, want map[string]string) {
	t.Helper()
	var fe FieldErrors
	if !errors.As(err, &fe) {
		t.Fatalf("want field errors %v, got %v", want, err)
	}
	for k, v := range want {
		if fe[k] != v {
			t.Errorf("field %s = %q, want %q (all: %v)", k, fe[k], v, fe)
		}
	}
}

var (
	pdfBytes = []byte("%PDF-1.4\n1 0 obj<<>>endobj\ntrailer<<>>\n%%EOF")
	pngBytes = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x02\x00\x00\x00")
)

// The whole onboarding flow against real Postgres in a rolled-back
// transaction. Skipped without DATABASE_URL.
func TestOnboardingFlow(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := db.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `DELETE FROM catalog.zones`); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := NewService(catalogdb.New(tx), cache.NewMemory(), time.Minute, log)
	box, _ := seal.New(devKeyForTests)
	store := blob.Disk{Dir: t.TempDir()}
	g := &fakeGranter{}
	o := NewOnboarding(tx, svc, store, box, SimulatedVerifier{}, g, log)
	user := uuid.New()
	admin := uuid.New()

	a, err := o.Mine(ctx, user)
	if err != nil || a.Status != AppDraft || !a.Editable || len(a.Missing) == 0 {
		t.Fatalf("new application: %+v %v", a, err)
	}

	// Format problems come back per field.
	_, err = o.Save(ctx, user, ApplicationInput{FssaiNumber: "123", Pan: "abcpd1234e", Gstin: "29AAGCB7383J1Z4", BankIfsc: "SBIN1001234", ContactPhone: "12345"})
	wantFields(t, err, map[string]string{"fssai_number": "format", "gstin": "pan_mismatch", "bank_ifsc": "format", "contact_phone": "format"})

	in := ApplicationInput{
		OutletName: "Mita's Kitchen", ContactPhone: "98300 12345", Address: "12 Lake Road, Kalighat, Kolkata 700029",
		Area: "Kalighat", Location: &geoPoint{Lat: 22.5205, Lng: 88.3458}, Cuisines: []string{"Bengali", "bengali", " Thali "},
		AvgCostForTwoPaise: 40000, FssaiNumber: "1281 9019 000123", Pan: "abcpd1234e", LegalName: "Mita Das",
		BankHolderName: "Smt. Mita Das", BankAccountNumber: "000123456789", BankIfsc: "sbin0001234",
	}
	a, err = o.Save(ctx, user, in)
	if err != nil {
		t.Fatal(err)
	}
	if a.ContactPhone != "+919830012345" || a.FssaiNumber != "12819019000123" || a.Pan != "ABCPD1234E" || len(a.Cuisines) != 2 || a.BankAccountLast4 != "6789" {
		t.Fatalf("not normalised: %+v", a)
	}
	// Saving again without the account number keeps it.
	in.BankAccountNumber = ""
	if a, err = o.Save(ctx, user, in); err != nil || a.BankAccountLast4 != "6789" {
		t.Fatalf("account kept: %v %+v", err, a)
	}

	// Submit needs the documents and the agreement.
	_, err = o.Submit(ctx, user, "", "1.2.3.4")
	wantFields(t, err, map[string]string{"doc_fssai_licence": "required", "doc_pan_card": "required", "contract": "required"})

	_, err = o.PutDocument(ctx, user, "pan_card", "pan.exe", []byte("MZ\x90\x00 not a pdf"))
	wantFields(t, err, map[string]string{"doc_pan_card": "type"})
	for _, k := range []string{"fssai_licence", "pan_card", "cancelled_cheque"} {
		if _, err := o.PutDocument(ctx, user, k, k+".pdf", pdfBytes); err != nil {
			t.Fatal(err)
		}
	}
	// Replacing a document deletes the old file.
	before, _ := o.Mine(ctx, user)
	oldKey := before.docs["pan_card"].Key
	if a, err = o.PutDocument(ctx, user, "pan_card", "pan.png", pngBytes); err != nil || a.Documents["pan_card"].Type != "image/png" {
		t.Fatalf("replace: %v %+v", err, a.Documents)
	}
	if _, err := store.Get(ctx, oldKey); !errors.Is(err, blob.ErrNotFound) {
		t.Fatalf("old file kept: %v", err)
	}
	if b, d, err := o.DocumentFile(ctx, a, "pan_card"); err != nil || d.Type != "image/png" || len(b) != len(pngBytes) {
		t.Fatalf("read back: %v %+v", err, d)
	}

	// A failed (simulated) bank check sends it straight back to the partner.
	in.BankAccountNumber = "123456780000"
	if _, err := o.Save(ctx, user, in); err != nil {
		t.Fatal(err)
	}
	_, err = o.Submit(ctx, user, ContractVersion, "1.2.3.4")
	wantFields(t, err, map[string]string{"bank_account_number": "not_verified"})
	in.BankAccountNumber = "000123456789"
	if _, err := o.Save(ctx, user, in); err != nil {
		t.Fatal(err)
	}

	a, err = o.Submit(ctx, user, ContractVersion, "1.2.3.4")
	if err != nil {
		t.Fatal(err)
	}
	if a.Status != AppSubmitted || a.Editable || a.Checks["bank"].Status != "verified" || a.CommissionBps == nil || *a.CommissionBps != CommissionBps {
		t.Fatalf("submitted: %+v", a)
	}
	for _, w := range a.Warnings {
		if w == "bank_name_differs" {
			t.Fatal("Smt. Mita Das and Mita Das are the same person")
		}
	}
	if _, err := o.Save(ctx, user, in); !errors.Is(err, ErrConflict) {
		t.Fatalf("submitted form must be locked, got %v", err)
	}

	// Admin queue.
	rows, _, counts, err := o.Queue(ctx, AppSubmitted, httpx.Page{Limit: 100})
	if err != nil || counts[AppSubmitted] < 1 || !hasApp(rows, a.ID) {
		t.Fatalf("queue: %v %v", counts, err)
	}

	// Ask for changes: the partner can edit and resubmit.
	if _, err := o.Decide(ctx, a.ID, admin, AppChangesRequested, "no"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("short reason accepted: %v", err)
	}
	if a, err = o.Decide(ctx, a.ID, admin, AppChangesRequested, "The FSSAI licence photo is blurry"); err != nil || a.Status != AppChangesRequested || !a.Editable {
		t.Fatalf("changes: %+v %v", a, err)
	}
	if _, err := o.Approve(ctx, a.ID, admin); !errors.Is(err, ErrConflict) {
		t.Fatalf("approve while with partner: %v", err)
	}
	if _, err := o.PutDocument(ctx, user, "fssai_licence", "fssai.png", pngBytes); err != nil {
		t.Fatal(err)
	}
	if a, err = o.Submit(ctx, user, ContractVersion, "1.2.3.4"); err != nil || a.DecisionReason != "" {
		t.Fatalf("resubmit: %v %+v", err, a)
	}

	// Identity down: restaurant created, approval retried later.
	g.fail = true
	if _, err := o.Approve(ctx, a.ID, admin); !errors.Is(err, ErrGrantPending) {
		t.Fatalf("want grant pending, got %v", err)
	}
	g.fail = false
	a, err = o.Approve(ctx, a.ID, admin)
	if err != nil || a.Status != AppApproved || a.RestaurantID == nil || g.user != user || g.rest != *a.RestaurantID {
		t.Fatalf("approve: %+v %v", a, err)
	}
	calls := g.calls
	if _, err := o.Approve(ctx, a.ID, admin); err != nil || g.calls != calls {
		t.Fatalf("approving twice must do nothing: %v", err)
	}
	r, err := catalogdb.New(tx).GetRestaurant(ctx, *a.RestaurantID)
	if err != nil || r.Name != "Mita's Kitchen" || r.IsAcceptingOrders || r.Slug != "mita-s-kitchen-kalighat" {
		t.Fatalf("restaurant: %+v %v", r, err)
	}
	// Settlements (#25) read the approved application's billing details.
	bl, err := NewService(catalogdb.New(tx), nil, time.Minute, slog.Default()).Billing(ctx, []uuid.UUID{*a.RestaurantID})
	if err != nil || len(bl) != 1 || bl[0].LegalName == "" || !bl[0].HasPAN || bl[0].BankLast4 == "" || bl[0].CommissionBPS == nil || *bl[0].CommissionBPS != CommissionBps {
		t.Fatalf("billing: %+v %v", bl, err)
	}
	if _, err := o.Decide(ctx, a.ID, admin, AppRejected, "too late now"); !errors.Is(err, ErrConflict) {
		t.Fatalf("reject after approval: %v", err)
	}

	// Another outlet: a fresh application with the legal and bank details
	// carried over and nothing else; asking twice gives the same one.
	first, _ := o.Mine(ctx, user)
	if _, err := tx.Exec(ctx, `UPDATE catalog.applications SET status = 'approved' WHERE id = $1`, first.ID); err != nil {
		t.Fatal(err)
	}
	next, err := o.Another(ctx, user)
	if err != nil || next.ID == first.ID || next.Status != AppDraft || next.OutletName != "" || next.Pan != first.Pan || next.BankAccountLast4 != first.BankAccountLast4 || len(next.Documents) != 0 {
		t.Fatalf("another: %+v %v", next, err)
	}
	if again, err := o.Another(ctx, user); err != nil || again.ID != next.ID {
		t.Fatalf("one at a time: %+v %v", again, err)
	}
	row, err := o.q.GetApplicationByUser(ctx, user)
	if err != nil {
		t.Fatal(err)
	}
	if acct, err := box.Open(row.BankAccountEnc, next.ID[:]); err != nil || string(acct) != "000123456789" {
		t.Fatalf("account sealed again: %v", err)
	}
}

func hasApp(rows []ApplicationSummary, id uuid.UUID) bool {
	for _, r := range rows {
		if r.ID == id {
			return true
		}
	}
	return false
}

const devKeyForTests = "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY="
