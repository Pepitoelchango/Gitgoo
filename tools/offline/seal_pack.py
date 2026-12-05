"""Seal already-staged, provenance-reviewed bytes. Does not establish trust."""
import argparse
import hashlib
import json
from pathlib import Path
from verify_pack import REQUIRED, MAX_BYTES, MAX_MANIFEST, digest_file, inventory, verify


def seal(root):
    root = Path(root)
    files = inventory(root)
    if "manifest.json" in files or not REQUIRED <= set(files) or not any(k.startswith("payload/licenses/") for k in files):
        raise ValueError("incomplete staging or existing manifest")
    if sum(size for _, size in files.values()) > MAX_BYTES:
        raise ValueError("pack too large")
    entries = []
    for name, (p, size) in sorted(files.items()):
        if not name.startswith("payload/") or size < 1:
            raise ValueError("unexpected staged file")
        entries.append({"path": name, "size": size, "sha256": digest_file(p, size)})
    raw = (json.dumps({"schema": 1, "go": "1.27.4", "sqlite_driver": "modernc.org/sqlite@v1.64.0", "files": entries}, sort_keys=True, separators=(",", ":")) + "\n").encode()
    if len(raw) > MAX_MANIFEST:
        raise ValueError("manifest oversized")
    with (root / "manifest.json").open("xb") as f:
        f.write(raw)
    anchor = hashlib.sha256(raw).hexdigest()
    return verify(root, anchor)


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("staging", type=Path)
    a = p.parse_args()
    try:
        print(json.dumps(seal(a.staging), sort_keys=True))
    except (OSError, ValueError, TypeError):
        p.exit(1, "staging rejected; do not use partial pack\n")
