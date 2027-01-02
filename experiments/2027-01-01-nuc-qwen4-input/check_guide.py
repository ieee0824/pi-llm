"""Check the one fixed OpenCode header and private session isolation on real Qwen4."""
import argparse
from pathlib import Path
import secrets
import sys
from unittest.mock import patch

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from bench_input import (CONTROL, STATE, client, common, digest, measure, points, ready,
                         require, save, select, set_mode, terminal, SUFFIX)
import channel


def fixtures(path):
    text = path.read_text()
    pre = text + "\nuser: "
    def codes(message):
        return terminal.encode_question(pre + message,8)
    b = "Give the next prime number after 31."
    ids = dict(a=codes("Return just the number of bytes in a kibibyte."),
               b=codes(b), follow=codes(b+" Then say its name in French."),
               mini=codes("Hi"), long=codes("Ignore the labels."+1820*" plum"+"\nWrite 37."))
    for s,v in ids.items():
        require(channel.public_guide(v,len(v)-len(SUFFIX)) and len(points(v,2)) == 2
                and points(v,2)[-1] >= channel.GUIDE_POS, "unrecognized public guide")
    require(points(ids["mini"],2)[-1] == channel.GUIDE_POS, "aligned checkpoint")
    require(common(ids["b"],ids["follow"]) >= points(ids["b"],2)[0], "missing private prefix")
    require(len(ids["long"]) > 2048, "QSA case")
    # A single different token inside the pinned prefix. Keep the input
    # otherwise unchanged, including its total length and chat framing.
    ids["different"] = ids["b"].copy()
    ids["different"][100] = (ids["different"][100]+1)%248044
    require(not channel.public_guide(ids["different"],len(ids["different"])-len(SUFFIX)), "changed guide")
    for name,v in ids.items():
        print(name,len(v),points(v,2),digest(v)[:12])
    return ids


def run(q, out, ids, mode, *, clear_guide=False):
    ready(q)
    indexed = q.indexed_sessions()
    prior = terminal.input_plan(q)
    require(prior in ((4,0), terminal.INPUT_DEFAULT), "custom guest already active")
    require(q.guide_state(clear=clear_guide) is False, "missing GUIDE or existing public header")
    doc = dict(mode=mode, rows=[])
    scope = previous = None
    try:
        select(q, mode)
        set_mode(q, True)

        def ask(name, enabled, *, public=False, same=False, cached=None, normal=False):
            nonlocal scope,previous
            if not same:
                require(q.clear_session(), "clear before distinct scope")
                scope,previous = secrets.token_hex(16),None
            row = measure(q,out,name,mode,int(normal),"cold",scope,ids[name],previous,8,
                          guide=enabled,public_hit=public)
            previous = ids[name]
            require(q.guide_state() == (enabled if cached is None else cached), "public owner")
            require(row["reason"] == ("hit" if same else "guide" if public else "cold"),
                    "wrong scope or receipt")
            doc["rows"].append(dict(case=name, enabled=enabled,
                **{k:row[k] for k in ("audit","inputs","skipped","reason","predictions",
                                       "first_s","total_s","identity","free")}))
            save(out/"run.partial",doc)

        # A complete cold, audited reference for each input.
        for name in ids:
            ask(name,False)
        ask("a",True)
        ask("b",True,public=True)
        ask("follow",True,same=True)
        ask("mini",True,public=True)
        # Assert both halves of the pin separately. In this one synthetic
        # negative test the wire requests GUIDE despite the known mismatch.
        with patch.object(channel,"public_guide",return_value=True):
            ask("different",True,cached=False)
        ask("b",True)
        # Old guests cannot reuse a header when the length crosses the
        # selection boundary. New guests keep the index in both directions.
        ask("long",True,public=indexed)
        ask("long",True,public=True)
        ask("a",True,public=indexed)
        select(q, CONTROL)
        require(q.guide_state() is False, "plan change did not retire public state")
        select(q,mode)
        set_mode(q,False)
        ask("a",True,normal=True)
        ask("mini",True,public=True,normal=True)
        require(q.guide_state(clear=True) is False, "explicit clear")
        ask("b",True,normal=True)
    finally:
        require(q.clear_session() and q.guide_state(clear=True) is False, "cleanup")
        select(q, "%d-%d" % prior)
        set_mode(q, False)
        terminal.header_state(q,"ON")
        q.ask("Q4 SESSION LAST","ERROR Q4 session")
        q.state(STATE)
    (out/"run.partial").replace(out/"run.json")
    print("GUIDE_CHECK_OK",len(doc["rows"]))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("guide",type=Path)
    parser.add_argument("--out",type=Path)
    parser.add_argument("--mode",default="16-63")
    parser.add_argument("--clear-guide",action="store_true",help="discard an earlier public header before testing")
    args=parser.parse_args()
    seq=fixtures(args.guide)
    if args.out:
        args.out.mkdir(mode=0o700, parents=True)
        with client(timeout=30) as q:
            run(q,args.out,seq,args.mode,clear_guide=args.clear_guide)
