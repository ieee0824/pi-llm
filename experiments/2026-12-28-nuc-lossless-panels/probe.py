"""Exercise actual VBMI decode instructions in a private, seeded UEFI guest."""
from pathlib import Path
import shutil
import sys
import tempfile

HERE = Path(__file__).resolve().parent
WORK = HERE.parents[1]/"build/nuc/lossless-panels"
sys.path.insert(0,str(HERE.parent/"2026-12-28-nuc-attention"))
from vm import instrument, bx, replace, shadow, WIDE_SUCCESS

EXPECT = WIDE_SUCCESS+" DECODE 2048"


def inject(folder):
    instrument(folder,True,True)
    path = folder/"nuc/src"
    shutil.copyfile(HERE/"decoder.rs",path/"decoder.rs")
    with (path/"lib.rs").open("a") as out:
        out.write("\nmod decoder;\n")
    replace(path/"panel/micro.rs",'    Ok(format!("VNNICHECK {tests} {values} ATTENTION',
        '''    let decoded = crate::decoder::verify();
    if avx::status()? != original { return Err("ERROR decoder state"); }
    Ok(format!("VNNICHECK {tests} {values} ATTENTION''')
    replace(path/"panel/micro.rs",'{p2} 4096"', '{p2} 4096 DECODE {decoded}"')


def check(log):
    data = log.read_text().splitlines()
    assert data[0].startswith("VM-only EFI ") and data[1]=="CPU tigerlake EFI "+data[0].split()[-1]
    assert data.count("VNNICHECK -> "+EXPECT)==1
    assert [s for s in data if s.startswith("VSTATE ")]==["VSTATE -> VSTATE 1 0 1 0 231 231 228 2688"]*3
    assert data[-2:]==["QUIT -> BYE","PASS"]


if __name__=="__main__":
    if not __debug__:
        raise SystemExit("enable assertions")
    if len(sys.argv)==1:
        check(HERE/"decoder.log")
    else:
        WORK.mkdir(exist_ok=True,parents=True)
        with tempfile.TemporaryDirectory(dir=WORK,prefix="probe-") as tmp:
            folder=Path(tmp)
            esp=shadow.build(folder,inject)
            bx.exercise(Path(sys.argv[1]),esp/"EFI/BOOT/BOOTX64.EFI",folder/"tgl",bx.TGL,
                        swap=True,timeout=400,check_result=EXPECT)
