package repository

import (
	"database/sql"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	entschema "entgo.io/ent/dialect/sql/schema"
	dbmigrate "github.com/Wei-Shaw/sub2api/ent/migrate"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func TestSupportTicketEntSQLiteDefaultsAndConstraints(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	db.SetMaxOpenConns(1)
	_, err = db.Exec("PRAGMA foreign_keys = ON")
	require.NoError(t, err)

	tables := []*entschema.Table{
		dbmigrate.SupportTicketsTable,
		dbmigrate.SupportTicketCategoriesTable,
		dbmigrate.SupportTicketMessagesTable,
		dbmigrate.SupportTicketAttachmentsTable,
		dbmigrate.SupportTicketEventsTable,
		dbmigrate.SupportTicketReadsTable,
		dbmigrate.SupportTicketReplyTemplatesTable,
		dbmigrate.SupportTicketNotificationJobsTable,
		dbmigrate.SupportTicketRequestsTable,
	}
	require.NoError(t, dbmigrate.Create(t.Context(), dbmigrate.NewSchema(entsql.OpenDB(dialect.SQLite, db)), tables))

	var category, ticketID, messageID int64
	require.NoError(t, db.QueryRow(`INSERT INTO support_ticket_categories(name) VALUES('Test') RETURNING id`).Scan(&category))
	var snapshot string
	var timestampsPresent bool
	require.NoError(t, db.QueryRow(`INSERT INTO support_tickets(number,user_id,category_id,category_name,subject,status,priority)
		VALUES('sqlite-fixture',1,?,'Test','subject','pending','normal')
		RETURNING id,reference_snapshot,created_at IS NOT NULL AND updated_at IS NOT NULL AND public_updated_at IS NOT NULL AND waiting_since IS NOT NULL`, category).Scan(&ticketID, &snapshot, &timestampsPresent))
	require.Equal(t, "[]", snapshot)
	require.True(t, timestampsPresent)

	_, err = db.Exec(`INSERT INTO support_ticket_messages(ticket_id,sequence,author_id,author_role,author_name,actor_scope,visibility,body)
		VALUES(?,1,1,'user','One','user:1','public','missing public sequence')`, ticketID)
	require.ErrorContains(t, err, "CHECK constraint failed")
	_, err = db.Exec(`INSERT INTO support_ticket_messages(ticket_id,sequence,public_sequence,author_id,author_role,author_name,actor_scope,visibility,body)
		VALUES(-1,1,1,1,'user','One','user:1','public','orphan')`)
	require.ErrorContains(t, err, "FOREIGN KEY constraint failed")
	require.NoError(t, db.QueryRow(`INSERT INTO support_ticket_messages(ticket_id,sequence,public_sequence,author_id,author_role,author_name,actor_scope,visibility,body)
		VALUES(?,1,1,1,'user','One','user:1','public','message') RETURNING id`, ticketID).Scan(&messageID))

	content := []byte{0, 0xff, 0xc3, 0xa9}
	const insertAttachment = `INSERT INTO support_ticket_attachments(message_id,filename,mime_type,size,digest,content) VALUES(?,'test.png','image/png',?,'digest',?)`
	_, err = db.Exec(insertAttachment, messageID, len(content), content)
	require.NoError(t, err)
	_, err = db.Exec(insertAttachment, messageID, len(content)-1, content)
	require.ErrorContains(t, err, "CHECK constraint failed")
}

func TestTicketAssignmentLabelUsesManagementDisplayName(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	_, err = db.Exec(`CREATE TABLE users(id bigint PRIMARY KEY, username text, email text, role text, status text, deleted_at timestamp);
	INSERT INTO users VALUES (1,'','admin@example.invalid','admin','active',NULL),
	(2,'Named admin','named@example.invalid','admin','active',NULL),
	(3,'Removed admin','removed@example.invalid','admin','active',CURRENT_TIMESTAMP)`)
	require.NoError(t, err)
	label, err := ticketAssignmentLabel(t.Context(), db, 1, 2)
	require.NoError(t, err)
	require.JSONEq(t, `{"from":{"kind":"person","name":"admin@example.invalid"},"to":{"kind":"person","name":"Named admin"}}`, label)
	label, err = ticketAssignmentLabel(t.Context(), db, 0, 3)
	require.NoError(t, err)
	require.JSONEq(t, `{"from":{"kind":"unassigned"},"to":{"kind":"unavailable"}}`, label)
}
