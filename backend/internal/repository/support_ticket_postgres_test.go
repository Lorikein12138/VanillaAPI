//go:build unit && postgres

package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	entschema "entgo.io/ent/dialect/sql/schema"
	dbmigrate "github.com/Wei-Shaw/sub2api/ent/migrate"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

var ticketOwner = domain.TicketActor{UserID: 1}
var ticketOther = domain.TicketActor{UserID: 2}
var ticketAdmin = domain.TicketActor{UserID: 3, Admin: true}
var ticketAdmin2 = domain.TicketActor{UserID: 4, Admin: true}

func setupTicketPostgres(t *testing.T) (*sql.DB, service.TicketRepository) {
	t.Helper()
	dsn := os.Getenv("SCOPED_ADMIN_TEST_DSN")
	if dsn == "" {
		t.Skip("set SCOPED_ADMIN_TEST_DSN to an isolated PostgreSQL fixture")
	}
	base, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	schema := fmt.Sprintf("support_ticket_test_%d", time.Now().UnixNano())
	_, err = base.Exec("CREATE SCHEMA " + pq.QuoteIdentifier(schema))
	require.NoError(t, err)
	db, err := sql.Open("postgres", dsn+" search_path="+schema)
	require.NoError(t, err)
	db.SetMaxOpenConns(8)
	t.Cleanup(func() {
		require.NoError(t, db.Close())
		_, err := base.Exec("DROP SCHEMA " + pq.QuoteIdentifier(schema) + " CASCADE")
		require.NoError(t, err)
		require.NoError(t, base.Close())
	})
	_, err = db.Exec(`
	CREATE TABLE users(id bigint PRIMARY KEY,username text NOT NULL,email text NOT NULL,status text NOT NULL DEFAULT 'active',role text NOT NULL DEFAULT 'user',deleted_at timestamptz,restrict_public_groups boolean NOT NULL DEFAULT false);
	INSERT INTO users(id,username,email,role) VALUES (1,'One','one@example.invalid','user'),(2,'Two','two@example.invalid','user'),(3,'Admin','admin@example.invalid','admin'),(4,'Other admin','admin2@example.invalid','admin');
	CREATE TABLE settings(key text PRIMARY KEY,value text NOT NULL,updated_at timestamptz NOT NULL DEFAULT now());
	CREATE TABLE payment_orders(id bigint PRIMARY KEY,user_id bigint NOT NULL,out_trade_no text NOT NULL,status text NOT NULL,amount numeric NOT NULL,pay_amount numeric NOT NULL);
	INSERT INTO payment_orders VALUES (1,1,'owner-order','COMPLETED',5,5),(2,2,'other-order','PAID',10,10);
	CREATE TABLE usage_logs(id bigint PRIMARY KEY,user_id bigint NOT NULL,requested_model text,model text NOT NULL,request_id text NOT NULL,created_at timestamptz NOT NULL DEFAULT now());
	INSERT INTO usage_logs(id,user_id,model,request_id) VALUES(1,1,'model-a','owner-request'),(2,2,'model-b','other-request');
	CREATE TABLE api_keys(id bigint PRIMARY KEY,user_id bigint NOT NULL,name text NOT NULL,status text NOT NULL,key text NOT NULL,deleted_at timestamptz);
	INSERT INTO api_keys VALUES(1,1,'owner key','active','sk-private-secret',NULL),(2,2,'other key','active','sk-other-secret',NULL);
	CREATE TABLE groups(id bigint PRIMARY KEY,name text NOT NULL,platform text NOT NULL,status text NOT NULL,is_exclusive boolean NOT NULL,subscription_type text NOT NULL,deleted_at timestamptz);
	INSERT INTO groups VALUES(1,'public','openai','active',false,'standard',NULL),(2,'exclusive','openai','active',true,'standard',NULL),(3,'subscription','openai','active',false,'subscription',NULL);
	CREATE TABLE user_allowed_groups(user_id bigint,group_id bigint);
	CREATE TABLE user_subscriptions(user_id bigint,group_id bigint,status text,deleted_at timestamptz,expires_at timestamptz);
	`)
	require.NoError(t, err)
	migration, err := os.ReadFile(filepath.Join("..", "..", "migrations", "265_support_tickets.sql"))
	require.NoError(t, err)
	for range 2 {
		_, err = db.Exec(string(migration))
		require.NoError(t, err)
	}
	editMigration, err := os.ReadFile(filepath.Join("..", "..", "migrations", "270_support_ticket_message_edits.sql"))
	require.NoError(t, err)
	for range 2 {
		_, err = db.Exec(string(editMigration))
		require.NoError(t, err)
	}
	var count int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM support_ticket_categories").Scan(&count))
	require.Equal(t, 6, count)
	repo := NewTicketRepository(db)
	config := domain.DefaultTicketConfig()
	config.Enabled = true
	config.EmailEvents["replied"] = true
	config.EmailEvents["resolved"] = true
	config.EmailEvents["closed"] = true
	_, err = repo.SaveConfig(t.Context(), ticketAdmin, config)
	require.NoError(t, err)
	return db, repo
}

func createTestTicket(t *testing.T, repo service.TicketRepository) domain.TicketDetail {
	t.Helper()
	d, err := repo.Create(t.Context(), ticketOwner, domain.TicketCreate{CategoryID: 1, Subject: "Test ticket", Body: "first"})
	require.NoError(t, err)
	require.Regexp(t, `^TK-[0-9]{8}-[0-9]{4,}$`, d.Number)
	return d
}
func TestPostgresTicketIsolationAndReadSequences(t *testing.T) {
	_, repo := setupTicketPostgres(t)
	ctx := t.Context()
	d := createTestTicket(t, repo)
	_, err := repo.Get(ctx, ticketOther, d.ID, 0)
	require.ErrorIs(t, err, domain.ErrTicketNotFound)
	private, err := repo.Reply(ctx, ticketAdmin, d.ID, domain.TicketReply{Version: d.Version, Body: "private note", Visibility: "internal", Files: []domain.TicketFile{{Filename: "private.txt", Content: []byte("private")}}})
	require.NoError(t, err)
	require.Equal(t, "pending", private.Status)
	privateAttachment := private.Messages[1].Attachments[0].ID
	owner, err := repo.Get(ctx, ticketOwner, d.ID, 0)
	require.NoError(t, err)
	require.Len(t, owner.Messages, 1)
	require.Empty(t, owner.Events)
	require.Equal(t, "normal", owner.Priority)
	require.Nil(t, owner.Assignee)
	require.False(t, owner.Unread)
	require.Equal(t, d.UpdatedAt, owner.UpdatedAt)
	require.Equal(t, d.Version, owner.Version, "private notes must not advance the user-visible revision")
	_, _, err = repo.Download(ctx, ticketOwner, d.ID, privateAttachment)
	require.ErrorIs(t, err, domain.ErrTicketNotFound)
	require.Error(t, repo.MarkRead(ctx, ticketOwner, d.ID, private.Messages[1].Sequence))
	public, err := repo.Reply(ctx, ticketAdmin, d.ID, domain.TicketReply{Version: private.Version, Body: "visible response", Visibility: "public", Status: "waiting_user", Files: []domain.TicketFile{{Filename: "public.txt", Content: []byte("public")}}})
	require.NoError(t, err)
	require.Equal(t, "waiting_user", public.Status)
	owner, err = repo.Get(ctx, ticketOwner, d.ID, 0)
	require.NoError(t, err)
	require.Len(t, owner.Messages, 2)
	require.Equal(t, int64(1), owner.Messages[0].Sequence)
	require.Equal(t, int64(2), owner.Messages[1].Sequence, "private notes must not leave gaps in the public stream")
	history, err := repo.Get(ctx, ticketOwner, d.ID, owner.Messages[1].Sequence)
	require.NoError(t, err)
	require.Len(t, history.Messages, 1)
	require.Equal(t, int64(1), history.Messages[0].Sequence)
	require.True(t, owner.Unread)
	_, bytes, err := repo.Download(ctx, ticketOwner, d.ID, public.Messages[2].Attachments[0].ID)
	require.NoError(t, err)
	require.Equal(t, []byte("public"), bytes)
	require.NoError(t, repo.MarkRead(ctx, ticketOwner, d.ID, owner.Messages[0].Sequence))
	count, err := repo.UnreadCount(ctx, ticketOwner)
	require.NoError(t, err)
	require.Equal(t, 1, count)
	require.NoError(t, repo.MarkRead(ctx, ticketOwner, d.ID, owner.Messages[1].Sequence))
	count, err = repo.UnreadCount(ctx, ticketOwner)
	require.NoError(t, err)
	require.Zero(t, count)
	require.NoError(t, repo.MarkRead(ctx, ticketOwner, d.ID, owner.Messages[0].Sequence))
	got, err := repo.Get(ctx, ticketOwner, d.ID, 0)
	require.NoError(t, err)
	require.Equal(t, owner.Messages[1].Sequence, got.LastReadSequence)
	require.NoError(t, repo.MarkRead(ctx, ticketAdmin, d.ID, public.Messages[2].Sequence))
	got, err = repo.Get(ctx, ticketAdmin2, d.ID, 0)
	require.NoError(t, err)
	require.True(t, got.Unread)
	require.Zero(t, got.LastReadSequence)
	key := ticketAdmin
	key.KeyID = "distinct"
	key.KeyName = "automation"
	got, err = repo.Get(ctx, key, d.ID, 0)
	require.NoError(t, err)
	require.Zero(t, got.LastReadSequence)
	list, err := repo.List(ctx, ticketOther, domain.TicketFilters{Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.Zero(t, list.Total)
	require.Zero(t, list.Counts.All)
	list, err = repo.List(ctx, ticketAdmin, domain.TicketFilters{Page: 1, PageSize: 20, Queue: "waiting_user"})
	require.NoError(t, err)
	require.Equal(t, 1, list.Total)
	falseValue := false
	list, err = repo.List(ctx, ticketAdmin2, domain.TicketFilters{Page: 1, PageSize: 20, Unread: &falseValue, Overdue: &falseValue})
	require.NoError(t, err)
	require.Equal(t, 1, list.Total, "unchecked filters show all tickets")
	stats, err := repo.Stats(ctx, ticketAdmin, 30)
	require.NoError(t, err)
	require.Equal(t, 1, stats.Total)
	require.NotNil(t, stats.FirstResponseSeconds)
}

func TestPostgresTicketConcurrentReplayAndCapacity(t *testing.T) {
	db, repo := setupTicketPostgres(t)
	ctx := t.Context()
	input := domain.TicketCreate{CategoryID: 1, Subject: "retry", Body: "first", RequestID: "create-retry"}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	ids := make(chan int64, 2)
	for range 2 {
		wg.Go(func() { d, e := repo.Create(ctx, ticketOwner, input); ids <- d.ID; errs <- e })
	}
	wg.Wait()
	for range 2 {
		require.NoError(t, <-errs)
	}
	id := <-ids
	require.Equal(t, id, <-ids)
	d, err := repo.Get(ctx, ticketOwner, id, 0)
	require.NoError(t, err)
	input.Body = "changed"
	_, err = repo.Create(ctx, ticketOwner, input)
	require.ErrorIs(t, err, domain.ErrTicketConflict)
	reply := domain.TicketReply{Body: "retry reply", Visibility: "public", Version: d.Version, RequestID: "reply-retry"}
	for range 2 {
		wg.Go(func() { _, e := repo.Reply(ctx, ticketOwner, id, reply); errs <- e })
	}
	wg.Wait()
	for range 2 {
		require.NoError(t, <-errs)
	}
	d, err = repo.Get(ctx, ticketOwner, id, 0)
	require.NoError(t, err)
	require.Len(t, d.Messages, 2)
	reply.Version = d.Version
	_, err = repo.Reply(ctx, ticketOwner, id, reply)
	require.NoError(t, err)
	reply.Body = "different"
	_, err = repo.Reply(ctx, ticketOwner, id, reply)
	require.ErrorIs(t, err, domain.ErrTicketConflict)
	config, err := repo.Config(ctx)
	require.NoError(t, err)
	config.MaxAttachmentMiB = 1
	config.MaxTicketAttachmentMiB = 1
	config.MaxUserAttachmentMiB = 1
	_, err = repo.SaveConfig(ctx, ticketAdmin, config)
	require.NoError(t, err)
	d2 := createTestTicket(t, repo)
	file := domain.TicketFile{Filename: "log.txt", Content: []byte(string(makeSpaceBytes(600 * 1024)))}
	for _, ticket := range []domain.TicketDetail{d, d2} {
		wg.Go(func() {
			_, e := repo.Reply(ctx, ticketOwner, ticket.ID, domain.TicketReply{Body: "attachment", Visibility: "public", Version: ticket.Version, Files: []domain.TicketFile{file}})
			errs <- e
		})
	}
	wg.Wait()
	e1, e2 := <-errs, <-errs
	require.True(t, (e1 == nil && e2 == domain.ErrTicketLimit) || (e2 == nil && e1 == domain.ErrTicketLimit), "errors %v %v", e1, e2)
	var count int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM support_ticket_attachments").Scan(&count))
	require.Equal(t, 1, count)
}
func makeSpaceBytes(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = 'a'
	}
	return b
}

func TestPostgresTicketReferencesAndAutoClose(t *testing.T) {
	db, repo := setupTicketPostgres(t)
	ctx := t.Context()
	in := domain.TicketCreate{CategoryID: 1, Subject: "references", Body: "message", References: []domain.TicketReferenceInput{{Type: "order", ID: "2"}}}
	_, err := repo.Create(ctx, ticketOwner, in)
	require.ErrorIs(t, err, domain.ErrTicketNotFound)
	in.References = []domain.TicketReferenceInput{{Type: "group", ID: "2"}}
	_, err = repo.Create(ctx, ticketOwner, in)
	require.ErrorIs(t, err, domain.ErrTicketNotFound)
	in.References = []domain.TicketReferenceInput{{Type: "group", ID: "3"}}
	_, err = repo.Create(ctx, ticketOwner, in)
	require.ErrorIs(t, err, domain.ErrTicketNotFound)
	in.References = []domain.TicketReferenceInput{{Type: "usage", ID: "1"}, {Type: "order", ID: "1"}, {Type: "api_key", ID: "1"}, {Type: "group", ID: "1"}}
	d, err := repo.Create(ctx, ticketOwner, in)
	require.NoError(t, err)
	require.Len(t, d.References, 4)
	require.Equal(t, "owner key", d.References[2].Label)
	d, err = repo.Reply(ctx, ticketAdmin, d.ID, domain.TicketReply{Version: d.Version, Body: "resolved", Visibility: "public", Status: "resolved"})
	require.NoError(t, err)
	_, err = db.Exec("UPDATE support_tickets SET resolved_at=now()-interval '10 days' WHERE id=$1", d.ID)
	require.NoError(t, err)
	var wg sync.WaitGroup
	counts := make(chan int, 2)
	errs := make(chan error, 2)
	for range 2 {
		wg.Go(func() { n, e := repo.AutoClose(context.Background(), 10); counts <- n; errs <- e })
	}
	wg.Wait()
	for range 2 {
		require.NoError(t, <-errs)
	}
	require.Equal(t, 1, (<-counts)+(<-counts))
	d, err = repo.Get(ctx, ticketOwner, d.ID, 0)
	require.NoError(t, err)
	require.Equal(t, "closed", d.Status)
	require.True(t, d.Unread)
	_, err = repo.Reply(ctx, ticketOwner, d.ID, domain.TicketReply{Version: d.Version, Body: "retry", Visibility: "public"})
	require.Error(t, err)
	jobs, err := repo.ClaimNotifications(ctx, 10)
	require.NoError(t, err)
	require.Len(t, jobs, 3)
	again, err := repo.ClaimNotifications(ctx, 10)
	require.NoError(t, err)
	require.Empty(t, again)
	require.NoError(t, repo.CompleteNotification(ctx, jobs[0], false))
	require.ErrorIs(t, repo.CompleteNotification(ctx, jobs[0], true), domain.ErrTicketConflict)
}

func TestPostgresTicketWaitSideAndInvalidAssignee(t *testing.T) {
	db, repo := setupTicketPostgres(t)
	ctx := t.Context()
	config, err := repo.Config(ctx)
	require.NoError(t, err)
	config.EmailEvents["created"] = true
	config.EmailEvents["assigned"] = true
	config.EmailEvents["overdue"] = true
	_, err = repo.SaveConfig(ctx, ticketAdmin, config)
	require.NoError(t, err)
	assignee := ticketAdmin2.UserID
	_, err = db.Exec("UPDATE support_ticket_categories SET default_assignee_id=$1 WHERE id=1", assignee)
	require.NoError(t, err)
	d := createTestTicket(t, repo)
	_, err = db.Exec("UPDATE support_tickets SET created_at=now()-interval '2 days',waiting_since=now()-interval '1 day' WHERE id=$1", d.ID)
	require.NoError(t, err)
	d, err = repo.Get(ctx, ticketAdmin, d.ID, 0)
	require.NoError(t, err)
	start := d.WaitingSince
	require.NotNil(t, start)
	_, err = db.Exec("UPDATE users SET role='user' WHERE id=$1", assignee)
	require.NoError(t, err)
	d, err = repo.Get(ctx, ticketAdmin, d.ID, 0)
	require.NoError(t, err)
	require.Nil(t, *d.Assignee)
	user, err := repo.Get(ctx, ticketOwner, d.ID, 0)
	require.NoError(t, err)
	_, err = repo.Reply(ctx, ticketOwner, d.ID, domain.TicketReply{Body: "follow-up", Visibility: "public", Version: user.Version})
	require.NoError(t, err)
	d, err = repo.Get(ctx, ticketAdmin, d.ID, 0)
	require.NoError(t, err)
	require.Equal(t, *start, *d.WaitingSince)
	var count int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM support_ticket_notification_jobs WHERE recipient_id=$1 AND notification_type='replied'", assignee).Scan(&count))
	require.Zero(t, count)
	enqueued, err := repo.EnqueueOverdue(ctx, 10)
	require.NoError(t, err)
	require.Zero(t, enqueued)
	_, err = db.Exec("UPDATE users SET role='admin',status='disabled' WHERE id=$1", assignee)
	require.NoError(t, err)
	enqueued, err = repo.EnqueueOverdue(ctx, 10)
	require.NoError(t, err)
	require.Zero(t, enqueued)
	assigned := ticketAdmin.UserID
	d, err = repo.Update(ctx, ticketAdmin, d.ID, domain.TicketUpdate{Version: d.Version, AssigneeSet: true, AssigneeID: &assigned})
	require.NoError(t, err)
	enqueued, err = repo.EnqueueOverdue(ctx, 10)
	require.NoError(t, err)
	require.Equal(t, 1, enqueued)
	d, err = repo.Reply(ctx, ticketAdmin, d.ID, domain.TicketReply{Body: "waiting", Visibility: "public", Version: d.Version, Status: "waiting_user"})
	require.NoError(t, err)
	require.True(t, d.WaitingSince.After(*start))
	waiting := *d.WaitingSince
	d, err = repo.Reply(ctx, ticketAdmin, d.ID, domain.TicketReply{Body: "internal", Visibility: "internal", Version: d.Version})
	require.NoError(t, err)
	require.Equal(t, waiting, *d.WaitingSince)
	d, err = repo.Update(ctx, ticketAdmin, d.ID, domain.TicketUpdate{Version: d.Version, Status: "resolved"})
	require.NoError(t, err)
	require.Nil(t, d.WaitingSince)
	d, err = repo.Update(ctx, ticketAdmin, d.ID, domain.TicketUpdate{Version: d.Version, Status: "closed", Reason: "done"})
	require.NoError(t, err)
	require.Nil(t, d.WaitingSince)
}

func waitForTicketLock(t *testing.T, db *sql.DB, queryPrefix string, count int) {
	t.Helper()
	require.Eventually(t, func() bool {
		var waiting int
		err := db.QueryRow("SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND state='active' AND wait_event_type='Lock' AND strpos(query,$1)=1", queryPrefix).Scan(&waiting)
		return err == nil && waiting >= count
	}, 5*time.Second, 10*time.Millisecond)
}

type ticketCallResult struct {
	detail domain.TicketDetail
	err    error
}

func TestPostgresTicketReplayWaitsForConsistentSnapshot(t *testing.T) {
	db, repo := setupTicketPostgres(t)
	ctx := t.Context()
	in := domain.TicketCreate{CategoryID: 1, Subject: "replay snapshot", Body: "first", RequestID: "initial"}
	d, err := repo.Create(ctx, ticketOwner, in)
	require.NoError(t, err)
	barrier, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = barrier.Rollback() })
	require.NoError(t, ticketLockUser(ctx, barrier, ticketOwner.UserID))
	results := make(chan ticketCallResult, 2)
	go func() {
		d, e := repo.Reply(ctx, ticketAdmin, d.ID, domain.TicketReply{Version: d.Version, Body: "response", Visibility: "public", RequestID: "reply"})
		results <- ticketCallResult{d, e}
	}()
	waitForTicketLock(t, db, "SELECT id FROM users WHERE id=$1 FOR UPDATE", 1)
	go func() { d, e := repo.Create(ctx, ticketOwner, in); results <- ticketCallResult{d, e} }()
	waitForTicketLock(t, db, "SELECT id FROM users WHERE id=$1 FOR UPDATE", 2)
	require.NoError(t, barrier.Commit())
	for range 2 {
		result := <-results
		require.NoError(t, result.err)
		require.Equal(t, int64(2), result.detail.Version)
		require.Len(t, result.detail.Messages, 2)
		require.Equal(t, "in_progress", result.detail.Status)
	}
}

func TestPostgresTicketCompetingAdminVersions(t *testing.T) {
	_, repo := setupTicketPostgres(t)
	ctx := t.Context()
	d := createTestTicket(t, repo)
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, actor := range []domain.TicketActor{ticketAdmin, ticketAdmin2} {
		go func() {
			<-start
			_, err := repo.Reply(ctx, actor, d.ID, domain.TicketReply{Version: d.Version, Body: "response", Visibility: "public", RequestID: fmt.Sprint(actor.UserID)})
			results <- err
		}()
	}
	close(start)
	first, second := <-results, <-results
	require.True(t, (first == nil && second == domain.ErrTicketConflict) || (second == nil && first == domain.ErrTicketConflict), "errors: %v / %v", first, second)
	got, err := repo.Get(ctx, ticketAdmin, d.ID, 0)
	require.NoError(t, err)
	require.Len(t, got.Messages, 2)
}

func TestPostgresTicketAutoCloseRechecksAfterUserReply(t *testing.T) {
	db, repo := setupTicketPostgres(t)
	ctx := t.Context()
	d := createTestTicket(t, repo)
	d, err := repo.Reply(ctx, ticketAdmin, d.ID, domain.TicketReply{Version: d.Version, Body: "resolved", Visibility: "public", Status: "resolved"})
	require.NoError(t, err)
	_, err = db.Exec("UPDATE support_tickets SET resolved_at=now()-interval '10 days' WHERE id=$1", d.ID)
	require.NoError(t, err)
	user, err := repo.Get(ctx, ticketOwner, d.ID, 0)
	require.NoError(t, err)
	barrier, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = barrier.Rollback() })
	require.NoError(t, ticketLockUser(ctx, barrier, ticketOwner.UserID))
	replied := make(chan error, 1)
	go func() {
		_, e := repo.Reply(ctx, ticketOwner, d.ID, domain.TicketReply{Version: user.Version, Body: "not resolved", Visibility: "public"})
		replied <- e
	}()
	waitForTicketLock(t, db, "SELECT id FROM users WHERE id=$1 FOR UPDATE", 1)
	counts := make(chan int, 1)
	closeErr := make(chan error, 1)
	go func() { count, e := repo.AutoClose(ctx, 10); counts <- count; closeErr <- e }()
	waitForTicketLock(t, db, "SELECT id FROM users WHERE id=$1 FOR UPDATE", 2)
	require.NoError(t, barrier.Commit())
	require.NoError(t, <-replied)
	require.NoError(t, <-closeErr)
	require.Zero(t, <-counts)
	owner, err := repo.Get(ctx, ticketOwner, d.ID, 0)
	require.NoError(t, err)
	require.Equal(t, "pending", owner.Status)
	require.Len(t, owner.Messages, 3)
}

func TestPostgresTicketReadDoesNotSkipConcurrentReply(t *testing.T) {
	db, repo := setupTicketPostgres(t)
	ctx := t.Context()
	d := createTestTicket(t, repo)
	d, err := repo.Reply(ctx, ticketAdmin, d.ID, domain.TicketReply{Version: d.Version, Body: "first response", Visibility: "public"})
	require.NoError(t, err)
	owner, err := repo.Get(ctx, ticketOwner, d.ID, 0)
	require.NoError(t, err)
	require.NoError(t, repo.MarkRead(ctx, ticketOwner, d.ID, 1))
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback() })
	var lockedID int64
	require.NoError(t, tx.QueryRow("SELECT id FROM support_ticket_reads WHERE ticket_id=$1 AND actor_scope='user:1' FOR UPDATE", d.ID).Scan(&lockedID))
	readErr := make(chan error, 1)
	go func() {
		readErr <- repo.MarkRead(ctx, ticketOwner, d.ID, owner.Messages[len(owner.Messages)-1].Sequence)
	}()
	waitForTicketLock(t, db, "INSERT INTO support_ticket_reads", 1)
	_, err = repo.Reply(ctx, ticketAdmin, d.ID, domain.TicketReply{Version: d.Version, Body: "second response", Visibility: "public"})
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	require.NoError(t, <-readErr)
	owner, err = repo.Get(ctx, ticketOwner, d.ID, 0)
	require.NoError(t, err)
	require.Equal(t, int64(2), owner.LastReadSequence)
	require.True(t, owner.Unread)
	require.Equal(t, int64(3), owner.Messages[2].Sequence)
}

func TestPostgresTicketNotificationLeaseRecovery(t *testing.T) {
	db, repo := setupTicketPostgres(t)
	ctx := t.Context()
	d := createTestTicket(t, repo)
	_, err := repo.Reply(ctx, ticketAdmin, d.ID, domain.TicketReply{Version: d.Version, Body: "visible response", Visibility: "public"})
	require.NoError(t, err)
	jobs, err := repo.ClaimNotifications(ctx, 1)
	require.NoError(t, err)
	require.Len(t, jobs, 1)
	initial := jobs[0]
	require.Equal(t, domain.TicketRecipientOwner, initial.RecipientPurpose)
	eligible, err := repo.NotificationRecipientEligible(ctx, initial)
	require.NoError(t, err)
	require.True(t, eligible)
	_, err = db.Exec("UPDATE support_ticket_notification_jobs SET lease_until=now()-interval '1 second' WHERE id=$1", initial.ID)
	require.NoError(t, err)
	jobs, err = repo.ClaimNotifications(ctx, 1)
	require.NoError(t, err)
	require.Len(t, jobs, 1)
	retry := jobs[0]
	require.Equal(t, initial.ID, retry.ID)
	require.NotEqual(t, initial.LeaseToken, retry.LeaseToken)
	require.Equal(t, 2, retry.Attempts)
	eligible, err = repo.NotificationRecipientEligible(ctx, initial)
	require.NoError(t, err)
	require.False(t, eligible)
	require.ErrorIs(t, repo.CompleteNotification(ctx, initial, true), domain.ErrTicketConflict)
	_, err = db.Exec("UPDATE support_ticket_notification_jobs SET lease_until=now()-interval '1 second',attempts=9 WHERE id=$1", initial.ID)
	require.NoError(t, err)
	jobs, err = repo.ClaimNotifications(ctx, 1)
	require.NoError(t, err)
	require.Len(t, jobs, 1)
	require.Equal(t, 10, jobs[0].Attempts)
	require.NoError(t, repo.CompleteNotification(ctx, jobs[0], false))
	var status string
	require.NoError(t, db.QueryRow("SELECT status FROM support_ticket_notification_jobs WHERE id=$1", initial.ID).Scan(&status))
	require.Equal(t, "failed", status)
	_, err = db.Exec("UPDATE support_ticket_notification_jobs SET status='leased',lease_until=now()-interval '1 second' WHERE id=$1", initial.ID)
	require.NoError(t, err)
	jobs, err = repo.ClaimNotifications(ctx, 1)
	require.NoError(t, err)
	require.Empty(t, jobs)
	require.NoError(t, db.QueryRow("SELECT status FROM support_ticket_notification_jobs WHERE id=$1", initial.ID).Scan(&status))
	require.Equal(t, "failed", status)
}

func TestPostgresTicketNotificationRecipientPurpose(t *testing.T) {
	db, repo := setupTicketPostgres(t)
	ctx := t.Context()
	c, err := repo.Config(ctx)
	require.NoError(t, err)
	c.EmailEvents["created"] = true
	c.EmailEvents["assigned"] = true
	c.EmailEvents["overdue"] = true
	_, err = repo.SaveConfig(ctx, ticketAdmin, c)
	require.NoError(t, err)
	assignee := ticketAdmin2.UserID
	_, err = db.Exec("UPDATE support_ticket_categories SET default_assignee_id=$1 WHERE id=1", assignee)
	require.NoError(t, err)
	d := createTestTicket(t, repo)
	jobs, err := repo.ClaimNotifications(ctx, 10)
	require.NoError(t, err)
	require.Len(t, jobs, 1)
	old := jobs[0]
	require.Equal(t, domain.TicketRecipientAssignee, old.RecipientPurpose)
	require.Equal(t, assignee, old.RecipientID)
	eligible, err := repo.NotificationRecipientEligible(ctx, old)
	require.NoError(t, err)
	require.True(t, eligible)
	_, err = db.Exec("UPDATE users SET role='user' WHERE id=$1", assignee)
	require.NoError(t, err)
	eligible, err = repo.NotificationRecipientEligible(ctx, old)
	require.NoError(t, err)
	require.False(t, eligible)
	d, err = repo.Reply(ctx, ticketOwner, d.ID, domain.TicketReply{Version: d.Version, Body: "user follow-up", Visibility: "public"})
	require.NoError(t, err)
	jobs, err = repo.ClaimNotifications(ctx, 10)
	require.NoError(t, err)
	require.Empty(t, jobs)
	_, err = db.Exec("UPDATE users SET role='admin', status='disabled' WHERE id=$1", assignee)
	require.NoError(t, err)
	eligible, err = repo.NotificationRecipientEligible(ctx, old)
	require.NoError(t, err)
	require.False(t, eligible)
	d, err = repo.Reply(ctx, ticketOwner, d.ID, domain.TicketReply{Version: d.Version, Body: "another follow-up", Visibility: "public"})
	require.NoError(t, err)
	jobs, err = repo.ClaimNotifications(ctx, 10)
	require.NoError(t, err)
	require.Empty(t, jobs)
	_, err = db.Exec("UPDATE support_tickets SET created_at=now()-interval '2 days' WHERE id=$1", d.ID)
	require.NoError(t, err)
	n, err := repo.EnqueueOverdue(ctx, 10)
	require.NoError(t, err)
	require.Zero(t, n)
	current, err := repo.Get(ctx, ticketAdmin, d.ID, 0)
	require.NoError(t, err)
	next := ticketAdmin.UserID
	current, err = repo.Update(ctx, ticketAdmin, d.ID, domain.TicketUpdate{Version: current.Version, AssigneeSet: true, AssigneeID: &next})
	require.NoError(t, err)
	n, err = repo.EnqueueOverdue(ctx, 10)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	_, err = repo.Reply(ctx, ticketAdmin, d.ID, domain.TicketReply{Version: current.Version, Body: "admin reply", Visibility: "public"})
	require.NoError(t, err)
	jobs, err = repo.ClaimNotifications(ctx, 10)
	require.NoError(t, err)
	require.Len(t, jobs, 3)
	for _, job := range jobs {
		eligible, err = repo.NotificationRecipientEligible(ctx, job)
		require.NoError(t, err)
		require.True(t, eligible)
		if job.Type == "replied" {
			require.Equal(t, domain.TicketRecipientOwner, job.RecipientPurpose)
			require.Equal(t, ticketOwner.UserID, job.RecipientID)
		} else {
			require.Equal(t, domain.TicketRecipientAssignee, job.RecipientPurpose)
			require.Equal(t, next, job.RecipientID)
		}
	}
	_, err = db.Exec("UPDATE users SET role='admin',status='active' WHERE id=$1", assignee)
	require.NoError(t, err)
	eligible, err = repo.NotificationRecipientEligible(ctx, old)
	require.NoError(t, err)
	require.False(t, eligible, "even reactivated previous assignee must not send a stale job after reassignment")
}

func TestPostgresTicketMigrationAndEntConstraints(t *testing.T) {
	db, _ := setupTicketPostgres(t)
	ctx := t.Context()
	checkConstraints := func(conn *sql.DB) {
		t.Helper()
		var foreignKeys, checks int
		require.NoError(t, conn.QueryRow(`SELECT count(*) FILTER(WHERE c.contype='f'),count(*) FILTER(WHERE c.contype='c')
		FROM pg_constraint c JOIN pg_class t ON c.conrelid=t.oid JOIN pg_namespace n ON n.oid=t.relnamespace
		WHERE n.nspname=current_schema() AND t.relname LIKE 'support_ticket%'`).Scan(&foreignKeys, &checks))
		require.Equal(t, 9, foreignKeys)
		require.Equal(t, 19, checks)
		var category int64
		require.NoError(t, conn.QueryRow("INSERT INTO support_ticket_categories(name) VALUES('Test') RETURNING id").Scan(&category))
		var ticketID int64
		var snapshot string
		var created time.Time
		require.NoError(t, conn.QueryRow(`INSERT INTO support_tickets(number,user_id,category_id,category_name,subject,status,priority)
		VALUES('constraint-fixture',1,$1,'Test','subject','pending','normal') RETURNING id,reference_snapshot::text,created_at`, category).Scan(&ticketID, &snapshot, &created))
		require.Equal(t, "[]", snapshot)
		require.False(t, created.IsZero())
		_, err := conn.Exec(`INSERT INTO support_ticket_messages(ticket_id,sequence,author_id,author_role,author_name,actor_scope,visibility,body)
		VALUES($1,1,1,'user','One','user:1','public','missing sequence')`, ticketID)
		var violation *pq.Error
		require.ErrorAs(t, err, &violation)
		require.Equal(t, pq.ErrorCode("23514"), violation.Code)
		_, err = conn.Exec(`INSERT INTO support_ticket_messages(ticket_id,sequence,public_sequence,author_id,author_role,author_name,actor_scope,visibility,body)
		VALUES(-1,1,1,1,'user','One','user:1','public','orphan')`)
		require.ErrorAs(t, err, &violation)
		require.Equal(t, pq.ErrorCode("23503"), violation.Code)
	}
	checkConstraints(db)
	schema := fmt.Sprintf("support_ticket_ent_test_%d", time.Now().UnixNano())
	_, err := db.Exec("CREATE SCHEMA " + pq.QuoteIdentifier(schema))
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := db.Exec("DROP SCHEMA " + pq.QuoteIdentifier(schema) + " CASCADE")
		require.NoError(t, err)
	})
	entDB, err := sql.Open("postgres", os.Getenv("SCOPED_ADMIN_TEST_DSN")+" search_path="+schema)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, entDB.Close()) })
	tables := []*entschema.Table{dbmigrate.SupportTicketsTable, dbmigrate.SupportTicketCategoriesTable, dbmigrate.SupportTicketMessagesTable, dbmigrate.SupportTicketAttachmentsTable, dbmigrate.SupportTicketEventsTable, dbmigrate.SupportTicketReadsTable, dbmigrate.SupportTicketReplyTemplatesTable, dbmigrate.SupportTicketNotificationJobsTable, dbmigrate.SupportTicketRequestsTable}
	require.NoError(t, dbmigrate.Create(ctx, dbmigrate.NewSchema(entsql.OpenDB(dialect.Postgres, entDB)), tables))
	checkConstraints(entDB)
}

func TestPostgresTicketReferenceExactIDAndReopenReason(t *testing.T) {
	db, repo := setupTicketPostgres(t)
	ctx := t.Context()
	_, err := db.Exec("INSERT INTO payment_orders SELECT i,1,'label-1','PAID',1,1 FROM generate_series(3,60) i")
	require.NoError(t, err)
	refs, err := repo.References(ctx, ticketOwner, 1, "order", "1")
	require.NoError(t, err)
	require.NotEmpty(t, refs)
	require.Equal(t, "1", refs[0].ID)
	_, err = db.Exec("INSERT INTO usage_logs(id,user_id,model,request_id) SELECT i,1,'model','request-1' FROM generate_series(3,60) i")
	require.NoError(t, err)
	refs, err = repo.References(ctx, ticketOwner, 1, "usage", "1")
	require.NoError(t, err)
	require.Equal(t, "1", refs[0].ID)
	d := createTestTicket(t, repo)
	for _, reopener := range []domain.TicketActor{ticketOwner, ticketAdmin} {
		d, err = repo.Reply(ctx, ticketAdmin, d.ID, domain.TicketReply{Version: d.Version, Body: "resolved", Visibility: "public", Status: "resolved"})
		require.NoError(t, err)
		d, err = repo.Get(ctx, reopener, d.ID, 0)
		require.NoError(t, err)
		input := domain.TicketReply{Version: d.Version, Body: "reopen-sensitive-body", Visibility: "public"}
		if reopener.Admin {
			input.Status = "pending"
		}
		d, err = repo.Reply(ctx, reopener, d.ID, input)
		require.NoError(t, err)
		msgID := d.Messages[len(d.Messages)-1].ID
		d, err = repo.Get(ctx, ticketAdmin, d.ID, 0)
		require.NoError(t, err)
		require.Equal(t, "reopened", d.Events[0].Type)
		require.Contains(t, d.Events[0].Label, fmt.Sprintf("message #%d", msgID))
		require.NotContains(t, d.Events[0].Label, "reopen-sensitive-body")
	}
}

func TestPostgresTicketMessageAuthoredByViewer(t *testing.T) {
	_, repo := setupTicketPostgres(t)
	ctx := t.Context()
	d := createTestTicket(t, repo)
	assertOwn := func(actor domain.TicketActor, expected ...bool) {
		t.Helper()
		got, err := repo.Get(ctx, actor, d.ID, 0)
		require.NoError(t, err)
		raw, err := json.Marshal(got.Messages)
		require.NoError(t, err)
		var messages []map[string]any
		require.NoError(t, json.Unmarshal(raw, &messages))
		require.Len(t, messages, len(expected))
		for i, own := range expected {
			require.Equal(t, own, messages[i]["authored_by_viewer"], "message %d", i)
		}
	}
	assertOwn(ticketOwner, true)
	key := ticketAdmin
	key.KeyID = "fixture-key"
	key.KeyName = "Scoped author"
	d, err := repo.Reply(ctx, key, d.ID, domain.TicketReply{Version: d.Version, Visibility: "public", Body: "Key reply"})
	require.NoError(t, err)
	d, err = repo.Reply(ctx, ticketAdmin, d.ID, domain.TicketReply{Version: d.Version, Visibility: "public", Body: "Admin reply"})
	require.NoError(t, err)
	owner, err := repo.Get(ctx, ticketOwner, d.ID, 0)
	require.NoError(t, err)
	owner, err = repo.Reply(ctx, ticketOwner, d.ID, domain.TicketReply{Version: owner.Version, Visibility: "public", Body: "Own reply"})
	require.NoError(t, err)
	assertOwn(ticketOwner, true, false, false, true)
	assertOwn(ticketAdmin, false, false, true, false)
	assertOwn(key, false, true, false, false)
	_, err = repo.Update(ctx, ticketOwner, d.ID, domain.TicketUpdate{Version: owner.Version, Status: "closed", Reason: "Requester closed"})
	require.NoError(t, err)
	assertOwn(ticketOwner, true, false, false, true, true)
}
