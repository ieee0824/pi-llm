"""No NUC, network, tokenizer or generated code execution."""
import csv
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest
from types import SimpleNamespace

import confirm
import cross
import integrated


class Factorial(unittest.TestCase):
    def test_frozen_prompts_and_history(self):
        tasks, limit, refs = cross.prompts("coding")
        self.assertEqual([len(ids) for _, _, ids in tasks], [150,128,154,125,157,125,157,119])
        self.assertEqual(len({q for _, q, _ in tasks}), 8)
        self.assertEqual((limit,refs), (192,{}))
        hist, limit, refs = cross.prompts("history")
        self.assertEqual((len(hist),limit,len(refs)), (12,192,12))
        with self.assertRaises(AssertionError):
            cross.prompts("dev")

    def test_fresh_client_cannot_mix_runs(self):
        with TemporaryDirectory() as tmp:
            path = Path(tmp).resolve()
            client = path / "test"
            client.write_bytes(b"one")
            args = SimpleNamespace(live=True, root=path / "trial", client=client)
            self.assertEqual(cross.capture(args, "board").exe, client)
            self.assertEqual(cross.capture(args, "board").exe, client)
            client.write_bytes(b"two")
            with self.assertRaises(ValueError):
                cross.capture(args, "board")
            args.client = None
            with self.assertRaises(ValueError):
                cross.capture(args, "board")
            args.client, args.root = client, path
            with self.assertRaises(ValueError):
                cross.capture(args, "board")
            args.live = False
            with self.assertRaises(ValueError):
                cross.capture(args, "board")
            args.live, args.root = True, None
            with self.assertRaises(ValueError):
                cross.capture(args, "board")

    def test_combined_verification_needs_all_three_checks(self):
        self.assertEqual(integrated.checked("ref"), "ref")
        self.assertEqual(integrated.checked("soft"), "check-soft")
        out = dict(n=15, inputs=40, proposed=13, hits=6, eos=True, digest="good",
                   w1=1, w2=3, w3=2, w4=2, checked=5, compared=6, glu_compared=7,
                   attention="check-soft", swiglu="check-wide", reuse=0)
        ref = {k:str(v) for k, v in out.items()}
        integrated.compare(out, ref)
        for key in ("checked", "compared", "glu_compared", "w1", "digest", "hits"):
            with self.assertRaises(AssertionError):
                integrated.compare(dict(out, **{key: 0}), ref)

    def test_checked_counts_cover_reuse_and_discards(self):
        with (cross.HERE / "integrated/elements.csv").open() as f:
            recorded = list(csv.DictReader(f))
        for item in recorded:
            text = (cross.HERE / ("integrated/verify-" + item["task"] + ".log")).read_text()
            fields = ("task", "inputs", "reuse", "n", "proposed", "hits", "compared", "glu_compared")
            work = {k: int(item[k]) for k in fields}
            confirm.receipts(text, [work])
            self.assertEqual(work["checked"], int(item["checked"]))
            with self.assertRaises(AssertionError):
                confirm.receipts(text, [dict(work, proposed=work["proposed"]-1)])
        # Second answer reuses two positions, computes three new ones,
        # including the rejected candidate. No output projection on the reused prefix.
        first = dict(task=1, inputs=2, reuse=0, n=2, proposed=0, hits=0)
        other = dict(task=2, inputs=3, reuse=2, n=2, proposed=1, hits=0)
        for row in (first, other):
            row.update(compared=3*36*2048, glu_compared=3*36*11008)
        counts = [3*cross.m.BODY+151936*n for n in (2, 3)]
        msgs = ["SHADOW on", *[f"CHECKED {n}" for n in counts], "SHADOW off"]
        text = "".join(f"> {msg}\nNUC {msg}\n" for msg in msgs)
        confirm.receipts(text, [first, other])
        self.assertEqual([first["checked"], other["checked"]], counts)
        for bad in [text.replace(str(counts[1]), str(counts[0])),
                    text.replace("NUC SHADOW off", ""), text.replace("SHADOW on", "SHADOW off")]:
            with self.assertRaises(AssertionError):
                confirm.receipts(bad, [first, other])
        with self.assertRaises(AssertionError):
            confirm.receipts(text, [first, dict(other, reuse=0)])

    def test_confirmation_requires_identical_work_to_the_timed_question(self):
        row = {k: i for i, k in enumerate(confirm.COMMON)}
        row.update(port="zswap", draft="3:40:dep-80-70-70",
                   attention="check-soft", swiglu="check-wide")
        ref = {k: str(v).removeprefix("check-") for k, v in row.items()}
        confirm.compare([row], [ref])
        for key in (*confirm.COMMON, *confirm.FEATURES):
            with self.assertRaises(AssertionError):
                confirm.compare([row], [dict(ref, **{key: "changed"})])

    def test_select_only_fastest_development_gate(self):
        with TemporaryDirectory() as buf:
            file = Path(buf) / "summary.csv"
            def test(value):
                p, d = cross.s.CONTROL
                with file.open("w", newline="") as stream:
                    out = csv.writer(stream)
                    out.writerow(["port","draft","attention","swiglu","trial","continued","decode_s"])
                    out.writerows([[p, d, "ref", "ref", "all", 596, 30],
                                   [p, d, "ref", "wide", "all", 596, value],
                                   [p, cross.m.ONE, "ref", "wide", "all", 596, 2],
                                   [p, d, "ref", "wide", "1", 298, 1]])
                return cross.choose_gate(file)
            self.assertEqual(test(28), "wide")
            self.assertEqual(test(30), "ref")
            self.assertEqual(test(31), "ref")
            with self.assertRaises(AssertionError):
                test("NaN")

    def test_interactions_pair_trials_and_reject_mismatch(self):
        opts = cross.modes(("zswap", "soft", "wide"), "2:50:dep-90-70")
        self.assertEqual(list(opts), ["M0","F0","M1","F1","MK","FK"])
        def sample(decode):
            return [dict(task=q, trial=t, n=6, inputs=10, reuse=0, eos=True, first=1,
                         digest=f"q{q}", decode=decode, total=1+decode)
                    for t in (1, 2) for q in (1, 2)]
        time = dict(M0=12, F0=6, M1=10, F1=4, MK=8, FK=2)
        data = {v:sample(time[k]) for k,v in opts.items()}
        checks = list(cross.contrasts(data, opts))
        self.assertEqual(len(checks), 10)
        self.assertEqual([c["both"] for c in checks[:4]], [5.,2.,2.5,4.])
        self.assertEqual(checks[0]["full"], round(11/3,6))
        self.assertEqual([r["interaction"] for r in cross.interaction(data, opts)],
                         [1.25,1.6,2.0]*3)
        hist = {opts[k]:data[opts[k]] for k in ("M1", "FK")}
        self.assertEqual(list(cross.contrasts(hist, opts)), checks[:1])
        data[opts["FK"]][-1]["digest"] = "changed"
        with self.assertRaises(AssertionError):
            list(cross.contrasts(data, opts))


if __name__ == "__main__":
    unittest.main()
