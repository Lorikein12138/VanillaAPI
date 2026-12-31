-- Stop older workers before upgrading. A Redis reservation and its SQL release
-- marker must be reconciled together by the old media worker, never by DDL.
SET LOCAL lock_timeout = '5s';
SET LOCAL statement_timeout = '60s';
LOCK TABLE audio_generation_tasks IN SHARE ROW EXCLUSIVE MODE;
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM audio_generation_tasks
        WHERE snapshot->>'WorkbenchJobID' <> ''
          AND (released_at IS NULL OR state NOT IN ('settled', 'failed'))
    ) THEN
        RAISE EXCEPTION 'Cannot remove workbench: unreleased workbench media tasks remain'
            USING HINT = 'Reconcile media reservations with the previous version before retrying.';
    END IF;
END $$;

DROP INDEX IF EXISTS media_workbench_job;
DELETE FROM settings WHERE key = 'creation_workbench_enabled';

-- Identity rows point at inactive keys retained for the shared usage ledger.
DROP TABLE IF EXISTS workbench_job_inputs, workbench_assets, workbench_jobs,
                     workbench_conversations, workbench_drafts, workbench_identities;
