// Package audit writes the staff audit log (#30): every change made through
// an admin route, by whom, with the request (secrets removed) and the result.
package audit

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
)

// Log writes entries to audit.events. A failed write is logged, never
// returned: the change itself already happened.
type Log struct {
	pool    *pgxpool.Pool
	service string
	log     *slog.Logger
}

// New returns a Log for one service.
func New(pool *pgxpool.Pool, service string, log *slog.Logger) *Log {
	return &Log{pool: pool, service: service, log: log}
}

// Record implements auth.Auditor.
func (l *Log) Record(ctx context.Context, e auth.AuditEntry) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var body any
	if len(e.Body) > 0 {
		body = string(e.Body)
	}
	_, err := l.pool.Exec(ctx, `INSERT INTO audit.events (at, actor_id, roles, service, method, path, status, body, ip)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb, $9)`,
		e.At, e.ActorID, e.Roles, l.service, e.Method, e.Path, e.Status, body, e.IP)
	if err != nil {
		l.log.Error("audit: entry not written", "err", err, "actor", e.ActorID, "method", e.Method, "path", e.Path)
	}
}
