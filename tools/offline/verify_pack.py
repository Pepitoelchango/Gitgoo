"""Verify a prepared *directory* against an independently trusted manifest hash.

No network, execution, extraction, installation or state changes. Only run over
an isolated, non-concurrently-written input. Integrity is not publisher trust.
"""
import argparse
import hashlib
import json
import os
import re
import stat
from pathlib import Path

MAX_MANIFEST = 8 * 1024 * 1024
MAX_FILES = 20000
MAX_BYTES = 16 * 1024**3
HEX = re.compile(r"[0-9a-f]{64}\Z")
SEG = re.compile(r"[A-Za-z0-9_!+.@-]+\Z")
RESERVED = {"CON", "PRN", "AUX", "NUL", *(f"COM{i}" for i in range(1, 10)), *(f"LPT{i}" for i in range(1, 10))}
REQUIRED = {
    "payload/go/go1.27.4.linux-amd64.tar.gz",
    "payload/go/go1.27.4.windows-amd64.zip",
    "payload/probe/go.mod", "payload/probe/go.sum", "payload/probe/main.go",
    "payload/provenance.json", "payload/modules.json",
    "payload/proxy/modernc.org/sqlite/@v/v1.64.0.info",
    "payload/proxy/modernc.org/sqlite/@v/v1.64.0.mod",
    "payload/proxy/modernc.org/sqlite/@v/v1.64.0.zip",
}


def unique(pairs):
    obj = {}
    for key, val in pairs:
        if key in obj:
            raise ValueError("duplicate manifest key")
        obj[key] = val
    return obj


def clean(name):
    if not isinstance(name, str) or len(name) > 512:
        raise ValueError("invalid relative path")
    parts = name.split("/")
    if not parts or any(not SEG.fullmatch(p) or p in (".", "..") or p.endswith(".") or p.split(".")[0].upper() in RESERVED for p in parts):
        raise ValueError("invalid relative path")
    return name


def safe_stat(p):
    s = p.lstat()
    if stat.S_ISLNK(s.st_mode) or getattr(s, "st_file_attributes", 0) & 0x400:
        raise ValueError("links and reparse points are forbidden")
    return s


def inventory(root):
    root = root.absolute()
    # Reject linked ancestors too. The pack must be in a trusted staging area.
    for parent in reversed([root, *root.parents]):
        if not stat.S_ISDIR(safe_stat(parent).st_mode):
            raise ValueError("not a directory")
    files = {}
    folded = set()
    count = 0
    stack = [root]
    while stack:
        current = stack.pop()
        for p in current.iterdir():
            count += 1
            if count > MAX_FILES * 2:
                raise ValueError("entry limit exceeded")
            rel = clean(p.relative_to(root).as_posix())
            k = rel.casefold()
            if k in folded:
                raise ValueError("case-insensitive path collision")
            folded.add(k)
            s = safe_stat(p)
            if stat.S_ISDIR(s.st_mode):
                stack.append(p)
            elif stat.S_ISREG(s.st_mode) and s.st_nlink == 1:
                files[rel] = (p, s.st_size)
                if len(files) > MAX_FILES:
                    raise ValueError("file limit exceeded")
            else:
                raise ValueError("not a regular single-link file")
    return files


def digest_file(p, expected_size):
    h = hashlib.sha256()
    count = 0
    with p.open("rb") as f:
        while chunk := f.read(1024 * 1024):
            count += len(chunk)
            if count > expected_size:
                raise ValueError("file grew during verification")
            h.update(chunk)
    if count != expected_size:
        raise ValueError("file size changed")
    return h.hexdigest()


def verify(root, trusted_sha):
    if not isinstance(trusted_sha, str) or not HEX.fullmatch(trusted_sha):
        raise ValueError("independent manifest SHA-256 required")
    files = inventory(Path(root))
    manifest, size = files.pop("manifest.json", (None, 0))
    if manifest is None or not 0 < size <= MAX_MANIFEST:
        raise ValueError("manifest missing or oversized")
    raw = manifest.read_bytes()
    if len(raw) != size or hashlib.sha256(raw).hexdigest() != trusted_sha:
        raise ValueError("manifest digest mismatch")
    data = json.loads(raw, object_pairs_hook=unique)
    if not isinstance(data, dict) or set(data) != {"schema", "go", "sqlite_driver", "files"} or type(data["schema"]) is not int or data["schema"] != 1 or data["go"] != "1.27.4" or data["sqlite_driver"] != "modernc.org/sqlite@v1.64.0":
        raise ValueError("unsupported manifest or candidate versions")
    entries = data["files"]
    if not isinstance(entries, list) or not 0 < len(entries) <= MAX_FILES:
        raise ValueError("invalid manifest inventory")
    expected = {}
    total = 0
    for item in entries:
        if not isinstance(item, dict) or set(item) != {"path", "size", "sha256"}:
            raise ValueError("invalid manifest entry")
        name = clean(item["path"])
        size, sha = item["size"], item["sha256"]
        if not name.startswith("payload/") or name in expected or type(size) is not int or size < 1 or not isinstance(sha, str) or not HEX.fullmatch(sha):
            raise ValueError("invalid manifest file")
        total += size
        if total > MAX_BYTES:
            raise ValueError("pack too large")
        expected[name] = (size, sha)
    if set(expected) != set(files) or not REQUIRED <= set(expected):
        raise ValueError("pack inventory missing or extra files")
    if not any(p.startswith("payload/licenses/") for p in expected):
        raise ValueError("license evidence missing")
    for name, (size, sha) in expected.items():
        p, actual_size = files[name]
        if size != actual_size or digest_file(p, size) != sha:
            raise ValueError("payload size or digest mismatch")
    return {"status": "integrity_verified_only", "files": len(expected), "bytes": total,
            "manifest_sha256": trusted_sha, "go": data["go"], "sqlite_driver": data["sqlite_driver"]}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("pack", type=Path)
    parser.add_argument("--trusted-manifest-sha256", required=True)
    args = parser.parse_args()
    try:
        print(json.dumps(verify(args.pack, args.trusted_manifest_sha256), sort_keys=True))
    except (OSError, ValueError, TypeError, RecursionError):
        # Avoid leaking paths, archive content or configuration.
        parser.exit(1, "offline pack rejected; inspect trusted staging input\n")


if __name__ == "__main__":
    main()
