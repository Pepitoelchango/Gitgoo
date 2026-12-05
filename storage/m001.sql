-- Provisional lab-only schema, not an operational database or migration runner.
-- Apply only to a fresh disposable database, with foreign_keys already enabled.
BEGIN IMMEDIATE;
CREATE TABLE lab_projects (
 id TEXT PRIMARY KEY NOT NULL CHECK(length(id) BETWEEN 1 AND 64),
 fixture_label TEXT NOT NULL UNIQUE CHECK(length(fixture_label) BETWEEN 1 AND 128)
) STRICT;
CREATE TABLE lab_policies (
 project_id TEXT PRIMARY KEY NOT NULL REFERENCES lab_projects(id) ON DELETE RESTRICT,
 automation INTEGER NOT NULL DEFAULT 0 CHECK(automation=0),
 remote INTEGER NOT NULL DEFAULT 0 CHECK(remote=0)
) STRICT;
PRAGMA user_version=1;
COMMIT;
