package identity

import (
	"context"

	"github.com/google/uuid"
)

// Contact is where the notification service can reach a user (#26).
type Contact struct {
	ID    uuid.UUID `json:"id"`
	Phone string    `json:"phone,omitempty"`
	Email string    `json:"email,omitempty"`
	Name  string    `json:"name"`
}

// Contacts reads many active users at once.
func (s *Service) Contacts(ctx context.Context, ids []uuid.UUID) ([]Contact, error) {
	rows, err := s.q.UserContacts(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]Contact, len(rows))
	for i, r := range rows {
		out[i] = Contact{ID: r.ID, Phone: r.Phone, Email: r.Email, Name: r.FullName}
	}
	return out, nil
}
