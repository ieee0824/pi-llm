"""Synthetic time differences and explicit key counts (no sockets)."""
import unittest
from savings import align, fit, positions, summarize, SINGLE


class Savings(unittest.TestCase):
    def test_centering_and_independent_gate(self):
        events=[]
        for trial in ("1","2"):
            for task, keys in [(1,100),(2,200)]:
                for start in range(5):
                    n=keys+start
                    delta=50+2*n+(1 if task==1 else -1)*200
                    for mode, elapsed in [("ref",2000),("x",2000-delta)]:
                        events.append(dict(port="zwordpf", draft=SINGLE, trial=trial, task=task,
                                           keys=n, start=start,end=start+1,width="1",hits="0",
                                           attention=mode, swiglu=mode, elapsed_ns=elapsed*1000))
        self.assertEqual(fit(events,"attention","x"),(50,2,20))
        self.assertEqual(fit(events,"swiglu","x"),(354,0,20))

    def test_reuse_and_failed_proposal_count(self):
        # With 4 input tokens and two reused, the prefill visits 3+4 keys.
        # Continuation evaluates prefix lengths 5,6 (miss) and 6 (retry).
        record=dict(inputs=4, reuse=2, proposed=1, hits=0, n=3,
                    groups=72*5, key_visits=(3+4+5+6+6)*72, decode=1.0)
        self.assertEqual(positions(record,"attention"), (3,17))
        self.assertEqual(positions(record,"swiglu"), (3,0))
        delta=summarize([(dict(record,decode=1.01), record)], 1000, 100, "attention")
        self.assertEqual((delta["estimated_saved_s"],delta["observed_saved_s"],delta["residual_s"]),
                         (0.0047,0.01,0.0053))
        with self.assertRaises(AssertionError):
            positions(dict(record, groups=4*72),"attention")

    def test_not_interchangeable(self):
        r=dict(trial=1,start=1)
        for other in ([r,r],[dict(r,start=5)],[]):
            with self.assertRaises(AssertionError):
                align([r],other,("trial","start"))


if __name__=="__main__":
    unittest.main()
