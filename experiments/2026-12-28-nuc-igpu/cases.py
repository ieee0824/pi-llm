"""Recreate the fixed decode and prefill requests and their UEFI log digests."""
import hashlib
import json
from pathlib import Path
import sys

from fixture import TRACE, TRACE_SHA

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(TRACE.parents[2]))
import coding

PREFIX = ("Return only the requested code. No comments, examples or explanations. "
          "Keep it concise. Check units, boundary conditions and the exact return type.\n")
TARGET = HERE.parents[1] / "nuc/gpu/src/cases.tsv"


def cases(task_ids=(1,8),limit=16):
    raw = TRACE.read_bytes()
    if hashlib.sha256(raw).hexdigest() != TRACE_SHA:
        raise ValueError("wrong trace")
    tasks = []
    for row in raw.decode().splitlines():
        line = row.removeprefix("> ")
        if line.startswith("INPUT "):
            tasks.append([line])
        elif line.startswith("TOKEN "):
            tasks[-1].append(line)
    questions = list(coding.questions())
    inputs = json.loads(coding.INPUTS.read_text())
    if not (len(tasks) == len(questions) == len(inputs) == 8):
        raise ValueError("wrong count")
    for i in task_ids:
        prompt = PREFIX + questions[i-1]
        rows = tasks[i-1][:limit+1]
        if len(rows) != limit+1 or rows[0] != "INPUT " + " ".join(map(str, inputs[i-1])):
            raise ValueError("different CPU input")
        digest = hashlib.sha256(("\n".join(rows) + "\n").encode()).hexdigest()
        yield f"{i}\t{digest}\t:{limit} {prompt.encode().hex()}\n"


if __name__ == "__main__":
    for target,text in [(TARGET,"".join(cases())),
                        (TARGET.with_name("prefill.tsv"),"".join(cases((1,2,7),1))),
                        (TARGET.with_name("joint.tsv"),"".join(cases((3,6))))]:
        if sys.argv[1:] == ["--write"] and not target.exists():
            with target.open("x") as out:
                out.write(text)
        if target.read_text() != text:
            raise ValueError("embedded cases do not match UEFI")
        print("CASES_OK", target.name, hashlib.sha256(text.encode()).hexdigest())
