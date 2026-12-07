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
UPDATE company_records SET has_cha = 'cha' = ANY (roles);
DROP INDEX IF EXISTS idx_company_records_roles;
ALTER TABLE company_records DROP COLUMN roles;
