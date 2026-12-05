-- Disposable SQL experiment only. Apply after verified m001/user_version=1.
-- The caller must verify foreign_keys=ON, rollback journal, migration history,
-- schema identity and integrity. This is not a production migration runner.
BEGIN IMMEDIATE;
CREATE TABLE lab_repositories (
 id TEXT PRIMARY KEY NOT NULL CHECK(length(id)=64 AND length(CAST(id AS BLOB))=64 AND id NOT GLOB '*[^0-9a-f]*' AND id GLOB '*[1-9a-f]*')
) STRICT;
CREATE TABLE lab_reservations (
 operation_id TEXT PRIMARY KEY NOT NULL CHECK(length(operation_id)=32 AND length(CAST(operation_id AS BLOB))=32 AND operation_id NOT GLOB '*[^0-9a-f]*' AND operation_id GLOB '*[1-9a-f]*'),
 repository_id TEXT NOT NULL REFERENCES lab_repositories(id) ON DELETE RESTRICT,
 owner_id TEXT NOT NULL CHECK(length(owner_id)=32 AND length(CAST(owner_id AS BLOB))=32 AND owner_id NOT GLOB '*[^0-9a-f]*' AND owner_id GLOB '*[1-9a-f]*'),
 epoch TEXT NOT NULL CHECK(length(epoch)=32 AND length(CAST(epoch AS BLOB))=32 AND epoch NOT GLOB '*[^0-9a-f]*' AND epoch GLOB '*[1-9a-f]*'),
 payload_digest TEXT NOT NULL CHECK(length(payload_digest)=64 AND length(CAST(payload_digest AS BLOB))=64 AND payload_digest NOT GLOB '*[^0-9a-f]*' AND payload_digest GLOB '*[1-9a-f]*'),
 deadline INTEGER NOT NULL CHECK(deadline>0),
 phase TEXT NOT NULL CHECK(phase IN ('held','uncertain','released')),
 completion_digest TEXT CHECK(completion_digest IS NULL OR (length(completion_digest)=64 AND length(CAST(completion_digest AS BLOB))=64 AND completion_digest NOT GLOB '*[^0-9a-f]*' AND completion_digest GLOB '*[1-9a-f]*')),
 reconciled INTEGER NOT NULL DEFAULT 0 CHECK(reconciled IN (0,1)),
 CHECK((phase='released' AND completion_digest IS NOT NULL) OR (phase!='released' AND completion_digest IS NULL AND reconciled=0))
) STRICT;
CREATE UNIQUE INDEX lab_one_active_reservation ON lab_reservations(repository_id) WHERE phase IN ('held','uncertain');
-- Guard before conflict resolution, including INSERT OR REPLACE/IGNORE.
CREATE TRIGGER lab_reservations_no_replay BEFORE INSERT ON lab_reservations
 WHEN EXISTS(SELECT 1 FROM lab_reservations WHERE operation_id=NEW.operation_id)
   OR EXISTS(SELECT 1 FROM lab_reservations WHERE repository_id=NEW.repository_id AND phase IN ('held','uncertain'))
 BEGIN SELECT RAISE(ABORT,'operation replay or active reservation'); END;
CREATE TRIGGER lab_reservations_start_held BEFORE INSERT ON lab_reservations
 WHEN NEW.phase!='held'
 BEGIN SELECT RAISE(ABORT,'reservation must start held'); END;
CREATE TRIGGER lab_reservations_identity_immutable BEFORE UPDATE ON lab_reservations
 WHEN OLD.operation_id!=NEW.operation_id OR OLD.repository_id!=NEW.repository_id OR OLD.owner_id!=NEW.owner_id OR OLD.epoch!=NEW.epoch OR OLD.payload_digest!=NEW.payload_digest OR OLD.deadline!=NEW.deadline
 BEGIN SELECT RAISE(ABORT,'reservation identity immutable'); END;
CREATE TRIGGER lab_reservations_transition BEFORE UPDATE ON lab_reservations
 WHEN NOT ((OLD.phase='held' AND NEW.phase IN ('uncertain','released')) OR (OLD.phase='uncertain' AND NEW.phase='released' AND NEW.reconciled=1))
 BEGIN SELECT RAISE(ABORT,'invalid reservation transition'); END;
CREATE TRIGGER lab_reservations_no_delete BEFORE DELETE ON lab_reservations
 BEGIN SELECT RAISE(ABORT,'reservation history must not be discarded'); END;
PRAGMA user_version=2;
COMMIT;
