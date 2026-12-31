"""Repeat the exact edge input, without switching guest or changing the CPU plan."""
import hashlib
import json
from pathlib import Path
import sys
sys.path.insert(0, str(Path(__file__).resolve().parent.parent/"2026-12-29-nuc-qwen-moe"))
from channel import client, COUNT
from terminal import cpu_mode, prompt_groups
from layout import require

def repeat(directory):
    prior = json.loads((directory/"long4096/board/edge.json").read_text())
    with client(timeout=15) as q:
        pages, state, wide = q.hello()
        require(pages == COUNT and wide and q.limits() == (4096, 1024), "guest")
        require(cpu_mode(q)[1] == (prior["mode"],4,0) and prompt_groups(q)[0]=="mix4", "mode")
        r, data = q.decode(prior["input"], 1, True)
        q.state(state)
        sha = hashlib.sha256(data).hexdigest()
        print(r["tokens"], r["total_s"], sha)
        require(sha==prior["sha256"], "changed NUC output")
        with (directory/"scores/board.f32").open("xb") as f:
            f.write(data)

if __name__ == "__main__":
    repeat(Path(sys.argv[1]))
