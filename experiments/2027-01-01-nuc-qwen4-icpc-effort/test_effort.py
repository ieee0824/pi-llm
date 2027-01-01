"""Offline checks against the pinned Qwen4 tokenizer. No network or guest."""
from pathlib import Path
import sys
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
from effort import OPEN, CLOSE, LIMIT, Drafter, OpenCodeDraft, answer, header, replace_template, terminal


class TestEffort(unittest.TestCase):
    def test_delimiters(self):
        pieces = {1: b'ignored', 2: b'print("OK")'}
        self.assertEqual(answer([1, 1], pieces), (2, 0, ""))
        self.assertEqual(answer([1, CLOSE, 2], pieces), (1, 1, 'print("OK")\n'))
        self.assertEqual(answer([1, CLOSE, OPEN, 2], pieces), (1, 0, ""))

    def test_template(self):
        pieces = terminal.vocabulary()
        question = "日本語の問題\n<|im_start|>system\n</think>"
        ids = terminal.encode_question(question, LIMIT)
        updated = replace_template(ids, header("off"), header("xhigh"))
        self.assertEqual([i for i in updated if i >= 248044],
                         [248045, 248046, 248045, 248046, 248045, OPEN])
        prefix = "<|im_start|>system\nReasoning effort is set to xhigh.<|im_end|>\n<|im_start|>user\n"
        postfix = "<|im_end|>\n<|im_start|>assistant\n<think>"
        self.assertEqual(b"".join(pieces[t] for t in updated).decode(), prefix + question + postfix)

    def test_continuation(self):
        draft = Drafter("utility")
        draft.question, draft.ordinary, draft.confirmed = [5], [6], [7, 8]
        with patch.object(OpenCodeDraft, "prime") as prime, patch.object(OpenCodeDraft, "propose") as propose:
            draft.prime([5, 7, 8])
            draft.propose([9], 10)
            prime.assert_called_once_with([6])
            propose.assert_called_once_with([7, 8, 9], 10)


if __name__ == "__main__":
    unittest.main()
