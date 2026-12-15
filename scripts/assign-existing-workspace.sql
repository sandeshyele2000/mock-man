-- Run against the existing Mockman database AFTER the target account signs up.
-- Default: psql "$DATABASE_URL" -v ON_ERROR_STOP=1 -f scripts/assign-existing-workspace.sql
-- Override: add -v account_email=another@example.com
-- Stop the application while running this script, then restart it afterwards.
\set ON_ERROR_STOP on
\if :{?account_email}
\else
  \set account_email 'mockman@getvymo.com'
\endif

BEGIN;
SELECT set_config('mockman.migration_email', lower(trim(:'account_email')), true);
DO $migration$
DECLARE
  target accounts%ROWTYPE;
  original_schema text := current_schema();
  project_count bigint;
  settings_changed boolean;
BEGIN
  SELECT * INTO target FROM accounts
    WHERE email = current_setting('mockman.migration_email') FOR UPDATE;
  IF NOT FOUND THEN
    RAISE EXCEPTION 'Account % does not exist. Sign up in Mockman first.', current_setting('mockman.migration_email');
  END IF;
  IF target.workspace_schema = original_schema THEN
    RAISE NOTICE 'Existing workspace already belongs to %; no changes made.', target.email;
    RETURN;
  END IF;
  IF EXISTS (SELECT 1 FROM accounts WHERE workspace_schema = original_schema) THEN
    RAISE EXCEPTION 'Existing workspace already belongs to another account.';
  END IF;
  PERFORM pg_advisory_xact_lock(hashtextextended(original_schema || '/mockman/workspace', 0));
  PERFORM pg_advisory_xact_lock(hashtextextended(target.workspace_schema || '/mockman/workspace', 0));
  EXECUTE format('SELECT count(*) FROM %I.projects', target.workspace_schema) INTO project_count;
  EXECUTE format('SELECT EXISTS(SELECT 1 FROM %I.forwarding_settings WHERE selected_url <> '''' OR common_project_id <> '''')', target.workspace_schema) INTO settings_changed;
  IF project_count <> 0 OR settings_changed THEN
    RAISE EXCEPTION 'Account % already has projects or forwarding settings. Transfer refused; no data changed.', target.email;
  END IF;
  -- Only ownership changes. Original project IDs, bodies, versions, logs,
  -- attempts, forwarding settings, and legacy public mock URLs are preserved.
  UPDATE accounts SET workspace_schema = original_schema WHERE id = target.id;
  -- Keep the account's original empty schema; no tables or data are dropped.
  RAISE NOTICE 'Assigned existing workspace to %. Legacy mock URLs remain valid.', target.email;
END
$migration$;
COMMIT;
