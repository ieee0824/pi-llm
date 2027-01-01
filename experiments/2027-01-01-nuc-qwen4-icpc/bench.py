"""One independent greedy pass per problem on the resident Qwen4 guest."""
from datetime import datetime
import json
from pathlib import Path
import re
import sys
import time

HERE = Path(__file__).resolve().parent
sys.path[:0] = [str(HERE), str(HERE.parent / "2026-12-29-nuc-qwen-moe")]
from inputs import PROBLEMS, digest

LIMIT = 1024
INSTRUCTION = """以下の競技プログラミングの問題を Python 3 の標準ライブラリだけで解いてください。
制約を満たす効率的なアルゴリズムを使い、標準入力から読み、指定の答えだけを標準出力に書く完全なプログラムを作成してください。
回答は実行可能なコードだけにしてください。説明や Markdown は不要です。

"""


def source(text):
    opening = re.search(r"(?im)^[ \t]*```(?:python3?|py)?[ \t]*\r?\n", text)
    if opening:
        text = re.split(r"(?m)^[ \t]*```[ \t]*\r?$", text[opening.end():], maxsplit=1)[0]
    return text.rstrip("\r\n") + "\n"


def now():
    return datetime.now().astimezone().isoformat(timespec="milliseconds")


def read_questions(root):
    questions = {}
    seen = set()
    for name in PROBLEMS:
        body = (root / "prompts" / (name + ".txt")).read_text(encoding="utf8")
        if not body.strip() or "<|" in body or body in seen:
            raise ValueError(name)
        seen.add(body)
        questions[name] = INSTRUCTION + body
    return questions


def bench(root):
    import terminal
    from measure import timing
    from opencode_draft import OpenCodeDraft
    from layout import require

    questions = read_questions(root)
    logs = root / "raw"
    logs.mkdir(exist_ok=True)
    pieces = terminal.vocabulary()
    draft = OpenCodeDraft("utility")
    draft.target = tuple(pieces)
    with terminal.OpenCodeLink(timeout=20) as link:
        with link.connection() as (q, hello):
            print(now(), hello, q.limits())
            q.ask("Q4 SESSION LAST", "ERROR Q4 session")
            for check in ("Q4 OPT 2 770000", "Q4 QSA 7", "Q4 MODE nt-ar-bc-du16-tvfast 4 0"):
                q.ask(" ".join(check.split()[:2]), check)
            draft.probe(q)
            require(draft.enabled, "draft unavailable")
        for name, question in questions.items():
            complete = logs / f"{name}.json"
            prompt_hash = digest(question.encode())
            if complete.exists():
                require(json.loads(complete.read_text())["prompt_sha256"] == prompt_hash, name)
                continue
            started = now()
            start = time.monotonic()
            ids = terminal.encode_question(question, LIMIT)
            buf = []
            print(started, name, len(ids), "input")
            with draft.request() as worker:
                require(worker is not None, "draft unavailable")
                # Never repeat an issued ASK on restart, even after a lost reply.
                with (logs / (name + ".started")).open("x") as marker:
                    marker.write(started + " " + prompt_hash)
                result, header = terminal.generate(ids, LIMIT, pieces, buf.append, timeout=20,
                                                   link=link, drafter=worker)
            raw = "".join(buf)
            row = dict(name=name, started=started, finished=now(), wall_s=time.monotonic()-start,
                       prompt_sha256=prompt_hash, header=header, draft_enabled=draft.enabled,
                       raw=raw, result=result)
            temp = complete.with_suffix(".tmp")
            temp.write_text(json.dumps(row, ensure_ascii=False), encoding="utf8")
            temp.replace(complete)
            perf = timing(result)
            print(now(), name, perf["visible"], round(row["wall_s"], 2), "s",
                  "end" if result["eog"] else "limit", result["draft"])
            require(draft.enabled, "draft stopped")


if __name__ == "__main__":
    bench(Path(sys.argv[1]))
