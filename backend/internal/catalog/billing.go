package catalog

import (
	"context"

	"github.com/google/uuid"
)

// Billing is what settlements (#25) need about a restaurant: names and tax
// ids for the commission invoice, where the money goes, and the commission
// agreed at sign-up (nil: the platform default).
type Billing struct {
	RestaurantID  uuid.UUID `json:"restaurant_id"`
	Name          string    `json:"name"`
	LegalName     string    `json:"legal_name"`
	Address       string    `json:"address"`
	GSTIN         string    `json:"gstin"`
	HasPAN        bool      `json:"has_pan"`
	FSSAI         string    `json:"fssai_number"`
	BankHolder    string    `json:"bank_holder_name"`
	BankLast4     string    `json:"bank_account_last4"`
	BankIFSC      string    `json:"bank_ifsc"`
	CommissionBPS *int32    `json:"commission_bps,omitempty"`
}

// Billing reads many restaurants in one query.
func (s *Service) Billing(ctx context.Context, ids []uuid.UUID) ([]Billing, error) {
	rows, err := s.q.RestaurantBilling(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]Billing, len(rows))
	for i, r := range rows {
		b := Billing{RestaurantID: r.ID, Name: r.Name, LegalName: r.LegalName, Address: r.Address, GSTIN: r.Gstin, HasPAN: r.HasPan,
			FSSAI: r.FssaiNumber, BankHolder: r.BankHolderName, BankLast4: r.BankAccountLast4, BankIFSC: r.BankIfsc}
		if r.Area != "" {
			b.Address += ", " + r.Area
		}
		if b.LegalName == "" {
			b.LegalName = r.Name
		}
		if r.CommissionBps.Valid {
			c := r.CommissionBps.Int32
			b.CommissionBPS = &c
		}
		out[i] = b
	}
	return out, nil
}
