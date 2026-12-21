package repository

import (
	"context"
	"database/sql"
	"errors"
	"net/mail"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

type ticketNotificationRecipientReader struct{ db *sql.DB }

func NewTicketNotificationRecipientReader(db *sql.DB) service.TicketNotificationRecipientReader {
	return &ticketNotificationRecipientReader{db: db}
}
func (r *ticketNotificationRecipientReader) TicketNotificationRecipient(ctx context.Context, j domain.TicketNotificationJob) (service.TicketNotificationRecipient, error) {
	var recipient service.TicketNotificationRecipient
	var primary, extra string
	var primaryVerified bool
	err := r.db.QueryRowContext(ctx, `SELECT t.number,u.email,COALESCE(NULLIF(u.username,''),'Support'),COALESCE(u.balance_notify_extra_emails,''),
 EXISTS(SELECT 1 FROM auth_identities ai WHERE ai.user_id=u.id
 AND ((ai.provider_type='email' AND ai.verified_at IS NOT NULL AND lower(ai.provider_subject)=lower(u.email)
 AND ai.metadata->>'source' IN ('auth_service_email_bind','auth_service_verified_registration'))
 OR (ai.provider_type IN ('github','google') AND ai.metadata->'email_verified'='true'::jsonb AND lower(ai.metadata->>'email')=lower(u.email))
 OR (ai.provider_type='oidc' AND ai.verified_at IS NOT NULL AND ai.metadata->>'email_verification_source'='verified_oauth'
 AND lower(ai.metadata->>'verified_notification_email')=lower(u.email))))
 FROM support_ticket_notification_jobs n
 JOIN support_tickets t ON t.id=n.ticket_id
 JOIN users u ON u.id=n.recipient_id
 WHERE n.id=$1 AND n.ticket_id=$2 AND n.recipient_id=$3 AND n.recipient_purpose=$4
 AND n.status='leased' AND n.lease_token=$5 AND n.attempts=$6 AND n.lease_until>now()
 AND n.notification_type=$7 AND u.status='active' AND u.deleted_at IS NULL
 AND ((n.recipient_purpose='owner' AND t.user_id=u.id) OR (n.recipient_purpose='assignee' AND t.assignee_id=u.id AND u.role='admin'))`, j.ID, j.TicketID, j.RecipientID, j.RecipientPurpose, j.LeaseToken, j.Attempts, j.Type).Scan(&recipient.Number, &primary, &recipient.Name, &extra, &primaryVerified)
	if errors.Is(err, sql.ErrNoRows) {
		return recipient, nil
	}
	if err != nil {
		return recipient, err
	}

	// Primary identity backfills set verified_at even if registration email
	// verification was disabled. Require explicit registration or binding proof, or server-verified OAuth metadata.
	if primaryVerified && validTicketNotificationEmail(primary) {
		recipient.Email = primary
		return recipient, nil
	}
	for _, entry := range service.ParseNotifyEmails(extra) {
		if entry.Verified && !entry.Disabled && validTicketNotificationEmail(entry.Email) {
			recipient.Email = entry.Email
			return recipient, nil
		}
	}
	return recipient, nil
}

func validTicketNotificationEmail(value string) bool {
	address, err := mail.ParseAddress(value)
	return err == nil && address.Address == strings.TrimSpace(value)
}
