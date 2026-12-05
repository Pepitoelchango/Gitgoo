-- Laboratory schema only; apply to an independently verified v2 fixture.
-- One immutable checkpoint intent and one exact observation per reservation.
BEGIN IMMEDIATE;
CREATE TABLE lab_checkpoint_intents (
 operation_id TEXT PRIMARY KEY NOT NULL REFERENCES lab_reservations(operation_id) ON DELETE RESTRICT,
 intent_json TEXT NOT NULL CHECK(length(CAST(intent_json AS BLOB)) BETWEEN 1 AND 4096 AND json_valid(intent_json)),
 CHECK(json_type(intent_json,'$.version') IS 'integer' AND json_extract(intent_json,'$.version')=1),
 CHECK(json_type(intent_json,'$.operation') IS 'text' AND json_extract(intent_json,'$.operation')=operation_id)
) STRICT;
CREATE TRIGGER lab_checkpoint_intent_insert BEFORE INSERT ON lab_checkpoint_intents
 WHEN EXISTS(SELECT 1 FROM lab_checkpoint_intents WHERE operation_id=NEW.operation_id)
 OR NOT EXISTS(SELECT 1 FROM lab_reservations r WHERE r.operation_id=NEW.operation_id AND r.phase='held' AND r.repository_id=json_extract(NEW.intent_json,'$.repository'))
 BEGIN SELECT RAISE(ABORT,'checkpoint intent replay or invalid reservation'); END;
CREATE TRIGGER lab_checkpoint_intent_no_update BEFORE UPDATE ON lab_checkpoint_intents BEGIN SELECT RAISE(ABORT,'immutable checkpoint intent'); END;
CREATE TRIGGER lab_checkpoint_intent_no_delete BEFORE DELETE ON lab_checkpoint_intents BEGIN SELECT RAISE(ABORT,'immutable checkpoint intent'); END;
CREATE TABLE lab_checkpoint_proofs (
 operation_id TEXT PRIMARY KEY NOT NULL REFERENCES lab_checkpoint_intents(operation_id) ON DELETE RESTRICT,
 proof_json TEXT NOT NULL CHECK(length(CAST(proof_json AS BLOB)) BETWEEN 1 AND 4096 AND json_valid(proof_json)),
 proof_digest TEXT NOT NULL CHECK(length(CAST(proof_digest AS BLOB))=64 AND length(proof_digest)=64 AND proof_digest NOT GLOB '*[^0-9a-f]*' AND proof_digest GLOB '*[1-9a-f]*')
) STRICT;
CREATE TRIGGER lab_checkpoint_proof_insert BEFORE INSERT ON lab_checkpoint_proofs
 WHEN EXISTS(SELECT 1 FROM lab_checkpoint_proofs WHERE operation_id=NEW.operation_id)
 OR NOT EXISTS(SELECT 1 FROM lab_reservations r JOIN lab_checkpoint_intents i USING(operation_id) WHERE r.operation_id=NEW.operation_id AND r.phase IN ('held','uncertain')
 AND json_extract(NEW.proof_json,'$.Repository')=r.repository_id
 AND json_extract(NEW.proof_json,'$.Ref')=json_extract(i.intent_json,'$.ref')
 AND json_extract(NEW.proof_json,'$.Commit')=json_extract(i.intent_json,'$.commit')
 AND json_extract(NEW.proof_json,'$.Tree')=json_extract(i.intent_json,'$.tree')
 AND json_extract(NEW.proof_json,'$.StagedCommit')=json_extract(i.intent_json,'$.staged_commit')
 AND json_extract(NEW.proof_json,'$.StagedTree')=json_extract(i.intent_json,'$.staged_tree')
 AND json_extract(NEW.proof_json,'$.Base')=json_extract(i.intent_json,'$.base')
 AND json_type(NEW.proof_json,'$.Returned')='true' AND json_type(NEW.proof_json,'$.Present')='true' AND json_type(NEW.proof_json,'$.Complete')='true')
 BEGIN SELECT RAISE(ABORT,'checkpoint proof replay or mismatch'); END;
CREATE TRIGGER lab_checkpoint_proof_no_update BEFORE UPDATE ON lab_checkpoint_proofs BEGIN SELECT RAISE(ABORT,'immutable checkpoint proof'); END;
CREATE TRIGGER lab_checkpoint_proof_no_delete BEFORE DELETE ON lab_checkpoint_proofs BEGIN SELECT RAISE(ABORT,'immutable checkpoint proof'); END;
CREATE TRIGGER lab_checkpoint_release_proof BEFORE UPDATE ON lab_reservations
 WHEN NEW.phase='released' AND EXISTS(SELECT 1 FROM lab_checkpoint_intents WHERE operation_id=NEW.operation_id)
 AND NOT EXISTS(SELECT 1 FROM lab_checkpoint_proofs WHERE operation_id=NEW.operation_id AND proof_digest=NEW.completion_digest)
 BEGIN SELECT RAISE(ABORT,'checkpoint release requires exact proof'); END;
PRAGMA user_version=3;
COMMIT;
