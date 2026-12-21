package repository

import (
	"context"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/google/uuid"
)

func (r *ticketRepository) AutoClose(ctx context.Context, limit int) (int, error) {
	c, err := r.Config(ctx)
	if err != nil || !c.AutoCloseEnabled {
		return 0, err
	}
	if limit < 1 || limit > 100 {
		return 0, domain.ErrTicketInvalid
	}
	rows, err := r.db.QueryContext(ctx, `SELECT id FROM support_tickets WHERE status='resolved' AND resolved_at<=now()-make_interval(days=>$1)
	ORDER BY resolved_at,id LIMIT $2`, c.AutoCloseDays, limit)
	if err != nil {
		return 0, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			_ = rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return 0, err
	}
	count := 0
	for _, id := range ids {
		closed, err := r.autoCloseTicket(ctx, id)
		if err != nil {
			return count, err
		}
		if closed {
			count++
		}
	}
	return count, nil
}
func (r *ticketRepository) autoCloseTicket(ctx context.Context, id int64) (bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	a := domain.TicketActor{Admin: true}
	t, err := lockTicket(ctx, tx, a, id)
	if errors.Is(err, domain.ErrTicketNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	c, err := ticketConfig(ctx, tx)
	if err != nil {
		return false, err
	}
	now := time.Now().UTC()
	if !c.AutoCloseEnabled || t.Status != domain.TicketResolved || t.ResolvedAt == nil || t.ResolvedAt.After(now.AddDate(0, 0, -c.AutoCloseDays)) {
		return false, nil
	}
	if err = applyTicketStatusUpdate(ctx, tx, c, &t, a, domain.TicketPerson{Name: "System"}, domain.TicketClosed, "Resolution confirmation period elapsed", now); err != nil {
		return false, err
	}
	t.Version++
	t.PublicVersion++
	t.UpdatedAt = now
	if err = persistTicket(ctx, tx, t); err != nil {
		return false, err
	}
	return true, tx.Commit()
}
func (r *ticketRepository) ClaimNotifications(ctx context.Context, limit int) ([]domain.TicketNotificationJob, error) {
	if limit < 1 || limit > 100 {
		return nil, domain.ErrTicketInvalid
	}
	token := uuid.NewString()
	rows, err := r.db.QueryContext(ctx, `WITH expired AS (
	UPDATE support_ticket_notification_jobs SET status='failed',lease_token='',lease_until=NULL
	WHERE status='leased' AND attempts>=10 AND lease_until<=now()
	),selected AS(
	SELECT id FROM support_ticket_notification_jobs WHERE attempts<10 AND ((status='pending' AND next_attempt_at<=now())
	OR (status='leased' AND lease_until<=now())) ORDER BY next_attempt_at,id LIMIT $1 FOR UPDATE SKIP LOCKED)
	UPDATE support_ticket_notification_jobs n SET status='leased',lease_token=$2,lease_until=now()+interval '10 minutes',attempts=attempts+1
	FROM selected WHERE n.id=selected.id RETURNING n.id,n.ticket_id,n.event_id,n.recipient_id,n.recipient_purpose,n.notification_type,n.attempts,n.lease_token`, limit, token)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	result := []domain.TicketNotificationJob{}
	for rows.Next() {
		var j domain.TicketNotificationJob
		if err = rows.Scan(&j.ID, &j.TicketID, &j.EventID, &j.RecipientID, &j.RecipientPurpose, &j.Type, &j.Attempts, &j.LeaseToken); err != nil {
			return nil, err
		}
		result = append(result, j)
	}
	return result, rows.Err()
}
func (r *ticketRepository) CompleteNotification(ctx context.Context, j domain.TicketNotificationJob, success bool) error {
	status := "done"
	if !success {
		status = "pending"
		if j.Attempts >= 10 {
			status = "failed"
		}
	}
	res, err := r.db.ExecContext(ctx, `UPDATE support_ticket_notification_jobs SET status=$1,lease_token='',lease_until=NULL,next_attempt_at=now()+make_interval(mins=>least(60,attempts*attempts))
	WHERE id=$2 AND status='leased' AND lease_token=$3 AND attempts=$4`, status, j.ID, j.LeaseToken, j.Attempts)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return domain.ErrTicketConflict
	}
	return nil
}

// EnqueueOverdue serializes each eligible ticket with other mutations and emits one reminder per eligible assignee.
func (r *ticketRepository) EnqueueOverdue(ctx context.Context, limit int) (int, error) {
	c, err := r.Config(ctx)
	if err != nil || !c.EmailEvents["overdue"] {
		return 0, err
	}
	if limit < 1 || limit > 100 {
		return 0, domain.ErrTicketInvalid
	}
	rows, err := r.db.QueryContext(ctx, `SELECT id FROM support_tickets t WHERE status IN ('pending','in_progress') AND first_response_at IS NULL
	AND EXISTS(SELECT 1 FROM users u WHERE u.id=t.assignee_id AND u.role='admin' AND u.status='active' AND u.deleted_at IS NULL) AND created_at<=now()-make_interval(hours=>CASE priority WHEN 'low' THEN $1::integer WHEN 'normal' THEN $2::integer WHEN 'high' THEN $3::integer ELSE $4::integer END)
	AND NOT EXISTS(SELECT 1 FROM support_ticket_notification_jobs n WHERE n.ticket_id=t.id AND n.notification_type='overdue' AND n.recipient_purpose='assignee' AND n.recipient_id=t.assignee_id)
	ORDER BY created_at,id LIMIT $5`, c.FirstResponseHours["low"], c.FirstResponseHours["normal"], c.FirstResponseHours["high"], c.FirstResponseHours["urgent"], limit)
	if err != nil {
		return 0, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			_ = rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return 0, err
	}
	count := 0
	for _, id := range ids {
		made, err := r.enqueueOverdueTicket(ctx, id)
		if err != nil {
			return count, err
		}
		if made {
			count++
		}
	}
	return count, nil
}
func (r *ticketRepository) enqueueOverdueTicket(ctx context.Context, id int64) (bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	a := domain.TicketActor{Admin: true}
	t, err := lockTicket(ctx, tx, a, id)
	if errors.Is(err, domain.ErrTicketNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	c, err := ticketConfig(ctx, tx)
	if err != nil {
		return false, err
	}
	if !c.EmailEvents["overdue"] || t.AssigneeID == nil || t.FirstResponseAt != nil || t.Status != domain.TicketPending && t.Status != domain.TicketInProgress || time.Since(t.CreatedAt) < time.Duration(c.FirstResponseHours[t.Priority])*time.Hour {
		return false, nil
	}
	var validAssignee bool
	err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM users WHERE id=$1 AND role='admin' AND status='active' AND deleted_at IS NULL)", t.AssigneeID).Scan(&validAssignee)
	if err != nil || !validAssignee {
		return false, err
	}
	var exists bool
	err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM support_ticket_notification_jobs WHERE ticket_id=$1 AND notification_type='overdue' AND recipient_purpose='assignee' AND recipient_id=$2)", id, t.AssigneeID).Scan(&exists)
	if err != nil || exists {
		return false, err
	}
	eventID, err := ticketEvent(ctx, tx, a, domain.TicketPerson{Name: "System"}, id, "overdue", "First response is overdue", time.Now().UTC())
	if err != nil {
		return false, err
	}
	enqueued, err := ticketNotify(ctx, tx, c, t, eventID, "overdue", domain.TicketRecipientAssignee)
	if err != nil || !enqueued {
		return false, err
	}
	return true, tx.Commit()
}

// NotificationRecipientEligible is rechecked immediately before delivery, using the
// leased job and the ticket's current owner/assignee rather than a historical email.
func (r *ticketRepository) NotificationRecipientEligible(ctx context.Context, j domain.TicketNotificationJob) (bool, error) {
	var eligible bool
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS(
		SELECT 1 FROM support_ticket_notification_jobs n JOIN support_tickets t ON t.id=n.ticket_id JOIN users u ON u.id=n.recipient_id
		WHERE n.id=$1 AND n.ticket_id=$2 AND n.recipient_id=$3 AND n.recipient_purpose=$4 AND n.status='leased'
		AND n.lease_token=$5 AND n.attempts=$6 AND n.lease_until>now() AND u.status='active' AND u.deleted_at IS NULL
		AND ((n.recipient_purpose='owner' AND t.user_id=u.id) OR (n.recipient_purpose='assignee' AND t.assignee_id=u.id AND u.role='admin'))
	)`, j.ID, j.TicketID, j.RecipientID, j.RecipientPurpose, j.LeaseToken, j.Attempts).Scan(&eligible)
	return eligible, err
}
