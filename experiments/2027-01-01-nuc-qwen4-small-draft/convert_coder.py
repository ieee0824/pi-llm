"""Convert tied Qwen2.5-Coder-0.5B/1.5B-Instruct to GGUF v3 for llama-quantize.

Standard library only. Tensor mapping and GPT-2 BPE metadata follow llama.cpp's
conversion/qwen.py and conversion/base.py at e7cf044795a45a80a7882f2399a462ab7135e521.
"""
import argparse
import json
import math
import os
from pathlib import Path
import struct


def require(ok, message):
    if not ok:
        raise ValueError(message)


def read_json(path):
    require(path.stat().st_size <= 16 * 1024**2, f"oversized {path.name}")
    return json.loads(path.read_bytes())


def metadata(source, config):
    size = config["vocab_size"]
    require(config["model_type"] == "qwen2" and config["tie_word_embeddings"] is True
            and not config.get("use_sliding_window") and not config.get("rope_scaling"),
            "expected tied Qwen2 without sliding window or RoPE scaling")
    require(0 < size <= 256_000, "invalid vocab size")
    tokenizer = read_json(source / "tokenizer.json")
    bpe = tokenizer["model"]
    require(bpe["type"] == "BPE" and bpe["merges"]
            and all(isinstance(m, str) for m in bpe["merges"]), "expected Qwen2 BPE merges")
    tokens = [f"[PAD{i}]" for i in range(size)]
    types = [5] * size  # UNUSED, including unassigned rows of the embedding
    for text, index in bpe["vocab"].items():
        require(0 <= index < size and types[index] == 5, "invalid BPE token ID")
        tokens[index], types[index] = text, 1
    for item in tokenizer["added_tokens"]:
        text, index = item["content"], item["id"]
        require(0 <= index < size and types[index] == 5, "invalid added token ID")
        control = item["special"] or (text.startswith("<|") and text.endswith("|>"))
        tokens[index], types[index] = text, 3 if control else 4
    require(len(set(tokens)) == size, "duplicate token")
    bos, eos = config["bos_token_id"], config["eos_token_id"]
    require(0 <= bos < size and tokens[bos] == "<|endoftext|>"
            and 0 <= eos < size and tokens[eos] == "<|im_end|>", "unexpected BOS or EOS")
    variant = {(896, 24): "0.5B", (1536, 28): "1.5B"}.get(
        (config["hidden_size"], config["num_hidden_layers"]), "custom")
    meta = {
        "general.architecture": "qwen2",
        "general.name": f"Qwen2.5-Coder-{variant}-Instruct",
        "general.file_type": 32,  # MOSTLY_BF16
        "qwen2.context_length": config["max_position_embeddings"],
        "qwen2.embedding_length": config["hidden_size"],
        "qwen2.block_count": config["num_hidden_layers"],
        "qwen2.feed_forward_length": config["intermediate_size"],
        "qwen2.attention.head_count": config["num_attention_heads"],
        "qwen2.attention.head_count_kv": config["num_key_value_heads"],
        "qwen2.attention.layer_norm_rms_epsilon": float(config["rms_norm_eps"]),
        "qwen2.rope.freq_base": float(config["rope_theta"]),
        "tokenizer.ggml.model": "gpt2",
        "tokenizer.ggml.pre": "qwen2",
        "tokenizer.ggml.tokens": tokens,
        "tokenizer.ggml.token_type": types,
        "tokenizer.ggml.merges": bpe["merges"],
        "tokenizer.ggml.bos_token_id": bos,
        "tokenizer.ggml.eos_token_id": eos,
        "tokenizer.ggml.padding_token_id": bos,
        "tokenizer.ggml.add_bos_token": False,
        "tokenizer.ggml.add_eos_token": False,
    }
    template = read_json(source / "tokenizer_config.json").get("chat_template")
    if isinstance(template, str):
        meta["tokenizer.chat_template"] = template
    return meta


def expected(config):
    width, ff = config["hidden_size"], config["intermediate_size"]
    heads, groups = config["num_attention_heads"], config["num_key_value_heads"]
    layers = config["num_hidden_layers"]
    require(0 < layers <= 64 and min(width, ff, heads, groups) > 0 and
            width % heads == heads % groups == 0, "invalid layer dimensions")
    kv = width // heads * groups
    # Reverse dimension descriptors, not payloads, for ggml's innermost-first order.
    yield "model.embed_tokens.weight", "token_embd.weight", (config["vocab_size"], width)
    yield "model.norm.weight", "output_norm.weight", (width,)
    for i in range(layers):
        hf, gg = f"model.layers.{i}.", f"blk.{i}."
        yield hf+"input_layernorm.weight", gg+"attn_norm.weight", (width,)
        yield hf+"post_attention_layernorm.weight", gg+"ffn_norm.weight", (width,)
        for name, rows in (("q", width), ("k", kv), ("v", kv)):
            prefix, target = hf+f"self_attn.{name}_proj.", gg+f"attn_{name}."
            yield prefix+"weight", target+"weight", (rows, width)
            yield prefix+"bias", target+"bias", (rows,)
        yield hf+"self_attn.o_proj.weight", gg+"attn_output.weight", (width, width)
        for name in ("gate", "up", "down"):
            shape = (width, ff) if name == "down" else (ff, width)
            yield hf+f"mlp.{name}_proj.weight", gg+f"ffn_{name}.weight", shape


def tensors(weights, config):
    length, = struct.unpack("<Q", weights.read(8))
    require(0 < length <= 1024**2, "invalid safetensors header size")
    header = json.loads(weights.read(length))
    header.pop("__metadata__", None)
    base = 8 + length
    plan = []
    for name, target, shape in expected(config):
        desc = header.pop(name, {})
        require(desc.get("dtype") == "BF16" and desc.get("shape") == list(shape),
                f"missing or incompatible tensor {name}")
        start, end = desc["data_offsets"]
        require(end - start == 2 * math.prod(shape), f"invalid length for {name}")
        plan.append((base+start, base+end, target, shape))
    require(not header, "unexpected tensor")
    cursor = base
    for start, end, name, shape in sorted(plan):
        require(start == cursor, f"gap or overlap at {name}")
        cursor = end
        yield name, shape, end - start
    require(cursor == os.fstat(weights.fileno()).st_size, "unexpected safetensors file size")


def string(text):
    raw = text.encode("utf-8")
    return struct.pack("<Q", len(raw)) + raw


def write_field(out, value):
    # GGUF metadata uses uint32 scalars and int32 tokenizer types.
    if isinstance(value, list):
        strings = isinstance(value[0], str)
        out.write(struct.pack("<IIQ", 9, 8 if strings else 5, len(value)))
        if strings:
            for text in value:
                out.write(string(text))
        else:
            out.write(struct.pack(f"<{len(value)}i", *value))
    elif isinstance(value, str):
        out.write(struct.pack("<I", 8) + string(value))
    else:
        kind, fmt = {int: (4, "I"), float: (6, "f"), bool: (7, "?")}[type(value)]
        out.write(struct.pack("<I"+fmt, kind, value))


def write_gguf(out, meta, plan, weights):
    out.write(struct.pack("<4sIQQ", b"GGUF", 3, len(plan), len(meta)))
    for key, value in meta.items():
        out.write(string(key))
        write_field(out, value)
    offset = 0
    for name, shape, nbytes in plan:
        out.write(string(name))
        out.write(struct.pack(f"<I{len(shape)}QIQ", len(shape), *reversed(shape),
                              0 if len(shape) == 1 else 30, offset))
        offset += nbytes * (2 if len(shape) == 1 else 1)
        offset += -offset % 32
    out.write(bytes(-out.tell() % 32))
    for name, shape, nbytes in plan:
        while nbytes:
            block = weights.read(min(nbytes, 1024**2))
            require(block and len(block) % 2 == 0, f"truncated {name}")
            nbytes -= len(block)
            if len(shape) == 1:
                # Widen BF16 biases and RMSNorm weights exactly, preserving bits.
                expanded = bytearray(len(block) * 2)
                expanded[2::4], expanded[3::4] = block[0::2], block[1::2]
                block = expanded
            out.write(block)
        out.write(bytes(-out.tell() % 32))


def convert(source, output):
    config = read_json(source / "config.json")
    meta = metadata(source, config)
    with (source / "model.safetensors").open("rb") as weights:
        plan = list(tensors(weights, config))
        out = output.open("xb")
        try:
            with out:
                write_gguf(out, meta, plan, weights)
        except BaseException:
            output.unlink(missing_ok=True)
            raise


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("source", type=Path, help="original Hugging Face model directory")
    parser.add_argument("output", type=Path, help="new GGUF file (will not overwrite)")
    args = parser.parse_args()
    convert(args.source, args.output)
    print(f"{args.output}: {args.output.stat().st_size} bytes")
