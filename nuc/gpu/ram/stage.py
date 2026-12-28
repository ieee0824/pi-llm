"""Make a new staging directory in the project's build tree. Never write a USB."""
import argparse
from base import Archive, KERNEL
import hashlib
from pathlib import Path
import shutil

HERE = Path(__file__).resolve().parent
CPU = "034fefac788be38c09c65710205faa9d2c0ae83681a52890febf079976e6e6a5"


def sha(p):
    with p.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def stage(work, cpu, dest):
    if sha(cpu) != CPU or not dest.resolve().is_relative_to(work.resolve()):
        raise ValueError("wrong CPU EFI or destination outside build tree")
    if not (work / "kernel.config").read_text().startswith("#"):
        raise ValueError("missing kernel configuration")
    dest.mkdir()
    boot, files = dest / "EFI/BOOT", dest / "EFI/PILLM"
    boot.mkdir(parents=True)
    files.mkdir()
    shutil.copyfile(work / "target/x86_64-unknown-uefi/release/nuc-gpu-boot.efi", boot / "BOOTX64.EFI")
    shutil.copyfile(cpu, files / "CPU.EFI")
    shutil.copyfile(work / "kernel.efi", files / "KERNEL.EFI")
    (dest / "nuc.cfg").write_text("ram tcp 10.0.2.15 10.0.2.100 24041\n")
    # Linux accepts concatenated compressed and uncompressed newc archives.
    with (files / "ROOT.GZ").open("xb") as out:
        with (work / "base.cpio.gz").open("rb") as base:
            shutil.copyfileobj(base, out)
        out.write(b"\0" * (-out.tell() % 4))
        tree = Archive(out)
        tree.program("init", (HERE / "init").read_bytes())
        tree.program("nuc-gpu", (work / "target/x86_64-unknown-linux-gnu/release/nuc-gpu").read_bytes())
        for kernel in ("qw41.cl", "dp4a.cl"):
            tree.add(kernel, (HERE.parent / "src" / kernel).read_bytes())
        tree.finish()
    print("staged", KERNEL)
    for p in sorted(dest.rglob("*")):
        if p.is_file():
            print(sha(p), p.stat().st_size, p.relative_to(dest))


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("work", type=Path)
    p.add_argument("cpu", type=Path)
    p.add_argument("dest", type=Path)
    args = p.parse_args()
    stage(args.work, args.cpu, args.dest)
