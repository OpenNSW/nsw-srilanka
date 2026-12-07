-- Created at: 2026-12-07T05:11:08Z
-- Need Postgres- or SQLite-only SQL? Nest -- @postgres / -- @sqlite blocks
-- inside @UP or @DOWN: see
-- https://github.com/OpenNSW/tools/tree/main/migrator#driver-specific-sql

-- @UP
-- A company's roles, such as cha for a company that may act as a Customs House Agent. The
-- deployment names them; the company list filters on them.
ALTER TABLE company_records ADD COLUMN roles text[] DEFAULT '{}' NOT NULL;
UPDATE company_records SET roles = '{cha}' WHERE has_cha;
CREATE INDEX idx_company_records_roles ON company_records USING gin (roles);
ALTER TABLE company_records DROP COLUMN has_cha;

-- @DOWN
ALTER TABLE company_records ADD COLUMN has_cha boolean DEFAULT false NOT NULL;
UPDATE company_records SET has_cha = true WHERE 'cha' = ANY (roles);
DROP INDEX IF EXISTS idx_company_records_roles;
ALTER TABLE company_records DROP COLUMN roles;
-- 000001 puts has_cha before data, created_at and updated_at, and a column is added only at the
-- end, so those three are re-created after it, keeping their values.
ALTER TABLE company_records RENAME COLUMN data TO data_moved;
ALTER TABLE company_records RENAME COLUMN created_at TO created_at_moved;
ALTER TABLE company_records RENAME COLUMN updated_at TO updated_at_moved;
ALTER TABLE company_records ADD COLUMN data jsonb DEFAULT '{}'::jsonb NOT NULL;
ALTER TABLE company_records ADD COLUMN created_at timestamp with time zone DEFAULT now();
ALTER TABLE company_records ADD COLUMN updated_at timestamp with time zone DEFAULT now();
UPDATE company_records SET data = data_moved, created_at = created_at_moved, updated_at = updated_at_moved;
ALTER TABLE company_records DROP COLUMN data_moved;
ALTER TABLE company_records DROP COLUMN created_at_moved;
ALTER TABLE company_records DROP COLUMN updated_at_moved;
