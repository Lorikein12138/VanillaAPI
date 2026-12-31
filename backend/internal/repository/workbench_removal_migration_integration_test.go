//go:build integration

package repository

import (
	"context"
	"testing"

	dbmigrations "github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func TestWorkbenchRemovalPreservesSharedLedger(t *testing.T) {
	ctx := context.Background()
	tx, err := integrationDB.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()

	// Run the destructive DDL exclusively against transaction-local fixtures.
	_, err = tx.ExecContext(ctx, `CREATE TEMP TABLE settings(key text);
SET LOCAL search_path TO pg_temp;
CREATE TEMP TABLE api_keys(id bigint PRIMARY KEY);
CREATE TEMP TABLE usage_logs(api_key_id bigint REFERENCES api_keys ON DELETE CASCADE);
CREATE TEMP TABLE audio_generation_tasks(snapshot jsonb, state text, released_at timestamptz);
CREATE INDEX media_workbench_job ON audio_generation_tasks ((snapshot->>'WorkbenchJobID'));
CREATE TEMP TABLE workbench_identities(api_key_id bigint REFERENCES api_keys);
CREATE TEMP TABLE workbench_conversations(id int PRIMARY KEY);
CREATE TEMP TABLE workbench_jobs(id int PRIMARY KEY, conversation_id int REFERENCES workbench_conversations);
CREATE TEMP TABLE workbench_assets(job_id int REFERENCES workbench_jobs);
CREATE TEMP TABLE workbench_job_inputs(job_id int REFERENCES workbench_jobs);
CREATE TEMP TABLE workbench_drafts(data text);
INSERT INTO api_keys VALUES (1);
INSERT INTO usage_logs VALUES (1);
INSERT INTO workbench_identities VALUES (1);
INSERT INTO settings VALUES ('creation_workbench_enabled'), ('creation_workbench_enabled_custom');
INSERT INTO audio_generation_tasks VALUES ('{}', 'ready', NULL), ('{"WorkbenchJobID":""}', 'pending', NULL),
    ('{"WorkbenchJobID":"old"}', 'settled', NOW());
SAVEPOINT original_ledger`)
	require.NoError(t, err)
	migration, err := dbmigrations.FS.ReadFile("278_remove_workbench.sql")
	require.NoError(t, err)
	for _, state := range []string{"pending", "ready", "settled", "failed"} {
		_, err = tx.ExecContext(ctx, `INSERT INTO audio_generation_tasks VALUES ('{"WorkbenchJobID":"held"}', $1, NULL)`, state)
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx, string(migration))
		require.ErrorContains(t, err, "unreleased workbench media")
		_, err = tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT original_ledger")
		require.NoError(t, err)
	}
	_, err = tx.ExecContext(ctx, string(migration))
	require.NoError(t, err)
	var n int
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM pg_class WHERE relnamespace = pg_my_temp_schema()
    AND relname IN ('media_workbench_job','workbench_identities','workbench_jobs','workbench_job_inputs',
                    'workbench_assets','workbench_conversations','workbench_drafts')`).Scan(&n))
	require.Zero(t, n)
	require.NoError(t, tx.QueryRowContext(ctx, "SELECT count(*) FROM audio_generation_tasks").Scan(&n))
	require.Equal(t, 3, n)
	require.NoError(t, tx.QueryRowContext(ctx, "SELECT count(*) FROM usage_logs JOIN api_keys ON api_keys.id = usage_logs.api_key_id").Scan(&n))
	require.Equal(t, 1, n)
	var key string
	require.NoError(t, tx.QueryRowContext(ctx, "SELECT string_agg(key, ',') FROM settings").Scan(&key))
	require.Equal(t, "creation_workbench_enabled_custom", key)
}
