"""Validate the three fixed Qwen4 GGUF headers. Does not read tensor payloads."""
from collections import Counter
from dataclasses import dataclass
import hashlib
import json
from pathlib import Path
import struct
import sys

REVISION = "3491e7cd686ae33d406931faf76db98fc6cb9c06"
FILES = [
    (10948032, "3541f3a49fa532033534566924d059f408365636fb0bb7e43743e3a1868e972c"),
    (27989660224, "5adee87dac6970b651dae0221d822f8ffbe99f3dbd49b9f654c750ae091a0634"),
    (4897230240, "70d8ede707bb6c36bdd91c3d728b76378e61a991177cdcc7b65bee70dde5f5e7"),
]
HEADERS = [
    FILES[0],
    (8768, "8997b125ab7eebbbb664f99274176314c90dca06279f2e851c4c6a39edb38eb4"),
    (48032, "728d32bd36b902bee3faf72e39c0a6eedaa6566372dd6336dde6015ed840395b"),
]
TYPES = {0: ("F32", 1, 4), 8: ("Q8_0", 32, 34), 12: ("Q4_K", 256, 144),
         20: ("IQ4_NL", 32, 18), 30: ("BF16", 1, 2)}
NUM = {0: "B", 1: "b", 2: "H", 3: "h", 4: "I", 5: "i", 6: "f", 7: "?",
       10: "Q", 11: "q", 12: "d"}


def require(cond, reason):
    if not cond:
        raise ValueError(reason)


def name(part):
    return f"Qwen4-35B-A3B-Q4_K_M-{part:05d}-of-00003.gguf"


class Reader:
    def __init__(self, data):
        self.data = data
        self.pos = 0

    def read(self, n):
        end = self.pos + n
        require(0 <= n <= len(self.data) - self.pos, "truncated header")
        data = self.data[self.pos:end]
        self.pos = end
        return data

    def num(self, fmt):
        return struct.unpack("<"+fmt, self.read(struct.calcsize("<"+fmt)))[0]

    def string(self):
        return self.read(self.num("Q")).decode("utf-8")

    def value(self, kind):
        if kind == 8:
            return self.string()
        if kind == 9:
            t, n = self.num("I"), self.num("Q")
            require((t in NUM or t == 8) and n <= 1_000_000, "unsupported array")
            if t in NUM:
                fmt = "<" + str(n) + NUM[t]
                return struct.unpack(fmt, self.read(struct.calcsize(fmt)))
            return [self.string() for _ in range(n)]
        require(kind in NUM, "unknown value type")
        return self.num(NUM[kind])


@dataclass(frozen=True)
class Tensor:
    part: int
    shape: tuple
    kind: str
    start: int
    row: int
    size: int


def parse(data, part, size):
    r = Reader(data)
    require(r.read(4) == b"GGUF" and r.num("I") == 3, "not a GGUF v3")
    nt, nk = r.num("Q"), r.num("Q")
    require(nt <= 882 and nk <= 128, "unexpected counts")
    meta = {}
    for _ in range(nk):
        key = r.string()
        require(key and key not in meta, "duplicate property")
        meta[key] = r.value(r.num("I"))
    require(meta.get("split.no") == part - 1 and meta.get("split.count") == 3
            and meta.get("split.tensors.count") == 882, "split metadata")
    require(meta.get("general.alignment", 32) == 32, "alignment")
    tensors = {}
    for _ in range(nt):
        key, rank = r.string(), r.num("I")
        require(key and key not in tensors and 1 <= rank <= 3, "tensor descriptor")
        shape = tuple(r.num("Q") for _ in range(rank))
        typ, off = r.num("I"), r.num("Q")
        require(min(shape) > 0 and typ in TYPES and off % 32 == 0, "tensor layout")
        kind, block, stride = TYPES[typ]
        require(shape[0] % block == 0, "quantization block")
        row = shape[0] // block * stride
        count = row
        for d in shape[1:]:
            count *= d
        tensors[key] = Tensor(part, shape, kind, len(data) + off, row, count)
    require((r.pos+31)//32*32 == len(data), "GGUF data offset")
    cursor = len(data)
    for desc in sorted(tensors.values(), key=lambda t: t.start):
        require(desc.start == cursor and desc.size <= size - cursor, "overlap, gap or overflow")
        cursor += (desc.size+31)//32*32
    require(cursor == size, "end of file")
    return meta, tensors


def expected():
    out = {
        "output.weight": ("Q8_0", (2048, 248320)),
        "token_embd.weight": ("Q8_0", (2048, 248320)),
        "output_hc_norm.weight": ("F32", (8192,)),
        "output_hc_down.weight": ("BF16", (8192, 256)),
        "output_hc_up.weight": ("BF16", (256, 8192)),
        "per_layer_token_embd.weight": ("IQ4_NL", (128, 160003584)),
        "blk.1.ple_conv1d.weight": ("BF16", (4, 8192)),
        "blk.1.ple_key.weight": ("Q8_0", (2048, 8192)),
        "blk.1.ple_value.weight": ("Q8_0", (2048, 2048)),
    }
    for group in ("key", "query", "conv"):
        out[f"blk.1.ple_norm_{group}.weight"] = ("F32", (8192,))
    for i in range(40):
        p = f"blk.{i}."
        for t, k in [("attn", "Q8_0"), ("ffn", "BF16")]:
            out[p+f"hc_{t}_down_inject.weight"] = (k, (8192, 260))
            out[p+f"hc_{t}_up.weight"] = (k, (256, 8192))
            out[p+f"hc_{t}_norm.weight"] = ("F32", (8192,))
        out[p+"ffn_gate_inp.weight"] = ("F32", (2048, 256))
        out[p+"ffn_gate_inp_shexp.weight"] = ("F32", (2048,))
        for t in ("gate", "up", "down"):
            shape = (512, 2048) if t == "down" else (2048, 512)
            out[p+f"ffn_{t}_exps.weight"] = ("Q4_K", (*shape, 256))
            out[p+f"ffn_{t}_shexp.weight"] = ("Q8_0", shape)
        if i % 4 == 3:
            for t in ("q", "k"):
                out[p+f"attn_{t}_norm.weight"] = ("F32", (256,))
                out[p+f"indexer.{t}_norm.weight"] = ("F32", (128,))
                out[p+f"indexer.{t}_proj.weight"] = ("BF16", (2048, 512 if t == "q" else 128))
            for t in ("q", "k", "v"):
                out[p+f"attn_{t}.weight"] = ("Q8_0", (2048, 8192 if t == "q" else 512))
            out[p+"attn_output.weight"] = ("Q8_0", (4096, 2048))
        else:
            out[p+"attn_qkv_gate.weight"] = ("Q8_0", (2048, 12288))
            out[p+"ssm_a"] = out[p+"ssm_dt.bias"] = ("F32", (32,))
            out[p+"ssm_conv1d.weight"] = ("F32", (4, 8192))
            out[p+"ssm_beta_alpha.weight"] = ("BF16", (2048, 64))
            out[p+"ssm_norm.weight"] = ("F32", (128,))
            out[p+"ssm_out.weight"] = ("Q8_0", (4096, 2048))
    return out


def verify_layout(meta, tensors):
    require(meta.get("general.architecture") == "qwen4exp", "architecture")
    for key, value in {
        "block_count": 40, "embedding_length": 2048,
        "expert_count": 256, "expert_used_count": 8,
        "attention.recurrent_layers": (True, True, True, False)*10,
        "attention.compress_ratios": (0, 0, 0, 4)*10,
        "attention.indexer.top_k": 2048, "rope.dimension_count": 64,
        "rope.freq_base": 10000000.0, "ple.layers": (1,),
        "ple.eos_token_id": 248044, "ple.ngram_size": 3, "ple.heads_per_ngram": 8,
    }.items():
        require(meta["qwen4exp."+key] == value, key)
    require(len(meta["tokenizer.ggml.tokens"]) == 248320, "vocabulary")
    require(meta["tokenizer.ggml.eos_token_id"] == 248046, "end of turn")
    shapes = {k: (t.kind, t.shape) for k, t in tensors.items()}
    require(shapes == expected(), "wrong names, types or shapes")


def load(folder):
    tensors = {}
    for i, ((n, pin), (size, _)) in enumerate(zip(HEADERS, FILES, strict=True), 1):
        path = folder / f"part{i}.header"
        if not path.is_file():
            path = folder / name(i)
        with path.open("rb") as f:
            header = f.read(n)
        require(hashlib.sha256(header).hexdigest() == pin, f"header {i} identity")
        info, part = parse(header, i, size)
        if i == 1:
            meta = info
        require(not tensors.keys() & part.keys(), "repeated tensor")
        tensors.update(part)
    verify_layout(meta, tensors)
    return meta, tensors


def describe(tensors):
    # Logical single-position reads, ignoring caches and padding. A short
    # causal sequence fits under the indexer budget, so omit indexer work.
    full, active, count = Counter(), Counter(), Counter()
    for k, t in tensors.items():
        count[t.kind] += 1
        full[t.kind] += t.size
        if k == "token_embd.weight":
            n = t.row
        elif k == "per_layer_token_embd.weight":
            n = t.row * 16
        elif k.endswith("_exps.weight"):
            n = t.size // 256 * 8
        elif ".indexer." in k:
            n = 0
        else:
            n = t.size
        active[t.kind] += n
    require(full.total() + sum(n for n, _ in HEADERS) == sum(n for n, _ in FILES), "file size")
    for k in sorted(count):
        print(k, count[k], full[k], active[k])
    print("all", count.total(), full.total(), active.total())
    print("total files", sum(n for n, _ in FILES))


if __name__ == "__main__":
    _, weights = load(Path(sys.argv[1]))
    describe(weights)
