"""Small arithmetic check only. No model execution, network or native build."""

import argparse
from array import array
import ctypes as c
from hashlib import sha256
import json
from pathlib import Path
import random
import re
import struct


ROOT = Path(__file__).resolve().parents[2] / "nuc/src/qwen4"
REVISION = "3491e7cd686ae33d406931faf76db98fc6cb9c06"
SIZES = (10948032, 27989660224, 4897230240)
SPLITS = {"development": 20261229, "confirmation": 20261230}
FMA = c.CDLL(None).fmaf
FMA.argtypes = (c.c_float,) * 3
FMA.restype = c.c_float


def fp32(x):
    return c.c_float(x).value


def bits(x):
    return struct.pack("<f", x)


def half(x):
    return struct.unpack("<e", struct.pack("<e", x))[0]


def metadata():
    src = (ROOT / "catalogue.rs").read_text()
    assert REVISION in src
    names = (ROOT / "store/panels.rs").read_text().split("const NAMES:", 1)[1]
    names = set(re.findall(r'"([a-z_0-9]+)\.weight"', names.split("];", 1)[0]))
    tensors = {}
    pattern = r'"([a-z_0-9]+)\.weight" => \(Kind::(Q[84]), (\d+), (\d+), (\d+), &\[([^\]]+)\]'
    for name, kind, k, n, e, offsets in re.findall(pattern, src):
        offsets = tuple(map(int, re.findall(r"\d+", offsets)))
        assert len(offsets) == 41
        tensors[name] = (kind, int(k), int(n), int(e), offsets)
    q8 = [name for name, t in tensors.items() if name in names and t[0] == "Q8"]
    assert len(q8) == 14 and "output" in q8 and "token_embd" not in q8
    return tensors, q8


def count(tensors, names, predict):
    tiles = seeds = matrices = 0
    for name in names:
        if name == "output" and not predict:
            continue
        kind, k, n, e, offsets = tensors[name]
        assert kind == "Q8" and e == 1 and k % 32 == 0
        calls = sum(bool(x) for x in offsets)
        matrices += calls
        seeds += calls * (k // 32)
        tiles += calls * (k // 32) * (n // 8)
    if predict:
        assert matrices == 303 and tiles * 272 == 2_233_794_560
    return {
        "matrices": matrices, "eight_row_blocks": tiles, "seed_blocks": seeds,
        "weight_bytes": 272 * tiles, "weight_products": 256 * tiles,
        "old_correction_products": 32 * tiles, "new_correction_products": 32 * seeds,
        "old_dpbusd_calls": tiles * 5, "new_dpbusd_calls": tiles * 4 + seeds,
        "extra_seed_read_bytes": tiles * 16, "seed_write_bytes": seeds * 16,
        "additional_q_read_if_second_pass": seeds * 32,
        "correction_reduction": 1 - seeds / tiles,
        "byte_product_reduction": (tiles - seeds) / (9 * tiles),
        "dpbusd_call_reduction": (tiles - seeds) / (5 * tiles),
    }


def plan(tensors, split):
    final = split == "confirmation"
    base = 32 if final else 0
    cases = [
        ("attn_qkv_gate", base, 0), ("ssm_out", base + 1, 0),
        ("hc_attn_up", base + 2, 0), ("hc_attn_down_inject", base, 0),
        ("ffn_down_shexp", base + 1, 0), ("output", 40, 0),
        ("ffn_gate_exps", base, 211 if final else 3),
        ("ffn_down_exps", base + 1, 223 if final else 5),
    ]
    for name, layer, expert in cases:
        kind, k, n, e, offsets = tensors[name]
        assert expert < e and offsets[layer] and k % 32 == 0
        rows = 16 if kind == "Q8" else 8
        stride = k // 32 * 34 if kind == "Q8" else k // 256 * 144
        first = n // 8 * 8 - rows if final else 0
        start = offsets[layer] + (expert * n + first) * stride
        assert 0 <= first <= n - rows and start + rows * stride <= sum(SIZES)
        yield dict(name=name, kind=kind, k=k, layer=layer, expert=expert,
                   first=first, rows=rows, start=start, size=rows * stride)


def sample(root, start, size):
    assert 0 < size <= 256 * 1024
    for i, n in enumerate(SIZES, 1):
        if start >= n:
            start -= n
            continue
        assert 0 <= start and start + size <= n
        file = root / f"Qwen4-35B-A3B-Q4_K_M-{i:05d}-of-00003.gguf"
        assert file.stat().st_size == n
        with file.open("rb", buffering=0) as f:
            f.seek(start)
            data = f.read(size)
            assert len(data) == size
            return data
    raise ValueError("sample outside GGUF")


def sum8(acc):
    def sum4(a, b, c, d):
        return fp32(fp32(a + b) + fp32(c + d))
    return fp32(sum4(*acc[:4]) + sum4(*acc[4:]))


def activation(k, width, mode, rng):
    for _ in range(k // width):
        if mode == "zero":
            yield [0] * width, 0.0
            continue
        q = [rng.randrange(-127, 128) for _ in range(width)]
        if mode == "limits":
            q = [rng.choice([-127, 127]) for _ in q]
        q[:2] = [127, -127]
        rng.shuffle(q)
        d = rng.uniform(2 ** -12, 2 ** -3)
        yield q, half(d) if width == 32 else fp32(d * rng.choice([-1, 1]))


def seeds(q):
    # VPDPBUSD(0, 0x80, q) gives eight groups of four. Fold halves in i32.
    p = [sum(128 * v for v in q[j:j + 4]) for j in range(0, 32, 4)]
    return [-(p[l] + p[l + 4]) for l in range(4)]


def q8_row(raw, x, seed_table):
    acc = [[0.0] * 8 for _ in range(4)]
    peak = 0
    for i, ((dw, *w), (q, dx), seed) in enumerate(zip(
        struct.iter_unpack("<e32b", raw), x, seed_table, strict=True
    )):
        d = fp32(dw * dx)
        # Wrong control keeps the total correction but moves it to lane 0.
        wrong = [sum(seed), 0, 0, 0]
        for lane in range(4):
            j = 4 * lane
            columns = (*range(j, j + 4), *range(j + 16, j + 20))
            signed = sum(w[t] * q[t] for t in columns)
            lo = sum((w[t] + 128) * q[t] for t in range(j, j + 4))
            hi = sum((w[t] + 128) * q[t] for t in range(j + 16, j + 20))
            old = lo + hi - 128 * sum(q[t] for t in columns)
            tmp = seed[lane] + lo
            proposed = tmp + hi
            peak = max(peak, abs(tmp))
            assert abs(tmp) <= 259588 and abs(signed) <= 130048
            assert signed == old == proposed
            a = (i & 1) * 4 + lane
            for chain, p in zip(acc, (signed, old, proposed, lo + hi + wrong[lane])):
                chain[a] = FMA(d, p, chain[a])
            assert bits(acc[0][a]) == bits(acc[1][a]) == bits(acc[2][a])
    ref, old, new, wrong = map(lambda a: bits(sum8(a)), acc)
    assert ref == old == new
    return ref != wrong, peak


def q8(data, k, rows, rng):
    results = {}
    stride = k // 32 * 34
    for mode in ("random", "limits", "zero"):
        x = list(activation(k, 32, mode, rng))
        seed_table = [seeds(q) for q, _ in x]
        per_row = [q8_row(data[r * stride:(r + 1) * stride], x, seed_table)
                   for r in range(rows)]
        results[mode] = {
            "matched_rows": rows, "matched_i32_and_fma": rows * k // 8,
            "control_changed_rows": sum(changed for changed, _ in per_row),
            "max_abs_partial": max(peak for _, peak in per_row),
        }
    return results


def extremes():
    count = 0
    for w in (-128, 0, 127):
        for u in (-127, 127):
            for v in (-127, 127):
                q = [u] * 16 + [v] * 16
                raw = struct.pack("<e32b", -0.5, *([w] * 32)) * 2
                q8_row(raw, [(q, 0.125)] * 2, [seeds(q)] * 2)
                count += 1
    return count


def pair_table(x, y):
    # Each list costs 14 additions. The 256 sums fit in signed i16.
    a, b = [0, x], [0, y]
    for _ in range(14):
        a.append(a[-1] + x)
        b.append(b[-1] + y)
    return array("h", (u + v for u in a for v in b))


def q4(data, k, rows, rng):
    x = list(activation(k, 256, "random", rng))
    tables = [[pair_table(q[j], q[j + 1]) for j in range(0, 256, 2)] for q, _ in x]
    assert array("h").itemsize == 2
    stride = k // 256 * 144
    peak = 0
    for row in range(rows):
        a = b = 0.0
        for i, (q, dx) in enumerate(x):
            start = row * stride + i * 144
            d, dm, *body = struct.unpack_from("<ee140B", data, start)
            p = t = bias = 0
            for g in range(8):
                j = g % 4
                if g < 4:
                    sc, m = body[j] & 63, body[j + 4] & 63
                else:
                    sc = (body[j + 8] & 15) | ((body[j] >> 6) << 4)
                    m = (body[j + 8] >> 4) | ((body[j + 4] >> 6) << 4)
                off = 12 + 32 * (g // 2)
                w = [(v >> (4 * (g % 2))) & 15 for v in body[off:off + 32]]
                y = q[g * 32:g * 32 + 32]
                signed = sum(u * v for u, v in zip(w, y))
                pair = sum(tables[i][16 * g + j // 2][w[j] << 4 | w[j + 1]]
                           for j in range(0, 32, 2))
                assert signed == pair and abs(pair) <= 32 * 15 * 127
                p += sc * signed
                t += sc * pair
                bias += m * sum(y)
            peak = max(peak, abs(t))
            assert p == t and abs(t) <= 256 * 63 * 15 * 127 and abs(bias) <= 256 * 63 * 127
            a = FMA(fp32(-dx * dm), bias, a)
            b = FMA(fp32(-dx * dm), bias, b)
            assert bits(a) == bits(b)
            a = FMA(fp32(dx * d), p, a)
            b = FMA(fp32(dx * d), t, b)
            assert bits(a) == bits(b)
        assert bits(a) == bits(b)
    return {"matched_rows": rows, "matched_i32_groups": rows * k // 32,
            "matched_superblocks": rows * k // 256, "max_abs_weighted_sum": peak,
            "table_bytes": k // 2 * 512}


def main():
    if not __debug__:
        raise RuntimeError("run without -O")
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--root", type=Path, required=True)
    parser.add_argument("--split", choices=SPLITS, required=True)
    args = parser.parse_args()
    tensors, names = metadata()
    samples = {key: list(plan(tensors, key)) for key in SPLITS}
    extents = sorted((s["start"], s["start"] + s["size"])
                     for plans in samples.values() for s in plans)
    assert all(x[1] <= y[0] for x, y in zip(extents, extents[1:]))
    selected = samples[args.split]
    total = sum(s["size"] for s in selected)
    assert total < 512 * 1024
    rng = random.Random(SPLITS[args.split])
    report = {
        "split": args.split, "seed": SPLITS[args.split], "revision": REVISION,
        "disjoint_extents": len(extents), "read_bytes": total, "samples": selected,
        "predict": count(tensors, names, True), "no_head": count(tensors, names, False),
        "synthetic_endpoint_rows": extremes(),
    }
    for s in selected:
        data = sample(args.root, s["start"], s["size"])
        s["sha256"] = sha256(data).hexdigest()
        verify = q8 if s["kind"] == "Q8" else q4
        s["results"] = verify(data, s["k"], s["rows"], rng)
    print(json.dumps(report, indent=2))


if __name__ == "__main__":
    main()
