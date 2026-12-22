package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/domain"
)

const ticketSummaryCTE = `WITH summaries AS (
SELECT t.id,t.number,t.subject,t.status,t.priority,t.category_id,t.category_name,t.user_id,
 COALESCE(NULLIF(u.username,''),u.email,'Deleted user') AS user_name,COALESCE(u.email,'') AS user_email,
 a.id AS assignee_id,COALESCE(NULLIF(a.username,''),a.email,'') AS assignee_name,COALESCE(a.email,'') AS assignee_email,
 t.created_at,CASE WHEN $1 THEN t.updated_at ELSE t.public_updated_at END AS updated_at,
 t.last_public_reply_at,CASE WHEN t.status IN ('pending','in_progress','waiting_user') THEN t.waiting_since END AS waiting_since,CASE WHEN $1 THEN t.version ELSE t.public_version END AS version,COALESCE(tr.sequence,0) AS read_sequence,
 EXISTS (SELECT 1 FROM support_ticket_messages m WHERE m.ticket_id=t.id AND (CASE WHEN $1 THEN m.sequence ELSE m.public_sequence END)>COALESCE(tr.sequence,0)
  AND m.actor_scope<>$3 AND ($1 OR m.visibility='public')) AS unread,
 (t.status IN('pending','in_progress') AND t.first_response_at IS NULL AND t.created_at <= now()-make_interval(hours => CASE t.priority
 WHEN 'low' THEN $4::integer WHEN 'normal' THEN $5::integer WHEN 'high' THEN $6::integer ELSE $7::integer END)) AS overdue
FROM support_tickets t LEFT JOIN users u ON u.id=t.user_id LEFT JOIN users a ON a.id=t.assignee_id AND a.role='admin' AND a.status='active' AND a.deleted_at IS NULL
LEFT JOIN support_ticket_reads tr ON tr.ticket_id=t.id AND tr.actor_scope=$3
WHERE ($1 OR t.user_id=$2))
`
const ticketSummaryColumns = "id,number,subject,status,priority,category_id,category_name,user_id,user_name,user_email,assignee_id,assignee_name,assignee_email,created_at,updated_at,last_public_reply_at,waiting_since,version,read_sequence,unread,overdue"

func ticketSummaryArgs(a domain.TicketActor, c domain.TicketConfig) []any {
	return []any{a.Admin, a.UserID, ticketScope(a), c.FirstResponseHours["low"], c.FirstResponseHours["normal"], c.FirstResponseHours["high"], c.FirstResponseHours["urgent"]}
}
func scanTicketSummary(row ticketScanner, admin bool) (domain.TicketSummary, int64, error) {
	var s domain.TicketSummary
	var assigneeID *int64
	var assigneeName, assigneeEmail, priority string
	var overdue bool
	var read int64
	err := row.Scan(&s.ID, &s.Number, &s.Subject, &s.Status, &priority, &s.Category.ID, &s.Category.Name, &s.User.ID, &s.User.Name, &s.User.Email, &assigneeID, &assigneeName, &assigneeEmail, &s.CreatedAt, &s.UpdatedAt, &s.LastPublicReplyAt, &s.WaitingSince, &s.Version, &read, &s.Unread, &overdue)
	if err != nil {
		return s, read, ticketLookupError(err)
	}
	s.Priority = priority
	if admin {
		var person *domain.TicketPerson
		if assigneeID != nil {
			person = &domain.TicketPerson{ID: *assigneeID, Name: assigneeName, Email: assigneeEmail}
		}
		s.Assignee = &person
		s.Overdue = &overdue
	} else {
		s.WaitingSince = nil
		s.User.Email = ""
	}
	return s, read, nil
}
func (r *ticketRepository) List(ctx context.Context, a domain.TicketActor, f domain.TicketFilters) (domain.TicketList, error) {
	out := domain.TicketList{Items: []domain.TicketSummary{}}
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return out, err
	}
	defer func() { _ = tx.Rollback() }()
	c, err := authorizeTicketAccess(ctx, tx, a)
	if err != nil {
		return out, err
	}
	if f.Page <= 0 {
		f.Page = 1
	}
	if f.PageSize <= 0 {
		f.PageSize = 20
	}
	if f.PageSize > 100 || f.Page > 1000000 {
		return out, domain.ErrTicketInvalid
	}
	if f.Status != "" && !domain.ValidTicketStatus(f.Status) || f.Priority != "" && !domain.ValidTicketPriority(f.Priority) {
		return out, domain.ErrTicketInvalid
	}
	if !a.Admin && (f.Priority != "" || (f.Overdue != nil && *f.Overdue) || f.Queue != "" && f.Queue != "all") {
		return out, domain.ErrTicketForbidden
	}
	switch f.Queue {
	case "", "all", "pending", "mine", "unassigned", "waiting_user", "resolved", "closed":
	default:
		return out, domain.ErrTicketInvalid
	}
	args := ticketSummaryArgs(a, c)
	err = tx.QueryRowContext(ctx, ticketSummaryCTE+`SELECT count(*) FILTER(WHERE status='pending'),
	count(*) FILTER(WHERE $1 AND assignee_id IS NULL AND status<>'closed'),count(*) FILTER(WHERE $1 AND overdue),
	count(*) FILTER(WHERE status='waiting_user'),count(*) FILTER(WHERE $1 AND assignee_id=$2 AND status<>'closed'),
	count(*) FILTER(WHERE status='resolved'),count(*) FILTER(WHERE status='closed'),count(*) FROM summaries`, args...).Scan(
		&out.Counts.Pending, &out.Counts.Unassigned, &out.Counts.Overdue, &out.Counts.WaitingUser, &out.Counts.Mine, &out.Counts.Resolved, &out.Counts.Closed, &out.Counts.All)
	if err != nil {
		return out, err
	}
	filter := ` FROM summaries WHERE ($8='' OR strpos(lower(number),lower($8))>0 OR strpos(lower(subject),lower($8))>0
	OR ($1 AND strpos(lower(user_name),lower($8))>0)) AND ($9='' OR status=$9) AND ($10='' OR $10='all'
	OR ($10 IN ('pending','waiting_user','resolved','closed') AND status=$10)
	OR ($10='mine' AND assignee_id=$2 AND status<>'closed') OR ($10='unassigned' AND assignee_id IS NULL AND status<>'closed'))
	AND ($11='' OR priority=$11) AND ($12::bigint=0 OR category_id=$12)
	AND (NOT COALESCE($13::boolean,false) OR unread) AND (NOT COALESCE($14::boolean,false) OR overdue)`
	args = append(args, strings.TrimSpace(f.Search), f.Status, f.Queue, f.Priority, f.CategoryID, f.Unread, f.Overdue)
	if err = tx.QueryRowContext(ctx, ticketSummaryCTE+"SELECT count(*)"+filter, args...).Scan(&out.Total); err != nil {
		return out, err
	}
	order := " DESC"
	if f.Sort == "updated_at_asc" {
		order = " ASC"
	} else if f.Sort != "" && f.Sort != "updated_at_desc" {
		return out, domain.ErrTicketInvalid
	}
	rows, err := tx.QueryContext(ctx, ticketSummaryCTE+"SELECT "+ticketSummaryColumns+filter+" ORDER BY updated_at"+order+",id"+order+" LIMIT $15 OFFSET $16", append(args, f.PageSize, (f.Page-1)*f.PageSize)...)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		summary, _, err := scanTicketSummary(rows, a.Admin)
		if err != nil {
			_ = rows.Close()
			return out, err
		}
		out.Items = append(out.Items, summary)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func (r *ticketRepository) ticketDetail(ctx context.Context, q ticketQuery, a domain.TicketActor, id, before int64) (domain.TicketDetail, error) {
	detail := domain.TicketDetail{Messages: []domain.TicketMessage{}, References: []domain.TicketReference{}}
	c, err := ticketConfig(ctx, q)
	if err != nil {
		return detail, err
	}
	args := append(ticketSummaryArgs(a, c), id)
	detail.TicketSummary, detail.LastReadSequence, err = scanTicketSummary(q.QueryRowContext(ctx, ticketSummaryCTE+"SELECT "+ticketSummaryColumns+" FROM summaries WHERE id=$8", args...), a.Admin)
	if err != nil {
		return detail, err
	}
	var snapshot []byte
	if err = q.QueryRowContext(ctx, "SELECT reference_snapshot FROM support_tickets WHERE id=$1", id).Scan(&snapshot); err != nil {
		return detail, err
	}
	if err = json.Unmarshal(snapshot, &detail.References); err != nil {
		return detail, err
	}
	rows, err := q.QueryContext(ctx, `SELECT id,sequence,author_id,author_name,author_role,authored_by_viewer,body,visibility,created_at,edited_at FROM (
	SELECT id,CASE WHEN $2 THEN sequence ELSE public_sequence END AS sequence,author_id,author_name,author_role,actor_scope=$4 AS authored_by_viewer,body,visibility,created_at,edited_at FROM support_ticket_messages
	WHERE ticket_id=$1 AND ($2 OR visibility='public') AND ($3::bigint=0 OR CASE WHEN $2 THEN sequence ELSE public_sequence END<$3) ORDER BY sequence DESC LIMIT 51
	) page ORDER BY sequence`, id, a.Admin, before, ticketScope(a))
	if err != nil {
		return detail, err
	}
	for rows.Next() {
		m := domain.TicketMessage{Attachments: []domain.TicketAttachment{}}
		if err = rows.Scan(&m.ID, &m.Sequence, &m.Author.ID, &m.Author.Name, &m.AuthorRole, &m.AuthoredByViewer, &m.Body, &m.Visibility, &m.CreatedAt, &m.EditedAt); err != nil {
			_ = rows.Close()
			return detail, err
		}
		detail.Messages = append(detail.Messages, m)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return detail, err
	}
	if len(detail.Messages) > 50 {
		detail.HasOlderMessages = true
		detail.Messages = detail.Messages[1:]
	}
	if len(detail.Messages) > 0 {
		rows, err = q.QueryContext(ctx, `SELECT a.message_id,a.id,a.filename,a.size,a.mime_type FROM support_ticket_attachments a JOIN support_ticket_messages m ON m.id=a.message_id
		WHERE m.ticket_id=$1 AND ($2 OR m.visibility='public') AND (CASE WHEN $2 THEN m.sequence ELSE m.public_sequence END) BETWEEN $3 AND $4 ORDER BY a.id`, id, a.Admin, detail.Messages[0].Sequence, detail.Messages[len(detail.Messages)-1].Sequence)
		if err != nil {
			return detail, err
		}
		indices := map[int64]int{}
		for i, m := range detail.Messages {
			indices[m.ID] = i
		}
		for rows.Next() {
			var att domain.TicketAttachment
			var messageID int64
			if err = rows.Scan(&messageID, &att.ID, &att.Filename, &att.Size, &att.MIMEType); err != nil {
				_ = rows.Close()
				return detail, err
			}
			if i, ok := indices[messageID]; ok {
				detail.Messages[i].Attachments = append(detail.Messages[i].Attachments, att)
			}
		}
		err = rows.Err()
		_ = rows.Close()
		if err != nil {
			return detail, err
		}
	}
	if a.Admin {
		rows, err = q.QueryContext(ctx, "SELECT id,event_type,label,created_at,actor_id,actor_name,key_name FROM support_ticket_events WHERE ticket_id=$1 ORDER BY id DESC LIMIT 200", id)
		if err != nil {
			return detail, err
		}
		for rows.Next() {
			var e domain.TicketEvent
			var p domain.TicketPerson
			var keyName string
			if err = rows.Scan(&e.ID, &e.Type, &e.Label, &e.CreatedAt, &p.ID, &p.Name, &keyName); err != nil {
				_ = rows.Close()
				return detail, err
			}
			if keyName != "" {
				p.Name += " (" + keyName + ")"
			}
			e.Actor = &p
			detail.Events = append(detail.Events, e)
		}
		err = rows.Err()
		_ = rows.Close()
		if err != nil {
			return detail, err
		}
		for i := range detail.Events {
			event := &detail.Events[i]
			if event.Type != "assigned" {
				continue
			}
			var old, next int64
			if n, _ := fmt.Sscanf(event.Label, "%d → %d", &old, &next); n == 2 {
				event.Label, err = ticketAssignmentLabel(ctx, q, old, next)
				if err != nil {
					return detail, err
				}
			}
		}
	}
	return detail, nil
}
func (r *ticketRepository) Get(ctx context.Context, a domain.TicketActor, id, before int64) (domain.TicketDetail, error) {
	var empty domain.TicketDetail
	if before < 0 {
		return empty, domain.ErrTicketInvalid
	}
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return empty, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = authorizeTicketAccess(ctx, tx, a); err != nil {
		return empty, err
	}
	d, err := r.ticketDetail(ctx, tx, a, id, before)
	if err != nil {
		return d, err
	}
	return d, tx.Commit()
}
func (r *ticketRepository) MarkRead(ctx context.Context, a domain.TicketActor, id, sequence int64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = authorizeTicketAccess(ctx, tx, a); err != nil {
		return err
	}
	var found int64
	err = tx.QueryRowContext(ctx, "SELECT id FROM support_tickets WHERE id=$1 AND ($2 OR user_id=$3)", id, a.Admin, a.UserID).Scan(&found)
	if err != nil {
		return ticketLookupError(err)
	}
	if sequence == 0 {
		return tx.Commit()
	}
	if sequence < 0 {
		return domain.ErrTicketInvalid
	}
	var exists bool
	err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM support_ticket_messages WHERE ticket_id=$1 AND (CASE WHEN $3 THEN sequence ELSE public_sequence END)=$2 AND ($3 OR visibility='public'))", id, sequence, a.Admin).Scan(&exists)
	if err != nil {
		return err
	}
	if !exists {
		return domain.ErrTicketInvalid
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO support_ticket_reads(ticket_id,actor_scope,sequence,updated_at) VALUES($1,$2,$3,now())
	ON CONFLICT(ticket_id,actor_scope) DO UPDATE SET sequence=GREATEST(support_ticket_reads.sequence,EXCLUDED.sequence),updated_at=now()`, id, ticketScope(a), sequence)
	if err != nil {
		return err
	}
	return tx.Commit()
}
func (r *ticketRepository) UnreadCount(ctx context.Context, a domain.TicketActor) (int, error) {
	c, err := authorizeTicketAccess(ctx, r.db, a)
	if err != nil {
		return 0, err
	}
	var count int
	err = r.db.QueryRowContext(ctx, ticketSummaryCTE+"SELECT count(*) FROM summaries WHERE unread", ticketSummaryArgs(a, c)...).Scan(&count)
	return count, err
}
func (r *ticketRepository) Download(ctx context.Context, a domain.TicketActor, id, attachmentID int64) (domain.TicketAttachment, []byte, error) {
	var att domain.TicketAttachment
	var content []byte
	if _, err := authorizeTicketAccess(ctx, r.db, a); err != nil {
		return att, nil, err
	}
	err := r.db.QueryRowContext(ctx, `SELECT a.id,a.filename,a.size,a.mime_type,a.content FROM support_ticket_attachments a
	JOIN support_ticket_messages m ON m.id=a.message_id JOIN support_tickets t ON t.id=m.ticket_id
	WHERE t.id=$1 AND a.id=$2 AND ($3 OR (t.user_id=$4 AND m.visibility='public'))`, id, attachmentID, a.Admin, a.UserID).Scan(&att.ID, &att.Filename, &att.Size, &att.MIMEType, &content)
	return att, content, ticketLookupError(err)
}
func (r *ticketRepository) Stats(ctx context.Context, a domain.TicketActor, days int) (domain.TicketStats, error) {
	var s domain.TicketStats
	if err := authorizeTicketAdmin(ctx, r.db, a); err != nil {
		return s, err
	}
	if days < 1 || days > 365 {
		return s, domain.ErrTicketInvalid
	}
	err := r.db.QueryRowContext(ctx, `SELECT count(*),avg(extract(epoch FROM first_response_at-created_at)),avg(extract(epoch FROM first_resolved_at-created_at)),
	avg(extract(epoch FROM closed_at-created_at)) FILTER (WHERE t.status='closed'),
	COALESCE(count(*) FILTER(WHERE EXISTS(SELECT 1 FROM support_ticket_events e WHERE e.ticket_id=t.id AND e.event_type='reopened'))::float8/NULLIF(count(*),0),0)
	FROM support_tickets t WHERE created_at>=now()-make_interval(days=>$1)`, days).Scan(&s.Total, &s.FirstResponseSeconds, &s.ResolutionSeconds, &s.FinalCloseSeconds, &s.ReopenRate)
	return s, err
}
