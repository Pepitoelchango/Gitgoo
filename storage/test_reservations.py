"""Disposable SQLite contract tests using Python's installed SQLite only.
No Go driver, WAL, external Git or production migration is exercised.
"""
import contextlib
import pathlib
import sqlite3
import subprocess
import sys
import tempfile
import threading
import unittest

HERE = pathlib.Path(__file__).parent
REPO, OTHER = 'a' * 64, 'b' * 64
OWNER, EPOCH = 'c' * 32, 'd' * 32
DIGEST, PROOF = 'e' * 64, 'f' * 64
INSERT = "INSERT INTO lab_reservations(operation_id,repository_id,owner_id,epoch,payload_digest,deadline,phase) VALUES (?,?,?,?,?,?,'held')"

def connect(path):
    db = sqlite3.connect(path, timeout=5)
    db.execute('PRAGMA foreign_keys=ON')
    # Verify existing mode, do not silently toggle it.
    if db.execute('PRAGMA journal_mode').fetchone() != ('delete',):
        db.close()
        raise RuntimeError('unexpected journal mode')
    return db

def op(n):
    return f'{n:032x}'

def insert(db, n, repo=REPO):
    db.execute(INSERT, (op(n), repo, OWNER, EPOCH, DIGEST, 1))

def complete(db, n, owner=OWNER, epoch=EPOCH, reconciled=0):
    # The database's constraints do not authenticate callers. The actual adapter
    # must verify complete trusted identity and evidence, then use a conditional
    # transition in a transaction and require one changed row.
    return db.execute("UPDATE lab_reservations SET phase='released',completion_digest=?,reconciled=? WHERE operation_id=? AND repository_id=? AND owner_id=? AND epoch=? AND payload_digest=? AND deadline=? AND phase IN ('held','uncertain')",
                      (PROOF, reconciled, op(n), REPO, owner, epoch, DIGEST, 1)).rowcount

class ReservationSchema(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.path = pathlib.Path(self.tmp.name) / 'fixture.db'
        self.db = connect(self.path)
        self.addCleanup(lambda: self.db.close())
        self.db.executescript((HERE / 'm001.sql').read_text())
        self.assertEqual(self.db.execute('PRAGMA user_version').fetchone(), (1,))
        self.db.executescript((HERE / 'm002.sql').read_text())
        self.assertEqual(self.db.execute('PRAGMA user_version').fetchone(), (2,))
        self.db.executemany('INSERT INTO lab_repositories VALUES (?)', [(REPO,), (OTHER,)])
        self.db.commit()

    def reopen(self):
        self.db.close()
        self.db = connect(self.path)
        self.assertEqual(self.db.execute('PRAGMA integrity_check').fetchone(), ('ok',))
        self.assertEqual(self.db.execute('PRAGMA foreign_key_check').fetchall(), [])

    def test_reopen_retains_active_and_uncertain(self):
        insert(self.db, 1)
        self.db.execute("UPDATE lab_reservations SET phase='uncertain' WHERE operation_id=?", (op(1),))
        self.db.commit()
        self.reopen()
        with self.assertRaises(sqlite3.IntegrityError):
            insert(self.db, 2)  # deadline is already ancient but still held
        insert(self.db, 3, OTHER)
        self.assertEqual(self.db.execute('SELECT phase FROM lab_reservations WHERE operation_id=?', (op(1),)).fetchone(), ('uncertain',))
        self.db.rollback()

    def test_exact_owner_and_reconciliation(self):
        insert(self.db, 1)
        self.db.execute("UPDATE lab_reservations SET phase='uncertain' WHERE operation_id=?", (op(1),))
        self.assertEqual(complete(self.db, 1, owner=EPOCH, reconciled=1), 0)
        self.assertEqual(complete(self.db, 1, epoch=OWNER, reconciled=1), 0)
        with self.assertRaises(sqlite3.IntegrityError):
            complete(self.db, 1)
        self.assertEqual(complete(self.db, 1, reconciled=1), 1)
        insert(self.db, 2)
        self.assertEqual(complete(self.db, 1, reconciled=1), 0)
        self.db.commit()
        self.reopen()
        self.assertEqual(self.db.execute('SELECT phase FROM lab_reservations ORDER BY operation_id').fetchall(), [('released',), ('held',)])

    def test_reject_tampering_and_replay(self):
        insert(self.db, 1)
        for field, value in [('owner_id', EPOCH), ('repository_id', OTHER), ('operation_id', op(2)), ('payload_digest', PROOF), ('deadline', 2), ('epoch', OWNER)]:
            with self.subTest(field=field), self.assertRaises(sqlite3.IntegrityError):
                self.db.execute(f'UPDATE lab_reservations SET {field}=? WHERE operation_id=?', (value, op(1)))
        with self.assertRaises(sqlite3.IntegrityError):
            self.db.execute("UPDATE lab_reservations SET phase='released' WHERE operation_id=?", (op(1),))
        self.assertEqual(complete(self.db, 1), 1)
        with self.assertRaises(sqlite3.IntegrityError):
            insert(self.db, 1)
        with self.assertRaises(sqlite3.IntegrityError):
            self.db.execute('DELETE FROM lab_reservations WHERE operation_id=?', (op(1),))
        with self.assertRaises(sqlite3.IntegrityError):
            self.db.execute("UPDATE lab_reservations SET phase='held',completion_digest=NULL WHERE operation_id=?", (op(1),))

    def test_replace_cannot_bypass_history_or_active_uniqueness(self):
        insert(self.db, 1)
        replace = INSERT.replace('INSERT INTO', 'INSERT OR REPLACE INTO', 1)
        for n in (1, 2):
            with self.assertRaises(sqlite3.IntegrityError):
                self.db.execute(replace, (op(n), REPO, OWNER, EPOCH, DIGEST, 1))
        self.assertEqual(complete(self.db, 1), 1)
        with self.assertRaises(sqlite3.IntegrityError):
            self.db.execute(replace, (op(1), REPO, OWNER, EPOCH, DIGEST, 1))
        self.assertEqual(self.db.execute('SELECT phase FROM lab_reservations').fetchall(), [('released',)])

    def test_reject_orphan_and_malformed_identity(self):
        with self.assertRaises(sqlite3.IntegrityError):
            insert(self.db, 1, '1' * 64)
        for invalid in ('0' * 32, op(1)+'\x00', 'g'*32, 'A'*32):
            with self.subTest(invalid=repr(invalid)), self.assertRaises(sqlite3.IntegrityError):
                self.db.execute(INSERT, (invalid, REPO, OWNER, EPOCH, DIGEST, 1))
        with self.assertRaises(sqlite3.IntegrityError):
            self.db.execute('INSERT INTO lab_repositories VALUES (?)', ('1'*64+'\x00',))
        with self.assertRaises(sqlite3.IntegrityError):
            self.db.execute("INSERT INTO lab_reservations(operation_id,repository_id,owner_id,epoch,payload_digest,deadline,phase) VALUES (?,?,?,?,?,?,'uncertain')", (op(2), REPO, OWNER, EPOCH, DIGEST, 1))

    def test_two_connections_one_winner(self):
        barrier = threading.Barrier(2, timeout=5)
        outcomes = []
        def competitor(n):
            try:
                with contextlib.closing(connect(self.path)) as db:
                    barrier.wait()
                    try:
                        db.execute('BEGIN IMMEDIATE')
                        insert(db, n)
                        db.commit()
                        outcomes.append('held')
                    except sqlite3.IntegrityError:
                        db.rollback()
                        outcomes.append('blocked')
            except Exception as e:
                outcomes.append(type(e).__name__)
        ts = [threading.Thread(target=competitor, args=(n,)) for n in (1, 2)]
        for t in ts:
            t.start()
        for t in ts:
            t.join(10)
            self.assertFalse(t.is_alive())
        self.assertCountEqual(outcomes, ['held', 'blocked'])
        self.assertEqual(self.db.execute('SELECT count(*) FROM lab_reservations').fetchone(), (1,))

    def test_process_death_before_and_after_commit(self):
        # Kill only this disposable Python writer after a controlled barrier.
        # Process death is not power loss or evidence for the missing Go driver.
        code = '''import sqlite3,sys,time
p,sql,*args=sys.argv[1:]
db=sqlite3.connect(p); db.execute('PRAGMA foreign_keys=ON'); db.execute('BEGIN IMMEDIATE')
db.execute(sql, tuple(args[:5])+(int(args[5]),))
if args[6]=='commit': db.commit()
print('ready',flush=True)
time.sleep(60)
'''
        for mode, n, expected in [('uncommitted', 1, 0), ('commit', 2, 1)]:
            with self.subTest(mode=mode):
                # Child writes a marker before sleeping. Use a reader thread to
                # bound the wait and kill on any unexpected response.
                p = subprocess.Popen([sys.executable, '-c', code, str(self.path), INSERT, op(n), REPO, OWNER, EPOCH, DIGEST, '1', mode], stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
                ready = []
                reader = threading.Thread(target=lambda: ready.append(p.stdout.readline()))
                reader.start()
                try:
                    reader.join(5)
                    self.assertEqual(ready, ['ready\n'])
                    self.assertIsNone(p.poll())
                finally:
                    if p.poll() is None:
                        p.kill()
                    p.wait(timeout=5)
                    reader.join(5)
                    p.stdout.close()
                    p.stderr.close()
                self.assertNotEqual(p.returncode, 0)
                self.reopen()
                self.assertEqual(self.db.execute('SELECT count(*) FROM lab_reservations').fetchone(), (expected,))
        self.assertEqual(self.db.execute('SELECT phase FROM lab_reservations').fetchone(), ('held',))
        with self.assertRaises(sqlite3.IntegrityError):
            insert(self.db, 3)

if __name__ == '__main__':
    print('SQLite runtime:', sqlite3.sqlite_version, flush=True)
    unittest.main(verbosity=2)
