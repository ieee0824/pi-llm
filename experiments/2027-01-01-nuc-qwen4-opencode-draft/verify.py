"""Run the real OpenCode CLI and resident NUC. Append metrics only, never execute the answer."""
import argparse
from contextlib import chdir, contextmanager
import hashlib
import json
import os
from pathlib import Path
import sys
from tempfile import TemporaryDirectory, TemporaryFile
import time
from unittest.mock import patch

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-29-nuc-qwen-moe"))
import opencode_nuc as oc
from layout import require
from measure import timing

CASES = {
    "chat": ("Return only Python code for a function count_words(text) that counts "
             "case-insensitive whitespace-separated words in a dict. Use a loop. "
             "No markdown, tests or explanation.", b"count_words", (False, True, True, False)),
    "agent": ("Do not use tools, run commands, or read or write files. Reply only with Python "
              "code for a function unique_items(items) that returns distinct hashable items "
              "in first-seen order. Use a loop and a set. No markdown, tests or explanation.",
              b"unique_items", (False, True)),
}


def digest(value):
    return hashlib.sha256(json.dumps(value, separators=(",", ":")).encode()).hexdigest()


@contextmanager
def cli_output():
    # oc.main's subprocess inherits the file descriptors. Capture its output
    # privately, including any error text, and never automate permissions.
    with TemporaryFile() as output, os.fdopen(os.dup(1), "wb") as out, os.fdopen(os.dup(2), "wb") as err:
        sys.stdout.flush()
        sys.stderr.flush()
        try:
            os.dup2(output.fileno(), 1)
            os.dup2(output.fileno(), 2)
            yield output
        finally:
            sys.stdout.flush()
            sys.stderr.flush()
            os.dup2(out.fileno(), 1)
            os.dup2(err.fileno(), 2)


def trial(case, enabled, row, baseline):
    prompt, symbol, _ = CASES[case]
    args = ["--agent-mode", prompt] if case == "agent" else [prompt]
    original = oc.terminal.generate
    results = []

    def observe(*args, **kwargs):
        result, header = original(*args, **kwargs)
        results.append(result)
        return result, header

    with TemporaryDirectory() as tmp, patch.dict(os.environ, NUC_SESSION_CACHE="0", NUC_OPENCODE_FAST="0"):
        project = Path(tmp) / "project"
        project.mkdir()
        if enabled:
            os.environ.pop("NUC_DRAFT", None)
        else:
            os.environ["NUC_DRAFT"] = "off"
        with chdir(project), patch.object(oc, "HOME", Path(tmp) / "profile"), \
                patch.object(oc.terminal, "generate", observe), cli_output() as output:
            start = time.monotonic()
            try:
                row["exit"] = oc.main(args)
            finally:
                row["wall_s"] = time.monotonic() - start
                row["requests"] = len(results)
            output.seek(0)
            row["printed_function"] = symbol in output.read()

    require(row["exit"] == 0 and len(results) == 1, "unexpected CLI status or request count")
    result, = results
    ids, tokens = result["input"], result["tokens"]
    identity = (ids, result["limit"], tokens, result["eog"])
    speed = timing(result)
    row.update(inputs=len(ids), input_hash=digest(ids), limit=result["limit"], eog=result["eog"],
               predictions=len(tokens), prediction_hash=digest(tokens), total_s=result["total_s"],
               visible=speed["visible"], first_s=speed["first_s"], decode_s=speed["decode_s"],
               tps=speed["tps"], predictions_per_s=speed["predictions_per_s"],
               wall_tps=speed["visible"]/row["wall_s"], matches=baseline is None or identity == baseline)
    counters = result.get("draft")
    row["draft"] = counters is not None
    require(row["draft"] == enabled, "unexpected draft activation")
    if enabled:
        pairs, quads, proposed, accepted = counters
        require(all(type(n) is int and n >= 0 for n in counters)
                and proposed == pairs + 3*quads and accepted <= proposed
                and pairs + quads + accepted < len(tokens), "invalid guest counters")
        row.update(pairs=pairs, quads=quads, proposed=proposed, accepted=accepted)
    require(row["matches"], "prompt, cap, top two IDs, score bits or stop changed")
    require(row["printed_function"] and speed["tps"] is not None, "missing CLI code or timing")
    return identity


def main():
    p = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    p.add_argument("output", type=Path, help="append-only JSONL results")
    p.add_argument("--mode", choices=("all", *CASES), default="all")
    args = p.parse_args()
    args.output.parent.mkdir(parents=True, exist_ok=True)
    with args.output.open("a", encoding="utf-8") as out:
        for case, (_, _, order) in CASES.items():
            if args.mode not in ("all", case):
                continue
            baseline = None
            for index, enabled in enumerate(order, 1):
                row = dict(case=case, trial=index, setting="default" if enabled else "off", ok=False)
                try:
                    identity = trial(case, enabled, row, baseline)
                    if baseline is None:
                        baseline = identity
                    row["ok"] = True
                except BaseException as exc:
                    row["error"] = type(exc).__name__
                    raise
                finally:
                    line = json.dumps(row, allow_nan=False)
                    print(line, file=out, flush=True)
                    print(line, flush=True)


if __name__ == "__main__":
    main()
