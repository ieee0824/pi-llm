"""Collect three earlier states of the same frozen teacher, strictly before the token."""
from hashlib import sha256
import json
from pathlib import Path
import struct
import sys
import time
from unittest.mock import patch

HERE = Path(__file__).resolve().parent
BASE = HERE.parent/"2026-12-28-nuc-3b-multistep"
sys.path.insert(0, str(BASE))
from make_examples import TRAIN, QUESTIONS, INPUT, old, mx, D

ROW = 8*(D+1)
TAPS = (2,18,33)
TEACHER = "f8e997886aba7b56751c4426ca3d1b59b64b64b3005abe51a12a7581329b5364"


class Capture:
    def __init__(self, model):
        self.norm = mx.fast.rms_norm
        self.weights = [value for block in model[2] for value in block[:2]]+[model[1]]
        self.taps = []
        self.count = 0

    def __call__(self, x, weight, eps):
        # The teacher calls pre-attention, pre-MLP for each block, then the final norm.
        assert self.weights[self.count] is weight
        if self.count in (2*k for k in TAPS):
            self.taps.append(x[:, -1])
        self.count += 1
        return self.norm(x, weight, eps)

    def take(self):
        assert self.count == len(self.weights) == 73 and len(self.taps) == 3
        data = mx.contiguous(mx.concatenate(self.taps, axis=1))
        self.taps = []
        self.count = 0
        return data


def batch(model, ids, order, answers, source, out, sanity=False):
    n = max(map(len, ids))
    pad = mx.array([n-len(p) for p in ids])
    tokens = mx.array([[0]*(n-len(p))+p for p in ids], dtype=mx.int32)
    cache, past, last, previous = [None]*len(model[2]), 0, None, None
    hook = Capture(model)
    saved = 0
    for step in range(max(len(answers[q]) for q in order)):
        with patch.object(mx.fast, "rms_norm", hook):
            a, b, state, inp = old.forward(model, tokens, pad, cache, past)
        tap = hook.take()
        mx.eval(tap)
        if last is not None:
            xs = memoryview(mx.contiguous(mx.concatenate((last, inp), axis=1))).cast("B")
            earlier = memoryview(previous).cast("B")
        for j, (q,y,z) in enumerate(zip(order,a.tolist(),b.tolist(),strict=True)):
            if step >= len(answers[q]):
                continue
            assert answers[q][step] == y and y != z and z < old.PIECES
            if step and not sanity:
                assert answers[q][step-1] not in old.EOS
                old_row = bytes(xs[j*8*D:(j+1)*8*D])+struct.pack("<II", y, z)
                assert source[q][(step-1)*ROW:step*ROW] == old_row, (q,step)
                # Time t-1 state and embedding of the already committed token only.
                out.write(struct.pack("<II",q,step-1))
                out.write(old_row[:-8])
                out.write(earlier[j*12*D:(j+1)*12*D])
                out.write(old_row[-8:])
                saved += 1
        previous, last, past, tokens = tap, state, past+tokens.shape[1], a[:,None]
    return saved


def main(src, dst):
    start = time.monotonic()
    raw = (TRAIN/"inputs.json").read_bytes()
    assert sha256(raw).hexdigest() == INPUT
    assert sha256((TRAIN/"questions.json").read_bytes()).hexdigest() == QUESTIONS
    sanity, *prompts = json.loads(raw)
    order = sorted(range(len(prompts)), key=lambda i: len(prompts[i]))
    assert len(order) == 320 and len(set(map(tuple, prompts))) == 320
    assert (src/"ids.json").read_bytes() == (BASE/"train.ids.json").read_bytes()
    answers = json.loads((src/"ids.json").read_text())
    with (src/"records.bin").open("rb") as f:
        import hashlib
        assert hashlib.file_digest(f, "sha256").hexdigest() == TEACHER
    old.D, old.FF, old.LAYERS, old.SIZE, old.CRC = old.PROFILES["3b"]
    mx.set_cache_limit(128 << 20)
    model = old.weights(Path("build/nuc/qwen-3b/boot/model.sfm"))
    assert batch(model, [sanity], [0], [[17,151645]], None, None, sanity=True) == 0
    print("sanity OK", INPUT, TEACHER, TAPS, flush=True)
    dst.mkdir(exist_ok=True)
    total = 0
    tmp = dst/"layers.tmp"
    assert not (dst/"layers.bin").exists()
    with (src/"records.bin").open("rb") as f, tmp.open("xb") as out:
        for offset in range(0,320,32):
            idx = order[offset:offset+32]
            source = {}
            for q in idx:
                i, count, first = struct.unpack("<III",f.read(12))
                assert (i,count,first) == (q,len(answers[q])-1,answers[q][0])
                source[i] = f.read(count*ROW)
                assert len(source[i]) == count*ROW
            n = batch(model, [prompts[q] for q in idx], idx, answers, source, out)
            assert n == sum(len(answers[q])-1 for q in idx)
            total += n
            print(f"prompts={offset+32} matched={total} elapsed={time.monotonic()-start:.1f}s "
                  f"peak_MiB={mx.get_peak_memory()//(1<<20)}", flush=True)
        assert not f.read(1) and total == 25882
        assert out.tell() == total * (20*D+16)
    with tmp.open("rb") as f:
        print(f"bytes={tmp.stat().st_size} sha256={hashlib.file_digest(f,'sha256').hexdigest()}")
    tmp.rename(dst/"layers.bin")


if __name__ == "__main__":
    if not __debug__:
        raise RuntimeError("enable assertions")
    main(*map(Path, sys.argv[1:]))
