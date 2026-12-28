// Package privacy keeps the records the DPDP Act asks of us (#31): consent
// history and account erasure. Every service shares the privacy schema.
package privacy

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Purposes a person can agree to or withdraw.
const (
	Terms             = "terms"
	Privacy           = "privacy"
	MarketingPush     = "marketing_push"
	MarketingSMS      = "marketing_sms"
	MarketingWhatsApp = "marketing_whatsapp"
	MarketingEmail    = "marketing_email"
)

// PolicyVersion is the terms and privacy notice people agree to at sign-up.
// Change it when either document changes; apps link to the matching text.
const PolicyVersion = "2027-01"

// Execer is a pool or a transaction.
type Execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// Consent is one entry in someone's consent history.
type Consent struct {
	Purpose string    `json:"purpose"`
	Granted bool      `json:"granted"`
	Version string    `json:"version"`
	Source  string    `json:"source"`
	At      time.Time `json:"at"`
}

// Record adds an entry to the consent history. Rows are never edited: the
// history is the proof of when someone agreed or changed their mind.
func Record(ctx context.Context, db Execer, userID uuid.UUID, purpose string, granted bool, version, source string) error {
	_, err := db.Exec(ctx, `INSERT INTO privacy.consents (user_id, purpose, granted, version, source) VALUES ($1, $2, $3, $4, $5)`,
		userID, purpose, granted, version, source)
	return err
}

// Querier is a pool or a transaction that can read.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// History lists someone's consent entries, newest first.
func History(ctx context.Context, db Querier, userID uuid.UUID) ([]Consent, error) {
	rows, err := db.Query(ctx, `SELECT purpose, granted, version, source, at FROM privacy.consents WHERE user_id = $1 ORDER BY at DESC, id DESC`, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Consent])
}

// EraseFunc removes or blanks one person's data in one service, inside tx.
// It must be safe to run twice.
type EraseFunc func(ctx context.Context, tx pgx.Tx, userID uuid.UUID) error

// Pending lists accounts deleted in identity whose data this service hasn't
// erased yet, oldest first (at most 50 at a time).
func Pending(ctx context.Context, db Querier, service string) ([]uuid.UUID, error) {
	rows, err := db.Query(ctx, `SELECT e.user_id FROM privacy.erasures e
		WHERE NOT EXISTS (SELECT 1 FROM privacy.erasure_steps s WHERE s.user_id = e.user_id AND s.service = $1)
		ORDER BY e.requested_at LIMIT 50`, service)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// EraseOne runs erase for one person and records the step, in one transaction.
func EraseOne(ctx context.Context, pool *pgxpool.Pool, service string, id uuid.UUID, erase EraseFunc) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if err := erase(ctx, tx, id); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO privacy.erasure_steps (user_id, service) VALUES ($1, $2) ON CONFLICT DO NOTHING`, id, service)
		return err
	})
}

// RunErasures erases this service's part of every deleted account, checking
// every interval until ctx ends. A failure is logged and retried next time.
func RunErasures(ctx context.Context, pool *pgxpool.Pool, service string, every time.Duration, erase EraseFunc, log *slog.Logger) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		ids, err := Pending(ctx, pool, service)
		if err != nil && ctx.Err() == nil {
			log.Error("privacy: list erasures", "err", err)
		}
		for _, id := range ids {
			if err := EraseOne(ctx, pool, service, id, erase); err != nil {
				log.Error("privacy: erase", "err", err, "user", id)
				continue
			}
			log.Info("privacy: erased", "user", id)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
