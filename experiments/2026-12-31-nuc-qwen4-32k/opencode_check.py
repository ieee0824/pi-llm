"""Exercise OpenCode and the real tokenizer in a scratch project without a board."""
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest.mock import patch
from contextlib import chdir
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent.parent/"2026-12-29-nuc-qwen-moe"))
import opencode_nuc as oc


def check():
    seen = []

    def generate(ids, limit, pieces, emit, timeout, progress=None, link=None):
        seen.append((len(ids), limit))
        emit("LOCAL_OK")
        return dict(tokens=[1], eog=True), None

    with TemporaryDirectory() as tmp, chdir(tmp), \
            patch.dict(oc.os.environ, NUC_SESSION_CACHE="0", NUC_DRAFT="off"), \
            patch.object(oc.terminal, "client", side_effect=AssertionError("offline check")), \
            patch.object(oc, "HOME", Path(tmp)/"profile"), \
            patch.object(oc, "guest_limits", return_value=(32768, 1024)), \
            patch.object(oc.terminal, "vocabulary", return_value=[]), \
            patch.object(oc.terminal, "generate", side_effect=generate):
        result = oc.main(["--agent-mode", "Padding:" + " oak"*20000 + "\nSay OK."])
    print("input, output limit", seen)
    assert result == 0 and any(n >= 20000 and n + k - 1 <= 32768 for n, k in seen)


if __name__ == "__main__":
    check()
