package ledger

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// KindWalletForfeit is a wallet balance given up when an account was deleted.
const KindWalletForfeit = "wallet_forfeit"

var accForfeited = platform("forfeited_balances", "revenue", "Wallet balances given up on account deletion")

// Erase books the wallet balance a deleted customer gave up (#31,
// privacy.RunErasures); the ledger holds no personal details to remove.
//
//	Dr the customer's wallet, Cr forfeited balances
func (s *Service) Erase(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	var paise int64
	if err := tx.QueryRow(ctx, `SELECT wallet_paise FROM privacy.erasures WHERE user_id = $1`, id).Scan(&paise); err != nil {
		return err
	}
	if paise <= 0 {
		return nil
	}
	// One entry per customer (the customer id stands in for the order id), so
	// a retry can't book it twice.
	_, err := s.Post(ctx, KindWalletForfeit, id, fmt.Sprintf("Wallet given up on account deletion (%s)", id), []Line{
		dr(accWallet(id), paise),
		cr(accForfeited, paise),
	})
	return err
}
