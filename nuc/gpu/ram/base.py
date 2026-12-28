"""Build a fixed RAM-only rootfs from signed-index package hashes; never unpack .debs on macOS."""
import argparse
import gzip
import hashlib
import lzma
import posixpath
from pathlib import Path, PurePosixPath
import re
import stat
import struct
import subprocess
import tarfile
import fetch

KERNEL = "6.12.117+deb13-amd64"
# Every module actually admitted by the recursive dependency walk is listed
# in modules.txt. A new kernel must be reviewed before changing the lock.
ROOTS = ("igc", "e1000", "i915")
FORBIDDEN = {"nvme", "nvme_core", "ahci", "libata", "usb_storage", "uas", "sd_mod",
             "virtio_blk", "mmc_block", "virtio_scsi", "vmd", "md_mod", "dm_mod"}


def members(package):
    with subprocess.Popen(["ar", "p", str(package), "data.tar.xz"], stdout=subprocess.PIPE) as ar:
        with tarfile.open(fileobj=ar.stdout, mode="r|xz", bufsize=256*1024) as archive:
            for ent in archive:
                path = ent.name.removeprefix("./")
                if not path or path.startswith("/") or ".." in PurePosixPath(path).parts:
                    raise ValueError(ent.name)
                if ent.issym():
                    yield path, ent.linkname
                elif ent.isfile():
                    yield path, archive.extractfile(ent).read()
            # Keep the pipe drained even if tar ended before the last xz block.
            ar.stdout.read()
        if ar.wait():
            raise ValueError(f"cannot read {package.name}")


def fields(data):
    # Section headers in a little-endian x86_64 ELF relocatable module.
    if data[:6] != b"\x7fELF\x02\x01" or data[18:20] != b">\0":
        raise ValueError("expected x64 kernel module")
    off, = struct.unpack_from("<Q", data, 40)
    size, count, index = struct.unpack_from("<HHH", data, 58)

    def section(idx):
        pos, length = struct.unpack_from("<QQ", data, off+idx*size+24)
        return data[pos:pos+length]

    names = section(index)
    for i in range(count):
        start, = struct.unpack_from("<I", data, off+i*size)
        if names[start:].startswith(b".modinfo\0"):
            return [entry for entry in section(i).split(b"\0") if entry]
    raise ValueError("missing .modinfo")


def resolve(modules, root):
    done = {}

    def visit(name):
        n = name.replace("-", "_")
        if n in FORBIDDEN or not re.fullmatch(r"[A-Za-z0-9_]+", n):
            raise ValueError("disallowed module: " + n)
        if n in done:
            return
        ko = lzma.decompress(modules[n])
        metadata = fields(ko)
        dependencies, = [s.split(b"=", 1)[1].decode() for s in metadata if s.startswith(b"depends=")]
        if not any(s.startswith(b"vermagic=" + KERNEL.encode() + b" ") for s in metadata):
            raise ValueError("wrong kernel module version")
        for dep in filter(None, dependencies.split(",")):
            visit(dep)
        done[n] = ko

    visit(root)
    return done


class Archive:
    """Linux newc, with no symlinks or special files created on the host."""
    def __init__(self, stream):
        self.stream = stream
        self.used = set()

    def add(self, path, data=b"", mode=stat.S_IFREG | 0o644, dev=(0, 0)):
        if not path or path[0] == "/" or ".." in PurePosixPath(path).parts or path in self.used:
            raise ValueError(path)
        if isinstance(data, str):
            data, mode = data.encode(), stat.S_IFLNK | 0o777
        parent = str(PurePosixPath(path).parent)
        if parent != "." and parent not in self.used:
            self.directory(parent)
        self.used.add(path)
        name = path.encode() + b"\0"
        words = (len(self.used), mode, 0, 0, 1, 0, len(data), 0, 0, *dev, len(name), 0)
        self.stream.write(b"070701" + b"".join(f"{w:08x}".encode() for w in words) + name)
        self.stream.write(b"\0" * ((-110-len(name)) % 4))
        self.stream.write(data)
        self.stream.write(b"\0" * (-len(data) % 4))

    def directory(self, name, perm=0o755):
        self.add(name, mode=stat.S_IFDIR | perm)

    def program(self, name, data):
        self.add(name, data, stat.S_IFREG | 0o755)

    def finish(self):
        self.add("TRAILER!!!", mode=0)


def baseline(packages, work):
    fetch.fetch(packages, False)
    modules, entries = {}, {}
    work.mkdir(exist_ok=True, parents=True)
    for pkg, _, _, _ in fetch.entries():
        for p, data in members(packages / (pkg + ".deb")):
            if pkg == "linux-image-" + KERNEL:
                if p == "boot/vmlinuz-" + KERNEL:
                    (work / "kernel.efi").write_bytes(data)
                elif p == "boot/config-" + KERNEL:
                    (work / "kernel.config").write_bytes(data)
                elif p.endswith(".ko.xz"):
                    n = PurePosixPath(p).name.removesuffix(".ko.xz").replace("-", "_")
                    if n in modules:
                        raise ValueError(n)
                    modules[n] = data
            elif pkg == "busybox-static" and p == "usr/bin/busybox" and isinstance(data, bytes):
                entries["bin/busybox"] = data
            elif pkg == "firmware-intel-graphics" and p.startswith("usr/lib/firmware/i915/tgl_"):
                entries[p[4:]] = data
            elif p.startswith(("lib/x86_64-linux-gnu/", "usr/lib/x86_64-linux-gnu/", "usr/lib/llvm-14/lib/")):
                if ".so" in PurePosixPath(p).name:
                    entries[p] = data
            elif p in ("lib64/ld-linux-x86-64.so.2", "etc/OpenCL/vendors/intel.icd", "usr/bin/ocloc"):
                entries[p] = data

    cfg = (work / "kernel.config").read_text().splitlines()
    for sym in ("EFI_STUB", "BLK_DEV_INITRD", "RD_GZIP", "DEVTMPFS", "TMPFS"):
        if f"CONFIG_{sym}=y" not in cfg:
            raise ValueError("missing " + sym)
    for sym in ("BLK_DEV_NVME", "SATA_AHCI", "USB_STORAGE", "BLK_DEV_SD", "VIRTIO_BLK"):
        if f"CONFIG_{sym}=y" in cfg:
            raise ValueError("built-in storage " + sym)
    for f in ("bin/busybox", "usr/bin/ocloc", "etc/OpenCL/vendors/intel.icd",
              "lib64/ld-linux-x86-64.so.2", "lib/firmware/i915/tgl_dmc_ver2_12.bin"):
        if f not in entries:
            raise ValueError("missing " + f)
    for binary in ("bin/busybox", "usr/bin/ocloc"):
        if entries[binary][:6] != b"\x7fELF\x02\x01" or entries[binary][18:20] != b">\0":
            raise ValueError(f"invalid x64 executable: {binary}")
    # This version of ocloc dlopens the unversioned IGA name. Debian's
    # runtime ships the versioned SONAME in libigc1; only a RAM symlink
    # is required for disassembly in the VM.
    entries["usr/lib/x86_64-linux-gnu/libiga64.so"] = "libiga64.so.1"
    for path, payload in entries.items():
        if isinstance(payload, str):
            target = posixpath.normpath(posixpath.join("/",posixpath.dirname(path),payload)).lstrip("/")
            if target not in entries:
                raise ValueError("unresolved " + path + " -> " + target)
    [loader] = [data for p,data in entries.items() if p.endswith("/libOpenCL.so.1.0.0")]
    (work / "libOpenCL.so").write_bytes(loader)

    manifest = []
    for root in ROOTS:
        deps = resolve(modules, root)
        manifest.append(root + " " + " ".join(deps))
        entries["modules/" + root + ".list"] = ("\n".join(deps) + "\n").encode()
        for n,raw in deps.items():
            entries["modules/" + n + ".ko"] = raw
    print(*manifest, sep="\n")
    (work / "modules.txt").write_text("\n".join(manifest) + "\n")
    modules.clear()
    # The newc archive is only interpreted inside the guest. Do not follow
    # absolute Debian symlinks on macOS.
    dst = work / "base.cpio.gz"
    with dst.open("wb") as file, gzip.GzipFile(filename="", fileobj=file, mode="wb",
                                                compresslevel=2, mtime=0) as gz:
        root = Archive(gz)
        for directory in ("dev", "proc", "sys", "run", "var", "root"):
            root.directory(directory)
        root.directory("tmp", 0o1777)
        root.add("dev/console", mode=stat.S_IFCHR | 0o600, dev=(5,1))
        for k,v in sorted(entries.items()):
            if k in ("bin/busybox", "usr/bin/ocloc") or "ld-linux-" in k:
                root.program(k,v)
            else:
                root.add(k,v)
        # No getty, remote login, package scripts, disk tools or autodiscovery.
        for cmd in ("sh","mount","cat","grep","sleep","dmesg","uname","ip","insmod",
                    "ls","poweroff","head","tail","timeout","cut","sync","mkdir","chmod"):
            root.add("bin/"+cmd,"busybox")
        root.finish()
    print("base",len(entries),dst.stat().st_size,hashlib.sha256(dst.read_bytes()).hexdigest())


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("work", type=Path)
    args = parser.parse_args()
    baseline(args.work / "packages", args.work)
