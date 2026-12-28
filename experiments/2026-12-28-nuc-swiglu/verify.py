"""Only temporary virtual guests receive the experimental activation tests."""
import argparse
from pathlib import Path
import shutil
import sys
import tempfile
from static_probe import HERE, WORK

sys.path.insert(0,str(HERE.parent/"2026-12-28-nuc-attention"))
from vm import instrument as instrument_attention, shadow, bx, replace, WIDE_SUCCESS

VALUES=3*3*(1+2+3+4+16)*11008
EXPECTED=WIDE_SUCCESS+f" GATE 45 {VALUES} 156"


def instrument(folder,seeded):
    instrument_attention(folder,seeded,True)
    path=folder/"nuc/src"
    shutil.copyfile(HERE/"compare.rs",path/"compare.rs")
    replace(path/"swiglu.rs","mod math;","pub(crate) mod math;")
    with (path/"lib.rs").open("a") as f:
        f.write("\nmod compare;\n")
    target=path/"panel/micro.rs"
    replace(target,'    Ok(format!("VNNICHECK {tests} {values} ATTENTION',
        '''    let (cases,outputs,saves) = crate::compare::verify();
    if avx::status()? != original { return Err("ERROR gate state"); }
    Ok(format!("VNNICHECK {tests} {values} ATTENTION''')
    replace(target,'{p2} 4096"', '{p2} 4096 GATE {cases} {outputs} {saves}"')


def check(path,seeded):
    data=path.read_text().splitlines()
    assert data[0].startswith("VM-only EFI ") and data[1]=="CPU tigerlake EFI "+data[0].split()[-1]
    assert data.count("VNNICHECK -> "+EXPECTED)==1
    state = "231 231 228 2688" if seeded else "1 231 4 832"
    cpus = bx.CPUS[:1] if seeded else bx.CPUS
    starts = [i for i,line in enumerate(data) if line.startswith("CPU ")]
    assert len(starts)==len(cpus)
    for cpu,start,end in zip(cpus,starts,starts[1:]+[len(data)],strict=True):
        block=data[start:end]
        assert block[0]==f"CPU {cpu} EFI "+data[0].split()[-1]
        expected=state if cpu!="broadwell_ult" else "1 7 4 832"
        assert [s for s in block if s.startswith("VSTATE ")]==["VSTATE -> VSTATE 1 0 1 0 "+expected]*3
        assert block[-2:]==["QUIT -> BYE","PASS"]
        assert block.count("VNNICHECK -> ERROR vnni unavailable")==int(cpu!=bx.TGL)
    assert data.count("VNNICHECK -> ERROR vnni unavailable")==(0 if seeded else 2)
    assert data.count("PASS")==data.count("QUIT -> BYE")==(1 if seeded else 3)
    print("verified",path.name,EXPECTED)


if __name__=="__main__":
    p=argparse.ArgumentParser()
    p.add_argument("--bochs",type=Path)
    p.add_argument("--seeded",action="store_true")
    a=p.parse_args()
    if not __debug__:
        p.error("enable assertions")
    if not a.bochs:
        check(HERE/"plain.log",False)
        check(HERE/"seeded.log",True)
    else:
        WORK.mkdir(exist_ok=True,parents=True)
        with tempfile.TemporaryDirectory(dir=WORK,prefix="probe-") as name:
            tmp=Path(name)
            esp=shadow.build(tmp,lambda f:instrument(f,a.seeded))
            efi=esp/"EFI/BOOT/BOOTX64.EFI"
            for cpu in (bx.CPUS[:1] if a.seeded else bx.CPUS):
                bx.exercise(a.bochs,efi,tmp/cpu,cpu,swap=True,timeout=600,check_result=EXPECTED)
