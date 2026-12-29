"""Offline A32 weight-only alias study. No EFI, network, or model writer."""
from argparse import ArgumentParser
from collections import Counter
import hashlib
from pathlib import Path
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-28-nuc-igpu-reuse"))
import reuse_asm as reuse
import translate

GROUPS, LOCAL, COL_BLOCKS = 1187, 8, 64
PANELS = GROUPS * LOCAL
LINE, BLOCK, PANEL = 64, 320, 20480
READS = ((0, 128), (128, 128), (256, 64))
FOLDS = (16, 64, 128, 256, 512, 1024, 4096)
SENDS = ("send.dc0 (16|M0) r20 r80 null 0x0 0x024804ff",
         "send.dc0 (16|M0) r24 r81 null 0x0 0x024804ff",
         "send.dc0 (16|M0) r28 r82 null 0x0 0x022803ff")


def require(condition, what):
    if not condition:
        raise ValueError(what)


def tile(striped, reads=READS):
    """Verify one complete tile. Other tiles differ by exactly its length."""
    owners = {}
    for local in range(LOCAL):
        for g in range(COL_BLOCKS):
            for off, size in reads:
                if striped:
                    base = g * LOCAL * BLOCK + off * LOCAL + local * size
                else:
                    base = local * PANEL + g * BLOCK + off
                require(base % LINE == size % LINE == 0 and size > 0, "unaligned")
                for line in range(base // LINE, (base + size) // LINE):
                    require(line not in owners, "weight line repeated in tile")
                    owners[line] = local
    require(set(owners) == set(range(LOCAL * PANEL // LINE)), "missing or extra line")
    require(Counter(owners.values()) == {k: PANEL // LINE for k in range(LOCAL)},
            "unbalanced tile")


def ownership(mask=0xffffffff, copies=1):
    # Every 16-row panel owns the same number of whole lines in either layout.
    # Distinct (walker, group, local) triples count as different owners.
    use = Counter(((g * LOCAL + t) & mask)
                  for _ in range(copies) for g in range(GROUPS) for t in range(LOCAL))
    return (len(use) * (PANEL // LINE), sum(k > 1 for k in use.values()) * (PANEL // LINE),
            min(use.values()), max(use.values()))


def activation(width, pos=0):
    require(1 <= width <= 4 and 0 <= pos <= (3 if width == 1 else 0), "position")
    start, stride = (8192 * pos, 96) if width == 1 else (32768, 384)
    lines = set()
    for g in range(COL_BLOCKS):
        offset = start + g * stride
        end = offset + 96 * width
        require(end <= 65536, "activation overflow")
        lines.update(range(offset // LINE, (end + LINE - 1) // LINE))
    return lines


def check_owners():
    w, x = reuse.head.WEIGHTS, reuse.head.INPUT
    require(w % 4096 == x % 4096 == 0 and w + PANELS * PANEL <= x, "weight range")
    require(x + 65536 <= reuse.speed.EXT and reuse.speed.EXT + (52 << 20) <= 2**32,
            "activation or output range")
    require(PANELS * 16 == reuse.speed.ROWS and PANELS * LINE <= 1 << 20, "row range")
    tile(False)
    tile(True)
    total, shared, lo, hi = ownership()
    require(total == 3038720 and shared == 0 and lo == hi == 1, "weight sharing")
    print(f"full panels={PANELS} bytes={total*LINE} lines={total} shared={shared} "
          "owners=1 canonical_tile=ok stripe_tile=ok")
    for n in range(1, 5):
        unique = {len(activation(n, p)) for p in range(4 if n == 1 else 1)}
        require(len(unique) == 1 and min(unique) > 0, "activation shape")
        print(f"width={n} all_reads_fd_shared_lines={min(unique)} owners={PANELS} "
              "weight_only_fd_shared_lines=0")
    for count in FOLDS:
        used, shared, lo, hi = ownership(count - 1)
        require(used == shared == count * PANEL // LINE and lo >= 2, "fold control")
        print(f"fold={count} used_lines={used} shared={shared} owners={lo}..{hi}")
    used, shared, lo, hi = ownership(copies=2)
    require(used == shared == total and lo == hi == 2, "two walkers")
    print(f"two_walkers_same_weights shared={shared} owners=2")


def change(src):
    lines = src.splitlines()
    for send in SENDS:
        require(lines.count(send) == 1, "missing or duplicate weight send")
        lines[lines.index(send)] = send[:-2] + "fd"
    return "\n".join(lines) + "\n"


def compare(raw, ref, alt, decoded):
    """Only normalize the alias after proving the machine and decoded diffs."""
    require(len(raw) == len(alt) == len(ref) * 16 == len(decoded) * 16, "code length")
    seen, normalized = [], []
    for i, (before, after) in enumerate(zip(ref, decoded)):
        start = 16 * i
        diff = int.from_bytes(raw[start:start+16], "little") ^ int.from_bytes(
            alt[start:start+16], "little")
        old, new = before.split(" //")[0], after.split(" //")[0]
        match = next((s for s in SENDS if old.split(" {")[0].lower() == s.lower()), None)
        if match:
            seen.append(match)
            # Match the exact IGA descriptor text and leave SWSB dependencies intact.
            desc = old.split()[6]
            nc = desc[:-2] + ("FD" if desc.endswith("FF") else "fd")
            require(new == old.replace(desc, nc, 1) and diff == 1 << 82
                    and raw[start+10] & 4, "alias or scoreboard")
            after = after.replace(nc, desc, 1)
        else:
            require(old == new and diff == 0, "unrelated edit")
        normalized.append(after)
    require(tuple(seen) == SENDS, "unexpected load order")
    return normalized


def candidate(iga, tmp, n):
    raw, ref, rust = reuse.build(iga, tmp, n)
    dest = reuse.speed.DEST if n == 1 else reuse.DEST
    require(rust in dest.read_text(), "fixed words changed")
    src = change(reuse.speed.source("BLOCK16") if n == 1 else reuse.source(n))
    messages = Counter(s.split()[-1] for s in src.splitlines()
                       if s.startswith("send.dc") and not s.endswith("0x0219e000"))
    counts = (2 * n, n, 5 if n <= 2 else 6)
    alt, decoded, _ = reuse.assemble.assemble(
        iga, tmp, f"WEIGHT{n}", source=src, counts=counts, messages=messages)
    normalized = compare(raw, ref, alt, decoded)
    print(f"width={n} instructions={len(decoded)} weight_sends_fd=3 changed_bits=3 "
          f"other_changes=0 sha256={hashlib.sha256(alt).hexdigest()}")
    return translate.translate(normalized, "solo" if n == 1 else f"batch{n}")


def main():
    parser = ArgumentParser(description=__doc__)
    parser.add_argument("--iga", type=Path, help="also audit IGA 12p1 machine code")
    parser.add_argument("--cpp", type=Path, help="write sequential host model include")
    args = parser.parse_args()
    if args.cpp and not args.iga:
        parser.error("--cpp requires --iga")
    check_owners()
    if not args.iga:
        return
    iga = args.iga.resolve()
    programs = []
    with TemporaryDirectory() as d:
        for n in range(1, 5):
            programs.append(candidate(iga, Path(d), n))
            if n > 1:
                # The old sequential harness also calls these unchanged controls.
                _, lines, _ = reuse.build(iga, Path(d), n, False)
                programs.append(translate.translate(lines, f"repeat{n}"))
    if args.cpp:
        args.cpp.write_text("\n".join(programs) + "\n")


if __name__ == "__main__":
    main()
