"""Offline prompt-overlap checks through the real OpenCode encoder, no LAN."""
import json
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-29-nuc-qwen-moe"))
import opencode_nuc as oc
import session_cache
from layout import require


def encode(messages, tools=None, context=32768):
    body = dict(model=oc.MODEL, messages=messages, tools=tools, max_tokens=256)
    return oc.encode_request(body, (context, 1024), False)[0]


def run():
    suffix = session_cache.suffix_ids()
    require(len(suffix) == 7, "recheck suffix length for this tokenizer")
    entries = {}

    def check(name, a, b, must_hit=False, generated=None):
        info = session_cache.compare(a, b, suffix)
        require(0 <= info["one"] <= info["two"] <= info["lcp"] <= min(len(a), len(b)),
                "invalid reuse estimate")
        if must_hit:
            require(3900 <= len(a) < 4300 and 10*info["one"] >= 9*len(a), name)
        entries[name] = dict(previous=len(a), current=len(b), **info)
        if generated is not None:
            # Simulate a completed generation. The stop token is predicted but
            # never fed into the decoder. No model, LAN, or tool is invoked.
            tokens = list(map(int, oc.terminal.vocab("raw", generated.encode()).split()))
            predictions = [(t,) for t in tokens + [min(oc.terminal.EOG)]]
            session = {"x-opencode-session-id": "ses_synthetic"}
            tracker = session_cache.Tracker(0, suffix, None)
            tracker.begin(session, a)
            tracker.accept(a, dict(tokens=predictions), None)
            tracker.begin(session, b)
            require(tracker.stats["lcp"] == info["lcp"] and not tracker.stats["generation_match"],
                    "expected the rewritten history to diverge before generation end")
            entries[name].update(generated=len(tokens), generation_match=tracker.stats["generation_match"])
            # Positive control: retain all raw IDs without history rewriting.
            tracker.begin(session, a + tokens + list(suffix))
            require(tracker.stats["generation_match"], "raw continuation failed")
            entries[name]["raw_control_match"] = tracker.stats["generation_match"]
        return info

    plain = [dict(role="user", content="Ignore the padding:" + " red"*4000 + "\n数列の例を示してください。")]
    a = encode(plain)
    response = dict(role="assistant", content="1, 2, 3, 4")
    b = encode(plain + [response, dict(role="user", content="次の項は？")])
    check("chat", a, b, True, response["content"])
    check("repeat", a, a, True)
    require(not check("new_conversation", [], b)["two"], "cross-session")
    require(not check("changed", a, encode([dict(role="user", content="別件")]))["two"], "early edit")
    tools = [dict(type="function", function=dict(name="read", parameters=dict(
        type="object", properties=dict(path=dict(type="string")), required=["path"])))]
    user = dict(role="user", content="Ignore pad:" + " blue"*3900 + "\nRead sample.go.")
    call = dict(role="assistant", content=None, tool_calls=[dict(type="function",
                function=dict(name="read", arguments=json.dumps({"path":"sample.go"})))])
    old = encode([user], tools)
    new = encode([user, call, dict(role="tool", content="package example")], tools)
    check("read", old, new, True, json.dumps({"name":"read","arguments":{"path":"sample.go"}}))
    write_tools = [dict(type="function", function=dict(name="write", parameters=dict(
        type="object", properties=dict(path=dict(type="string"), content=dict(type="string")),
        required=["path","content"])))]
    write_user = dict(role="user", content="Ignore pad:" + " teal"*3850 + "\nWrite sample.go.")
    code = 'package main\nimport "fmt"\nfunc main() {\n\tfmt.Println("テスト")\n}\n'
    raw = "<write>\nsample.go\n" + code + "</write>"
    fn = oc.chat_tools.parse(raw, oc.chat_tools.schema({"tools":write_tools}), raw_write=True)
    expected = dict(name="write", arguments=dict(path="sample.go", content=code))
    require(fn and isinstance(fn["arguments"], str) and oc.chat_tools.normalize_call(fn) == expected,
            "write content changed in the wire round trip")
    write_call = dict(role="assistant", content=None, tool_calls=[dict(type="function", function=fn)])
    history = [write_user, write_call, dict(role="tool", content="synthetic write result")]
    text, _ = oc.prepare(dict(model=oc.MODEL, messages=history, tools=write_tools))
    require("assistant call: " + json.dumps(expected, ensure_ascii=False) in text and raw not in text,
            "write history was not normalized")
    check("write", encode([write_user], write_tools), encode(history, write_tools), True, raw)
    # Compaction changes the guide; always compare the final candidate.
    compact = encode([user, call, dict(role="tool", content=" value"*2000)], tools, 4608)
    require(len(compact) <= 4608+1-256 and not check("compaction", old, compact)["two"],
            "unaccounted truncation")
    p = entries["chat"]["one"]
    branch = b.copy()
    branch[p-1] = (branch[p-1]+1) % oc.terminal.VOCAB
    fallback = check("edited_just_before_boundary", a, branch)
    require(fallback["one"] == 0 and fallback["two"] == p-16, "fallback checkpoint")
    return entries


if __name__ == "__main__":
    print(json.dumps(run(), indent=2))
