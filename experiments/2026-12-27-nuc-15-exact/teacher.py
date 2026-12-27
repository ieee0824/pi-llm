"""Create proposal data only. The NUC's original kernel remains the score oracle."""
import json
import struct
import sys
import time
import zlib
from pathlib import Path

import mlx.core as mx

KV, VOCAB, PIECES = 256, 151936, 151665
PROFILES = {
    "1.5b": (1536, 8960, 28, 965310528, 0x100689BC),
    "3b": (2048, 11008, 36, 1929527360, 0x1EF377ED),
}
D, FF, LAYERS, SIZE, CRC = PROFILES["1.5b"]
EOS = {151643, 151645}


def weights(path):
    with path.open("rb") as f:
        crc = 0
        while data := f.read(1 << 20):
            crc = zlib.crc32(data, crc)
        assert crc == CRC and f.tell() == SIZE, (path, hex(crc), f.tell())
        f.seek(64)

        def floats(n):
            return mx.array(memoryview(f.read(n * 4)).cast("f"))

        def layer(rows, cols):
            # QW41 C interleaves 16 rows. Each byte has columns j, j+4.
            data = f.read(rows * cols // 2)
            q = mx.array(memoryview(data).cast("I")).reshape(rows // 16, cols // 8, 16)
            q = mx.transpose(q, (0, 2, 1)).reshape(rows, -1)
            w = mx.zeros_like(q)
            for j in range(4):
                w |= ((q >> (8*j)) & 15) << (4*j)
                w |= ((q >> (8*j+4)) & 15) << (4*j+16)
            s = floats(rows * (cols // 32)).reshape(rows, -1)
            b = -8 * s
            mx.eval(w, s, b)
            # Verify nibbles across row and group boundaries directly.
            for i in (0, 15, rows-1):
                for g in (0, cols//8 - 1):
                    ofs = (i//16)*cols*8 + g*64 + (i % 16)*4
                    v = data[ofs:ofs+4]
                    want = sum(((v[j % 4] >> (4*(j//4))) & 15) << (4*j) for j in range(8))
                    assert w[i, g].item() == want
            return w, s, b

        emb, final = layer(VOCAB, D), floats(D)
        blocks = [(floats(D), floats(D), floats(D + 2*KV), layer(D + 2*KV, D),
                   layer(D, D), layer(FF, D), layer(FF, D), layer(D, FF)) for _ in range(LAYERS)]
        assert not f.read(1)
    return emb, final, blocks


def project(x, matrix):
    return mx.quantized_matmul(x, matrix[0], scales=matrix[1], biases=matrix[2], group_size=32, bits=4)


def forward(model, ids, pad, cache, past):
    emb, norm, blocks = model
    batch, n = ids.shape
    # Only unpack the input rows. Keep all large matrices in the original 4 bits.
    x = mx.dequantize(*(a[ids] for a in emb), group_size=32, bits=4)
    inp = x[:, -1]
    keys = mx.arange(n + past)
    valid = keys >= pad[:, None, None, None]
    mask = mx.where(valid & (keys <= (past + mx.arange(n))[:, None]), 0., -1e9)

    def split(t, heads):
        return t.reshape(batch, n, heads, 128).transpose(0, 2, 1, 3)

    def rotate(t):
        return mx.fast.rope(t, 128, traditional=False, base=1e6, scale=1., offset=past)

    for i, (pre, post, bias, wqkv, wo, gate, up, down) in enumerate(blocks):
        a = mx.fast.rms_norm(x, pre, 1e-6)
        q, k, v = mx.split(project(a, wqkv) + bias, [D, D+KV], axis=-1)
        q = rotate(split(q, D // 128))
        k = rotate(split(k, 2)).astype(mx.bfloat16)
        v = split(v, 2).astype(mx.bfloat16)
        if past:
            k, v = (mx.concatenate((old, cur), axis=2) for old, cur in zip(cache[i], (k, v)))
        cache[i] = k, v
        tmp = mx.fast.scaled_dot_product_attention(
            q, k.astype(mx.float32), v.astype(mx.float32), scale=128**-0.5, mask=mask)
        x = x + project(tmp.transpose(0, 2, 1, 3).reshape(batch, n, D), wo)
        a = mx.fast.rms_norm(x, post, 1e-6)
        g = project(a, gate)
        x = x + project(g * mx.sigmoid(g) * project(a, up), down)
        if n > 16:
            mx.eval(x, k, v)
    head = mx.fast.rms_norm(x[:, -1], norm, 1e-6)
    logits = project(head, emb)[:, :PIECES]
    next_id = mx.argmax(logits, axis=1)
    runner = mx.argmax(mx.where(mx.arange(PIECES) == next_id[:, None], -mx.inf, logits), axis=1)
    mx.eval(next_id, runner, head, inp, cache)
    return next_id, runner, head, inp


def examples(model, prompts, out, limit=112):
    n = max(map(len, prompts))
    pad = mx.array([n-len(p) for p in prompts])
    ids = mx.array([[0]*(n-len(p))+p for p in prompts], dtype=mx.int32)
    cache, past, last = [None]*len(model[2]), 0, None
    alive = [True]*len(prompts)
    check = []
    rows = 0
    for _ in range(limit):
        a, b, state, inp = forward(model, ids, pad, cache, past)
        if last is not None:
            xs = memoryview(mx.contiguous(mx.concatenate((last, inp), axis=1))).cast("B")
        for j, (y, z) in enumerate(zip(a.tolist(), b.tolist(), strict=True)):
            if not alive[j]:
                continue
            if out is None:
                check.append((y, z))
            elif last is not None:
                out.write(xs[j*8*D:(j+1)*8*D])
                out.write(struct.pack("<II", y, z))
                rows += 1
            alive[j] = y not in EOS
        if not any(alive):
            break
        last, ids, past = state, a[:, None], past+ids.shape[1]
    return rows, check


def main(stage, profile):
    global D, FF, LAYERS, SIZE, CRC
    D, FF, LAYERS, SIZE, CRC = PROFILES[profile]
    start = time.monotonic()
    mx.set_cache_limit(128 << 20)
    model = weights(Path(f"build/nuc/qwen-{profile}/boot/model.sfm"))
    check, *prompts = json.loads((stage/"inputs.json").read_text())
    assert len(prompts) == 320
    _, pair = examples(model, [check], None, 2)
    print("teacher sanity", pair)
    assert [i for i, _ in pair] == [17, 151645]
    prompts.sort(key=len)
    total = 0
    with (stage/"teacher.tmp").open("wb") as f:
        for i in range(0, len(prompts), 32):
            count, _ = examples(model, prompts[i:i+32], f)
            total += count
            print(f"done={i+32} examples={total} peak_MiB={mx.get_peak_memory()//(1<<20)} "
                  f"elapsed={time.monotonic()-start:.1f}s")
        assert f.tell() == total * (2*D+2)*4
    (stage/"teacher.tmp").replace(stage/"teacher.bin")


if __name__ == "__main__":
    main(Path(sys.argv[1]), sys.argv[2] if len(sys.argv) > 2 else "1.5b")
