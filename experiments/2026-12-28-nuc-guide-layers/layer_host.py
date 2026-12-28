"""Run x86-64 tests in a private copy. No changes to guest or to Pi sources."""
import hashlib
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
from layer_fit import HERE, ROOT, WORK, GUIDE, verify

CHOICES = HERE.parent/"2026-12-28-nuc-3b-25/choices.log"
DEV = WORK.parent/"multistep/dev.bin"
EXACT = "c878dc10c3b934cbf4f8bfb0932ae1eaed66a7069824617512c3894dae1dfd64"
LAYER = WORK/"dev-layers.bin"


def replace(file, marker, replacement):
    source = file.read_text()
    assert source.count(marker) == 1
    file.write_text(source.replace(marker, replacement))


def stage(work):
    (work/"experiments").symlink_to(ROOT/"experiments",target_is_directory=True)
    ja = work/"ja/sarashina/src"
    shutil.copytree(ROOT/"ja/sarashina/src", ja)
    nuc = work/"nuc"
    shutil.copytree(ROOT/"nuc/src", nuc/"src")
    for pattern in ("Cargo.*","build*.rs"):
        for path in (ROOT/"nuc").glob(pattern):
            shutil.copy(path, nuc)
    with (nuc/"src/host.rs").open("a") as out:
        out.write("\npub(crate) mod host_layers;\n")
    shutil.copy(HERE/"host_layers.rs",nuc/"src/host")
    replace(ja/"qwen/net.rs","        for l in 0..LAYERS {\n            let pre = vector(&mut b, D);",
            """        for l in 0..LAYERS {
            if D == 2048 { crate::host::host_layers::tap(l,x); }
            let pre = vector(&mut b, D);""")
    test = nuc/"src/host/replay3.rs"
    replace(test, "    let mut task = 0;", """    let mut layers = std::io::BufWriter::new(std::fs::File::create_new(
        std::env::var_os("NUC_LAYER_FEATURES").unwrap()).unwrap());
    let mut task = 0;""")
    replace(test,"                        checked += 1;", """                        super::host_layers::save(&mut layers, task, j, row);
                        checked += 1;""")
    replace(test,"        out.flush().unwrap();","        layers.flush().unwrap();\n        out.flush().unwrap();")
    # Only replace the way input vectors are filled. All normalization, packed
    # matrix operations, activation, ranking and softmax remain shared.
    replace(nuc/"src/trio/extend.rs","        for chunk in self.input.chunks_exact_mut(THREE_D) {","""
        self.predict_prepared()
    }

    pub(crate) fn predict_layers(&mut self,embed:Matrix<'_>,id:usize,layers:&[Vec<f32>])
        -> Option<(usize,f32)> {
        assert_eq!(self.input.len(), 4*THREE_D);
        assert_eq!(layers.len(),3);
        assert!(id<151643);
        self.input[..THREE_D].copy_from_slice(&layers[0]);
        embed.extract(id, &mut self.input[THREE_D..2*THREE_D]);
        self.input[2*THREE_D..3*THREE_D].copy_from_slice(&layers[1]);
        self.input[3*THREE_D..].copy_from_slice(&layers[2]);
        self.predict_prepared()
    }

    fn predict_prepared(&mut self) -> Option<(usize,f32)> {
        let n = self.input.len();
        for chunk in self.input.chunks_exact_mut(THREE_D) {""")
    return nuc


def run(mode, directory):
    assert mode in ("extract","predict") and __debug__
    assert hashlib.sha256(DEV.read_bytes()).hexdigest() == EXACT
    inputs = WORK/"dev-final.bin"
    extracting = mode == "extract"
    if extracting:
        assert not inputs.exists() and not LAYER.exists()
    else:
        verify(directory)
        assert inputs.read_bytes() == DEV.read_bytes()
        assert (WORK/"verified.sha256").read_text().strip() == hashlib.sha256(LAYER.read_bytes()).hexdigest()
    env = dict(os.environ, NUC_DEV_FEATURES=str(inputs), NUC_LAYER_FEATURES=str(LAYER),
               NUC_LAYER_HEADS=str(directory), NUC_GUIDE3=str(GUIDE), NUC_CHOICES=str(CHOICES),
               NUC_CODER3=str(WORK.parent/"qwen-3b/boot/model.sfm"),
               NUC_DEV_TRACE=str(HERE.parent/"2026-12-27-nuc-coder-3b/board/A.log"),
               CARGO_BUILD_JOBS="1", CARGO_PROFILE_RELEASE_PANIC="unwind")
    env.pop("NUC_STEP_HEADS",None)
    test = "host::replay3::decisions" if extracting else "host::host_layers::predict"
    with tempfile.TemporaryDirectory(dir=WORK) as temp:
        nuc = stage(Path(temp))
        command = ["cargo", "+nightly-2026-02-12", "test", "--locked", "--offline", "--release",
                   "--lib", "-Zbuild-std", "--target", "x86_64-apple-darwin",
                   "--manifest-path", nuc/"Cargo.toml", "--target-dir", WORK.parent/"x86-test",
                   test, "--", "--ignored", "--exact", "--test-threads=1", "--nocapture"]
        raw = WORK/f"{mode}.out"
        with raw.open("w") as out:
            subprocess.run(command, check=True, env=env, cwd=ROOT, stdout=out)
    data = raw.read_text()
    assert "1 passed; 0 failed" in data
    key = "REPLAY" if extracting else "LAYERS"
    first = key+" BEGIN"
    last = key+(" END 10 717" if extracting else " END 717")
    assert data.count(first) == data.count(last) == 1
    record = data[data.index(first):data.index(last)+len(last)]+"\n"
    if extracting:
        assert record == CHOICES.read_text() and inputs.read_bytes() == DEV.read_bytes()
        assert LAYER.stat().st_size == 717*(3*2048*4+8)
        digest = hashlib.sha256(LAYER.read_bytes()).hexdigest()
        (WORK/"verified.sha256").write_text(digest+"\n")
        print("matched 717 final features, top-2 bits, IDs and decisions",EXACT)
        print("prior layers",LAYER.stat().st_size,digest)
    else:
        assert len(record.splitlines()) == 719
        (WORK/"layers.log").write_text(record)
        print(last,hashlib.sha256(record.encode()).hexdigest())


if __name__ == "__main__":
    if not __debug__:
        raise RuntimeError("enable assertions")
    run(sys.argv[1],Path(sys.argv[2]).resolve())
