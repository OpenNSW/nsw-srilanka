-- Created at: 2026-12-14T05:34:22Z
-- Need Postgres- or SQLite-only SQL? Nest -- @postgres / -- @sqlite blocks
-- inside @UP or @DOWN: see
-- https://github.com/OpenNSW/tools/tree/main/migrator#driver-specific-sql

-- @UP
-- A case's kind, a value the host defines: for a consignment, its trade flow (IMPORT or
-- EXPORT, checked in Go). NULL for a case with no kind, such as an agency's.
ALTER TABLE cases ADD COLUMN type varchar(50);
UPDATE cases SET type = consignments.flow FROM consignments WHERE consignments.id = cases.id;
CREATE INDEX idx_cases_type ON cases (type);

-- @DOWN
DROP INDEX IF EXISTS idx_cases_type;
ALTER TABLE cases DROP COLUMN type;
