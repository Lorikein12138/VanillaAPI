package repository

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

func ticketFingerprint(payload any, files []domain.TicketFile) (string, error) {
	type fileHash struct{ Name, Digest string }
	list := make([]fileHash, 0, len(files))
	for _, f := range files {
		sum := sha256.Sum256(f.Content)
		list = append(list, fileHash{f.Filename, hex.EncodeToString(sum[:])})
	}
	data, err := json.Marshal(struct {
		Payload any
		Files   []fileHash
	}{payload, list})
	if err != nil {
		return "", err
	}
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:]), nil
}
func ticketReplay(ctx context.Context, tx *sql.Tx, a domain.TicketActor, operation, requestID, fingerprint string) (int64, error) {
	if requestID == "" {
		return 0, nil
	}
	if !validTicketText(requestID, 128) {
		return 0, domain.ErrTicketInvalid
	}
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,0))", ticketScope(a)+"/"+operation+"/"+requestID); err != nil {
		return 0, err
	}
	var id int64
	var saved string
	err := tx.QueryRowContext(ctx, `SELECT ticket_id,fingerprint FROM support_ticket_requests WHERE actor_scope=$1 AND operation=$2 AND request_id=$3`, ticketScope(a), operation, requestID).Scan(&id, &saved)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if saved != fingerprint {
		return 0, domain.ErrTicketConflict
	}
	return id, nil
}
func recordTicketRequest(ctx context.Context, tx *sql.Tx, a domain.TicketActor, operation, requestID, fingerprint string, id int64) error {
	if requestID == "" {
		return nil
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO support_ticket_requests(actor_scope,operation,request_id,fingerprint,ticket_id) VALUES($1,$2,$3,$4,$5)`, ticketScope(a), operation, requestID, fingerprint, id)
	return err
}
func ticketAttachmentTotal(ctx context.Context, tx *sql.Tx, c domain.TicketConfig, t ticketState, files []domain.TicketFile) (int64, error) {
	var bytes int64
	for _, f := range files {
		bytes += int64(len(f.Content))
	}
	if bytes == 0 {
		return 0, nil
	}
	var userBytes int64
	if err := tx.QueryRowContext(ctx, "SELECT COALESCE(SUM(attachment_bytes),0) FROM support_tickets WHERE user_id=$1", t.UserID).Scan(&userBytes); err != nil {
		return 0, err
	}
	if t.AttachmentBytes+bytes > int64(c.MaxTicketAttachmentMiB)*service.TicketMiB || userBytes+bytes > int64(c.MaxUserAttachmentMiB)*service.TicketMiB {
		return 0, domain.ErrTicketLimit
	}
	return bytes, nil
}
func addTicketMessage(ctx context.Context, tx *sql.Tx, t *ticketState, a domain.TicketActor, p domain.TicketPerson, role, visibility, body string, files []domain.TicketFile, now time.Time) (int64, error) {
	t.Sequence++
	var publicSequence *int64
	if visibility == domain.TicketPublic {
		t.PublicSequence++
		publicSequence = &t.PublicSequence
	}
	var id int64
	err := tx.QueryRowContext(ctx, `INSERT INTO support_ticket_messages(ticket_id,sequence,public_sequence,author_id,author_role,author_name,actor_scope,visibility,body,created_at)
	VALUES($1,$2,$10,$3,$4,$5,$6,$7,$8,$9) RETURNING id`, t.ID, t.Sequence, a.UserID, role, p.Name, ticketScope(a), visibility, body, now, publicSequence).Scan(&id)
	if err != nil {
		return 0, err
	}
	for _, f := range files {
		_, err = tx.ExecContext(ctx, `INSERT INTO support_ticket_attachments(message_id,filename,mime_type,size,digest,content) VALUES($1,$2,$3,$4,$5,$6)`, id, f.Filename, f.MIMEType, len(f.Content), f.Digest, f.Content)
		if err != nil {
			return 0, err
		}
	}
	if visibility == domain.TicketPublic {
		t.PublicUpdatedAt = now
		t.LastPublicReplyAt = &now
	}
	return id, nil
}
func (r *ticketRepository) finishTicketTx(ctx context.Context, tx *sql.Tx, a domain.TicketActor, id int64) (domain.TicketDetail, error) {
	detail, err := r.ticketDetail(ctx, tx, a, id, 0)
	if err != nil {
		return detail, err
	}
	if err = tx.Commit(); err != nil {
		return domain.TicketDetail{}, err
	}
	return detail, nil
}

func (r *ticketRepository) Create(ctx context.Context, a domain.TicketActor, in domain.TicketCreate) (domain.TicketDetail, error) {
	var empty domain.TicketDetail
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return empty, err
	}
	defer func() { _ = tx.Rollback() }()
	c, err := authorizeTicketAccess(ctx, tx, a)
	if err != nil {
		return empty, err
	}
	p, err := authorizeTicketActor(ctx, tx, a)
	if err != nil {
		return empty, err
	}
	if !a.Admin {
		if in.UserID != 0 && in.UserID != a.UserID {
			return empty, domain.ErrTicketForbidden
		}
		in.UserID = a.UserID
	}
	if in.UserID <= 0 {
		return empty, domain.ErrTicketInvalid
	}
	in.Subject = strings.TrimSpace(in.Subject)
	fingerprintInput := in
	fingerprintInput.RequestID = ""
	fingerprint, err := ticketFingerprint(fingerprintInput, in.Files)
	if err != nil {
		return empty, err
	}
	replay, err := ticketReplay(ctx, tx, a, "create", in.RequestID, fingerprint)
	if err != nil {
		return empty, err
	}
	if replay != 0 {
		if _, err = lockTicket(ctx, tx, a, replay); err != nil {
			return empty, err
		}
		return r.finishTicketTx(ctx, tx, a, replay)
	}
	if !validTicketText(in.Subject, 200) || !validTicketText(in.Body, 20000) {
		return empty, domain.ErrTicketInvalid
	}
	if err = ticketLockUser(ctx, tx, in.UserID); err != nil {
		return empty, err
	}
	if _, err = ticketPerson(ctx, tx, in.UserID, false, true); err != nil {
		return empty, err
	}
	// User creation limits do not prevent an administrator opening a support conversation.
	if !a.Admin {
		var open, hourly int
		err = tx.QueryRowContext(ctx, `SELECT count(*) FILTER(WHERE status<>'closed'), count(*) FILTER(WHERE created_at>=now()-interval '1 hour') FROM support_tickets WHERE user_id=$1`, in.UserID).Scan(&open, &hourly)
		if err != nil {
			return empty, err
		}
		if open >= c.MaxOpenTickets || hourly >= c.MaxTicketsPerHour {
			return empty, domain.ErrTicketLimit
		}
	}
	category, err := scanTicketCategory(tx.QueryRowContext(ctx, "SELECT "+ticketCategoryColumns+" FROM support_ticket_categories WHERE id=$1 AND enabled", in.CategoryID))
	if err != nil {
		return empty, err
	}
	if in.Priority != "" {
		if !domain.ValidTicketPriority(in.Priority) {
			return empty, domain.ErrTicketInvalid
		}
		category.DefaultPriority = in.Priority
	}
	if category.DefaultAssigneeID != nil {
		if _, err = ticketPerson(ctx, tx, *category.DefaultAssigneeID, true, true); errors.Is(err, domain.ErrTicketNotFound) {
			category.DefaultAssigneeID = nil
		} else if err != nil {
			return empty, err
		}
	}
	refs, err := ticketSnapshots(ctx, tx, in.UserID, in.References)
	if err != nil {
		return empty, err
	}
	raw, err := json.Marshal(refs)
	if err != nil {
		return empty, err
	}
	files, err := service.ValidateTicketFiles(c, in.Files)
	if err != nil {
		return empty, err
	}
	now := time.Now().UTC()
	t := ticketState{UserID: in.UserID, CategoryID: category.ID, CategoryName: category.Name, Subject: in.Subject, Priority: category.DefaultPriority, Status: domain.TicketPending, AssigneeID: category.DefaultAssigneeID, Version: 1, PublicVersion: 1, CreatedAt: now, UpdatedAt: now, PublicUpdatedAt: now, WaitingSince: now}
	if a.Admin {
		t.FirstResponseAt = &now
	}
	t.AttachmentBytes, err = ticketAttachmentTotal(ctx, tx, c, t, files)
	if err != nil {
		return empty, err
	}
	if err = tx.QueryRowContext(ctx, "SELECT nextval(pg_get_serial_sequence('support_tickets','id'))").Scan(&t.ID); err != nil {
		return empty, err
	}
	number := fmt.Sprintf("TK-%s-%04d", now.Format("20060102"), t.ID)
	err = tx.QueryRowContext(ctx, `INSERT INTO support_tickets(id,number,user_id,category_id,category_name,subject,status,priority,assignee_id,reference_snapshot,
	created_at,updated_at,public_updated_at,waiting_since,first_response_at,attachment_bytes)
	VALUES($13,$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$10,$10,$10,$11,$12) RETURNING id`, number, t.UserID, t.CategoryID, t.CategoryName, t.Subject, t.Status, t.Priority, t.AssigneeID, string(raw), now, t.FirstResponseAt, t.AttachmentBytes, t.ID).Scan(&t.ID)
	if err != nil {
		return empty, err
	}
	if _, err = addTicketMessage(ctx, tx, &t, a, p, ticketRole(a), domain.TicketPublic, in.Body, files, now); err != nil {
		return empty, err
	}
	if err = persistTicket(ctx, tx, t); err != nil {
		return empty, err
	}
	eventID, err := ticketEvent(ctx, tx, a, p, t.ID, "created", "Ticket created", now)
	if err != nil {
		return empty, err
	}
	purpose := domain.TicketRecipientAssignee
	if a.Admin {
		purpose = domain.TicketRecipientOwner
	}
	if _, err = ticketNotify(ctx, tx, c, t, eventID, "created", purpose); err != nil {
		return empty, err
	}
	if err = recordTicketRequest(ctx, tx, a, "create", in.RequestID, fingerprint, t.ID); err != nil {
		return empty, err
	}
	return r.finishTicketTx(ctx, tx, a, t.ID)
}

func (r *ticketRepository) Reply(ctx context.Context, a domain.TicketActor, id int64, in domain.TicketReply) (domain.TicketDetail, error) {
	var empty domain.TicketDetail
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return empty, err
	}
	defer func() { _ = tx.Rollback() }()
	c, err := authorizeTicketAccess(ctx, tx, a)
	if err != nil {
		return empty, err
	}
	p, err := authorizeTicketActor(ctx, tx, a)
	if err != nil {
		return empty, err
	}
	operation := fmt.Sprintf("reply:%d", id)
	fingerprintInput := in
	fingerprintInput.Version = 0
	fingerprintInput.RequestID = ""
	fingerprint, err := ticketFingerprint(fingerprintInput, in.Files)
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
	if !validTicketText(in.Body, 20000) {
		return empty, domain.ErrTicketInvalid
	}
	next, err := domain.TicketReplyStatus(t.Status, a.Admin, in.Visibility, in.Status)
	if err != nil {
		return empty, err
	}
	files, err := service.ValidateTicketFiles(c, in.Files)
	if err != nil {
		return empty, err
	}
	bytes, err := ticketAttachmentTotal(ctx, tx, c, t, files)
	if err != nil {
		return empty, err
	}
	t.AttachmentBytes += bytes
	now := time.Now().UTC()
	old := t.Status
	t.Version++
	t.UpdatedAt = now
	messageID, err := addTicketMessage(ctx, tx, &t, a, p, ticketRole(a), in.Visibility, in.Body, files, now)
	if err != nil {
		return empty, err
	}
	eventType := "noted"
	typ := ""
	if in.Visibility == domain.TicketPublic {
		t.PublicVersion++
		eventType = "replied"
		typ = "replied"
		if a.Admin && t.FirstResponseAt == nil {
			t.FirstResponseAt = &now
		}
		setTicketStatus(&t, next, now)
	}
	if err = persistTicket(ctx, tx, t); err != nil {
		return empty, err
	}
	eventID, err := ticketEvent(ctx, tx, a, p, id, eventType, "Message added", now)
	if err != nil {
		return empty, err
	}
	if typ != "" {
		purpose := domain.TicketRecipientAssignee
		if a.Admin {
			purpose = domain.TicketRecipientOwner
		}
		if _, err = ticketNotify(ctx, tx, c, t, eventID, typ, purpose); err != nil {
			return empty, err
		}
	}
	if old != next {
		statusEvent := ticketStatusEvent(old, next)
		label := old + " → " + next
		if statusEvent == "reopened" {
			label += fmt.Sprintf(" (message #%d)", messageID)
		}
		eventID, err = ticketEvent(ctx, tx, a, p, id, statusEvent, label, now)
		if err != nil {
			return empty, err
		}
		if next == domain.TicketResolved {
			if _, err = ticketNotify(ctx, tx, c, t, eventID, "resolved", domain.TicketRecipientOwner); err != nil {
				return empty, err
			}
		}
	}
	if err = recordTicketRequest(ctx, tx, a, operation, in.RequestID, fingerprint, id); err != nil {
		return empty, err
	}
	return r.finishTicketTx(ctx, tx, a, id)
}
func ticketStatusEvent(old, next string) string {
	switch next {
	case domain.TicketResolved:
		return "resolved"
	case domain.TicketClosed:
		return "closed"
	case domain.TicketPending:
		if old == domain.TicketClosed || old == domain.TicketResolved {
			return "reopened"
		}
	}
	return "status_changed"
}
func applyTicketStatusUpdate(ctx context.Context, tx *sql.Tx, c domain.TicketConfig, t *ticketState, a domain.TicketActor, p domain.TicketPerson, next, reason string, now time.Time) error {
	old := t.Status
	if next == "" || old == next {
		return nil
	}
	if err := domain.ValidateTicketStatusChange(old, next, a.Admin, reason); err != nil {
		return err
	}
	setTicketStatus(t, next, now)
	label := old + " → " + next
	if reason != "" {
		label += ": " + reason
	}
	// A public system message carries status-only changes through the same sequence/read protocol.
	if _, err := addTicketMessage(ctx, tx, t, a, domain.TicketPerson{Name: "System"}, "system", domain.TicketPublic, label, nil, now); err != nil {
		return err
	}
	typ := ticketStatusEvent(old, next)
	eventID, err := ticketEvent(ctx, tx, a, p, t.ID, typ, label, now)
	if err != nil {
		return err
	}
	switch typ {
	case "resolved", "closed":
		_, err = ticketNotify(ctx, tx, c, *t, eventID, typ, domain.TicketRecipientOwner)
		return err
	case "reopened":
		if !a.Admin {
			_, err = ticketNotify(ctx, tx, c, *t, eventID, "replied", domain.TicketRecipientAssignee)
			return err
		}
	}
	return nil
}
func (r *ticketRepository) Update(ctx context.Context, a domain.TicketActor, id int64, in domain.TicketUpdate) (domain.TicketDetail, error) {
	var empty domain.TicketDetail
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return empty, err
	}
	defer func() { _ = tx.Rollback() }()
	c, err := authorizeTicketAccess(ctx, tx, a)
	if err != nil {
		return empty, err
	}
	p, err := authorizeTicketActor(ctx, tx, a)
	if err != nil {
		return empty, err
	}
	t, err := lockTicket(ctx, tx, a, id)
	if err != nil {
		return empty, err
	}
	if ticketVersion(t, a) != in.Version {
		return empty, domain.ErrTicketConflict
	}
	if len([]rune(in.Reason)) > 2000 || strings.ContainsRune(in.Reason, 0) {
		return empty, domain.ErrTicketInvalid
	}
	if !a.Admin && (in.AdminFieldsSet || in.Priority != "" || in.AssigneeSet || in.AssigneeID != nil || in.CategoryID != 0 || in.Status == "") {
		return empty, domain.ErrTicketForbidden
	}
	if !a.Admin && (in.Status == t.Status || strings.TrimSpace(in.Reason) == "") {
		return empty, domain.ErrTicketInvalid
	}
	now := time.Now().UTC()
	changed := false
	publicChanged := false
	if !a.Admin && t.Status == domain.TicketClosed && in.Status == domain.TicketPending {
		var open int
		if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM support_tickets WHERE user_id=$1 AND status<>'closed'", t.UserID).Scan(&open); err != nil {
			return empty, err
		}
		if open >= c.MaxOpenTickets {
			return empty, domain.ErrTicketLimit
		}
	}
	if in.Status != "" && in.Status != t.Status {
		if err = applyTicketStatusUpdate(ctx, tx, c, &t, a, p, in.Status, strings.TrimSpace(in.Reason), now); err != nil {
			return empty, err
		}
		changed = true
		publicChanged = true
	}
	if in.Priority != "" && in.Priority != t.Priority {
		if !domain.ValidTicketPriority(in.Priority) {
			return empty, domain.ErrTicketInvalid
		}
		_, err = ticketEvent(ctx, tx, a, p, id, "priority_changed", t.Priority+" → "+in.Priority, now)
		if err != nil {
			return empty, err
		}
		t.Priority = in.Priority
		t.PublicUpdatedAt = now
		changed = true
		publicChanged = true
	}
	if in.CategoryID != 0 && in.CategoryID != t.CategoryID {
		category, err := scanTicketCategory(tx.QueryRowContext(ctx, "SELECT "+ticketCategoryColumns+" FROM support_ticket_categories WHERE id=$1 AND enabled", in.CategoryID))
		if err != nil {
			return empty, err
		}
		_, err = ticketEvent(ctx, tx, a, p, id, "category_changed", t.CategoryName+" → "+category.Name, now)
		if err != nil {
			return empty, err
		}
		t.CategoryID = category.ID
		t.CategoryName = category.Name
		t.PublicUpdatedAt = now
		changed = true
		publicChanged = true
	}
	if in.AssigneeSet || in.AssigneeID != nil {
		var old, newID int64
		if t.AssigneeID != nil {
			old = *t.AssigneeID
		}
		if in.AssigneeID != nil {
			newID = *in.AssigneeID
			if _, err = ticketPerson(ctx, tx, newID, true, true); err != nil {
				return empty, err
			}
		}
		if old != newID {
			t.AssigneeID = in.AssigneeID
			label, err := ticketAssignmentLabel(ctx, tx, old, newID)
			if err != nil {
				return empty, err
			}
			eventID, err := ticketEvent(ctx, tx, a, p, id, "assigned", label, now)
			if err != nil {
				return empty, err
			}
			if _, err = ticketNotify(ctx, tx, c, t, eventID, "assigned", domain.TicketRecipientAssignee); err != nil {
				return empty, err
			}
			changed = true
		}
	}
	if changed {
		if publicChanged {
			t.PublicVersion++
		}
		t.Version++
		t.UpdatedAt = now
		if err = persistTicket(ctx, tx, t); err != nil {
			return empty, err
		}
	}
	return r.finishTicketTx(ctx, tx, a, id)
}
