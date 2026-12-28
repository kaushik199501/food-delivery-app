package dispatch

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Erase cuts a deleted customer's drop points to the area, about 1 km
// (#31, privacy.RunErasures). Trips stay for rider pay records.
func Erase(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	_, err := tx.Exec(ctx, `UPDATE dispatch.jobs SET drop_lat = round(drop_lat::numeric, 2), drop_lng = round(drop_lng::numeric, 2)
		WHERE customer_id = $1`, id)
	return err
}
