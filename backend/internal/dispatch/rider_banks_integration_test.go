package dispatch

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func TestRiderBanks(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	ok, waiting := uuid.New(), uuid.New()
	f.verified(t, ok)
	f.verified(t, waiting)
	if _, err := f.pool.Exec(ctx, `UPDATE dispatch.riders SET kyc_masked = '{"bank_account":"•••• 4321","ifsc":"SBIN0001234"}'`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE dispatch.riders SET kyc_status = 'failed' WHERE rider_id = $1`, waiting); err != nil {
		t.Fatal(err)
	}
	got, err := f.svc.RiderBanks(ctx, []uuid.UUID{ok, waiting, uuid.New()})
	if err != nil || len(got) != 1 || got[0] != (RiderBank{RiderID: ok, BankHolder: "Test Rider", BankLast4: "4321", BankIFSC: "SBIN0001234"}) {
		t.Fatalf("banks: %+v %v", got, err)
	}
}
