"""Fetch or verify just the pinned amd64 files. Never install a package."""
import argparse
import hashlib
from pathlib import Path
import re
import subprocess
import sys

LOCK = Path(__file__).with_name("debian.tsv")


def entries():
    seen = set()
    for line in LOCK.read_text().splitlines():
        name, suite, n, digest, filename = line.split("\t")
        if (name in seen or suite not in ("bookworm", "trixie")
                or not re.fullmatch(r"[a-z0-9][a-z0-9.+-]+", name)
                or not re.fullmatch(r"pool/(main|non-free-firmware)/[a-z0-9.+/-]+/[a-zA-Z0-9~._+-]+_(amd64|all)\.deb", filename)
                or ".." in filename or not re.fullmatch(r"[a-f0-9]{64}", digest)):
            raise ValueError(line)
        seen.add(name)
        yield name, int(n), digest, filename


def verify(p, size, digest):
    if not p.is_file() or p.stat().st_size != size:
        return False
    with p.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest() == digest


def fetch(dest, download):
    dest.mkdir(exist_ok=True, parents=True)
    failed = []
    for name, size, sha, filename in entries():
        p = dest / (name + ".deb")
        if verify(p, size, sha):
            continue
        if not download or p.exists():
            raise ValueError(f"missing or incorrect package: {p}")
        print("get", name, size, flush=True)
        part = dest / (name + ".part")
        url = "https://deb.debian.org/debian/" + filename
        attempt = subprocess.run(["curl", "-fsSL", "--proto", "=https", "--connect-timeout", "10",
                                  "--retry", "1", "--max-time", "240", "--max-filesize", str(size),
                                  "--output", str(part), url])
        if attempt.returncode != 0 or not verify(part, size, sha):
            failed.append(name)
            continue
        part.rename(p)
    if failed:
        sys.exit("unverified or missing: " + " ".join(failed))
    print("All", len(list(entries())), "Debian packages verified.")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("directory", type=Path)
    parser.add_argument("--download", action="store_true")
    args = parser.parse_args()
    fetch(args.directory, args.download)
