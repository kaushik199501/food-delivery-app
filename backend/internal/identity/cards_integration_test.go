package identity

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/identity/identitydb"
)

func TestBlockFromFraudQueue(t *testing.T) {
	svc, _, _ := newTestService(t)
	ctx := context.Background()
	id, err := svc.q.CreatePhoneUser(ctx, identitydb.CreatePhoneUserParams{Phone: pgtype.Text{String: "+919830000001", Valid: true}, FullName: "Ananya Sen"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"disabled", "disabled", "active"} {
		if err := svc.SetBlocked(ctx, id, want == "disabled"); err != nil {
			t.Fatal(err)
		}
		got, err := svc.Cards(ctx, []uuid.UUID{id, uuid.New()})
		if err != nil || len(got) != 1 || got[0].Status != want || got[0].Name != "Ananya Sen" {
			t.Fatalf("cards: %+v %v", got, err)
		}
	}
	// Staff sign in with an email and are managed elsewhere.
	var staff uuid.UUID
	if err := svc.pool.QueryRow(ctx, `INSERT INTO identity.users (email, full_name) VALUES ('ops@t.test', 'Ops') RETURNING id`).Scan(&staff); err != nil {
		t.Fatal(err)
	}
	wantCode(t, svc.SetBlocked(ctx, staff, true), "not_found")
}
