"""Controlled loopback test. Real OpenCode, synthetic SSE, no NUC or model."""
from contextlib import chdir
from io import StringIO
import json
import os
from pathlib import Path
import select
import subprocess
import sys
from tempfile import TemporaryDirectory
from time import monotonic, sleep
from unittest.mock import patch

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2027-01-01-nuc-qwen4-opencode-ttft"))
import verify_tui as tui
from verify_tui import oc, require

QUESTION, FIRST = tui.QUESTIONS[0]
LAST = b"738"
DELAY = 1.5


def check(mode, pattern=None):
    marks = {}
    row = {"mode": mode}
    complete = oc.Handler.complete
    ansi = tui.ANSI

    class Scanner:
        @staticmethod
        def sub(replacement, data):
            plain = ansi.sub(replacement, data)
            if "sent" in marks and FIRST in plain:
                marks.setdefault("symbol", monotonic())
            return plain

    def timed(name, fn):
        def call(*args, **kwargs):
            t = monotonic()
            result = fn(*args, **kwargs)
            row[name] = monotonic()-t
            return result
        return call

    def http(handler):
        require("http" not in marks, "unexpected second HTTP request")
        marks["http"] = monotonic()
        if pattern is None:
            return complete(handler)
        output = handler.wfile

        class Writer:
            def __getattr__(self, name):
                return getattr(output, name)

            def write(self, data):
                n = output.write(data)
                when = monotonic()
                if data.startswith(b"data: {"):
                    for choice in json.loads(data[6:]).get("choices", []):
                        text = choice.get("delta", {}).get("content")
                        if text and "sent" not in marks:
                            require(text.encode() == FIRST + b" ", "wrong initial chunk")
                            marks["sent"] = when
                return n

        with patch.object(handler, "wfile", Writer()):
            return complete(handler)

    def output(ids, limit, pieces, emit, **options):
        require("first" not in marks and "drafter" not in options, "unexpected backend request")
        row.update(inputs=len(ids), limit=limit, session="session" in options,
                   guide=options.get("guide", False))
        marks["first"] = monotonic()
        emit(FIRST.decode() + " ")
        marks["flushed"] = monotonic()
        if pattern == "several":
            for part in ("369 ", "492 ", "615 "):
                sleep(.1)
                emit(part)
        # Deliberately put a known gap between two events belonging to one answer.
        sleep(DELAY)
        marks["second"] = monotonic()
        emit(("" if pattern == "several" else "369 492 615 ") + LAST.decode())
        # Dummy metadata for the PTY harness only. No actual draft or inference.
        return dict(input=ids, tokens=[(1,), (2,)], received_s=[0., DELAY],
                    draft=[0]*4, eog=True), None

    class CLI:
        check_output = staticmethod(timed("version_s", subprocess.check_output))
        SubprocessError = subprocess.SubprocessError

        @staticmethod
        def run(cmd, **kwargs):
            require(cmd[1] == "run", "expected single-shot CLI")
            marks["launch"] = monotonic()
            with subprocess.Popen(cmd, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                                  stderr=subprocess.DEVNULL, **kwargs) as proc:
                buf = b""
                try:
                    while True:
                        if not select.select([proc.stdout], [], [], 20)[0]:
                            raise TimeoutError("no CLI output")
                        data = proc.stdout.read1(4096)
                        if not data:
                            break
                        if "first" in marks:
                            buf = (buf + data)[-8192:]
                            if FIRST in buf:
                                marks.setdefault("symbol", monotonic())
                    require(FIRST in buf and LAST in buf, "incomplete CLI output")
                    return subprocess.CompletedProcess(cmd, proc.wait(timeout=5))
                finally:
                    if proc.poll() is None:
                        proc.terminate()
                        proc.wait(timeout=5)

    require(FIRST not in QUESTION and FIRST == b"246", "marker")
    with patch.object(oc, "guest_limits", return_value=oc.LIMITS), \
            patch.object(oc.terminal, "clear_session", return_value=True), \
            patch.object(oc.terminal, "generate", output), \
            patch.object(oc.opencode_draft, "configured", return_value=None), \
            patch.object(oc.terminal, "vocabulary", timed("vocab_s", oc.terminal.vocabulary)), \
            patch.object(oc.session_cache, "suffix_ids", timed("suffix_s", oc.session_cache.suffix_ids)), \
            patch.object(oc.Handler, "complete", http):
        if mode == "tui":
            out = StringIO()
            with patch.object(tui, "QUESTIONS", [(QUESTION, FIRST)]), \
                    patch.object(tui, "ANSI", Scanner if pattern else ansi):
                tui.run(True, out)
            info = json.loads(out.getvalue())
            require(info["ok"], "TUI display")
            row.update(enter_to_marker_s=info["display_s"])
        else:
            with TemporaryDirectory() as tmp, chdir(tmp), patch.dict(os.environ, HOME=tmp), \
                    patch.object(oc, "HOME", Path(tmp) / "profile"), patch.object(oc, "subprocess", CLI()):
                for key in ("NUC_OPENCODE_FAST", "NUC_SESSION_CACHE"):
                    os.environ.pop(key, None)
                start = monotonic()
                require(oc.main(["--agent-mode", QUESTION.decode()]) == 0, "CLI exit")
                row.update(start_to_http_s=marks["http"]-start, run_to_http_s=marks["http"]-marks["launch"],
                           flush_to_marker_s=marks["symbol"]-marks["flushed"],
                           second_to_marker_s=marks["symbol"]-marks["second"])
    row.update(http_to_emit_s=marks["first"]-marks["http"], gap_s=marks["second"]-marks["flushed"],
               emit_s=marks["flushed"]-marks["first"])
    if pattern:
        require(marks["first"] <= marks["sent"] <= marks["flushed"], "no immediate SSE content")
        row.update(pattern=pattern, content_to_marker_s=marks["symbol"]-marks["sent"],
                   final_to_marker_s=marks["symbol"]-marks["second"])
    return row


if __name__ == "__main__":
    path = Path(sys.argv[1]).resolve()
    data = {"synthetic": True, "rows": []}
    with path.open("x") as out:
        plan = [(m, None) for m in ("cli", "tui", "tui", "cli")]
        if sys.argv[2:] == ["--chunks"]:
            plan = [(m, p) for p in ("one", "several", "several", "one") for m in ("cli", "tui")]
        for mode, pattern in plan:
            row = check(mode, pattern)
            print(row, flush=True)
            data["rows"].append(row)
        json.dump(data, out, indent=2, allow_nan=False)
        out.write("\n")
