import sys
from pathlib import Path
import unittest
sys.path.insert(0,str(Path(__file__).resolve().parent))
import suffix


class History(unittest.TestCase):
    def test_longest_frequency_and_recency(self):
        self.assertEqual(suffix.propose([1,3,4,2,3,6,1,3], 1, 1), 4)
        self.assertEqual(suffix.propose([1,2,1,3,1], 1, 1), 3)
        self.assertEqual(suffix.propose([7,1,4,7,1,2,7], 1, 2), 1)
        self.assertIsNone(suffix.propose([4,1], 1, 1))
        self.assertIsNone(suffix.propose([1,2,1], 1, 2))

    def test_wrong_guess_is_never_part_of_history(self):
        history = []
        def guess(known, *args):
            history.append(tuple(known))
            return 12
        r = dict(input=[100], tokens=[[11], [8], [12], [6], [7]], eog=False, limit=5)
        s = suffix.simulate(r, ("all",1,1), guess)
        self.assertEqual(history, [(100,11),(100,11,8)])
        self.assertEqual((s["calls"],s["guesses"],s["extra"]),(3,2,1))
        self.assertEqual(suffix.ratio(s,1.5),1)

    def test_stop_does_not_save_a_position(self):
        r = dict(input=[4], tokens=[[11],[4]], eog=True, limit=3)
        v = suffix.simulate(r, ("all",1,1), lambda *_:4)
        self.assertEqual(v["matches"],1)
        self.assertEqual(v["extra"],0)
        self.assertEqual(v["displayed"],0)
        self.assertEqual(suffix.ratio(v,1.5),2/3)


if __name__ == "__main__":
    unittest.main()
