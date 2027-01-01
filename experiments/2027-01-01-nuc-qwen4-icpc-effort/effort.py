"""Native Qwen4 xhigh, 0.5B drafting, one greedy answer with optional continuation."""
import json
from pathlib import Path
import secrets
import sys
import time

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2027-01-01-nuc-qwen4-icpc"))
from bench import LIMIT, now, read_questions, source
from inputs import digest
from judge import judge, verify_files
from layout import require
from measure import vocab
import terminal
from opencode_draft import OpenCodeDraft

TASKS = ("2024C", "2025C", "2022C", "2025B")
OPEN, CLOSE = 248068, 248069
CHUNKS = 4


def header(level):
    require(level in ("xhigh", "off"), "effort")
    text = f"<|im_start|>system\nReasoning effort is set to {level}.<|im_end|>\n<|im_start|>"
    return list(map(int, vocab("raw", text.encode()).split()))


def replace_template(ids, old, new):
    # Replace only the known trusted framing. Keep the encoded user bytes intact.
    require(ids[:len(old)] == old and ids[-2:] == [OPEN, CLOSE], "unexpected framing")
    return new + ids[len(old):-1]


def answer(pred, pieces):
    # Never turn an unfinished thinking span into a submission or save it.
    if CLOSE not in pred:
        return len(pred), 0, ""
    end = pred.index(CLOSE)
    visible = pred[end + 1:]
    if OPEN in visible or CLOSE in visible:
        return end, 0, ""
    text = b"".join(pieces[t] for t in visible).decode(errors="replace")
    return end, len(visible), source(terminal.display(text)) if text.strip() else ""


class Drafter(OpenCodeDraft):
    """Give 0.5B the original user body and all confirmed assistant tokens."""

    def prime(self, ids):
        require(ids == self.question + self.confirmed, "continuation mismatch")
        super().prime(self.ordinary)

    def propose(self, committed, remaining):
        return super().propose(self.confirmed + committed, remaining)


def solve(name, text, original, link, draft, templates, folder):
    start = time.monotonic()
    draft.ordinary = terminal.encode_question(text, LIMIT)
    require(draft.ordinary == original["result"]["input"], "prompt changed")
    draft.question = replace_template(draft.ordinary, *templates)
    draft.confirmed = []
    scope = secrets.token_hex(16)
    intervals = []
    for part in range(CHUNKS):
        ids = draft.question + draft.confirmed
        with draft.request() as worker:
            require(worker is not None, "draft unavailable")
            if part == 0:
                (folder / (name + ".started")).open("x").close()
            data, cached = terminal.generate(ids, LIMIT, draft.target, lambda _: None, timeout=20,
                                             drafter=worker, link=link, session=(scope, len(ids), 1))
        elapsed = time.monotonic() - start
        receipt = data["session"]
        require(draft.enabled and cached[2] == 0, "unexpected mode")
        # A cache miss is valid. The guest then computes the entire input.
        if part == 0:
            require(receipt["skipped"] == 0, "unexpected cross-problem cache hit")
        tokens = [p[0] for p in data["tokens"]]
        draft.confirmed.extend(tokens[:-1] if data["eog"] else tokens)
        hidden, n, code = answer(draft.confirmed, draft.target)
        interval = dict(chunk=part + 1, input=len(ids), reused=receipt["skipped"], cache=receipt["reason"],
                        generated=len(tokens), ended=data["eog"], wall_s=round(elapsed, 3),
                        thinking=hidden, answer_tokens=n, proposed=data["draft"][2],
                        accepted=data["draft"][3], first_s=round(data["received_s"][0], 3))
        intervals.append(interval)
        if part == 0 or data["eog"] or part == CHUNKS - 1:
            interval["code"] = code
        print(now(), name, part + 1, receipt["reason"], "thinking", hidden, "answer", n, "end", data["eog"],
              "elapsed", round(elapsed, 1))
        if data["eog"]:
            break
    return intervals


def run(root, folder):
    verify_files(root)
    questions = read_questions(root)
    folder.mkdir(exist_ok=True, parents=True)
    templates = header("off"), header("xhigh")
    draft = Drafter("utility")
    draft.target = tuple(terminal.vocabulary())
    with terminal.OpenCodeLink(timeout=20) as link:
        with link.connection() as (q, hello):
            print(now(), hello, q.limits())
            q.ask("Q4 SESSION LAST", "ERROR Q4 session")
            for check in ("Q4 OPT 2 770000", "Q4 QSA 7", "Q4 MODE nt-ar-bc-du16-tvfast 4 0"):
                q.ask(" ".join(check.split()[:2]), check)
            draft.probe(q)
            require(draft.enabled and q.session_supported(), "draft/session unavailable")
        for name in TASKS:
            out = folder / (name + ".json")
            if out.exists():
                continue
            original = json.loads((root / "raw" / (name + ".json")).read_text())
            require(original["result"]["eog"], "off limit")
            start = now()
            try:
                intervals = solve(name, questions[name], original, link, draft, templates, folder)
            finally:
                require(terminal.clear_session(link=link), "session cleanup")
            row = dict(name=name, prompt_sha256=original["prompt_sha256"], start=start, end=now(),
                       intervals=intervals)
            out.write_text(json.dumps(row, ensure_ascii=False, indent=2) + "\n")


def evaluate(root, folder):
    verify_files(root)
    rows = []
    for name in TASKS:
        experiment = json.loads((folder / (name + ".json")).read_text())
        base = json.loads((root / "raw" / (name + ".json")).read_text())
        record = json.loads((root / "judgments" / (name + ".json")).read_text())
        require(base["prompt_sha256"] == experiment["prompt_sha256"], name)
        item = dict(problem=name, off=record["verdict"], off_s=round(base["wall_s"], 3),
                    off_tokens=len(base["result"]["tokens"])-1)
        intervals = experiment["intervals"]
        scored = {}
        for i, row in enumerate(intervals):
            code = row.pop("code", "")
            if i != 0 and i != len(intervals)-1:
                continue
            if code not in scored:
                if code:
                    scored[code] = judge(root, name, code)
                    scored[code]["code_sha256"] = digest(code.encode())
                    fn = f"{name}-{(i+1)*LIMIT}.py.txt"
                    (HERE / fn).write_text(code, encoding="utf-8")
                    scored[code]["file"] = fn
                else:
                    scored[code] = {"verdict": "NO_ANSWER"}
            row["grade"] = scored[code]
        item.update(xhigh_1024=intervals[0]["grade"]["verdict"],
                    xhigh_final=intervals[-1]["grade"]["verdict"], intervals=intervals)
        print(name, item["off"], item["xhigh_1024"], item["xhigh_final"], intervals[-1]["wall_s"])
        rows.append(item)
    (HERE / "results.json").write_text(json.dumps(rows, indent=2) + "\n")


if __name__ == "__main__":
    import argparse
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("root", type=Path)
    parser.add_argument("folder", type=Path)
    parser.add_argument("--score", action="store_true")
    args = parser.parse_args()
    (evaluate if args.score else run)(args.root, args.folder)
