package checkpoint

// This is a database/sql adapter, not a SQLite driver. It is not wired to the
// CLI. Until the pinned driver is installed and the Go integration is tested,
// only compilation and independent execution of its exact SQL are credited.
import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"sync"
	"time"

	"orionsoftware/gitautosync/internal/recovery"
	"orionsoftware/gitautosync/internal/reservation"
)

const insertReservation = `INSERT INTO lab_reservations(operation_id,repository_id,owner_id,epoch,payload_digest,deadline,phase) VALUES (?,?,?,?,?,?,'held')`
const insertIntent = `INSERT INTO lab_checkpoint_intents(operation_id,intent_json) VALUES (?,?)`
const lookup = `SELECT r.repository_id,r.owner_id,r.epoch,r.payload_digest,r.deadline,r.phase,i.intent_json,r.completion_digest,r.reconciled,p.proof_json,p.proof_digest FROM lab_reservations r JOIN lab_checkpoint_intents i USING(operation_id) LEFT JOIN lab_checkpoint_proofs p USING(operation_id) WHERE r.operation_id=?`
const quarantine = `UPDATE lab_reservations SET phase='uncertain' WHERE operation_id=? AND repository_id=? AND owner_id=? AND epoch=? AND payload_digest=? AND deadline=? AND phase='held'`
const insertProof = `INSERT INTO lab_checkpoint_proofs(operation_id,proof_json,proof_digest) VALUES (?,?,?)`
const pending = `SELECT r.operation_id,r.repository_id,r.phase,CASE WHEN i.operation_id IS NULL THEN 0 ELSE 1 END FROM lab_reservations r LEFT JOIN lab_checkpoint_intents i USING(operation_id) WHERE r.phase IN ('held','uncertain') ORDER BY r.operation_id LIMIT ?`
const release = `UPDATE lab_reservations SET phase='released',completion_digest=?,reconciled=? WHERE operation_id=? AND repository_id=? AND owner_id=? AND epoch=? AND payload_digest=? AND deadline=? AND phase=?`

// SQLStore pins one verified connection and serializes short transactions. It
// does not open paths, configure a DB, silently repair schema, or run migrations.
// Exclusive authority over the connection and a verified disposable v3 schema
// are caller prerequisites. No external effect runs within a SQL transaction.
type SQLStore struct {
	mu   sync.Mutex
	conn *sql.Conn
}

func OpenSQLStore(ctx context.Context, db *sql.DB) (*SQLStore, error) {
	if ctx == nil || db == nil {
		return nil, ErrInvalid
	}
	c, err := db.Conn(ctx)
	if err != nil {
		return nil, ErrState
	}
	ok := false
	defer func() {
		if !ok {
			_ = c.Close()
		}
	}()
	var v, fk, syncMode int
	var journal, integrity string
	if c.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v) != nil || v != 3 || c.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk) != nil || fk != 1 || c.QueryRowContext(ctx, "PRAGMA synchronous").Scan(&syncMode) != nil || syncMode < 2 || c.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&journal) != nil || journal != "delete" || c.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&integrity) != nil || integrity != "ok" {
		return nil, ErrState
	}
	rows, err := c.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return nil, ErrState
	}
	bad := rows.Next() || rows.Err() != nil
	closeErr := rows.Close()
	if bad || closeErr != nil {
		return nil, ErrState
	}
	ok = true
	return &SQLStore{conn: c}, nil
}
func (s *SQLStore) Close() error {
	if s == nil {
		return ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn == nil {
		return ErrState
	}
	c := s.conn
	s.conn = nil
	return c.Close()
}
func (s *SQLStore) transact(ctx context.Context, fn func(*sql.Tx) error) error {
	if s == nil || ctx == nil {
		return ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn == nil {
		return ErrState
	}
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return ErrState
	}
	defer tx.Rollback()
	if err = fn(tx); err != nil {
		return err
	}
	if tx.Commit() != nil {
		return ErrState
	}
	return nil
}
func identity(t Ticket, digest string) []any {
	return []any{t.Intent.Operation, t.Intent.Repository, t.Owner, t.Epoch, digest, t.Deadline}
}
func one(ctx context.Context, tx *sql.Tx, q string, args ...any) error {
	r, e := tx.ExecContext(ctx, q, args...)
	if e != nil {
		return ErrState
	}
	n, e := r.RowsAffected()
	if e != nil || n != 1 {
		return ErrState
	}
	return nil
}

func (s *SQLStore) Begin(ctx context.Context, t Ticket) error {
	b, h, e := t.Payload()
	now := time.Now().Unix()
	if e != nil || t.Deadline <= now || t.Deadline-now > 86400 {
		return ErrInvalid
	}
	return s.transact(ctx, func(tx *sql.Tx) error {
		if e := one(ctx, tx, insertReservation, identity(t, h)...); e != nil {
			return e
		}
		return one(ctx, tx, insertIntent, t.Intent.Operation, string(b))
	})
}

type rowQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func read(ctx context.Context, q rowQuerier, id string) (Record, error) {
	var r Record
	var repo, hash, phase, raw string
	var completion, proof, proofHash sql.NullString
	var reconciled int
	if q.QueryRowContext(ctx, lookup, id).Scan(&repo, &r.Ticket.Owner, &r.Ticket.Epoch, &hash, &r.Ticket.Deadline, &phase, &raw, &completion, &reconciled, &proof, &proofHash) != nil {
		return Record{}, ErrState
	}
	i, e := recovery.ParseIntent([]byte(raw))
	if e != nil || i.Operation != id || i.Repository != repo || Digest([]byte(raw)) != hash {
		return Record{}, ErrState
	}
	r.Ticket.Intent = i
	r.Phase = reservation.Phase(phase)
	if !r.Ticket.Valid() {
		return Record{}, ErrState
	}
	switch r.Phase {
	case reservation.Held, reservation.Uncertain:
		if completion.Valid || proof.Valid || proofHash.Valid || reconciled != 0 {
			return Record{}, ErrState
		}
	case reservation.Released:
		if !completion.Valid || !proof.Valid || !proofHash.Valid || !reservation.ValidRepository(completion.String) || completion.String != proofHash.String || Digest([]byte(proof.String)) != proofHash.String || (reconciled != 0 && reconciled != 1) {
			return Record{}, ErrState
		}
		var o recovery.Observation
		if json.Unmarshal([]byte(proof.String), &o) != nil || recovery.Assess(i, o) != recovery.ExactEvidence {
			return Record{}, ErrState
		}
		b, e := json.Marshal(o)
		if e != nil || !bytes.Equal(b, []byte(proof.String)) {
			return Record{}, ErrState
		}
		r.ProofDigest = completion.String
	default:
		return Record{}, ErrState
	}
	return r, nil
}
func (s *SQLStore) Lookup(ctx context.Context, id string) (Record, error) {
	if s == nil || ctx == nil || !reservation.ValidID(id) {
		return Record{}, ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn == nil {
		return Record{}, ErrState
	}
	return read(ctx, s.conn, id)
}

// PendingOperation is a read-only startup inventory, not permission to retry.
// A reservation from another operation type remains visible and blocked.
type PendingOperation struct {
	Operation, Repository string
	Phase                 reservation.Phase
	HasCheckpoint         bool
}

// Pending returns a complete bounded inventory or fails closed; it never
// silently truncates the set of unresolved writers or clears expired rows.
// A startup authority must call this before enabling any operation dispatch.
func (s *SQLStore) Pending(ctx context.Context, limit int) ([]PendingOperation, error) {
	if s == nil || ctx == nil || limit < 1 || limit > 1024 {
		return nil, ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn == nil {
		return nil, ErrState
	}
	rows, e := s.conn.QueryContext(ctx, pending, limit+1)
	if e != nil {
		return nil, ErrState
	}
	defer rows.Close()
	out := make([]PendingOperation, 0)
	for rows.Next() {
		var p PendingOperation
		var phase string
		var has int
		if len(out) >= limit || rows.Scan(&p.Operation, &p.Repository, &phase, &has) != nil || !reservation.ValidID(p.Operation) || !reservation.ValidRepository(p.Repository) || (has != 0 && has != 1) {
			return nil, ErrState
		}
		p.Phase = reservation.Phase(phase)
		if p.Phase != reservation.Held && p.Phase != reservation.Uncertain {
			return nil, ErrState
		}
		p.HasCheckpoint = has == 1
		out = append(out, p)
	}
	if rows.Err() != nil || rows.Close() != nil {
		return nil, ErrState
	}
	return out, nil
}

func (s *SQLStore) Quarantine(ctx context.Context, t Ticket) error {
	_, h, e := t.Payload()
	if e != nil {
		return e
	}
	return s.transact(ctx, func(tx *sql.Tx) error {
		r, e := read(ctx, tx, t.Intent.Operation)
		if e != nil || r.Ticket != t {
			return ErrState
		}
		if r.Phase == reservation.Uncertain {
			return nil
		}
		if r.Phase != reservation.Held {
			return ErrState
		}
		return one(ctx, tx, quarantine, identity(t, h)...)
	})
}
func (s *SQLStore) Confirm(ctx context.Context, t Ticket, o recovery.Observation, reconciled bool) error {
	_, h, e := t.Payload()
	if e != nil || recovery.Assess(t.Intent, o) != recovery.ExactEvidence {
		return ErrInvalid
	}
	b, e := json.Marshal(o)
	if e != nil {
		return ErrInvalid
	}
	proofHash := Digest(b)
	return s.transact(ctx, func(tx *sql.Tx) error {
		r, e := read(ctx, tx, t.Intent.Operation)
		if e != nil || r.Ticket != t || (r.Phase != reservation.Held && r.Phase != reservation.Uncertain) || (r.Phase == reservation.Uncertain && !reconciled) {
			return ErrState
		}
		if e := one(ctx, tx, insertProof, t.Intent.Operation, string(b), proofHash); e != nil {
			return e
		}
		n := 0
		if reconciled {
			n = 1
		}
		args := append([]any{proofHash, n}, identity(t, h)...)
		args = append(args, string(r.Phase))
		return one(ctx, tx, release, args...)
	})
}

var _ Store = (*SQLStore)(nil)
