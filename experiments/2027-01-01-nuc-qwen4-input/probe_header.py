"""Use isolated OpenCode profiles with stubbed output. No guest or user files."""
from contextlib import chdir
import argparse
import hashlib
import os
from pathlib import Path
import struct
import sys
from tempfile import TemporaryDirectory
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "2026-12-29-nuc-qwen-moe"))
import opencode_nuc as oc
from layout import require


def check():
    prefixes = []
    make = oc.chat_tools.compact_instruction
    for question in ("Never use tools. Just say hello.", "数字の5を表示してください。ツール禁止。"):
        calls = []

        def guide(tools, required):
            print("Tools", list(tools), "required",required,flush=True)
            require(not required and set(tools) <= {"read", "write", "edit", "bash", "grep", "glob",
                                                  "shell", "opencode_worktree_remove"},
                    "ignore non-builtin schema")
            text = make(tools, required)
            calls.append(text)
            return text

        def respond(ids, limit, pieces, emit, **options):
            emit("OK")
            require(len(calls) == 1, "expected one set of tools")
            text = calls[0]
            literal = oc.terminal.encode_question(text, 1)[:-7]
            require(ids[:len(literal)] == literal, "boundary tokenization")
            prefixes.append((text,literal))
            return {"tokens":[(1,2,0,0)], "eog":True}, None

        with TemporaryDirectory() as tmp, chdir(tmp), patch.dict(os.environ, HOME=tmp,
                NUC_DRAFT="off", NUC_OPENCODE_FAST="1", NUC_SESSION_CACHE="0"), \
                patch.object(oc, "HOME", Path(tmp)/"profile"), \
                patch.object(oc, "guest_limits", return_value=oc.LIMITS), \
                patch.object(oc.terminal, "vocabulary", return_value=[]), \
                patch.object(oc.terminal, "generate", respond), \
                patch.object(oc.chat_tools, "compact_instruction", guide):
            require(oc.main(["--agent-mode",question]) == 0, "opencode failure")
    require(len(prefixes) == 2 and prefixes[0] == prefixes[1], "unstable builtins")
    text, literal = prefixes[0]
    size = len(literal)//16*16
    signature = hashlib.sha256(struct.pack(f"<{size}I",*literal[:size])).hexdigest()
    require(size == 272 and signature == "10419a952046aef34c9cf88948bfa0b9b8de1dd2af8f40a8decccb14d868fc36",
            "changed public guide")
    print("HEADER",len(literal),size,signature)
    return text


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", type=Path, help="new local file for the fixed tool instruction")
    args = parser.parse_args()
    text = check()
    if args.out:
        with args.out.open("x") as f:
            f.write(text)
