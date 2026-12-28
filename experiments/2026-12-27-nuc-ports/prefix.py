"""Repeat a development prompt through the real CLI in an isolated VM."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import subprocess

import ports_board as b

PORT = "split1"
KERNEL = b.KERNEL["C"]
QUESTIONS = [b.prompts("dev")[i] for i in (0, 1, 1)]


def run(path):
    esp = b.CLI.parent/"lan"
    wanted = json.loads((b.HERE/"final/paths.json").read_text())["sha256"]
    efi = (esp/"EFI/BOOT/BOOTX64.EFI").read_bytes()
    assert hashlib.sha256(efi).hexdigest() == wanted
    args = [str(b.CLI), "nuc", "sim", "--usb", "--memory", "9216", "--ram", "--model", b.WEIGHTS,
            "--kernel", KERNEL, "--port", PORT, "--draft", "1:80", "--reuse", "--code", "--timing",
            "--trace", "--length", "128", "--timeout", "45m"]
    cmds = ["/status"]
    for _, q, _ in QUESTIONS:
        cmds += ["/ask " + json.dumps(q, ensure_ascii=False), "/stats", "/avx", "/pool", "/ports"]
    with path.with_suffix(".trace").open("xb") as log:
        subprocess.run(args, cwd=b.samples.ROOT, env=dict(os.environ, NUC_ESP=str(esp)),
                       check=True, stderr=log, stdout=subprocess.DEVNULL,
                       input=("\n".join([*cmds, "/quit"])+"\n").encode())
    with path.open("xb") as f:
        for line in path.with_suffix(".trace").read_bytes().splitlines(keepends=True):
            if not line.startswith(b"PROGRESS "):
                f.write(line)


def check(text):
    assert text.splitlines().count("NUC PASS") == 1
    assert text.splitlines().count("LOADED "+b.MODEL) == 1
    reference = list(b.frames((b.PREV/"board/A.log").read_text()))
    assert list(b.frames(text)) == [reference[i-1] for i, _, _ in QUESTIONS]
    rows = b.session(text, KERNEL, PORT, QUESTIONS, 128, 1, vm=True)
    a, c, d = rows
    assert a["reuse"] == 0 and 0 < c["reuse"] < c["inputs"]-1
    assert d["reuse"] == d["inputs"]-1 and d["n4"] == 0
    assert c["digest"] == d["digest"] and c["hits"] == d["hits"]
    return rows


if __name__ == "__main__":
    if not __debug__:
        raise RuntimeError("assertions must be enabled")
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("path", type=Path)
    p.add_argument("--vm", action="store_true", help="launch exactly one local QEMU; otherwise replay")
    args = p.parse_args()
    if args.vm:
        run(args.path)
    rows = check(args.path.read_text())
    for r in rows:
        print("task", r["task"], "inputs", r["inputs"], "reused", r["reuse"],
              "exact", r["n"], "restores", r["entered"], "proposal/hit", r["proposed"], r["hits"])
