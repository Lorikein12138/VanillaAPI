package repository

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/domain"
)

const ticketCategoryColumns = "id,name,description,enabled,sort_order,default_priority,default_assignee_id"

type ticketScanner interface{ Scan(...any) error }

func scanTicketCategory(row ticketScanner) (domain.TicketCategory, error) {
	var c domain.TicketCategory
	err := row.Scan(&c.ID, &c.Name, &c.Description, &c.Enabled, &c.SortOrder, &c.DefaultPriority, &c.DefaultAssigneeID)
	return c, ticketLookupError(err)
}
func (r *ticketRepository) Categories(ctx context.Context, a domain.TicketActor) ([]domain.TicketCategory, error) {
	if _, err := authorizeTicketAccess(ctx, r.db, a); err != nil {
		return nil, err
	}
	rows, err := r.db.QueryContext(ctx, "SELECT "+ticketCategoryColumns+" FROM support_ticket_categories WHERE $1 OR enabled ORDER BY sort_order,id", a.Admin)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []domain.TicketCategory{}
	for rows.Next() {
		c, err := scanTicketCategory(rows)
		if err != nil {
			return nil, err
		}
		if !a.Admin {
			c.DefaultAssigneeID = nil
			c.DefaultPriority = ""
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
func (r *ticketRepository) SaveCategory(ctx context.Context, a domain.TicketActor, c domain.TicketCategory) (domain.TicketCategory, error) {
	if err := authorizeTicketAdmin(ctx, r.db, a); err != nil {
		return c, err
	}
	c.Name = strings.TrimSpace(c.Name)
	if !validTicketText(c.Name, 200) || len([]rune(c.Description)) > 2000 || strings.ContainsRune(c.Description, 0) || !domain.ValidTicketPriority(c.DefaultPriority) || c.ID < 0 {
		return c, domain.ErrTicketInvalid
	}
	if c.DefaultAssigneeID != nil {
		if _, err := ticketPerson(ctx, r.db, *c.DefaultAssigneeID, true, true); err != nil {
			return c, err
		}
	}
	args := []any{c.Name, c.Description, c.Enabled, c.SortOrder, c.DefaultPriority, c.DefaultAssigneeID}
	if c.ID == 0 {
		return scanTicketCategory(r.db.QueryRowContext(ctx, `INSERT INTO support_ticket_categories(name,description,enabled,sort_order,default_priority,default_assignee_id)
		VALUES($1,$2,$3,$4,$5,$6) RETURNING `+ticketCategoryColumns, args...))
	}
	return scanTicketCategory(r.db.QueryRowContext(ctx, `UPDATE support_ticket_categories SET name=$1,description=$2,enabled=$3,sort_order=$4,default_priority=$5,default_assignee_id=$6 WHERE id=$7 RETURNING `+ticketCategoryColumns, append(args, c.ID)...))
}

const ticketTemplateColumns = "id,name,body,category_id,enabled,sort_order"

func scanTicketTemplate(row ticketScanner) (domain.TicketTemplate, error) {
	var t domain.TicketTemplate
	err := row.Scan(&t.ID, &t.Name, &t.Body, &t.CategoryID, &t.Enabled, &t.SortOrder)
	return t, ticketLookupError(err)
}
func (r *ticketRepository) Templates(ctx context.Context, a domain.TicketActor) ([]domain.TicketTemplate, error) {
	if err := authorizeTicketAdmin(ctx, r.db, a); err != nil {
		return nil, err
	}
	rows, err := r.db.QueryContext(ctx, "SELECT "+ticketTemplateColumns+" FROM support_ticket_reply_templates ORDER BY sort_order,id")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []domain.TicketTemplate{}
	for rows.Next() {
		t, err := scanTicketTemplate(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
func (r *ticketRepository) SaveTemplate(ctx context.Context, a domain.TicketActor, t domain.TicketTemplate) (domain.TicketTemplate, error) {
	if err := authorizeTicketAdmin(ctx, r.db, a); err != nil {
		return t, err
	}
	if !validTicketText(t.Name, 200) || !validTicketText(t.Body, 20000) || t.ID < 0 {
		return t, domain.ErrTicketInvalid
	}
	if t.CategoryID != nil {
		var exists bool
		if err := r.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM support_ticket_categories WHERE id=$1)", *t.CategoryID).Scan(&exists); err != nil {
			return t, err
		}
		if !exists {
			return t, domain.ErrTicketNotFound
		}
	}
	args := []any{strings.TrimSpace(t.Name), t.Body, t.CategoryID, t.Enabled, t.SortOrder}
	if t.ID == 0 {
		return scanTicketTemplate(r.db.QueryRowContext(ctx, `INSERT INTO support_ticket_reply_templates(name,body,category_id,enabled,sort_order) VALUES($1,$2,$3,$4,$5) RETURNING `+ticketTemplateColumns, args...))
	}
	return scanTicketTemplate(r.db.QueryRowContext(ctx, `UPDATE support_ticket_reply_templates SET name=$1,body=$2,category_id=$3,enabled=$4,sort_order=$5 WHERE id=$6 RETURNING `+ticketTemplateColumns, append(args, t.ID)...))
}
func (r *ticketRepository) People(ctx context.Context, a domain.TicketActor, admins bool, search string) ([]domain.TicketPerson, error) {
	if err := authorizeTicketAdmin(ctx, r.db, a); err != nil {
		return nil, err
	}
	rows, err := r.db.QueryContext(ctx, `SELECT id,COALESCE(NULLIF(username,''),email),email FROM users WHERE deleted_at IS NULL AND status='active'
	AND (NOT $1 OR role='admin') AND ($2='' OR strpos(lower(email),lower($2))>0 OR strpos(lower(username),lower($2))>0 OR id::text=$2)
	ORDER BY id LIMIT 50`, admins, strings.TrimSpace(search))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []domain.TicketPerson{}
	for rows.Next() {
		var p domain.TicketPerson
		if err := rows.Scan(&p.ID, &p.Name, &p.Email); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// All snapshots use explicitly selected public business fields. Secrets and upstream account metadata are excluded.
func queryTicketReferences(ctx context.Context, q ticketQuery, userID int64, typ, search string, id *int64) ([]domain.TicketReference, error) {
	var selectSQL string
	switch typ {
	case "usage":
		selectSQL = `SELECT id,COALESCE(NULLIF(requested_model,''),model)||' · '||request_id AS label, created_at::text AS summary FROM usage_logs WHERE user_id=$1`
	case "order":
		selectSQL = `SELECT id,COALESCE(NULLIF(out_trade_no,''),id::text) AS label, status||' · '||amount::text||' / '||pay_amount::text AS summary FROM payment_orders WHERE user_id=$1`
	case "api_key":
		selectSQL = `SELECT id,name AS label,status AS summary FROM api_keys WHERE user_id=$1 AND deleted_at IS NULL`
	case "ticket":
		selectSQL = `SELECT id,number||' · '||subject AS label,status AS summary FROM support_tickets WHERE user_id=$1`
	case "group":
		selectSQL = `SELECT g.id,g.name AS label,g.platform AS summary FROM groups g JOIN users u ON u.id=$1 WHERE g.deleted_at IS NULL AND g.status='active'
		AND ((g.subscription_type='subscription' AND EXISTS (SELECT 1 FROM user_subscriptions s WHERE s.user_id=u.id AND s.group_id=g.id AND s.status='active' AND s.deleted_at IS NULL AND s.expires_at>now()))
		OR (g.subscription_type<>'subscription' AND ((NOT g.is_exclusive AND NOT u.restrict_public_groups) OR EXISTS (SELECT 1 FROM user_allowed_groups a WHERE a.user_id=u.id AND a.group_id=g.id))))`
	default:
		return nil, domain.ErrTicketInvalid
	}
	rows, err := q.QueryContext(ctx, `SELECT id,label,summary FROM (`+selectSQL+`) x WHERE ($2::bigint IS NULL OR id=$2)
	AND ($3='' OR id::text=$3 OR strpos(lower(label),lower($3))>0) ORDER BY (id::text=$3) DESC,id DESC LIMIT 50`, userID, id, strings.TrimSpace(search))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []domain.TicketReference{}
	for rows.Next() {
		var ref domain.TicketReference
		var id int64
		if err := rows.Scan(&id, &ref.Label, &ref.Summary); err != nil {
			return nil, err
		}
		ref.ID = strconv.FormatInt(id, 10)
		ref.Type = typ
		out = append(out, ref)
	}
	return out, rows.Err()
}
func (r *ticketRepository) References(ctx context.Context, a domain.TicketActor, userID int64, typ, search string) ([]domain.TicketReference, error) {
	if _, err := authorizeTicketAccess(ctx, r.db, a); err != nil {
		return nil, err
	}
	if !a.Admin && userID != 0 && userID != a.UserID {
		return nil, domain.ErrTicketForbidden
	}
	if userID == 0 {
		userID = a.UserID
	}
	if _, err := ticketPerson(ctx, r.db, userID, false, true); err != nil {
		return nil, err
	}
	return queryTicketReferences(ctx, r.db, userID, typ, search, nil)
}
func ticketSnapshots(ctx context.Context, q ticketQuery, userID int64, input []domain.TicketReferenceInput) ([]domain.TicketReference, error) {
	if len(input) > 10 {
		return nil, domain.ErrTicketLimit
	}
	snapshots := []domain.TicketReference{}
	seen := make(map[string]bool)
	for _, ref := range input {
		id, err := strconv.ParseInt(ref.ID, 10, 64)
		if err != nil || id <= 0 {
			return nil, domain.ErrTicketInvalid
		}
		key := fmt.Sprintf("%s:%d", ref.Type, id)
		if seen[key] {
			continue
		}
		seen[key] = true
		rows, err := queryTicketReferences(ctx, q, userID, ref.Type, "", &id)
		if err != nil {
			return nil, err
		}
		if len(rows) != 1 {
			return nil, domain.ErrTicketNotFound
		}
		snapshots = append(snapshots, rows[0])
	}
	return snapshots, nil
}

var _ ticketScanner = (*sql.Row)(nil)
