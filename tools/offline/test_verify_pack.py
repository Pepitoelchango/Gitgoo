import hashlib
import json
import os
import tempfile
import unittest
from pathlib import Path
from verify_pack import REQUIRED, verify
from seal_pack import seal


class OfflineVerification(unittest.TestCase):
    def setUp(self):
        # Synthetic placeholder bytes ONLY; these are not toolchain artifacts.
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name).resolve()
        self.items = []
        for name in sorted(REQUIRED | {"payload/licenses/fixture.txt"}):
            p = self.root / name
            p.parent.mkdir(parents=True, exist_ok=True)
            b = ("synthetic fixture " + name).encode()
            p.write_bytes(b)
            self.items.append({"path": name, "size": len(b), "sha256": hashlib.sha256(b).hexdigest()})
        self.data = {"schema": 1, "go": "1.27.4", "sqlite_driver": "modernc.org/sqlite@v1.64.0", "files": self.items}
        self.seal()

    def seal(self):
        b = json.dumps(self.data, sort_keys=True).encode()
        (self.root / "manifest.json").write_bytes(b)
        self.sha = hashlib.sha256(b).hexdigest()

    def reject(self):
        with self.assertRaises((ValueError, OSError)):
            verify(self.root, self.sha)

    def test_valid(self):
        self.assertEqual(verify(self.root, self.sha)["status"], "integrity_verified_only")

    def test_seal_reproducible_and_no_overwrite(self):
        (self.root / "manifest.json").unlink()
        first = seal(self.root)
        raw = (self.root / "manifest.json").read_bytes()
        with self.assertRaises(ValueError):
            seal(self.root)
        self.assertEqual((self.root / "manifest.json").read_bytes(), raw)
        (self.root / "manifest.json").unlink()
        self.assertEqual(seal(self.root), first)

    def test_wrong_anchor(self):
        self.sha = "0" * 64
        self.reject()

    def test_payload_tampered_same_size(self):
        p = self.root / self.items[0]["path"]
        p.write_bytes(b"x" * p.stat().st_size)
        self.reject()

    def test_extra_file(self):
        (self.root / "extra").write_bytes(b"x")
        self.reject()

    def test_missing_file(self):
        (self.root / self.items[0]["path"]).unlink()
        self.reject()

    def test_required_probe_source_even_with_valid_anchor(self):
        name = "payload/probe/main.go"
        (self.root / name).unlink()
        self.data["files"] = [item for item in self.items if item["path"] != name]
        self.seal()
        self.reject()

    def test_duplicate_path(self):
        self.items.append(self.items[0].copy())
        self.seal()
        self.reject()

    def test_traversal(self):
        self.items[0]["path"] = "payload/../outside"
        self.seal()
        self.reject()

    def test_candidate_downgrade(self):
        self.data["go"] = "1.23.2"
        self.seal()
        self.reject()

    def test_symlink(self):
        try:
            (self.root / "link").symlink_to(self.root / "manifest.json")
        except OSError:
            self.skipTest("symlinks not available to test account")
        self.reject()

    def test_hardlink(self):
        try:
            os.link(self.root / "manifest.json", self.root / "linked")
        except OSError:
            self.skipTest("hardlinks unavailable")
        self.reject()

    def test_case_collision(self):
        p = self.root / "extra"
        p.write_bytes(b"x")
        q = self.root / "EXTRA"
        if q.exists():
            self.skipTest("case-insensitive filesystem disallows separate fixture")
        q.write_bytes(b"x")
        self.reject()

    def test_duplicate_json_key(self):
        p = self.root / "manifest.json"
        b = b'{"schema":1,' + p.read_bytes()[1:]
        p.write_bytes(b)
        self.sha = hashlib.sha256(b).hexdigest()
        self.reject()


if __name__ == "__main__":
    unittest.main(verbosity=2)
