"""Run the unmodified guest prediction routine against archived development data."""
from collections import Counter
from hashlib import sha256
import json
import struct
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
from build import HERE, ROOT, BUILD, BASE


def verify(directory):
    tokens = Counter(t for seq in json.loads((BASE/"train.ids.json").read_text()) for t in seq[3:])
    assert sum(tokens.values()) == 25242
    classes = sorted(range(151665), key=lambda t: (-tokens[t], t))[:1023]+[0xffffffff]
    for seed in [42, 43]:
        for lag in range(3):
            name = f"lag{lag}-{seed}"
            data = (directory/(name+".bin")).read_bytes()
            log = (BUILD/(name+".log")).read_text()
            width = (2+lag)*2048
            assert len(data) == (width+1024)*256*5//8+4096
            assert list(struct.unpack("<1024I",data[-4096:])) == classes
            assert log.startswith(f"head={name} features={width} hidden=256 rows=25242 epochs=16 seed={seed},15\n")
            assert log.count("training_token_hits=") == 16
            assert f"head={name} bytes={len(data)} sha256={sha256(data).hexdigest()} " in log


def replay(directory):
    assert directory.is_absolute()
    verify(directory)
    run_host(directory, BUILD, HERE/"replay.rs")


def run_host(directory, work_dir, probe):
    """Test a caller-verified set of heads in a private copy of the guest."""
    assert work_dir.parent==BUILD.parent and directory.is_absolute()
    dev = BUILD.parent/"multistep/dev.bin"
    assert sha256(dev.read_bytes()).hexdigest() == "c878dc10c3b934cbf4f8bfb0932ae1eaed66a7069824617512c3894dae1dfd64"
    env = dict(os.environ, NUC_CONTEXT_HEADS=str(directory), NUC_DEV_FEATURES=str(dev),
               NUC_CHOICES=str(HERE.parent/"2026-12-28-nuc-3b-25/choices.log"),
               NUC_CODER3=str(BUILD.parent/"qwen-3b/boot/model.sfm"),
               NUC_GUIDE3=str(BUILD.parent/"coder3b/train/guide.bin"),
               CARGO_BUILD_JOBS="1", CARGO_PROFILE_RELEASE_PANIC="unwind")
    env.pop("NUC_STEP_HEADS", None)
    with tempfile.TemporaryDirectory(dir=work_dir) as temp:
        work = Path(temp)
        for name in ("experiments", "ja"):
            (work/name).symlink_to(ROOT/name, target_is_directory=True)
        nuc = work/"nuc"
        shutil.copytree(ROOT/"nuc/src", nuc/"src")
        for pattern in ("Cargo.*", "build*.rs"):
            for path in (ROOT/"nuc").glob(pattern):
                shutil.copy(path, nuc)
        with (nuc/"src/host.rs").open("a") as f:
            f.write("\nmod context;\n")
        shutil.copy(probe, nuc/"src/host/context.rs")
        command = ["cargo", "+nightly-2026-02-12", "test", "--locked", "--offline", "--release",
                   "--lib", "-Zbuild-std", "--target", "x86_64-apple-darwin",
                   "--manifest-path", nuc/"Cargo.toml", "--target-dir", BUILD.parent/"x86-test",
                   "host::context::predict", "--", "--ignored", "--exact", "--test-threads=1", "--nocapture"]
        result = subprocess.run(command, check=True, env=env, cwd=ROOT, stdout=subprocess.PIPE, text=True)
    out = result.stdout
    assert "1 passed; 0 failed" in out and out.count("HISTORY BEGIN") == out.count("HISTORY END 717") == 1
    text = out[out.index("HISTORY BEGIN"):out.index("HISTORY END 717")+len("HISTORY END 717")]+ "\n"
    assert len(text.splitlines()) == 719
    (work_dir/"history.log").write_text(text)
    print(text.splitlines()[-1], sha256(text.encode()).hexdigest())


if __name__ == "__main__":
    replay(Path(sys.argv[1]))
