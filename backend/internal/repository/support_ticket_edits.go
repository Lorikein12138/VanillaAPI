package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
)

type ticketAssigneeLabel struct {
	Kind string `json:"kind"`
	Name string `json:"name,omitempty"`
}

func ticketAssignmentLabel(ctx context.Context, q ticketQuery, old, next int64) (string, error) {
	label := func(id int64) (ticketAssigneeLabel, error) {
		if id == 0 {
			return ticketAssigneeLabel{Kind: "unassigned"}, nil
		}
		var name string
		err := ticketLookupError(q.QueryRowContext(ctx, `SELECT COALESCE(NULLIF(username,''),email)
			FROM users WHERE id=$1 AND role='admin' AND status='active' AND deleted_at IS NULL`, id).Scan(&name))
		if errors.Is(err, domain.ErrTicketNotFound) {
			return ticketAssigneeLabel{Kind: "unavailable"}, nil
		}
		return ticketAssigneeLabel{Kind: "person", Name: name}, err
	}
	from, err := label(old)
	if err != nil {
		return "", err
	}
	to, err := label(next)
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(struct {
		From ticketAssigneeLabel `json:"from"`
		To   ticketAssigneeLabel `json:"to"`
	}{from, to})
	return string(raw), err
}

// Edits use the same owner lock, public version and request replay protocol as replies.
// A message edit changes the existing row and keeps its sequence and attachments.
func (r *ticketRepository) Edit(ctx context.Context, a domain.TicketActor, id, messageID int64, in domain.TicketEdit) (domain.TicketDetail, error) {
	var empty domain.TicketDetail
	if a.Admin || a.KeyID != "" {
		return empty, domain.ErrTicketForbidden
	}
	if messageID == 0 {
		in.Text = strings.TrimSpace(in.Text)
	}
	maxLength := 20000
	if messageID == 0 {
		maxLength = 200
	}
	if !validTicketText(in.Text, maxLength) {
		return empty, domain.ErrTicketInvalid
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return empty, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = authorizeTicketAccess(ctx, tx, a); err != nil {
		return empty, err
	}
	p, err := authorizeTicketActor(ctx, tx, a)
	if err != nil {
		return empty, err
	}
	operation := fmt.Sprintf("edit-subject:%d", id)
	if messageID != 0 {
		operation = fmt.Sprintf("edit-message:%d", messageID)
	}
	fingerprint, err := ticketFingerprint([]any{id, in.Text}, nil)
	if err != nil {
		return empty, err
	}
	replay, err := ticketReplay(ctx, tx, a, operation, in.RequestID, fingerprint)
	if err != nil {
		return empty, err
	}
	t, err := lockTicket(ctx, tx, a, id)
	if err != nil {
		return empty, err
	}
	if replay != 0 {
		return r.finishTicketTx(ctx, tx, a, id)
	}
	if ticketVersion(t, a) != in.Version {
		return empty, domain.ErrTicketConflict
	}

	now := time.Now().UTC()
	var changed bool
	if messageID == 0 {
		if t.Subject != in.Text {
			raw, err := json.Marshal(struct {
				From string `json:"from"`
				To   string `json:"to"`
			}{t.Subject, in.Text})
			if err != nil {
				return empty, err
			}
			label := string(raw)
			// Keep the subject history in the public sequence, without turning it
			// into a new reply or changing the ticket's workflow/SLA.
			previousReplyAt := t.LastPublicReplyAt
			if _, err = addTicketMessage(ctx, tx, &t, a, domain.TicketPerson{Name: "System"}, "system", domain.TicketPublic, "subject_changed:"+label, nil, now); err != nil {
				return empty, err
			}
			t.LastPublicReplyAt = previousReplyAt
			t.Subject = in.Text
			if _, err = ticketEvent(ctx, tx, a, p, id, "subject_changed", label, now); err != nil {
				return empty, err
			}
			changed = true
		}
	} else {
		var old string
		err = tx.QueryRowContext(ctx, `SELECT body FROM support_ticket_messages
			WHERE ticket_id=$1 AND id=$2 AND author_role='user' AND author_id=$3 AND actor_scope=$4 AND visibility='public'`, id, messageID, a.UserID, ticketScope(a)).Scan(&old)
		if err != nil {
			return empty, ticketLookupError(err)
		}
		if old != in.Text {
			if _, err = tx.ExecContext(ctx, "UPDATE support_ticket_messages SET body=$1,edited_at=$2 WHERE id=$3", in.Text, now, messageID); err != nil {
				return empty, err
			}
			if _, err = ticketEvent(ctx, tx, a, p, id, "message_edited", fmt.Sprintf("Message #%d edited", messageID), now); err != nil {
				return empty, err
			}
			changed = true
		}
	}
	if changed {
		t.Version++
		t.PublicVersion++
		t.UpdatedAt = now
		t.PublicUpdatedAt = now
		if err = persistTicket(ctx, tx, t); err != nil {
			return empty, err
		}
	}
	if err = recordTicketRequest(ctx, tx, a, operation, in.RequestID, fingerprint, id); err != nil {
		return empty, err
	}
	return r.finishTicketTx(ctx, tx, a, id)
}
