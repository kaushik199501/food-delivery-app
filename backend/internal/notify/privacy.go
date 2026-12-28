package notify

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ---------- Privacy (#31) ----------

// myDataSQL is the notify part of "Download my data": choices, devices,
// messages sent to them and what they wrote in chats, in one query.
const myDataSQL = `SELECT json_build_object(
  'preferences', (SELECT row_to_json(p) FROM (SELECT locale, order_push, order_sms, marketing_push, marketing_sms,
      marketing_whatsapp, marketing_email, consent_at FROM notify.preferences WHERE user_id = $1) p),
  'devices', coalesce((SELECT json_agg(json_build_object('app', d.app, 'locale', d.locale, 'added_at', d.created_at))
      FROM notify.devices d WHERE d.user_id = $1), '[]'),
  'messages_sent_to_you', coalesce((SELECT json_agg(json_build_object('channel', m.channel, 'kind', m.kind, 'title', m.title,
      'body', m.body, 'status', m.status, 'at', m.created_at) ORDER BY m.created_at DESC)
      FROM (SELECT * FROM notify.messages WHERE user_id = $1 ORDER BY created_at DESC LIMIT 1000) m), '[]'),
  'chat_messages_you_wrote', coalesce((SELECT json_agg(json_build_object('thread', c.thread, 'text', c.body, 'at', c.created_at)
      ORDER BY c.created_at DESC) FROM notify.chat_messages c WHERE c.sender_id = $1), '[]'))`

// MyData is the notify part of "Download my data" as JSON.
func (s *Service) MyData(ctx context.Context, user uuid.UUID) (json.RawMessage, error) {
	var out json.RawMessage
	err := s.pool.QueryRow(ctx, myDataSQL, user).Scan(&out)
	return out, err
}

// Erase removes a deleted account's devices, choices and message log, and
// blanks what they wrote in chats (privacy.RunErasures). Chat threads stay so
// the other side's history still reads in order.
func (s *Service) Erase(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	for _, q := range []string{
		`DELETE FROM notify.devices WHERE user_id = $1`,
		`DELETE FROM notify.preferences WHERE user_id = $1`,
		`DELETE FROM notify.messages WHERE user_id = $1`,
		`UPDATE notify.chat_messages SET body = '[deleted]' WHERE sender_id = $1`,
	} {
		if _, err := tx.Exec(ctx, q, id); err != nil {
			return err
		}
	}
	return nil
}

func (h *Handler) myData(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.MyData(r.Context(), caller(r).ID)
	if err != nil {
		h.reply(w, http.StatusOK, nil, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(out)
}
