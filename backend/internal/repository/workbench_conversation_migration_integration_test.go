//go:build integration

package repository

import (
	"context"
	"testing"

	dbmigrations "github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

// Upgrade fixtures deliberately share identical prompts. A text match must
// never merge separate histories, nor restore expired or removed answers.
func TestWorkbenchConversationUpgradePreservesDistinctLegacyTurns(t *testing.T) {
	ctx := context.Background()
	tx, err := integrationDB.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	_, err = tx.ExecContext(ctx, `CREATE TEMP TABLE users(id bigint PRIMARY KEY);
 SET LOCAL search_path TO pg_temp;
 INSERT INTO users VALUES(1),(2);
 CREATE TEMP TABLE workbench_jobs(
   user_id bigint,id uuid,kind text,status text,billing_status text,deleted_at timestamptz,
   input jsonb,output_text text,favorite boolean,completed_at timestamptz,updated_at timestamptz,expires_at timestamptz
 );
 CREATE TEMP TABLE workbench_drafts(kind text,data jsonb);
 INSERT INTO workbench_drafts VALUES('text','{"prompt":"unsent","messages":[{"text":"private"}],"conversation_id":"gone"}'),
 ('canvas','{"messages":"unrelated"}');
 INSERT INTO workbench_jobs
 SELECT CASE WHEN i=2 THEN 2 ELSE 1 END,md5(i::text)::uuid,CASE WHEN i=3 THEN 'image' ELSE 'text' END,
 CASE WHEN i=4 THEN 'failed' ELSE 'succeeded' END,CASE WHEN i=4 THEN 'not_charged' ELSE 'settled' END,
 CASE WHEN i=5 THEN now() END,
 '{"prompt":"same  words","messages":[{"role":"user","text":"old"},{"role":"assistant","text":"legacy reply"}]}'::jsonb,
 'reply',i=1,now()-INTERVAL '2 days',now(),CASE WHEN i=6 THEN now() ELSE now()+INTERVAL '5 days' END
 FROM generate_series(1,7) AS i`)
	require.NoError(t, err)
	migration, err := dbmigrations.FS.ReadFile("277_workbench_text_conversations.sql")
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, string(migration))
	require.NoError(t, err)
	var n int
	require.NoError(t, tx.QueryRowContext(ctx, "SELECT count(*) FROM workbench_conversations").Scan(&n))
	require.Equal(t, 3, n)
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM workbench_jobs j JOIN workbench_conversations c
 ON c.id=j.conversation_id AND c.user_id=j.user_id WHERE j.conversation_turn=1 AND c.revision=1
 AND c.id=j.id AND c.title='same words' AND c.favorite=j.favorite AND c.last_active_at=j.completed_at
 AND c.expires_at=j.expires_at AND j.input->'messages'->1->>'text'='legacy reply'`).Scan(&n))
	require.Equal(t, 3, n)
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM workbench_drafts
 WHERE (kind='text' AND data='{"prompt":"unsent"}'::jsonb)
 OR (kind='canvas' AND data='{"messages":"unrelated"}'::jsonb)`).Scan(&n))
	require.Equal(t, 2, n)
	_, err = tx.ExecContext(ctx, "SET CONSTRAINTS ALL IMMEDIATE")
	require.NoError(t, err)
}
