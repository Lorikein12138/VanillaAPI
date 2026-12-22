package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

type ticketRepository struct{ db *sql.DB }

func NewTicketRepository(db *sql.DB) service.TicketRepository { return &ticketRepository{db: db} }

type ticketQuery interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func ticketScope(a domain.TicketActor) string {
	if a.KeyID != "" {
		return "key:" + a.KeyID
	}
	if a.Admin {
		return fmt.Sprintf("admin:%d", a.UserID)
	}
	return fmt.Sprintf("user:%d", a.UserID)
}
func ticketRole(a domain.TicketActor) string {
	if a.Admin {
		return "admin"
	}
	return "user"
}
func ticketLookupError(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ErrTicketNotFound
	}
	return err
}
func ticketConfig(ctx context.Context, q ticketQuery) (domain.TicketConfig, error) {
	c := domain.DefaultTicketConfig()
	var raw, enabled string
	err := q.QueryRowContext(ctx, `SELECT COALESCE((SELECT value FROM settings WHERE key=$1),''),
		COALESCE((SELECT value FROM settings WHERE key=$2),'false')`, domain.TicketConfigSetting, domain.TicketEnabledSetting).Scan(&raw, &enabled)
	if err != nil {
		return c, err
	}
	if raw != "" {
		if err = json.Unmarshal([]byte(raw), &c); err != nil {
			return c, err
		}
	}
	c.Enabled = enabled == "true"
	return c, c.Validate()
}
func (r *ticketRepository) Config(ctx context.Context) (domain.TicketConfig, error) {
	return ticketConfig(ctx, r.db)
}

func ticketPerson(ctx context.Context, q ticketQuery, id int64, admin bool, active bool) (domain.TicketPerson, error) {
	var person domain.TicketPerson
	err := q.QueryRowContext(ctx, `SELECT id,COALESCE(NULLIF(username,''),CASE WHEN role='admin' THEN 'Support' ELSE email END),email FROM users WHERE id=$1
		AND (NOT $2 OR (status='active' AND deleted_at IS NULL)) AND (NOT $3 OR role='admin')`, id, active, admin).Scan(&person.ID, &person.Name, &person.Email)
	return person, ticketLookupError(err)
}
func authorizeTicketActor(ctx context.Context, q ticketQuery, a domain.TicketActor) (domain.TicketPerson, error) {
	if a.UserID <= 0 || (!a.Admin && a.KeyID != "") {
		return domain.TicketPerson{}, domain.ErrTicketForbidden
	}
	p, err := ticketPerson(ctx, q, a.UserID, a.Admin, true)
	if errors.Is(err, domain.ErrTicketNotFound) {
		return p, domain.ErrTicketForbidden
	}
	return p, err
}
func authorizeTicketAccess(ctx context.Context, q ticketQuery, a domain.TicketActor) (domain.TicketConfig, error) {
	if _, err := authorizeTicketActor(ctx, q, a); err != nil {
		return domain.TicketConfig{}, err
	}
	c, err := ticketConfig(ctx, q)
	if err == nil && !a.Admin && !c.Enabled {
		err = domain.ErrTicketDisabled
	}
	return c, err
}
func authorizeTicketAdmin(ctx context.Context, q ticketQuery, a domain.TicketActor) error {
	if !a.Admin {
		return domain.ErrTicketForbidden
	}
	_, err := authorizeTicketActor(ctx, q, a)
	return err
}

func (r *ticketRepository) SaveConfig(ctx context.Context, a domain.TicketActor, c domain.TicketConfig) (domain.TicketConfig, error) {
	if err := authorizeTicketAdmin(ctx, r.db, a); err != nil {
		return c, err
	}
	if err := c.Validate(); err != nil {
		return c, err
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return c, err
	}
	_, err = r.db.ExecContext(ctx, `INSERT INTO settings(key,value,updated_at) VALUES ($1,$2,now()),($3,$4,now())
	ON CONFLICT(key) DO UPDATE SET value=EXCLUDED.value,updated_at=now()`, domain.TicketConfigSetting, string(raw), domain.TicketEnabledSetting, fmt.Sprint(c.Enabled))
	return c, err
}

type ticketState struct {
	ID, UserID, CategoryID, Version, PublicVersion, Sequence, PublicSequence, AttachmentBytes int64
	Subject, CategoryName, Status, Priority                                                   string
	AssigneeID                                                                                *int64
	CreatedAt, UpdatedAt, PublicUpdatedAt, WaitingSince                                       time.Time
	LastPublicReplyAt, FirstResponseAt, FirstResolvedAt, ResolvedAt, ClosedAt                 *time.Time
}

const ticketStateColumns = "id,user_id,category_id,version,public_version,last_sequence,last_public_sequence,attachment_bytes,subject,category_name,status,priority,assignee_id,created_at,updated_at,public_updated_at,waiting_since,last_public_reply_at,first_response_at,first_resolved_at,resolved_at,closed_at"

func scanTicketState(row *sql.Row) (ticketState, error) {
	var t ticketState
	err := row.Scan(&t.ID, &t.UserID, &t.CategoryID, &t.Version, &t.PublicVersion, &t.Sequence, &t.PublicSequence, &t.AttachmentBytes, &t.Subject, &t.CategoryName, &t.Status, &t.Priority, &t.AssigneeID, &t.CreatedAt, &t.UpdatedAt, &t.PublicUpdatedAt, &t.WaitingSince, &t.LastPublicReplyAt, &t.FirstResponseAt, &t.FirstResolvedAt, &t.ResolvedAt, &t.ClosedAt)
	return t, ticketLookupError(err)
}
func ticketLockUser(ctx context.Context, tx *sql.Tx, id int64) error {
	var got int64
	return ticketLookupError(tx.QueryRowContext(ctx, "SELECT id FROM users WHERE id=$1 FOR UPDATE", id).Scan(&got))
}
func lockTicket(ctx context.Context, tx *sql.Tx, a domain.TicketActor, id int64) (ticketState, error) {
	var userID int64
	if err := tx.QueryRowContext(ctx, "SELECT user_id FROM support_tickets WHERE id=$1 AND ($2 OR user_id=$3)", id, a.Admin, a.UserID).Scan(&userID); err != nil {
		return ticketState{}, ticketLookupError(err)
	}
	// Lock the owner before the ticket, serializing per-user creation and aggregate attachment limits.
	if err := ticketLockUser(ctx, tx, userID); err != nil {
		return ticketState{}, err
	}
	return scanTicketState(tx.QueryRowContext(ctx, "SELECT "+ticketStateColumns+" FROM support_tickets WHERE id=$1 AND ($2 OR user_id=$3) FOR UPDATE", id, a.Admin, a.UserID))
}
func ticketVersion(t ticketState, a domain.TicketActor) int64 {
	if a.Admin {
		return t.Version
	}
	return t.PublicVersion
}
func persistTicket(ctx context.Context, tx *sql.Tx, t ticketState) error {
	_, err := tx.ExecContext(ctx, `UPDATE support_tickets SET category_id=$2,category_name=$3,status=$4,priority=$5,assignee_id=$6,version=$7,
	last_sequence=$8,attachment_bytes=$9,updated_at=$10,public_updated_at=$11,waiting_since=$12,last_public_reply_at=$13,
	first_response_at=$14,first_resolved_at=$15,resolved_at=$16,closed_at=$17,public_version=$18,last_public_sequence=$19,subject=$20 WHERE id=$1`,
		t.ID, t.CategoryID, t.CategoryName, t.Status, t.Priority, t.AssigneeID, t.Version, t.Sequence, t.AttachmentBytes, t.UpdatedAt, t.PublicUpdatedAt, t.WaitingSince, t.LastPublicReplyAt, t.FirstResponseAt, t.FirstResolvedAt, t.ResolvedAt, t.ClosedAt, t.PublicVersion, t.PublicSequence, t.Subject)
	return err
}
func setTicketStatus(t *ticketState, next string, now time.Time) {
	if next == t.Status {
		return
	}
	old := t.Status
	t.Status = next
	if next == domain.TicketResolved {
		t.ResolvedAt = &now
		if t.FirstResolvedAt == nil {
			t.FirstResolvedAt = &now
		}
	} else {
		t.ResolvedAt = nil
	}
	if next == domain.TicketClosed {
		t.ClosedAt = &now
	} else {
		t.ClosedAt = nil
	}
	waitingAdmin := func(s string) bool { return s == domain.TicketPending || s == domain.TicketInProgress }
	if waitingAdmin(old) != waitingAdmin(next) || (old == domain.TicketWaitingUser) != (next == domain.TicketWaitingUser) {
		t.WaitingSince = now
	}
}

func ticketEvent(ctx context.Context, tx *sql.Tx, a domain.TicketActor, p domain.TicketPerson, id int64, typ, label string, now time.Time) (int64, error) {
	var eventID int64
	err := tx.QueryRowContext(ctx, `INSERT INTO support_ticket_events(ticket_id,actor_id,actor_scope,actor_name,key_id,key_name,event_type,label,created_at)
	VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`, id, a.UserID, ticketScope(a), p.Name, a.KeyID, a.KeyName, typ, label, now).Scan(&eventID)
	return eventID, err
}
func ticketNotify(ctx context.Context, tx *sql.Tx, c domain.TicketConfig, t ticketState, eventID int64, typ, purpose string) (bool, error) {
	if !c.EmailEvents[typ] {
		return false, nil
	}
	var recipient int64
	switch purpose {
	case domain.TicketRecipientOwner:
		recipient = t.UserID
	case domain.TicketRecipientAssignee:
		if t.AssigneeID == nil {
			return false, nil
		}
		recipient = *t.AssigneeID
	default:
		return false, domain.ErrTicketInvalid
	}
	// Re-evaluate active account and role in the INSERT, closing the gap between a
	// stale default assignee or ticket row and the account's current eligibility.
	res, err := tx.ExecContext(ctx, `INSERT INTO support_ticket_notification_jobs(ticket_id,event_id,recipient_id,notification_type,recipient_purpose)
	SELECT $1,$2,u.id,$4,$5::varchar FROM users u WHERE u.id=$3 AND u.status='active' AND u.deleted_at IS NULL AND ($5::varchar='owner' OR u.role='admin')
	ON CONFLICT(event_id,recipient_id,notification_type) DO NOTHING`, t.ID, eventID, recipient, typ, purpose)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}
func (r *ticketRepository) AttachmentUsage(ctx context.Context) (int64, error) {
	var size int64
	err := r.db.QueryRowContext(ctx, "SELECT COALESCE(SUM(attachment_bytes),0) FROM support_tickets").Scan(&size)
	return size, err
}

func validTicketText(s string, max int) bool {
	return strings.TrimSpace(s) != "" && len([]rune(s)) <= max && !strings.ContainsRune(s, 0)
}
