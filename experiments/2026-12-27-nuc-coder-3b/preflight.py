"""Validate frozen splits and create expected input IDs with the independent Go tokenizer."""
from pathlib import Path
import hashlib
import json
import subprocess
import sys
import tasks

ROOT = Path(__file__).resolve().parents[2]
HERE = Path(__file__).resolve().parent
PREV = HERE.parent / "2026-12-27-nuc-15-exact"
sys.path.insert(0, str(PREV))
try:
    import audit
finally:
    # Keep this experiment's check_vm module ahead of the 1.5B script.
    sys.path.remove(str(PREV))


def questions(stage):
    if stage == "dev":
        return audit.prompts("dev")
    assert stage == "confirm"
    return list(tasks.questions())


def preflight(folder):
    tasks.check()
    train = (folder/"train/questions.json").read_bytes()
    assert hashlib.sha256(train).hexdigest() == "c57e0a285e6c1d79b108df6a01db1dd9810204a3e50df8c4cf9b6546ed39ad85"
    dev, confirm = questions("dev"), questions("confirm")
    assert len(set(dev + confirm)) == 22
    other = "\n".join(json.loads(train) + dev + audit.prompts("confirm"))
    other += (ROOT/"cmd/qwenpack/data.go").read_text()
    for (sig, _), q in zip(tasks.TASKS, confirm, strict=True):
        assert sig.split("(")[0] not in other and q not in other
    tokens = ["go", "run", "-p", "1", "-buildvcs=false", str(audit.LEGACY/"tokens.go")]
    payload = json.dumps([audit.PREFIX + q for q in dev+confirm], ensure_ascii=False).encode()
    print("prefixed prompts SHA256", hashlib.sha256(payload).hexdigest())
    ids = json.loads(subprocess.check_output(tokens, input=payload, cwd=ROOT))
    assert len({tuple(row) for row in ids}) == len(ids) == 22
    assert ids[:10] == json.loads((PREV/"inputs.json").read_text())["dev"]
    assert not {tuple(row) for row in ids[10:]}.intersection(
        map(tuple, json.loads((folder/"train/inputs.json").read_text())))
    print("training=320 dev=10 confirm=12 no identical prompts or input IDs in holdout")
    inputs = dict(dev=ids[:10], confirm=ids[10:])
    for stage, rows in inputs.items():
        print(stage, "token counts", [len(v) for v in rows])
        assert all(len(v)+audit.LIMITS[stage] <= 4096 for v in rows)
    out = json.dumps(inputs, separators=(",", ":")) + "\n"
    if (HERE/"inputs.json").exists():
        assert out == (HERE/"inputs.json").read_text()
    (folder/"inputs.json").write_text(out)


if __name__ == "__main__":
    if not __debug__:
        raise RuntimeError("assertions must be enabled")
    preflight(Path(sys.argv[1]))
