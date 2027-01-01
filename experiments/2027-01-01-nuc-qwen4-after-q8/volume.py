"""Logical Q8_0 projection bytes per single-position prediction, not DRAM traffic."""
from pathlib import Path
import re

CATALOGUE = Path(__file__).resolve().parents[2] / "nuc/src/qwen4/catalogue.rs"
LAYERS = set(range(40))
FULL = set(range(3, 40, 4))
LINEAR = LAYERS - FULL

# Decoder::step, Hc::{mix,ple}, Gdn::step_with, Attention::step and
# Moe::step_traced call each listed matrix once per indicated layer.
# Only the shared expert uses Q8_0 here. The eight routed experts use Q4_K.
CALLS = {
    "output": {40},
    "attn_qkv_gate": LINEAR, "ssm_out": LINEAR,
    "attn_q": FULL, "attn_k": FULL, "attn_v": FULL, "attn_output": FULL,
    "ffn_down_shexp": LAYERS, "ffn_gate_shexp": LAYERS, "ffn_up_shexp": LAYERS,
    "hc_attn_down_inject": LAYERS, "hc_attn_up": LAYERS,
    "ple_key": {1}, "ple_value": {1},
}


def q8_bytes():
    """Return six byte counts in store.rs Tensor::family / Q4 OPT LAST order."""
    source = CATALOGUE.read_text()
    entries = re.findall(
        r'"(\w+)\.weight" => \(Kind::Q8, (\d+), (\d+), 1, &\[([\d,\s]+)\]\)', source)
    if (len(entries) != source.count("Kind::Q8") or len(entries) != len(CALLS)+1
            or {e[0] for e in entries} != CALLS.keys() | {"token_embd"}):
        raise ValueError("Q8 catalogue changed")
    totals = [0] * 6
    packed = 0
    for name, width, height, raw in entries:
        if name == "token_embd":
            # A single row via Weights::read, outside the projection timers.
            continue
        offsets = [int(x) for x in raw.split(",") if x.strip()]
        layers = {i for i, offset in enumerate(offsets) if offset}
        if len(offsets) != 41 or layers != CALLS[name]:
            raise ValueError(f"unexpected projection layers for {name}")
        cols, rows = int(width), int(height)
        if cols == 2048:
            family = {248320: 0, 12288: 1}.get(rows, 2)
        else:
            family = {4096: 3, 256: 4, 512: 4, 8192: 5}[cols]
        # store.rs Bound::mv computes the four HC injection rows from
        # the original tensor after the 256 packed rows, in the same timer.
        stride = cols // 32 * 34
        totals[family] += len(layers) * rows * stride
        packed += len(layers) * (rows // 8 * 8) * stride
    if packed != 2_233_794_560 or sum(totals) - packed != 40 * 4 * (8192 // 32 * 34):
        raise ValueError("unexpected Q8 panel size or HC tail")
    return tuple(totals)


if __name__ == "__main__":
    print(q8_bytes())
