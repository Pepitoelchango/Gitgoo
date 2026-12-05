"""Local SQLite SQL experiment only: never the Go runtime or real project data."""
import pathlib, sqlite3, tempfile, unittest
SQL=pathlib.Path(__file__).with_name('m001.sql').read_text()
class Schema(unittest.TestCase):
    def setUp(self):
        self.tmp=tempfile.TemporaryDirectory()
        self.path=pathlib.Path(self.tmp.name)/'fixture.db'
        self.db=sqlite3.connect(self.path)
        self.db.execute('PRAGMA foreign_keys=ON')
        self.db.executescript(SQL)
    def tearDown(self):
        self.db.close(); self.tmp.cleanup()
    def test_defaults_and_reopen(self):
        self.db.execute("INSERT INTO lab_projects VALUES ('lab-a','fixture')")
        self.db.execute("INSERT INTO lab_policies(project_id) VALUES ('lab-a')")
        self.db.commit(); self.db.close(); self.db=sqlite3.connect(self.path)
        self.assertEqual(self.db.execute('SELECT automation,remote FROM lab_policies').fetchone(),(0,0))
        self.assertEqual(self.db.execute('PRAGMA user_version').fetchone(),(1,))
        self.assertEqual(self.db.execute('PRAGMA integrity_check').fetchone(),('ok',))
        self.assertEqual(self.db.execute('PRAGMA journal_mode').fetchone(),('delete',))
    def test_reject_enable(self):
        self.db.execute("INSERT INTO lab_projects VALUES ('lab-a','fixture')")
        for flags in [(1,0),(0,1),(-1,0),(0,None)]:
            with self.assertRaises(sqlite3.IntegrityError):
                self.db.execute("INSERT INTO lab_policies VALUES ('lab-a',?,?)",flags)
    def test_reject_orphan(self):
        with self.assertRaises(sqlite3.IntegrityError):
            self.db.execute("INSERT INTO lab_policies(project_id) VALUES ('missing')")
    def test_duplicate_identity(self):
        self.db.execute("INSERT INTO lab_projects VALUES ('lab-a','fixture')")
        with self.assertRaises(sqlite3.IntegrityError):
            self.db.execute("INSERT INTO lab_projects VALUES ('lab-a','different')")
    def test_rollback(self):
        self.db.execute("INSERT INTO lab_projects VALUES ('lab-a','fixture')")
        self.db.rollback()
        self.assertEqual(self.db.execute('SELECT count(*) FROM lab_projects').fetchone(),(0,))
if __name__=='__main__':
    print('SQLite runtime:',sqlite3.sqlite_version,flush=True)
    unittest.main(verbosity=2)
