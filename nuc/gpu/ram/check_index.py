"""Recheck debian.tsv against the signed amd64 indices used in the lab."""
import argparse
import hashlib
import lzma
from pathlib import Path
import re
import subprocess

from fetch import LOCK, entries, verify

ARCHIVES = {
    "B8B80B5B623EAB6AD8775C45B7C5D7D6350947F8",  # bookworm archive
    "04B54C3CDCA79751B16BC6B5225629DF75B188BD",  # trixie archive
}
RELEASES = {
    "trixie": (
        "41587F7DB8C774BCCF131416762F67A0B2C39DE4",
        "bfacad4ca61899ce20d4a0d439f29339f66541561b67506364efb88e27dee870",
    ),
    "bookworm": (
        "4D64FEC119C2029067D6E791F8D2585B8783D481",
        "77737fa4b34f2693e982cc9ee35736816c35a7778fc2d326cc1bbf5b301fe1aa",
    ),
}


def release(path, suite):
    key, digest = RELEASES[suite]
    file = path / "InRelease"
    signed = file.read_bytes()
    if hashlib.sha256(signed).hexdigest() != digest:
        raise ValueError("index changed since the measurement")
    status = subprocess.run(["gpgv", "--status-fd", "1", "--keyring", str((path/"all.gpg").resolve()),
                             str(file)], capture_output=True, check=True, text=True).stdout
    valid = {line.split()[-1] for line in status.splitlines() if line.startswith("[GNUPG:] VALIDSIG ")}
    if valid != ARCHIVES | {key}:
        raise ValueError("wrong signing keys")
    raw = signed.decode()
    if f"\nCodename: {suite}\n" not in raw:
        raise ValueError("wrong suite")
    print(suite, digest, *sorted(valid))
    return raw.split("\nSHA256:\n",1)[1].split("\n-----BEGIN PGP SIGNATURE-----",1)[0]


def index(path, section, raw, targets):
    filename = section+"/binary-amd64/Packages.xz"
    [record] = [s.split() for s in raw.splitlines() if s.endswith(" "+filename) and
                re.match(r"^ [0-9a-f]{64} ",s)]
    digest, size, _ = record
    file = path / (section+".xz")
    if not verify(file,int(size),digest):
        raise ValueError(filename)
    print(filename,size,digest)
    found = set()
    # Only interpret fields of the chosen packages. No maintainer scripts.
    with lzma.open(file, "rb") as source:
        row = {}
        for line in source:
            if line == b"\n":
                if row.get("Package") in targets:
                    expect = targets[row["Package"]]
                    if (row["Size"], row["SHA256"], row["Filename"]) == expect:
                        if row["Package"] in found:
                            raise ValueError("duplicate record")
                        found.add(row["Package"])
                row = {}
            elif line.startswith((b"Package: ", b"Filename: ", b"Size: ", b"SHA256: ")):
                k, v = line.decode().rstrip().split(": ",1)
                row[k] = v
    if found != set(targets):
        raise ValueError(("no exact package record",sorted(set(targets)-found)))


def check(root):
    locked = list(entries())  # validate paths, suites and uniqueness
    if len(locked) != 28:
        raise ValueError("unexpected package count")
    records = [line.split("\t") for line in LOCK.read_text().splitlines()]
    for suite in RELEASES:
        path = root / suite if suite=="bookworm" else root
        manifest = release(path, suite)
        for section in ("main","non-free-firmware"):
            targets = {r[0]:tuple(r[2:]) for r in records if r[1]==suite and r[4].split("/")[1]==section}
            if targets:
                index(path, section, manifest, targets)
    print("SIGNED_PACKAGES_OK",len(locked),sum(r[1] for r in locked),hashlib.sha256(LOCK.read_bytes()).hexdigest())


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("directory", type=Path)
    check(parser.parse_args().directory)
