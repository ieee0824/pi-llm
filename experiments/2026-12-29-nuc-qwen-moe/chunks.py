"""Reproduce the 64 MiB RAM transfer digest table from the pinned originals."""
import argparse
from collections import Counter
import hashlib
from pathlib import Path
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent))
from layout import FILES, load, name, require

CHUNK = 64 << 20
FRAME = 4 << 20
TOTAL = sum(n for n, _ in FILES)
COUNT = (TOTAL+CHUNK-1)//CHUNK


def lengths(i):
    require(0 <= i < COUNT, "page index")
    return min(CHUNK, TOTAL-i*CHUNK)


def parts(folder):
    for i, (size, digest) in enumerate(FILES, 1):
        p = folder / name(i)
        require(not p.is_symlink() and p.is_file() and p.stat().st_size == size, "file identity")
        yield p, size, digest


def page(folder, index, digests):
    """Read one full page, crossing shard boundaries when necessary."""
    require(len(digests) == COUNT*32, "manifest size")
    data = bytearray(lengths(index))
    view = memoryview(data)
    offset = index*CHUNK
    for path, size, _ in parts(folder):
        if offset >= size:
            offset -= size
            continue
        n = min(len(view), size-offset)
        with path.open("rb") as f:
            f.seek(offset)
            require(f.readinto(view[:n]) == n, "short page")
        view = view[n:]
        if not view:
            break
        offset = 0
    require(not view, "missing shard")
    require(hashlib.sha256(data).digest() == digests[32*index:32*(index+1)], f"page {index}")
    return data


def crossings(tensors):
    """Counts of logical rows that span two non-contiguous EFI allocations."""
    result = Counter()
    for t in tensors.values():
        start = sum(n for n,_ in FILES[:t.part-1]) + t.start
        end = start + t.size
        for boundary in range((start//CHUNK+1)*CHUNK, end, CHUNK):
            if (boundary-start) % t.row:
                result[t.kind] += 1
    return result


def table(folder):
    _,tensors = load(folder)
    spans = crossings(tensors)
    require(spans == {"Q4_K":242, "IQ4_NL":153, "Q8_0":43, "BF16":5}, "page boundaries")
    print(spans.total(), "rows crossing EFI pages", sorted(spans.items()), flush=True)
    result = bytearray()
    digest = hashlib.sha256()
    left = CHUNK
    for path, size, expected in parts(folder):
        full = hashlib.sha256()
        with path.open("rb") as f:
            while size:
                n = min(FRAME, left, size)
                b = f.read(n)
                require(len(b) == n, "short shard")
                full.update(b)
                digest.update(b)
                size -= n
                left -= n
                if not left:
                    result.extend(digest.digest())
                    digest = hashlib.sha256()
                    left = CHUNK
            require(not f.read(1), "long shard")
        require(full.hexdigest() == expected, f"invalid {path.name}")
        print("file verified", path.name, expected, flush=True)
    if left != CHUNK:
        result.extend(digest.digest())
    require(len(result) == COUNT*32, "chunk count")
    boundaries = {0, COUNT-1, 64, FILES[0][0]//CHUNK, sum(s for s, _ in FILES[:2])//CHUNK}
    for i in sorted(boundaries):
        page(folder, i, result)
    print(COUNT, "pages", TOTAL, "bytes", hashlib.sha256(result).hexdigest(), flush=True)
    return result


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("folder", type=Path)
    p.add_argument("manifest", type=Path)
    p.add_argument("--create", action="store_true", help="exclusive create after verifying all files")
    a = p.parse_args()
    data = table(a.folder)
    if a.create:
        with a.manifest.open("xb") as f:
            f.write(data)
    else:
        require(a.manifest.read_bytes() == data, "wrong manifest")


if __name__ == "__main__":
    main()
