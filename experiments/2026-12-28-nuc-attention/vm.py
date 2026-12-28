"""Run synthetic tests in a disposable guest, never the USB or any live image."""
import argparse
from pathlib import Path
import sys
import tempfile
import shutil
from harness import HERE, WORK, oracle
sys.path.insert(0,str(HERE.parent/"2026-12-28-nuc-3b-25"))
from wide_state import ENTER, SEED, shadow
import bochs_check as bx

SUCCESS="VNNICHECK 72 61824 ATTENTION 131072 509152 128"
WIDE_SUCCESS=SUCCESS+" SOFT 131072 509152 4096"
TEST = '''
    let (y,p) = crate::cases::verify(crate::reference::run, |k,v,q,d,s| {
        let ok = crate::panel::with_wide_state(|| {
            // SAFETY: the closure is only entered with the CPU-local plan in effect.
            unsafe { crate::attention::zmm(k,v,q,d,s,false); }
        });
        assert!(ok);
    });
    if avx::status()? != original {
        return Err("ERROR attention state");
    }
    Ok(format!("VNNICHECK {tests} {values} ATTENTION {y} {p} 128"))
'''


def replace(path,a,b):
    assert not path.is_symlink()
    raw = path.read_text()
    assert raw.count(a)==1,(path,a)
    path.write_text(raw.replace(a,b))


def instrument(folder,seeded,wide):
    src = folder/"nuc/src"
    shutil.copyfile(HERE/"cases.rs",src/"cases.rs")
    (src/"reference.rs").write_text(oracle())
    with (src/"lib.rs").open("a") as out:
        out.write("\nmod cases;\nmod reference;\n")
    with (src/"attention.rs").open("a") as out:
        out.write("\npub(crate) use kernels::{CacheRow,Row,Scores,zmm};\n")
    test = TEST
    if wide:
        shutil.copyfile(HERE/"exponents.rs", src/"exponents.rs")
        with (src/"lib.rs").open("a") as out:
            out.write("\nmod exponents;\n")
        test = test.replace("    if avx::status()?", """
    let (y2,p2) = crate::cases::verify(crate::reference::run, |k,v,q,d,s| {
        let ok = crate::panel::with_wide_state(|| {
            unsafe { crate::attention::zmm(k,v,q,d,s,true); }
        });
        assert!(ok);
    });
    let xs = crate::exponents::samples();
    let mut ys = [0f32;4096];
    let ok = crate::panel::with_wide_state(|| {
        unsafe { crate::exponents::check(&xs, &mut ys); }
    });
    assert!(ok);
    for (&x, &v) in xs.iter().zip(&ys) {
        assert_eq!(crate::net::exp(x).to_bits(),v.to_bits());
    }
    if avx::status()?""").replace("{p} 128", "{p} 128 SOFT {y2} {p2} 4096")
    replace(src/"panel/micro.rs",'    Ok(format!("VNNICHECK {tests} {values}"))',test)
    state=src/"panel/avx/state.rs"
    if seeded:
        replace(state,"""        let old = xcr0();
        let result = run(old);
        let mut ok = xcr0() == old;""",ENTER)
        # Establish non-zero YMM, opmask and both high ZMM components.
        seed = SEED.replace("assert!(N==LARGE && p.mask==0xe4);","")
        seed = seed.replace("Area([0;N])","Area([0;LARGE])")
        seed = seed.replace("let rows = worker(job, first, limit);","run();")
        seed = seed.replace("(rows, matched)","matched")
        extra=state.read_text()
        a=extra.index("                save(&mut before",extra.index("fn wide_guard"))
        b=extra.index("\n            } else {",a)
        state.write_text(extra[:a]+seed+extra[b:])


def exercise(tree,efi,work,cpu,wide):
    bx.exercise(tree,efi,work,cpu,swap=True,timeout=600,
                check_result=WIDE_SUCCESS if wide else SUCCESS)


def main():
    parser=argparse.ArgumentParser()
    parser.add_argument("bochs",type=Path)
    parser.add_argument("--seeded",action="store_true")
    parser.add_argument("--wide",action="store_true")
    args=parser.parse_args()
    if not __debug__:
        raise ValueError("enable assertions")
    with tempfile.TemporaryDirectory(dir=WORK,prefix="virtual-") as name:
        tmp=Path(name)
        esp=shadow.build(tmp,lambda d:instrument(d,args.seeded,args.wide))
        efi=esp/"EFI/BOOT/BOOTX64.EFI"
        if not args.seeded:
            shutil.copyfile(efi, WORK/("soft-test-only.efi" if args.wide else "attention-test-only.efi"))
        for cpu in (bx.CPUS[:1] if args.seeded else bx.CPUS):
            exercise(args.bochs,efi,tmp/cpu,cpu,args.wide)


if __name__=="__main__":
    main()
