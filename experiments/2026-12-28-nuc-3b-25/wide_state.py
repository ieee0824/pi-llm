"""VM-only high-register restoration test. No USB or production binary access."""
import argparse
from pathlib import Path
import sys
from tempfile import TemporaryDirectory

from bochs_check import exercise,TGL
from measure import WORK,PORTS
sys.path.insert(0,str(PORTS))
import shadow

# The emulator provides the same standard XSAVE offsets as the Intel SDM.
# XMM4 is volatile under the EFI ABI. Overwrite ymm4_hi, zmm4_hi, K1
# and zmm20, clear them explicitly, and require all four to come back.
SEED = """
        assert!(N==LARGE && p.mask==0xe4);
        let mut native = Area([0;N]);
        save(&mut native,p.mask);
        asm!("vpbroadcastd zmm4, eax", "vpbroadcastd zmm20, eax", "kmovw k1, eax",
            in("eax") 0xa5a5a5a5u32, out("xmm4") _, out("zmm20") _, out("k1") _,
            options(nostack,preserves_flags));
        save(&mut before,p.mask);
        let ranges = [(576+16*4,16),(1088+8,2),(1152+32*4,32),(1664+64*4,64)];
        let seeded = ranges.iter().all(|&(o,len)|before.0[o..o+len].iter().all(|&b|b==0xa5));
        let rows = worker(job, first, limit);
        asm!("vpxord zmm4, zmm4, zmm4", "vpxord zmm20, zmm20, zmm20", "kxorw k1, k1, k1",
            out("xmm4") _, out("zmm20") _, out("k1") _, options(nostack,preserves_flags));
        restore(&before,p.mask);
        save(&mut after,p.mask);
        let mut matched = seeded && p.same(&before,&after);
        for (o,_) in ranges {
            after.0[o] ^= 1;
            matched &= !p.same(&before,&after);
            after.0[o] ^= 1;
        }
        restore(&native, p.mask);
        (rows, matched)"""

ENTER = """        let native = xcr0();
        set_xcr0(native | 0xe7);
        let old = xcr0();
        let result = run(old);
        let mut ok = old==0xe7 && xcr0() == old;
        set_xcr0(native);
        ok &= xcr0()==native;"""


def instrument(folder):
    path=folder/"nuc/src/panel/avx/state.rs"
    assert not path.is_symlink() and path.resolve().is_relative_to(folder.resolve())
    code=path.read_text()
    for before,after in [
        ("""        let old = xcr0();
        let result = run(old);
        let mut ok = xcr0() == old;""",ENTER),
        ("""
        save(&mut before, p.mask);
        let rows = worker(job, first, limit);
        restore(&before, p.mask);
        save(&mut after, p.mask);
        (rows, p.same(&before, &after))""",SEED)
    ]:
        assert code.count(before)==1
        code=code.replace(before,after)
    path.write_text(code)


def check(text, *, triple=False, swap=False):
    lines=text.splitlines()
    assert lines[0].startswith("VM-only EFI ") and lines[1]=="CPU tigerlake EFI "+lines[0].split()[-1]
    assert lines.count("VSTATE -> VSTATE 1 0 1 0 231 231 228 2688")==3
    ok="72 61824" if swap else "63 54096" if triple else "54 46368"
    assert f"VNNICHECK -> VNNICHECK {ok}" in lines and "MICROCHECK -> MICROCHECK 80 27440 90" in lines
    assert lines[-1]=="PASS" and "ERROR" not in text


if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("--bochs",type=Path)
    p.add_argument("--check",type=Path)
    p.add_argument("--triple",action="store_true")
    p.add_argument("--swap",action="store_true")
    args=p.parse_args()
    if not __debug__ or bool(args.bochs)==bool(args.check):
        p.error("supply either --check LOG or --bochs SOURCE with assertions on")
    if args.bochs:
        with TemporaryDirectory(dir=WORK,prefix="guest-state-") as name:
            tmp=Path(name)
            esp=shadow.build(tmp,instrument)
            exercise(args.bochs,esp/"EFI/BOOT/BOOTX64.EFI",tmp/"virtual",TGL,triple=args.triple,swap=args.swap)
    else:
        check(args.check.read_text(),triple=args.triple,swap=args.swap)
        print("wide state replay verified")
