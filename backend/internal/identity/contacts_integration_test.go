package identity

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/identity/identitydb"
)

func TestContacts(t *testing.T) {
	svc, _, _ := newTestService(t)
	ctx := context.Background()
	a, err := svc.q.CreatePhoneUser(ctx, identitydb.CreatePhoneUserParams{Phone: pgtype.Text{String: "+919830000011", Valid: true}, FullName: "Asha"})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := svc.q.CreatePhoneUser(ctx, identitydb.CreatePhoneUserParams{Phone: pgtype.Text{String: "+919830000012", Valid: true}, FullName: "Ravi"})
	if err := svc.SetUserStatus(ctx, b, "disabled"); err != nil {
		t.Fatal(err)
	}
	got, err := svc.Contacts(ctx, []uuid.UUID{a, b, uuid.New()})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != a || got[0].Phone != "+919830000011" || got[0].Name != "Asha" {
		t.Fatalf("contacts: %+v", got)
	}
}
