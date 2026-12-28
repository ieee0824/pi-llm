"""Recreate the existing 320-question teacher, retaining sequence boundaries.

On-disk records (little endian) are grouped by prompt. First come the prompt
index, number of records and the first token. Each record contains the state
before the current token, its embedding, and the next token and runner.
"""
from hashlib import sha256
import json
from pathlib import Path
import struct
import sys
import time

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-27-nuc-15-exact"))
import teacher as old
from teacher import mx

TRAIN = Path("build/nuc/coder3b/train")
INPUT = "d72fb14ed8b28908b23e34b023b25164530c7fa349d52e71a4e1cc24ccf82ac3"
QUESTIONS = "c57e0a285e6c1d79b108df6a01db1dd9810204a3e50df8c4cf9b6546ed39ad85"
D = 2048


def generate(model, prompts, limit=112):
    n = max(map(len, prompts))
    pad = mx.array([n-len(p) for p in prompts])
    ids = mx.array([[0]*(n-len(p))+p for p in prompts], dtype=mx.int32)
    cache, past, last = [None]*len(model[2]), 0, None
    alive = [True]*len(prompts)
    labels = [[] for _ in prompts]
    records = [bytearray() for _ in prompts]
    for step in range(limit):
        a, b, state, inp = old.forward(model, ids, pad, cache, past)
        if last is not None:
            xs = memoryview(mx.contiguous(mx.concatenate((last, inp), axis=1))).cast("B")
        for j, (y, z) in enumerate(zip(a.tolist(), b.tolist(), strict=True)):
            if not alive[j]:
                continue
            assert y != z and 0 <= y < old.PIECES and 0 <= z < old.PIECES
            labels[j].append(y)
            if last is not None:
                records[j].extend(xs[j*8*D:(j+1)*8*D])
                records[j].extend(struct.pack("<II", y, z))
            alive[j] = y not in old.EOS
        if not any(alive):
            break
        last, ids, past = state, a[:, None], past+ids.shape[1]
    for ys, rec in zip(labels, records, strict=True):
        assert len(ys) == limit or ys[-1] in old.EOS
        assert len(rec) == (len(ys)-1)*(D*2+2)*4
        yield ys, rec


def main(dst):
    if not __debug__:
        raise ValueError("enable assertions")
    raw = (TRAIN/"inputs.json").read_bytes()
    assert sha256(raw).hexdigest() == INPUT
    assert sha256((TRAIN/"questions.json").read_bytes()).hexdigest() == QUESTIONS
    sanity, *prompts = json.loads(raw)
    order = sorted(range(len(prompts)), key=lambda i: len(prompts[i]))
    assert len(order) == 320 and len(set(map(tuple, prompts))) == 320
    dst.mkdir(exist_ok=True, parents=True)
    assert not (dst/"records.bin").exists() and not (dst/"ids.json").exists()
    start = time.monotonic()
    old.D, old.FF, old.LAYERS, old.SIZE, old.CRC = old.PROFILES["3b"]
    mx.set_cache_limit(128 << 20)
    model = old.weights(Path("build/nuc/qwen-3b/boot/model.sfm"))
    (ys, _), = generate(model, [sanity], limit=2)
    assert ys == [17, 151645]
    total = 0
    print("sanity", ys, "prompts", len(order), "input_sha256", INPUT, flush=True)
    out = [None] * len(order)
    tmp = dst / "records.tmp"
    with tmp.open("xb") as stream:
        for offset in range(0, len(order), 32):
            idx = order[offset:offset+32]
            parts = generate(model, [prompts[i] for i in idx])
            for i, (ids, rec) in zip(idx, parts, strict=True):
                out[i] = ids
                n = len(ids)-1
                stream.write(struct.pack("<III", i, n, ids[0]))
                stream.write(rec)
                total += n
            print(f"done={offset+32} examples={total} peak_MiB={mx.get_peak_memory()//(1<<20)} "
                  f"elapsed={time.monotonic()-start:.1f}s", flush=True)
        assert stream.tell() == 12*len(order)+total*4*(2*D+2)
    raw = (json.dumps(out, separators=(",", ":"))+"\n").encode()
    print(f"ids_sha256={sha256(raw).hexdigest()}")
    with tmp.open("rb") as stream:
        import hashlib
        print("teacher_sha256=" + hashlib.file_digest(stream, "sha256").hexdigest())
    tmp.rename(dst/"records.bin")
    with (dst/"ids.json").open("xb") as stream:
        stream.write(raw)


if __name__ == "__main__":
    main(Path(sys.argv[1]))
