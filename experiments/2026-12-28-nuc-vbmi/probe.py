"""Build and test a VBMI-only guest, or validate the saved VM evidence."""
from collections import Counter
import csv
from hashlib import sha256
from pathlib import Path
import re
import subprocess
import sys
from tempfile import TemporaryDirectory

from candidates import BASE, CHAINS, HERE, WORK, instrument

sys.path.insert(0, str(BASE))
import wide_state as vm
import mca


def decode(efi, chain):
    raw = subprocess.check_output(["llvm-objdump","-d","--x86-asm-syntax=intel",str(efi)],text=True)
    binary = {int(m[1],16): bytes.fromhex(m[2]) for m in re.finditer(
        r"^([0-9a-f]+):\s+((?:[a-f0-9]{2} )*[a-f0-9]{2})\s",raw,re.M)}
    ins = mca.disassemble(efi)
    markers = {addr for addr, (s,n) in ins.items() if s.startswith("vpmultishiftqb")}
    assert len(markers) == 4*12, len(markers)
    found = {}
    for last,(s,_) in ins.items():
        end = re.match(r"^jne\s+0x([0-9a-f]+)",s)
        if not end:
            continue
        first = int(end[1],16)
        if not 0 < last-first < 2048 or not any(first <= a < last for a in markers):
            continue
        body = list(mca.path_asm(ins,[(first,last)]))
        assert first%32 == 0 and body[-2][1].startswith("dec")
        asm = [op for _,op,_ in body]
        count = Counter(op.split()[0] for op in asm)
        w = count["vcvtdq2ps"]
        assert w in range(1,5) and w not in found
        assert count["vpmultishiftqb"]==12 and count["vpandd"]==16
        assert count["vpdpwssd"]==16*w and count["vpxord"]==chain*w
        assert count["vmovups"]==5 and count["vaddps"]==count["vpsubd"]==w
        assert count["vmulps"]==2*w and count["vpaddd"]==(chain-1)*w
        assert count["prefetcht0"]==3 and not any(op.startswith(("vpsr","vpsl","vpshuf")) for op in asm)
        assert sum("{1to16}" in op for op in asm)==18*w
        assert not any(re.search(r"\b(?:[er]sp|[er]bp)\b",op) or op.startswith(("j","call","ret"))
                       for op in asm[:-1])
        regs = set(re.findall(r"\bzmm(\d+)\b"," ".join(asm)))
        assert len(regs) == w*(1+chain)+12
        code = b"".join(binary[a] for a,_,_ in body)
        assert all(len(binary[a])==n for a,_,n in body)
        assert code[-6:-4]==b"\x0f\x85" and int.from_bytes(code[-4:],"little",signed=True)==-len(code)
        found[w] = (f"c{chain}w{w}",first%64,len(code),len(body),sha256(code).hexdigest(),code.hex())
    assert sorted(found)==[1,2,3,4]
    return [found[w] for w in sorted(found)]


def guest(chain, bx):
    assert chain in CHAINS
    WORK.mkdir(exist_ok=True,parents=True)
    with TemporaryDirectory(dir=WORK,prefix=f"guest-{chain}-") as name:
        folder = Path(name)
        esp = vm.shadow.build(folder,lambda f:instrument(f,chain))
        efi = esp / "EFI/BOOT/BOOTX64.EFI"
        out = decode(efi,chain)
        vm.exercise(bx,efi,folder/"virtual",vm.TGL,swap=True,timeout=300)
        with (WORK/f"c{chain}.csv").open("x",newline="") as stream:
            writer = csv.writer(stream,lineterminator="\n")
            writer.writerows(out)


def collect(folder):
    rows = []
    for chain in CHAINS:
        text = (folder/f"c{chain}.log").read_text()
        vm.check(text,swap=True)
        with (folder/f"c{chain}.csv").open() as f:
            group = list(csv.reader(f))
        for w,(name,off,size,n,digest,code) in enumerate(group,1):
            assert name == f"c{chain}w{w}" and int(off) in (0,32)
            raw = bytes.fromhex(code)
            assert len(raw)==int(size) and sha256(raw).hexdigest()==digest
            assert int(n)>40 and int.from_bytes(raw[-4:],"little",signed=True)==-len(raw)
        assert len(group)==4
        rows.extend(group)
    writer=csv.writer(sys.stdout,lineterminator="\n")
    writer.writerow(("name","offset","bytes","instructions","sha256","encoding_hex"))
    writer.writerows(rows)


if __name__=="__main__":
    if not __debug__:
        raise ValueError("enable assertions")
    if len(sys.argv)==1:
        collect(HERE)
    elif len(sys.argv)==2:
        collect(Path(sys.argv[1]))
    else:
        guest(int(sys.argv[1]),Path(sys.argv[2]).resolve())
