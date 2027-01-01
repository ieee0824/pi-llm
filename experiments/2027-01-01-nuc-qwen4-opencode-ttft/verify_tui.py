"""Time the OpenCode v2 terminal's answer bytes on a private PTY. No tool approvals."""
import argparse
from contextlib import chdir
import json
import os
from pathlib import Path
import re
import select
import subprocess
import sys
from tempfile import TemporaryDirectory
import termios
import time
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "2026-12-29-nuc-qwen-moe"))
import opencode_nuc as oc
from layout import require

QUESTIONS = [
    (b"Without tools: list five multiples of 123 starting at twice 123. Just five space-separated numbers.", b"246"),
    (b"Add one to each number in that answer. Just five space-separated numbers. No tools.", b"247"),
]
ANSI = re.compile(rb"\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b\[[0-?]*[ -/]*[@-~]")


def run(fast, out):
    generate = oc.terminal.generate
    results = []

    def observe(*args, **kwargs):
        result, header = generate(*args, **kwargs)
        results.append(result)
        return result, header

    class CLI:
        def __getattr__(self, name):
            return getattr(subprocess, name)

        def run(self, cmd, **kwargs):
            require(cmd[1:] == ["--standalone"], "expected OpenCode v2 TUI")
            master, slave = os.openpty()
            termios.tcsetwinsize(slave, (36, 140))
            try:
                proc = subprocess.Popen(cmd, stdin=slave, stdout=slave, stderr=slave,
                                        start_new_session=True, **kwargs)
            finally:
                os.close(slave)

            def read():
                if select.select([master], [], [], .1)[0]:
                    return os.read(master, 65536)
                return b""

            def search(marker, seconds):
                buf = b""
                end = time.monotonic() + seconds
                while time.monotonic() < end and proc.poll() is None:
                    buf = (buf + read())[-262144:]
                    if marker in ANSI.sub(b"", buf):
                        return
                raise TimeoutError("missing TUI marker " + repr(marker))

            def pause(seconds):
                until = time.monotonic()+seconds
                while time.monotonic() < until and proc.poll() is None:
                    read()

            def submit(text):
                os.write(master, text)
                pause(.45)
                os.write(master, b"\r")
                return time.monotonic()

            try:
                search(b"Qwen4", 12)
                pause(1.2)
                for index, (question, expected) in enumerate(QUESTIONS, 1):
                    row = dict(fast=fast, turn=index, ok=False)
                    try:
                        start = submit(question)
                        search(expected, 100)
                        row["display_s"] = time.monotonic()-start
                        while len(results) < index and time.monotonic()-start < 120:
                            read()
                        require(len(results) == index, "unexpected number of TUI generations")
                        result = results[-1]
                        receipt = result.get("session", {})
                        row.update(inputs=len(result["input"]), predictions=len(result["tokens"]),
                                   first_s=result["received_s"][0], reason=receipt.get("reason"),
                                   skipped=receipt.get("skipped", 0), accepted=result["draft"][3])
                        row["ok"] = True
                    finally:
                        line = json.dumps(row, allow_nan=False)
                        print(line, file=out, flush=True)
                        print(line, flush=True)
                    pause(1.5)
                submit(b"/exit")
                pause(2)
                return subprocess.CompletedProcess(cmd, proc.wait(timeout=5))
            finally:
                os.close(master)
                if proc.poll() is None:
                    proc.terminate()
                    proc.wait(timeout=10)

    with TemporaryDirectory() as tmp, chdir(tmp), patch.dict(os.environ, HOME=tmp, TERM="xterm-256color"), \
            patch.object(oc, "HOME", Path(tmp) / "profile"), patch.object(oc, "subprocess", CLI()), \
            patch.object(oc.terminal, "generate", observe):
        for key in ("NUC_OPENCODE_FAST", "NUC_DRAFT", "NUC_SESSION_CACHE"):
            os.environ.pop(key, None)
        if not fast:
            os.environ["NUC_OPENCODE_FAST"] = "0"
        require(oc.main(["--agent-mode"]) == 0, "unexpected TUI exit")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("output", type=Path)
    parser.add_argument("--mode", choices=("old", "new", "both"), default="both")
    args = parser.parse_args()
    with args.output.open("a") as out:
        for fast in (False, True):
            if args.mode in ("both", "new" if fast else "old"):
                run(fast, out)
