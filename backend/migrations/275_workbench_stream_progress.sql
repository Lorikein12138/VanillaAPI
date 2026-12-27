-- In-progress text is private until its usage and payment have committed.
ALTER TABLE workbench_jobs ADD COLUMN IF NOT EXISTS progress_chars integer NOT NULL DEFAULT 0 CHECK (progress_chars >= 0);
UPDATE workbench_jobs SET output_text = ''
 WHERE output_text <> '' AND (status <> 'succeeded' OR billing_status <> 'settled');
