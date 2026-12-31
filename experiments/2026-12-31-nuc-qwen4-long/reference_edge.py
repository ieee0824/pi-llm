"""One independent 4096-position CPU reference, stored locally."""
import hashlib
import json
from pathlib import Path
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent))
from long import make_input
from measure import local, verify


def reference(out):
    ids, limit = make_input(4096, 1)
    out.mkdir(exist_ok=False)
    result = local(out, "reference", ids, limit, False)
    logits = (out/"first.f32").read_bytes()
    result.update(backend="reference", sha256=hashlib.sha256(logits).hexdigest())
    verify(result, logits)
    (out/"result.json").write_text(json.dumps(result)+"\n")
    print(result["tokens"], result["sha256"], result["process_s"])


if __name__ == "__main__":
    reference(Path(sys.argv[1]))
