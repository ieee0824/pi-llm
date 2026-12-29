"""Cache the three pinned public GGUF shards on Cache. No credentials or inference."""
import argparse
from hashlib import file_digest
from pathlib import Path
import shutil
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent))
from layout import FILES, REVISION, load, name, require

DISK = Path("/Volumes/Cache")
CACHE = DISK / "AI-Models/Qwen4-35B-A3B/ggml-org-Q4_K_M-3491e7cd"
URL = f"https://huggingface.co/ggml-org/Qwen4-35B-A3B-GGUF/resolve/{REVISION}/"


def verified(path, size, sha):
    require(not path.is_symlink() and path.is_file() and path.stat().st_size == size,
            f"unexpected file {path.name}")
    with path.open("rb") as f:
        require(file_digest(f, "sha256").hexdigest() == sha, f"digest of {path.name}")
    print(path.name, size, sha, "OK", flush=True)


def fetch(index, size, sha, check):
    path = CACHE / name(index)
    tmp = path.with_suffix(".gguf.partial")
    require(not path.is_symlink() and not tmp.is_symlink(), "unexpected symbolic link")
    if path.exists() or check:
        verified(path, size, sha)
        return
    done = 0
    if tmp.exists():
        require(tmp.is_file(), "partial file type")
        done = tmp.stat().st_size
        require(done <= size, "oversized partial")
    require(shutil.disk_usage(CACHE).free > size-done+(4 << 30), "insufficient space")
    if done < size:
        print("fetch", path.name, "from", done, "of", size, flush=True)
        subprocess.run(["curl", "-q", "--proto", "=https", "--fail", "--location",
                        "--silent", "--show-error", "--connect-timeout", "30",
                        "--speed-limit", "4096", "--speed-time", "120", "--retry", "3",
                        "--max-filesize", str(size), "--continue-at", "-", "--output", str(tmp),
                        "--write-out", "received %{size_download} bytes in %{time_total} s\n",
                        URL + name(index)], check=True)
    verified(tmp, size, sha)
    require(not path.exists(), "destination already exists")
    tmp.rename(path)


def main():
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--check", action="store_true", help="only verify, without network access")
    args = ap.parse_args()
    require(DISK.is_mount() and CACHE.resolve().is_relative_to(DISK), "external drive missing")
    if not args.check:
        CACHE.mkdir(parents=True, exist_ok=True)
    require(CACHE.stat().st_dev == DISK.stat().st_dev, "wrong destination")
    for i, (size, sha) in enumerate(FILES, 1):
        fetch(i, size, sha, args.check)
    _, tensors = load(CACHE)
    print("verified", len(tensors), "tensors", sum(p[0] for p in FILES), "bytes")


if __name__ == "__main__":
    main()
