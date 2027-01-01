"""Time actual OpenCode stdout, first SSE content and NUC prediction. Save metrics only."""
import argparse
from contextlib import chdir
import json
import os
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory
from time import monotonic
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "2026-12-29-nuc-qwen-moe"))
import opencode_nuc as oc
from layout import require

CASES = {
    "chat": ("Return only Python code for a function sum_squares(values) that sums the squares "
             "of all numbers in values. Use a loop. No markdown, tests or explanation.",
             b"sum_squares", (False, True)),
    "agent": ("Do not use tools, run commands, or read or write files. Reply only with Python "
              "code for a function count_even(values) that counts even integers using a loop. "
              "No markdown, tests or explanation.", b"count_even", (True, False)),
}


def trial(case, fast, row, previous):
    prompt, symbol, _ = CASES[case]
    args = ["--agent-mode", prompt] if case == "agent" else [prompt]
    generate = oc.terminal.generate
    complete = oc.Handler.complete
    results = []

    def observe(*args, **kwargs):
        result, header = generate(*args, **kwargs)
        results.append(result)
        return result, header

    def receive(handler):
        received = monotonic()
        row["to_http_s"] = received - start
        output = handler.wfile

        class Writer:
            def __getattr__(self, name):
                return getattr(output, name)

            def write(self, data):
                n = output.write(data)
                sent = monotonic()
                if data.startswith(b"data: {"):
                    for choice in json.loads(data[6:]).get("choices", []):
                        delta = choice.get("delta", {})
                        if delta.get("content"):
                            row.setdefault("first_http_s", sent - received)
                        if delta.get("tool_calls"):
                            row["tool_call"] = True
                return n

        with patch.object(handler, "wfile", Writer()):
            return complete(handler)

    class CLI:
        # Replace only oc's reference to subprocess, never subprocess.run
        # globally. Keep the actual tokenizer, draft helper and CLI intact.
        def __getattr__(self, name):
            return getattr(subprocess, name)

        def run(self, cmd, **kwargs):
            if cmd[1:2] != ["run"]:
                return subprocess.run(cmd, **kwargs)
            with subprocess.Popen(cmd, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL,
                                  stdin=subprocess.DEVNULL, **kwargs) as proc:
                tail = b""
                while chunk := proc.stdout.read1(4096):
                    if "cli_symbol_s" not in row:
                        data = tail + chunk
                        if symbol in data and "first_http_s" in row:
                            row["cli_symbol_s"] = monotonic() - start
                        tail = data[-len(symbol):]
                return subprocess.CompletedProcess(cmd, proc.wait())

    with TemporaryDirectory() as tmp, patch.dict(os.environ, HOME=tmp):
        for key in ("NUC_OPENCODE_FAST", "NUC_DRAFT", "NUC_SESSION_CACHE"):
            os.environ.pop(key, None)
        if not fast:
            os.environ["NUC_OPENCODE_FAST"] = "0"
        project = Path(tmp) / "project"
        project.mkdir()
        with chdir(project), patch.object(oc, "HOME", Path(tmp) / "profile"), \
                patch.object(oc, "subprocess", CLI()), patch.object(oc.Handler, "complete", receive), \
                patch.object(oc.terminal, "generate", observe):
            start = monotonic()
            try:
                row["exit"] = oc.main(args)
            finally:
                row["wall_s"] = monotonic() - start
                row["requests"] = len(results)
                row.setdefault("cli_symbol_s", None)

    require(row["exit"] == 0 and len(results) == 1, "unexpected CLI status or request count")
    result, = results
    ids, tokens = result["input"], result["tokens"]
    identity = (ids, result["limit"], tokens, result["eog"])
    row.update(inputs=len(ids), predictions=len(tokens), eog=result["eog"],
               first_s=result["received_s"][0], total_s=result["total_s"],
               setup_s=result["ask_s"] - start - row["to_http_s"])
    if previous is not None:
        row["same_input"] = ids == previous[0]
        row["same_output_ids"] = [p[0] for p in tokens] == [p[0] for p in previous[2]]
        if row["same_input"]:
            row["matches"] = identity == previous
            require(row["matches"], "cap, top two IDs, score bits or stop changed")
    require("draft" in result, "0.5B not enabled")
    _, _, row["proposed"], row["accepted"] = result["draft"]
    row["skipped"] = result.get("session", {}).get("skipped", 0) if "session" in result else None
    require(row["cli_symbol_s"] is not None, "function name missing from CLI output")
    require(row["eog"] and "first_http_s" in row and not row.get("tool_call"),
            "missing complete text response")
    return identity


def main():
    p = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    p.add_argument("output", type=Path, help="append-only JSONL measurements")
    p.add_argument("--mode", choices=("all", *CASES), default="all")
    args = p.parse_args()
    args.output.parent.mkdir(parents=True, exist_ok=True)
    with args.output.open("a", encoding="utf-8") as out:
        for case, (_, _, order) in CASES.items():
            if args.mode not in ("all", case):
                continue
            previous = None
            for index, fast in enumerate(order, 1):
                row = dict(case=case, trial=index, setting="default" if fast else "off", ok=False)
                try:
                    previous = trial(case, fast, row, previous)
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
