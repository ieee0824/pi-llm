"""No network or generated Python execution."""
import json
import re
import unittest

import business
import matrix


class Matrix(unittest.TestCase):
    def test_prompts_and_grader(self):
        tasks, limit, refs = matrix.prompts("matrix")
        self.assertEqual([len(ids) for _, _, ids in tasks], [155, 128, 153, 118, 159, 114, 149, 145])
        self.assertEqual((limit, refs), (192, {}))
        for i, ((sig, _), source) in enumerate(zip(business.TASKS, business.REFERENCES,
                                                    strict=True), 1):
            def grade(expr):
                data = dict(task=i, n=5, eos=True, digest="example", trial=1,
                            output=f"def {sig}: return {expr}".encode())
                return next(matrix.a.grade([data], business))["grade"]
            self.assertEqual(grade(source), "pass")
            self.assertEqual(grade("0"), "wrong")
            self.assertEqual(grade("unexpected()"), "unsupported")

    def test_saved_terminal_session(self):
        # This was a separate CLI smoke test, not another timed trial.
        session = json.loads((matrix.HERE / "launcher.json").read_text())
        tasks, limit, refs = matrix.prompts("matrix")
        self.assertEqual(session["stdin"].splitlines(),
                         ["/status", "/vstate", tasks[2][1], "/vstate", "/detach"])
        port, draft, attn, glu = matrix.settings()[-1]
        path = matrix.HERE / "board/matrix/1-zswap-3-40-dep-80-70-70-soft-wide.log"
        row = matrix.s.parse(path.read_text(), tasks, limit, refs, 1, port, draft, False)[2]
        out, status = session["stdout"], session["stderr"]
        self.assertIn("RAMにある3B", out)
        self.assertTrue(out.encode().endswith(row["output"] + b"\n"))
        for option in (f"port {port}", f"attention {attn}", f"swiglu {glu}",
                       "MODEL QW41 1929527360 1ef377ed pi-block-guide-avx2-pool4"):
            self.assertIn("NUC " + option, status)
        states = re.findall(r"NUC state (.+)", status)
        self.assertEqual(len(states), 2)
        self.assertEqual(states[0], states[1])
        self.assertIn("xcr0=0xe7", states[0])
        timing = re.findall(r"NUC timing inputs=(\d+) reused=0 predictions=(\d+) .*?decode_s=([0-9.]+)", status)
        self.assertEqual(len(timing), 1)
        inputs, predictions, seconds = timing[0]
        self.assertEqual((int(inputs), int(predictions)), (row["inputs"], row["n"]))
        count = row["n"] - 1 - int(row["eos"])
        self.assertIn(f"継続出力 {count}トークン、{count / float(seconds):.2f}トークン/秒", status)

    def test_order_and_invariants(self):
        order = matrix.settings()
        self.assertEqual([x[0] for x in order], list(matrix.PORTS))
        self.assertEqual(len(set(x[1:] for x in order)), 1)
        def make(seconds):
            return [dict(task=q, trial=t, inputs=14, reuse=0, n=6, eos=True,
                         first=.5, decode=seconds, total=seconds+.5, digest=str(q),
                         proposed=3, hits=2, w1=1, w2=1, w3=1, w4=0,
                         groups=20, key_visits=1234, glu_rows=10, restored=20, glu_restored=10)
                    for t in (1, 2) for q in (1, 2)]
        groups = dict(zip(order, map(make, (8, 4, 2, 1)), strict=True))
        rows = list(matrix.compare(groups))
        self.assertEqual([r["both"] for r in rows], [2, 2, 2, 8])
        self.assertEqual([r["saved_s"] for r in rows], [16, 8, 4, 28])
        groups[order[1]][2]["key_visits"] += 1
        with self.assertRaises(AssertionError):
            list(matrix.compare(groups))


if __name__ == "__main__":
    unittest.main()
