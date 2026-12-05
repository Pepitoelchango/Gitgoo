"""Exact SQL used by Go checkpoint adapter, executed by local Python SQLite.
No Go driver, actual Git effect, power-loss or Windows-native credit.
"""
import hashlib
import json
import os
import pathlib
import re
import secrets
import sqlite3
import subprocess
import sys
import tempfile
import threading
import platform
import unittest

HERE = pathlib.Path(__file__).parent
GO = (HERE.parent / 'internal/checkpoint/sqlstore.go').read_text()
SQL = dict(re.findall(r'^const (\w+) = `([^`]+)`$', GO, re.M))
assert set(SQL) == {'insertReservation', 'insertIntent', 'lookup', 'quarantine', 'insertProof', 'release', 'pending'}
REPO, OTHER = 'a'*64, 'b'*64
OWNER, EPOCH = 'c'*32, 'd'*32
DEADLINE = 2_000_000_000

def compact(x):
    return json.dumps(x, separators=(',', ':'))

def digest(x):
    return hashlib.sha256(x.encode()).hexdigest()

def op(n):
    return f'{n:032x}'

def ticket(n=1, repo=REPO):
    intent = compact(dict(version=1, operation=op(n), repository=repo,
                         ref='refs/gitautosync/checkpoints/recovery-lab', old='0'*40,
                         base='1'*40, staged_commit='2'*40, staged_tree='3'*40,
                         commit='4'*40, tree='5'*40))
    return (op(n), repo, OWNER, EPOCH, digest(intent), DEADLINE), intent

def observation(intent):
    x = json.loads(intent)
    return compact(dict(Repository=x['repository'], Ref=x['ref'], Commit=x['commit'], Tree=x['tree'],
                        StagedCommit=x['staged_commit'], StagedTree=x['staged_tree'], Base=x['base'],
                        Present=True, Complete=True, Returned=True))

def connection(path):
    db = sqlite3.connect(path, timeout=5)
    db.execute('PRAGMA foreign_keys=ON')
    assert db.execute('PRAGMA foreign_keys').fetchone() == (1,)
    assert db.execute('PRAGMA journal_mode').fetchone() == ('delete',)
    assert db.execute('PRAGMA synchronous').fetchone()[0] >= 2
    return db

def start(db, key, intent):
    db.execute(SQL['insertReservation'], key)
    db.execute(SQL['insertIntent'], (key[0], intent))

def release(db, key, intent, phase='held', reconciled=0):
    proof = observation(intent)
    db.execute(SQL['insertProof'], (key[0], proof, digest(proof)))
    n = db.execute(SQL['release'], (digest(proof), reconciled, *key, phase)).rowcount
    if n != 1:
        raise RuntimeError('conditional transition did not affect exactly one row')

class CheckpointSQL(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.path = pathlib.Path(self.tmp.name) / 'fixture.db'
        self.db = connection(self.path)
        self.addCleanup(lambda: self.db.close())
        for n in range(1,4):
            self.db.executescript((HERE / f'm00{n}.sql').read_text())
            self.assertEqual(self.db.execute('PRAGMA user_version').fetchone(), (n,))
        self.db.executemany('INSERT INTO lab_repositories VALUES (?)', [(REPO,), (OTHER,)])
        self.db.commit()

    def row(self, n=1):
        return self.db.execute(SQL['lookup'], (op(n),)).fetchone()

    def reopen(self):
        self.db.close()
        self.db = connection(self.path)
        self.assertEqual(self.db.execute('PRAGMA integrity_check').fetchone(), ('ok',))
        self.assertEqual(self.db.execute('PRAGMA foreign_key_check').fetchall(), [])

    def test_atomic_begin_and_replay(self):
        key, intent = ticket()
        with self.db:
            start(self.db, key, intent)
        self.reopen()
        row = self.row()
        self.assertEqual(row[:7], (REPO, OWNER, EPOCH, digest(intent), DEADLINE, 'held', intent))
        self.assertEqual(row[7:], (None, 0, None, None))
        for n in (1, 2):
            with self.assertRaises(sqlite3.IntegrityError), self.db:
                start(self.db, *ticket(n))
        with self.db:
            start(self.db, *ticket(3, OTHER))

    def test_failed_intent_rolls_back_reservation(self):
        key, intent = ticket()
        with self.assertRaises(sqlite3.IntegrityError), self.db:
            start(self.db, key, intent.replace(REPO, OTHER))
        self.assertIsNone(self.row())
        self.assertEqual(self.db.execute('SELECT count(*) FROM lab_reservations').fetchone(), (0,))

    def test_identity_and_reconcile(self):
        key, intent = ticket()
        with self.db:
            start(self.db, key, intent)
            wrong = (key[0],key[1],EPOCH,key[3],key[4],key[5])
            self.assertEqual(self.db.execute(SQL['quarantine'], wrong).rowcount, 0)
            self.assertEqual(self.db.execute(SQL['quarantine'], key).rowcount, 1)
        with self.assertRaises(sqlite3.IntegrityError), self.db:
            release(self.db, key, intent, phase='uncertain')
        self.assertEqual(self.row()[5], 'uncertain')
        self.assertIsNone(self.row()[9])
        with self.db:
            release(self.db, key, intent, phase='uncertain', reconciled=1)
        self.reopen()
        self.assertEqual(self.row()[5], 'released')
        self.assertEqual(self.row()[7:], (digest(observation(intent)),1,observation(intent),digest(observation(intent))))
        with self.db:
            start(self.db, *ticket(2))
        self.assertEqual(self.db.execute(SQL['quarantine'], key).rowcount, 0)

    def test_proof_mismatch_or_absent(self):
        key, intent = ticket()
        with self.db:
            start(self.db, key, intent)
        proof = json.loads(observation(intent))
        with self.assertRaises(sqlite3.IntegrityError), self.db:
            self.db.execute(SQL['release'], ('e'*64, 0, *key, 'held'))
        for field in proof:
            with self.subTest(field=field):
                bad = dict(proof)
                bad[field] = False if isinstance(bad[field], bool) else 'wrong'
                with self.assertRaises(sqlite3.IntegrityError), self.db:
                    self.db.execute(SQL['insertProof'], (key[0], compact(bad), digest(compact(bad))))
        with self.db:
            release(self.db, key, intent)
        self.assertEqual(self.row()[5], 'released')

    def test_immutable_and_no_replace(self):
        key, intent = ticket()
        with self.db:
            start(self.db, key, intent)
            release(self.db, key, intent)
        proof = observation(intent)
        for sql, params in [
            ('UPDATE lab_checkpoint_intents SET intent_json=? WHERE operation_id=?', (intent,key[0])),
            ('DELETE FROM lab_checkpoint_intents WHERE operation_id=?', (key[0],)),
            ('UPDATE lab_checkpoint_proofs SET proof_digest=? WHERE operation_id=?', (digest(proof),key[0])),
            ('DELETE FROM lab_checkpoint_proofs WHERE operation_id=?', (key[0],)),
            (SQL['insertIntent'].replace('INSERT INTO','INSERT OR REPLACE INTO'), (key[0],intent)),
            (SQL['insertProof'].replace('INSERT INTO','INSERT OR REPLACE INTO'), (key[0],proof,digest(proof)))
        ]:
            with self.subTest(sql=sql), self.assertRaises(sqlite3.IntegrityError), self.db:
                self.db.execute(sql, params)
        self.assertEqual(self.row()[5], 'released')

    def test_incorrect_release_rolls_back_proof(self):
        key, intent = ticket()
        with self.db:
            start(self.db, key, intent)
        wrong = (key[0],key[1],EPOCH,key[3],key[4],key[5])
        with self.assertRaises(RuntimeError), self.db:
            release(self.db, wrong, intent)
        self.assertEqual(self.row()[5], 'held')
        self.assertIsNone(self.row()[9])

    def test_startup_inventory_includes_unknown_reservation(self):
        key, intent = ticket()
        with self.db:
            start(self.db, key, intent)
            self.db.execute(SQL['quarantine'], key)
            # A legacy/other-kind active reservation must not disappear.
            self.db.execute(SQL['insertReservation'], ticket(2, OTHER)[0])
        self.reopen()
        rows = self.db.execute(SQL['pending'], (3,)).fetchall()
        self.assertEqual(rows, [(op(1), REPO, 'uncertain', 1), (op(2), OTHER, 'held', 0)])
        # Adapter requests limit+1 to detect overflow, never silently truncates.
        self.assertEqual(len(self.db.execute(SQL['pending'], (2,)).fetchall()), 2)
        with self.db:
            release(self.db, key, intent, phase='uncertain', reconciled=1)
        self.assertEqual(self.db.execute(SQL['pending'], (3,)).fetchall(), [(op(2), OTHER, 'held', 0)])

    @unittest.skipUnless(platform.system() == 'Linux' and pathlib.Path('/usr/bin/git').is_file(), 'Linux synthetic Git only; not Windows-native evidence')
    def test_git_and_sqlite_crash_boundary(self):
        # Two new repos, no inherited Git config, no remote, no external input.
        # Python drives the exact SQL and real Git; this is not a Go-driver test.
        child = """import json,sqlite3,subprocess,sys,time
p,steps,repo,ref,head,old,mode=sys.argv[1:]
db=sqlite3.connect(p);db.execute('PRAGMA foreign_keys=ON');db.execute('BEGIN IMMEDIATE')
for sql,args in json.loads(steps): db.execute(sql,args)
db.commit()
if mode=='after': subprocess.run(['/usr/bin/git','-c','core.hooksPath=/dev/null','-c','protocol.allow=never','update-ref',ref,head,old],cwd=repo,check=True,stdout=subprocess.DEVNULL,stderr=subprocess.PIPE)
print('ready',flush=True);time.sleep(60)
"""
        for n, mode in [(11, 'before'), (12, 'after')]:
            with self.subTest(mode=mode):
                root = pathlib.Path(self.tmp.name) / mode
                root.mkdir()
                repo = root / 'repo space'
                repo.mkdir()
                home = root / 'home'
                home.mkdir()
                hooks = root / 'hooks'
                hooks.mkdir()
                template = root / 'template'
                template.mkdir()
                env = {'PATH':'/usr/bin:/bin','HOME':str(home),'XDG_CONFIG_HOME':str(home),
                       'LC_ALL':'C','GIT_CONFIG_NOSYSTEM':'1','GIT_CONFIG_GLOBAL':'/dev/null',
                       'GIT_TERMINAL_PROMPT':'0','GIT_OPTIONAL_LOCKS':'0',
                       'GIT_AUTHOR_DATE':'2026-12-05T00:00:00Z','GIT_COMMITTER_DATE':'2026-12-05T00:00:00Z'}
                def git(*args, index=None, check=True):
                    e = env.copy()
                    if index is not None: e['GIT_INDEX_FILE'] = str(index)
                    return subprocess.run(['/usr/bin/git','-c','core.hooksPath='+str(hooks),
                                           '-c','protocol.allow=never','-c','credential.helper=',
                                           '-c','core.autocrlf=false','-c','commit.gpgSign=false',
                                           '-c','user.name=GitAutoSync Lab','-c','user.email=lab@example.invalid',*args],
                                          cwd=repo,env=e,check=check,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=5)
                def oid(*args,index=None): return git(*args,index=index).stdout.decode().strip()
                git('init','--object-format=sha1','--initial-branch=main','--template='+str(template))
                f=repo/'dual.txt'
                f.write_text('base\n');git('add','--','dual.txt');git('commit','-m','base')
                base=oid('rev-parse','HEAD');f.write_text('staged\n');git('add','--','dual.txt');f.write_text('working\n')
                idx=repo/'.git'/'index';before=idx.read_bytes();status=git('status','--porcelain=v1','-z').stdout
                stage=root/'stage.index';stage.write_bytes(before)
                st=oid('write-tree',index=stage);sc=oid('commit-tree',st,'-p',base,'-m','stage',index=stage)
                work=root/'work.index';git('read-tree',base,index=work);git('add','--','dual.txt',index=work)
                wt=oid('write-tree',index=work);wc=oid('commit-tree',wt,'-p',sc,'-m','work',index=work)
                marker=root/'identity';marker.write_text(secrets.token_hex(16))
                def identity(): return digest(oid('rev-parse','--path-format=absolute','--git-common-dir')+'\0'+marker.read_text())
                rid=identity();ref='refs/gitautosync/checkpoints/recovery-lab';old='0'*40
                intent=compact(dict(version=1,operation=op(n),repository=rid,ref=ref,old=old,
                                    base=base,staged_commit=sc,staged_tree=st,commit=wc,tree=wt))
                key=(op(n),rid,OWNER,EPOCH,digest(intent),DEADLINE)
                with self.db: self.db.execute('INSERT INTO lab_repositories VALUES (?)',(rid,))
                steps=[(SQL['insertReservation'],key),(SQL['insertIntent'],(key[0],intent))]
                p=subprocess.Popen([sys.executable,'-c',child,str(self.path),json.dumps(steps),str(repo),ref,wc,old,mode],
                                   env=env,stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True)
                ready=[];reader=threading.Thread(target=lambda:ready.append(p.stdout.readline()));reader.start()
                try:
                    reader.join(5);self.assertEqual(ready,['ready\n']);self.assertIsNone(p.poll())
                finally:
                    if p.poll() is None:p.kill()
                    p.wait(timeout=5);reader.join(5);p.stdout.close();p.stderr.close()
                self.assertNotEqual(p.returncode,0);self.reopen()
                self.assertEqual(self.row(n)[5],'held')
                with self.db:self.assertEqual(self.db.execute(SQL['quarantine'],key).rowcount,1)
                seen=git('rev-parse','--verify',ref,check=False)
                if mode=='before':
                    self.assertNotEqual(seen.returncode,0)
                    # Absence is not permission to re-execute; hold for review.
                    self.assertEqual(self.row(n)[5],'uncertain')
                else:
                    self.assertEqual(seen.returncode,0)
                    commit=seen.stdout.decode().strip()
                    observed=compact(dict(Repository=identity(),Ref=ref,Commit=commit,
                                          Tree=oid('rev-parse',commit+'^{tree}'),StagedCommit=oid('rev-parse',commit+'^'),
                                          StagedTree=oid('rev-parse',commit+'^^{tree}'),Base=oid('rev-parse',commit+'^^'),
                                          Present=True,Complete=True,Returned=True))
                    self.assertEqual(observed,observation(intent))
                    # Use only the actual observed bytes as durable proof.
                    with self.db:
                        self.db.execute(SQL['insertProof'],(key[0],observed,digest(observed)))
                        self.assertEqual(self.db.execute(SQL['release'],(digest(observed),1,*key,'uncertain')).rowcount,1)
                    self.reopen();self.assertEqual(self.row(n)[5],'released')
                    self.assertEqual(self.row(n)[9],observed)
                self.assertEqual(oid('rev-parse','HEAD'),base)
                self.assertEqual(oid('symbolic-ref','HEAD'),'refs/heads/main')
                self.assertEqual(idx.read_bytes(),before)
                self.assertEqual(git('status','--porcelain=v1','-z').stdout,status)
                self.assertEqual(f.read_text(),'working\n')

    def test_process_kill_at_transaction_boundaries(self):
        key, intent = ticket()
        proof = observation(intent)
        # Child executes the exact adapter statements and pauses at an explicit
        # barrier. A parent kill is real process death, not simulated power loss.
        code = '''import sqlite3,sys,json,time
p,steps,commit=sys.argv[1:]
db=sqlite3.connect(p);db.execute('PRAGMA foreign_keys=ON');db.execute('BEGIN IMMEDIATE')
for sql,args in json.loads(steps):
 db.execute(sql,args)
if commit=='yes': db.commit()
print('ready',flush=True);time.sleep(60)
'''
        begin = [(SQL['insertReservation'],key),(SQL['insertIntent'],(key[0],intent))]
        finish = [(SQL['insertProof'],(key[0],proof,digest(proof))),(SQL['release'],(digest(proof),0,*key,'held'))]
        cases = [(begin[:1],False,None),(begin,False,None),(begin,True,'held'),(finish[:1],False,'held'),(finish,False,'held'),(finish,True,'released')]
        for ix,(steps,commit,expected) in enumerate(cases):
            with self.subTest(boundary=ix):
                p = subprocess.Popen([sys.executable,'-c',code,str(self.path),json.dumps(steps),'yes' if commit else 'no'],stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True)
                ready=[]
                reader=threading.Thread(target=lambda:ready.append(p.stdout.readline()))
                reader.start()
                try:
                    reader.join(5)
                    self.assertEqual(ready,['ready\n'])
                    self.assertIsNone(p.poll())
                finally:
                    if p.poll() is None:
                        p.kill()
                    p.wait(timeout=5)
                    reader.join(5)
                    p.stdout.close();p.stderr.close()
                self.reopen()
                row=self.row()
                if expected is None:
                    self.assertIsNone(row)
                    self.assertEqual(self.db.execute('SELECT count(*) FROM lab_reservations').fetchone(),(0,))
                else:
                    self.assertEqual(row[5],expected)
                    self.assertEqual(row[9],proof if expected=='released' else None)

if __name__ == '__main__':
    print('SQLite runtime:',sqlite3.sqlite_version,flush=True)
    unittest.main(verbosity=2)
