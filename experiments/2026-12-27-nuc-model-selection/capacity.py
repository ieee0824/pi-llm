"""First-order NUC sizing, not a benchmark of the larger candidates."""
from pathlib import Path
import struct

# Official Qwen2.5-Coder-Instruct configs linked in the experiment record.
# Name, hidden, FFN, layers, query heads, KV heads, vocabulary, tied output.
MODELS = [
    ("0.5B", 896, 4864, 24, 14, 2, 151936, True),
    ("1.5B", 1536, 8960, 28, 12, 2, 151936, True),
    ("3B", 2048, 11008, 36, 16, 2, 151936, True),
    ("7B", 3584, 18944, 28, 28, 4, 152064, False),
]
CTX = 4096
GROUP = 32
MIB = 1024 ** 2
LINK = 17.83 * MIB
SPEED = 52.21143


def layout(d, f, layers, q, k, v, tied):
    assert d % q == 0 and q % k == 0 and d % GROUP == f % GROUP == 0
    width = d // q
    kv = width * k
    # QKV and attention output projections, then three FFN matrices.
    layer = (d + 2*kv)*d + d*d + 3*d*f
    scan = v*d + layers*layer
    stored = scan if tied else scan + v*d
    # Q, K, V biases and RMSNorm gains remain FP32.
    vectors = d + layers*(3*d + 2*kv)
    image = 64 + stored//2 + stored//GROUP*4 + vectors*4
    cache = 2 * layers * CTX * kv * 2
    return image, cache, scan, (image, d, kv, f, layers, width, v, GROUP, CTX)


def check_file(shape, path):
    with path.open("rb") as f:
        b = f.read(64)
    assert b[:9] == b"SFM2\x64QW41"
    assert struct.unpack_from("<9I", b, 12) == shape and path.stat().st_size == shape[0]


if __name__ == "__main__":
    import argparse
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--check-files", action="store_true")
    args = p.parse_args()
    reference = layout(*MODELS[0][1:])[2]
    print("model bytes MiB kv_MiB image_panels_kv_MiB initial_s relative_scan estimated_pred_s fits_u32")
    for name, *cfg in MODELS:
        size, cache, scan, header = layout(*cfg)
        if args.check_files and name in {"0.5B", "1.5B"}:
            root = "build/qwen" if name == "0.5B" else "build/nuc/selection/qwen-1.5b"
            check_file(header, Path(root)/"boot/model.sfm")
        print(name, size, f"{size/MIB:.2f} {cache/MIB:.0f} {(size*2+cache)/MIB:.2f}",
              f"{size/LINK:.2f} {scan/reference:.4f} {SPEED*reference/scan:.2f} {size < 2**32}")
