package ledger

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

// Payer sends money to a restaurant's bank account and returns the bank
// reference (UTR). A real provider (RazorpayX, Cashfree payouts) replaces
// SimPayer once one is chosen.
type Payer interface {
	Pay(ctx context.Context, payoutID uuid.UUID, b Billing, paise int64) (reference string, err error)
}

// ErrPayoutRefused is a payout the bank won't take; the reason is for people.
var ErrPayoutRefused = errors.New("payout refused")

// SimPayer is the test bank: it pays any account on file except ones ending
// 0000, like the other simulated checks.
type SimPayer struct{}

func (SimPayer) Pay(_ context.Context, payoutID uuid.UUID, b Billing, paise int64) (string, error) {
	switch {
	case b.BankLast4 == "" || b.BankIFSC == "":
		return "", fmt.Errorf("%w: no bank account on file; pay outside the app and mark it paid", ErrPayoutRefused)
	case strings.HasSuffix(b.BankLast4, "0000"):
		return "", fmt.Errorf("%w: the bank rejected account ending %s (test account)", ErrPayoutRefused, b.BankLast4)
	case paise <= 0:
		return "", fmt.Errorf("%w: nothing to pay", ErrPayoutRefused)
	}
	return "SIMUTR" + strings.ToUpper(strings.ReplaceAll(payoutID.String(), "-", "")[:12]), nil
}
