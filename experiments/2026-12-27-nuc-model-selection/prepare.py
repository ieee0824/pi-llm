"""Build two offline Go reference runners. No EFI, USB or LAN changes."""
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
OUT = ROOT / "build/nuc/selection"
SMALL, LARGE = "qwen-0.5b", "qwen-1.5b"
SNAP = ROOT / "build/asm-comparison"
OLD = ROOT / "experiments/2026-12-24-asm-comparison"
SOURCE_SHA = "c1b9b30e907950516ba3c646bdf570d8084c25a6410a0cdca80cf04b11bc13a8"
ENV = dict(os.environ, GOMAXPROCS="2", VECLIB_MAXIMUM_THREADS="2", GOWORK="off",
           GOCACHE=str(ROOT / "build/nuc/gocache"), GOPROXY="off", GOTOOLCHAIN="local")


def run(*args, stdout=None):
    subprocess.run([str(x) for x in args], cwd=ROOT, check=True, env=ENV, stdout=stdout)


def digest(p):
    h = hashlib.sha256()
    with p.open("rb") as f:
        for block in iter(lambda: f.read(4*1024*1024), b""):
            h.update(block)
    return h.hexdigest()


def read_json(path):
    return json.loads(path.read_text(encoding="utf-8"))


def runner(name):
    return OUT / ("reference-" + name)


def source_overlay():
    """Only the 1.5B runner gets these changes. Source files stay untouched."""
    original = ROOT / "internal/qwen/model.go"
    model = original.read_text()
    changes = {"D": (896, 1536), "H": (64, 128), "KV": (128, 256),
               "F": (4864, 8960), "L": (24, 28)}
    for key, (old, new) in changes.items():
        model, n = re.subn(rf"(?m)^(\s*{key}\s*=\s*){old}$", rf"\g<1>{new}", model)
        assert n == 1, key
    # Retain the layout length check and use the experiment's own size cap.
    for before, after in [
        ("off > 296<<20", "off > 1024<<20"),
        ("f9523886352217ded3aeeef552b381af79d568c6d49a4b9e423288cea56b0a44", SOURCE_SHA)
    ]:
        assert model.count(before) == 1
        model = model.replace(before, after)
    model = model.replace("0.5B-Instruct", "1.5B-Instruct")
    reference = ROOT / "cmd/qwenpack/reference.go"
    ref = reference.read_text()
    before = "float64(z) * 0.125"
    assert ref.count(before) == 1
    ref = ref.replace(before, "float64(z) / math.Sqrt(float64(head))")
    paths = {}
    for path, data in ((original, model), (reference, ref)):
        target = OUT / path.name
        target.write_text(data)
        paths[str(path)] = str(target)
    overlay = OUT / "overlay.json"
    overlay.write_text(json.dumps({"Replace": paths}))
    return "-overlay=" + str(overlay)


def check(name):
    cfg = read_json(SNAP / name / "config.json")
    dims = tuple(cfg[k] for k in ("hidden_size", "intermediate_size", "num_hidden_layers",
                                  "num_attention_heads", "num_key_value_heads", "vocab_size"))
    assert dims == {SMALL: (896, 4864, 24, 14, 2, 151936),
                    LARGE: (1536, 8960, 28, 12, 2, 151936)}[name]
    assert cfg["tie_word_embeddings"] and cfg["model_type"] == "qwen2"
    assert cfg["rope_theta"] == 1e6 and cfg["rms_norm_eps"] == 1e-6
    assert cfg["hidden_act"] == "silu" and not cfg["use_sliding_window"]
    assert digest(SNAP / name / "tokenizer_config.json") == (
        "959e7f1d9a1b7641a6d6ce05ca97b75c7894fcb66cbe5a040406458fb1128ee4")
    # qwenpack validates the original weights and tokenizer against pinned hashes.
    known = [read_json(OLD / name / f"q{i}.json") for i in range(1, 4)]
    p = OUT / (name + "-dev.json")
    p.write_text(json.dumps([r["Prompt"] for r in known], ensure_ascii=False))
    result = OUT / (name + "-dev.jsonl")
    with result.open("w") as f:
        run(runner(name), "-variant", "original", "-src", SNAP/name,
            "-length", "6", "-prompts", p, stdout=f)
    current = list(map(json.loads, result.read_text().splitlines()))
    assert len(current) == len(known)
    for i, (a, b) in enumerate(zip(known, current), 1):
        assert a["InputIDs"] == b["InputIDs"] and a["Prompt"] == b["Prompt"]
        expected = a["OutputIDs"][:6]
        ids = [r["ID"] for r in b["Tokens"]]
        if b["EOS"]:
            assert ids.pop() in (151643, 151645)
        assert ids == expected and b["EOS"] == (len(expected) < 6), (name, i, expected, ids)
        print(name, "dev", i, "inputs", len(b["InputIDs"]), "tokens", ids,
              "eos", b["EOS"], "match", flush=True)


if __name__ == "__main__":
    assert __debug__
    OUT.mkdir(exist_ok=True, parents=True)
    overlay = source_overlay()
    for model in (SMALL, LARGE):
        opts = [] if model == SMALL else [overlay]
        run("go", "build", "-p", "1", "-buildvcs=false", *opts, "-o", runner(model), "./cmd/qwenpack")
        check(model)
    print("Building QW41 C with the 1.5B snapshot", flush=True)
    run(runner(LARGE), "-src", SNAP/LARGE, "-variant", "C", "-out", OUT/LARGE)
