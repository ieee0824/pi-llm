"""Prepare the exact causal Rust probe in an isolated source copy."""
from hashlib import sha256
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile


HERE=Path(__file__).resolve().parent
ROOT=HERE.parents[1]
WORK=ROOT/"build/nuc/3b-cutoff"
sys.path.insert(0,str(HERE.parent/"2026-12-28-nuc-3b-multistep"))
import project as p


def build():
    seqs=p.load()
    dev=WORK.parent/"multistep/dev.bin"
    assert sha256(dev.read_bytes()).hexdigest()=="c878dc10c3b934cbf4f8bfb0932ae1eaed66a7069824617512c3894dae1dfd64"
    WORK.mkdir(parents=True,exist_ok=True)
    with tempfile.TemporaryDirectory(dir=WORK) as td:
        folder=Path(td)
        prefixes=folder/"inputs.txt"
        with prefixes.open("w") as out:
            for q,_,ids in p.m.question_set("policy")[0]:
                print(q,*ids,file=out)
                for i,entry in enumerate(seqs[q]):
                    print(q,i,entry.token,file=out)
        env=dict(os.environ, NUC_DEV_FEATURES=str(dev),NUC_PREFIXES=str(prefixes),
                 NUC_CODER3=str(WORK.parent/"qwen-3b/boot/model.sfm"),
                 NUC_GUIDE3=str(WORK.parent/"coder3b/train/guide.bin"),
                 CARGO_BUILD_JOBS="1",CARGO_PROFILE_RELEASE_PANIC="unwind")
        env.pop("NUC_STEP_HEADS",None)
        for name in ("experiments","ja"):
            (folder/name).symlink_to(ROOT/name,target_is_directory=True)
        nuc=folder/"nuc"
        shutil.copytree(ROOT/"nuc/src",nuc/"src")
        for pattern in ("build*.rs","Cargo.*"):
            for path in (ROOT/"nuc").glob(pattern):
                shutil.copyfile(path,nuc/path.name)
        with (nuc/"src/host.rs").open("a") as out:
            out.write("\nmod cutoff;\n")
        shutil.copyfile(HERE/"score.rs",nuc/"src/host/cutoff.rs")
        command=["cargo","+nightly-2026-02-12","test","--locked","--offline","--release",
                 "--lib","-Zbuild-std","--target","x86_64-apple-darwin",
                 "--manifest-path",nuc/"Cargo.toml","--target-dir",WORK.parent/"x86-test",
                 "host::cutoff::scores","--","--ignored","--exact","--test-threads=1","--nocapture"]
        raw=subprocess.check_output(command,cwd=ROOT,env=env,text=True)
    assert "1 passed; 0 failed" in raw and raw.count("CUTOFF BEGIN")==raw.count("CUTOFF END 717")==1
    text=raw[raw.index("CUTOFF BEGIN"):raw.index("CUTOFF END 717")+len("CUTOFF END 717")]+"\n"
    assert len(text.splitlines())==719
    (WORK/"scores.log").write_text(text)
    print("717 records",sha256(text.encode()).hexdigest())


if __name__=="__main__":
    if not __debug__:
        raise ValueError("enable assertions")
    build()
