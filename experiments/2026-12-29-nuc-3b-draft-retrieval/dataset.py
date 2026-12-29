"""Read the two old development traces. Alignment, data and overlap checks."""
from hashlib import sha256
import json
import os
from pathlib import Path
import struct
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-28-nuc-code-draft"))
import policies as old

HASH = {
    "NUC_DEV_FEATURES": "0068dff143839c522b4323b733f37c3dbf4c9212e71108600735e9fd5032b6d6",
    "NUC_POLICY_FEATURES": "c878dc10c3b934cbf4f8bfb0932ae1eaed66a7069824617512c3894dae1dfd64",
}
TRAIN = "f8e997886aba7b56751c4426ca3d1b59b64b64b3005abe51a12a7581329b5364"
INPUT = "d72fb14ed8b28908b23e34b023b25164530c7fa349d52e71a4e1cc24ccf82ac3"
TEACHER = "fdee5c6f63b042978c4cb86dba9e656f054238b0da8bcc2567a6f53720b8aab4"
P = old.c.p
CUTOFF, CFG = old.c.config(old.K)


def data(name):
    if name == "coding":
        qs, limit, _ = old.cross.prompts("coding")
        seqs = old.cross.m.decisions.recorded(old.HERE / "choices.log", old.TRACE, len(qs))
        heads = P.read_heads(seqs, old.HERE / "drafts.log")
    else:
        assert name == "policy"
        qs, limit, _ = old.c.m.question_set("policy")
        seqs, heads = old.c.load()
    prompts = {q: ids for q, _, ids in qs}
    assert set(prompts) == set(seqs)
    base = P.prepare("1:40:prefer", seqs, heads, None,
                     methods=("dep",), prompts=prompts)["dep"]
    return prompts, seqs, base, limit


def training():
    prompts = Path("build/nuc/coder3b/train/inputs.json").read_bytes()
    assert sha256(prompts).hexdigest() == INPUT
    _, *items = json.loads(prompts)
    assert len(items) == len(set(map(tuple, items))) == 320
    return set(map(tuple, items))


def teacher():
    x = (old.c.HERE / "train.ids.json").read_bytes()
    assert sha256(x).hexdigest() == TEACHER
    seqs = json.loads(x)
    assert len(seqs) == 320 and sum(len(s)-1 for s in seqs) == 25882
    return seqs


def prepare(dst):
    assert sys.byteorder == "little" and __debug__
    from hashlib import file_digest
    train = Path(os.environ["NUC_STEP_HEADS"]) / "records.bin"
    with train.open("rb") as f:
        assert file_digest(f, "sha256").hexdigest() == TRAIN
    ids = teacher()
    prompts_seen = training()
    dst.mkdir(parents=True, exist_ok=True)
    with train.open("rb") as stream, (dst/"keys.bin").open("wb") as out:
        seen = set()
        for _ in ids:
            idx, n, first = struct.unpack("<III", stream.read(12))
            assert idx not in seen and ids[idx][0] == first and n + 1 == len(ids[idx])
            seen.add(idx)
            for cur, nxt in zip(ids[idx][:-1], ids[idx][1:], strict=True):
                record = stream.read(16392)
                assert struct.unpack_from("<I", record, 16384)[0] == nxt
                out.write(struct.pack("<II", cur, nxt))
                out.write(record[:8192])
        assert not stream.read(1)
    print("teacher", len(ids), sum(len(s)-1 for s in ids), TRAIN)
    with (dst/"queries.bin").open("wb") as out:
        for j, (name, env) in enumerate(zip(("coding","policy"), HASH, strict=True)):
            prompts, seqs, base, limit = data(name)
            assert (len(prompts), limit) == [(8,192),(10,128)][j]
            for prefix in prompts.values():
                assert tuple(prefix) not in prompts_seen
                prompts_seen.add(tuple(prefix))
            raw = Path(os.environ[env]).read_bytes()
            assert sha256(raw).hexdigest() == HASH[env]
            offset = 0
            for q in sorted(seqs):
                for i, row in enumerate(seqs[q]):
                    assert (q, i) == struct.unpack_from("<II", raw, offset)
                    # Only the current ID and current state, no labels or embeddings of t+1.
                    out.write(struct.pack("<IIII", j, q, i, row.token))
                    out.write(raw[offset+8:offset+8200])
                    offset += 8200
            assert offset == len(raw)
            print(name, len(seqs), offset//8200, len(base), limit, HASH[env])
    print("distinct prompts", len(prompts_seen))


if __name__ == "__main__":
    if not __debug__:
        raise SystemExit("requires Python assertions")
    prepare(Path(sys.argv[1]))
