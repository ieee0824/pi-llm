"""Offline replay by default. --live uses one existing, isolated NUC link."""
import argparse
import hashlib
import json
from pathlib import Path
import subprocess

from check_runs import KERNEL, MODEL, ORDER, board_log, check, records
from holdout import ROOT, questions

CLI = ROOT/"build/nuc/bsp4/pillm"
WEIGHTS = "build/nuc/qwen-3b/boot/model.sfm"
SHA = "b8d9a64357de5a2f39d398cad24d84077a937b0061f1f963c0cc0bde12af07b7"


def capture(path, args, commands, *, executable=CLI, timeout="12m"):
    cmd = [str(executable), "nuc", "listen", "--ram", "--addr", "10.0.2.100:24041",
           "--peer", "10.0.2.15", "--timeout", timeout, "--trace", *args]
    print("waiting for NUC", path.stem, flush=True)
    raw = path.with_suffix(".trace")
    with raw.open("xb") as output:
        subprocess.run(cmd, cwd=ROOT, check=True, stdout=subprocess.DEVNULL, stderr=output,
                       input=("\n".join([*commands, "/detach"])+"\n").encode())
    with path.open("xb") as output:
        for line in raw.read_bytes().splitlines(keepends=True):
            if not line.startswith(b"PROGRESS "):
                output.write(line)


def setup(folder, live):
    # Refuse to mix sessions or replace another experiment's resident model.
    probe = folder/"probe.log"
    if live:
        if not CLI.is_file():
            raise FileNotFoundError(CLI)
        with (ROOT/WEIGHTS).open("rb") as f:
            if hashlib.file_digest(f, "sha256").hexdigest() != SHA:
                raise ValueError("wrong 3B weights")
        folder.mkdir(exist_ok=False, parents=True)
        capture(probe, [], ["/poolcheck"])
    state, result, end = list(records(probe.read_text()))
    assert result == "POOL OK" and end == "DETACHED", "pool unavailable, stop before upload"
    if state.startswith("MODEL none "):
        path = folder/"load.log"
        if live:
            capture(path, ["--model", WEIGHTS, "--kernel", KERNEL["A"]], [])
        assert list(records(path.read_text())) == ["KERNEL "+KERNEL["A"],
                f"MODEL {MODEL} {KERNEL['A']}", "DETACHED"]
        assert "LOADED "+MODEL in path.read_text().splitlines()
    else:
        assert state.startswith("MODEL "+MODEL+" "), state


def measure(folder, live=False):
    if not __debug__:
        raise RuntimeError("assertions must be enabled")
    setup(folder, live)
    results, expected = [], {}
    for trial, order in enumerate(ORDER, 1):
        for mode in order:
            path = folder/f"{mode}{trial}.log"
            if live:
                commands = ["/status"]
                qs = list(questions())
                for q in qs if trial == 1 else qs[::-1]:
                    commands += ["/ask "+json.dumps(q, ensure_ascii=False), "/stats", "/avx", "/pool"]
                capture(path, ["--kernel", KERNEL[mode], "--draft", "1:80", "--reuse",
                               "--code", "--timing", "--length", "192"], commands)
            rows = board_log(path, trial, mode)
            for r in rows:
                assert expected.setdefault(r["task"], r["digest"]) == r["digest"], (path, r["task"])
            results.extend(rows)
            print("verified", path.stem, len(rows), "answers", flush=True)
    check(results)
    return results


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("folder", type=Path)
    parser.add_argument("--live", action="store_true", help="listen on the isolated NUC cable and create a new log directory")
    args = parser.parse_args()
    measure(args.folder, args.live)
