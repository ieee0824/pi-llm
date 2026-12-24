"""Build a host-only checker from the local sources. Write only to a temporary directory."""
import hashlib
import os
from pathlib import Path
import platform
import subprocess
import tempfile

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
SRC = ROOT / "ja/sarashina/src"
ASSETS = Path(os.environ.get("SARA_ASSETS", ROOT / "build/sarashina/dev-kv2048/assets")).resolve()


def read(path, binary=False):
    data = path.read_bytes()
    name = path.relative_to(ROOT) if path.is_relative_to(ROOT) else path.name
    print(f"{hashlib.sha256(data).hexdigest()}  {name}", flush=True)
    return data if binary else data.decode("utf-8")


def section(text, a, b, include_b=False):
    start = text.index(a)
    end = text.index(b, start)
    return text[start:end + (len(b) if include_b else 0)]


def replace_once(text, a, b):
    assert text.count(a) == 1, f"check source for {a!r}"
    return text.replace(a, b)


def generate(tmp):
    # Compile the original tokenizer intact and add a clone with just a new
    # candidate iterator. Both paths share the exact DP and backtracking code.
    tokenizer = read(SRC / "text.rs")
    probe = section(tokenizer, "    let mask = HASHES.len()", "\n}", True)
    probe = replace_once(probe, "        let id = u32at(HASHES", "        counts.slots += 1;\n        let id = u32at(HASHES")
    encode = section(tokenizer, "    pub fn encode(", "\n    }", True)
    encode = replace_once(encode, "pub fn encode(&mut self,",
                          "pub fn counted(&mut self, mode: u8, masks: &[u32; 1024], counts: &mut Counts,")
    loop = section(encode, "            for j in end..=", "                if let Some(id) = find(&self.raw[i..j]) {", True)
    encode = replace_once(encode, loop, r"""
            let allowed = if mode == 3 { masks[ch as usize & 1023] } else { u32::MAX };
            let cap = MAX_PIECE.min(32 - allowed.leading_zeros() as usize);
            let mut h = 2166136261u32;
            for j in (i + 1)..=n.min(i + cap) {
                if mode > 0 {
                    h = (h ^ u32::from(self.raw[j - 1])).wrapping_mul(16777619);
                    counts.bytes += 1;
                }
                if j < end || (mode >= 2 && !s.is_char_boundary(j)) || (allowed & (1 << (j - i - 1))) == 0 {
                    continue;
                }
                if mode == 0 {
                    h = 2166136261;
                    for b in &self.raw[i..j] {
                        h = (h ^ u32::from(*b)).wrapping_mul(16777619);
                        counts.bytes += 1;
                    }
                }
                counts.queries += 1;
                if let Some(id) = probe(&self.raw[i..j], h, counts) {""")
    (tmp / "tokenizer.rs").write_text(
        tokenizer + "\nuse crate::Counts;\n"
        + "fn probe(key: &[u8], h: u32, counts: &mut Counts) -> Option<usize> {\n"
        + probe + "\nimpl Tokenizer {\n" + encode + "\n}\n"
        + 'include!("token_tests.rs");\n'
    )
    (tmp / "prefix.rs").write_text(read(SRC / "prefix.rs") + """
impl Prefix {
    pub fn blank() -> Self { Self { ids: [0; CTX], length: 0, session: 0, mode: 0 } }
}
""")
    sfm = read(SRC / "sfm.rs")
    (tmp / "sfm.rs").write_text("\n".join(section(sfm, "pub fn " + name + "(", "\n}", True)
                                            for name in ("u32at", "from_bf", "to_bf")))
    kv = read(SRC / "kv_eval.rs")
    fast = read(SRC / "kv_fast.rs")
    (tmp / "kv.rs").write_text(section(kv, "const fn width(", "// This is part of USB WORK")
                                + section(fast, "// put() rounds", "#[cold]"))
    net = read(SRC / "net.rs")
    best = section(net, "        let mut p = Prediction {", "        Some(p)")
    best = replace_once(best, "self.logits", "logits")
    best = replace_once(best, "if v > p.score", "if gt(v, p.score, &mut comparisons)")
    best = replace_once(best, "if v > p.runner", "if gt(v, p.runner, &mut comparisons)")
    (tmp / "top.rs").write_text(section(net, "pub struct Prediction {", "\n}", True)
        + "\nfn reference(logits: &[f32]) -> (Prediction, usize) {\n    let mut comparisons = 0;\n"
        + best + "(p, comparisons)\n}\n")
    index = read(ASSETS / "index.rs")
    consts = [s for s in index.splitlines() if s.startswith(("const CTX:", "const MAX_PIECE:", "const UNK:"))]
    consts.extend(s for s in net.splitlines() if s.startswith(("const HEAD:", "const KV:", "const GROUPS:", "const LAYERS:")))
    assert len(consts) == 7, consts
    (tmp / "index.rs").write_text("\n".join(consts))
    for name in ("hashes.bin", "names.bin", "offsets.bin", "scores.bin"):
        read(ASSETS / name, binary=True)
    prompts = []
    for name in ("gate-overlap", "integration", "value-columns"):
        lines = read(ROOT / f"experiments/2026-12-23-sarashina-{name}/prompts.txt").splitlines()
        prompts.extend(s.split(" ", 1)[1] for s in lines)
    assert len(set(prompts)) == len(prompts) == 15
    (tmp / "dev.txt").write_text("\n".join(prompts))
    for name in ("check.rs", "token_tests.rs"):
        (tmp / name).write_text(read(HERE / name))


def run():
    read(HERE / "run.py")
    print(platform.system(), platform.machine(), subprocess.check_output(["rustc", "--version"], text=True).strip(), flush=True)
    with tempfile.TemporaryDirectory() as d:
        tmp = Path(d)
        generate(tmp)
        env = dict(os.environ, SARA_ASSETS=str(ASSETS))
        cli = ["rustc", "--edition=2021", "-C", "opt-level=1", "--cfg", 'feature="kv-k8v7"']
        clt = Path("/Library/Developer/CommandLineTools")
        if platform.system() == "Darwin" and (clt / "usr/bin/clang").exists():
            env["SDKROOT"] = str(clt / "SDKs/MacOSX.sdk")
            cli.extend(["-C", f"linker={clt}/usr/bin/clang", "-C", f"link-arg=-B{clt}/usr/bin"])
        subprocess.run([*cli, "check.rs", "-o", "check"], env=env, cwd=tmp, check=True)
        subprocess.run([str(tmp / "check")], cwd=tmp, check=True)


if __name__ == "__main__":
    run()
