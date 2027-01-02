"""Reject busy, damaged or unsupported guests before the old application exits."""
from contextlib import closing
from pathlib import Path
import sys
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
import switch_input as upgrade
import test_switch_small as prev
from channel import Channel
from test_switch import Wire


def before(vm):
    return prev.previous(vm)[:-2] + ["Q4 DRAFT 1 3", "ERROR Q4 command", "ERROR Q4 command", "BYE"]


def after(vm):
    lines = prev.upgraded(vm)
    status = next(s for s in lines if s.startswith("Q4 STATUS") and s.endswith(" 1 0"))
    probe = "ERROR Q4 config" if vm else "Q4 BATCH TEST 5760"
    return lines + ["Q4 BATCH 4 0", "ERROR Q4 no stats", "Q4 GUIDE 1 256 0", probe, lines[3], status]


class Switch(unittest.TestCase):
    def test_joint_dots_require_an_idle_indexed_guest_without_dot(self):
        for vm in (False, True):
            batch = "Q4 BATCH 4 0" if vm else "Q4 BATCH 16 127"
            guide = "Q4 GUIDE 1 256 " + ("0" if vm else "1")
            lines = before(vm)[:-3] + [batch, guide, upgrade.INDEX, "ERROR Q4 command", "BYE"]
            old = Wire(None, lines)
            with closing(Channel(old)) as q:
                state, wide = upgrade.leave_old(q, vm, dot=True)
                self.assertEqual(old.sent[-3:], [b"Q4 INDEX\n", b"Q4 DOT\n", b"QUIT\n"])
            for value, bad in [(upgrade.INDEX, "ERROR Q4 command"),
                               ("ERROR Q4 command", "Q4 DOT 0"),
                               ("ERROR Q4 session", "Q4 SESSION LAST 48 48 48 32 0 hit")]:
                wrong = lines.copy()
                wrong[len(lines)-1-lines[::-1].index(value)] = bad
                old = Wire(None, wrong)
                with closing(Channel(old)) as q:
                    with self.assertRaises(ValueError):
                        upgrade.leave_old(q, vm, dot=True)
                self.assertNotIn(b"QUIT\n", old.sent)
            for mode in ("Q4 DOT 0", "Q4 DOT 1", "ERROR Q4 command"):
                lines = after(vm)
                lines[-2:-2] = [upgrade.INDEX, mode, "ERROR Q4 no stats"]
                with closing(Channel(Wire(None, lines))) as q:
                    if mode == "Q4 DOT 0":
                        upgrade.verify_new(q, vm, state, wide, dot=True)
                    else:
                        with self.assertRaises(ValueError):
                            upgrade.verify_new(q, vm, state, wide, dot=True)

    def test_index_upgrade_requires_input2_and_an_idle_session(self):
        for vm in (False, True):
            batch = "Q4 BATCH 4 0" if vm else "Q4 BATCH 16 127"
            guide = "Q4 GUIDE 1 256 " + ("0" if vm else "1")
            lines = before(vm)[:-3] + [batch, guide, "ERROR Q4 command", "BYE"]
            old = Wire(None, lines)
            with closing(Channel(old)) as q:
                state, wide = upgrade.leave_old(q, vm, index=True)
                self.assertEqual(old.sent[-2:], [b"Q4 INDEX\n", b"QUIT\n"])
            for bad, replacement in [(batch, "Q4 BATCH 16 63"), (guide, "ERROR Q4 command"),
                                     ("ERROR Q4 session", "Q4 SESSION LAST 48 48 48 32 0 hit"),
                                     ("ERROR Q4 command", upgrade.INDEX)]:
                wrong = lines.copy()
                wrong[len(lines)-1-lines[::-1].index(bad)] = replacement
                old = Wire(None, wrong)
                with closing(Channel(old)) as q:
                    with self.assertRaises(ValueError):
                        upgrade.leave_old(q, vm, index=True)
                    self.assertNotIn(b"QUIT\n", old.sent)
            for version in [upgrade.INDEX, "ERROR Q4 command", "Q4 INDEX 1 2048"]:
                replies = after(vm)
                replies.insert(-2, version)
                with closing(Channel(Wire(None, replies))) as q:
                    if version == upgrade.INDEX:
                        upgrade.verify_new(q, vm, state, wide, index=True)
                    else:
                        with self.assertRaises(ValueError):
                            upgrade.verify_new(q, vm, state, wide, index=True)

    def test_success(self):
        for vm in [False, True]:
            old = Wire(None, before(vm))
            with closing(Channel(old)) as q:
                state, wide = upgrade.leave_old(q, vm)
                self.assertEqual(old.sent[-3:], [b"Q4 BATCH\n", b"Q4 GUIDE\n", b"QUIT\n"])
                self.assertNotIn(b"Q4 SESSION CLEAR\n", old.sent)
            with closing(Channel(Wire(None, after(vm)))) as q:
                upgrade.verify_new(q, vm, state, wide)

    def test_from_first_candidate_only_without_guide(self):
        for reply in ["ERROR Q4 command", "Q4 GUIDE 1 256 0"]:
            lines = before(False)
            lines[-3:-1] = ["Q4 BATCH 4 0", reply]
            old = Wire(None,lines)
            with closing(Channel(old)) as q:
                if reply.startswith("ERROR"):
                    upgrade.leave_old(q,False)
                    self.assertIn(b"QUIT\n", old.sent)
                else:
                    with self.assertRaises(ValueError):
                        upgrade.leave_old(q,False)
                    self.assertNotIn(b"QUIT\n", old.sent)

    def test_no_restart_if_wrong_or_busy(self):
        for vm in [False, True]:
            for old, unexpected in [
                ("ERROR Q4 session", "Q4 SESSION LAST 64 64 0"),
                ("Q4 SPEC 0", "Q4 SPEC 1"),
                ("Q4 DRAFT 1 3", "ERROR Q4 command"),
                ("ERROR Q4 command", "Q4 BATCH 8 1"),
                ("Q4 QSA 7", "Q4 QSA 1"),
            ]:
                lines = before(vm)
                lines[lines.index(old)] = unexpected
                s = Wire(None, lines)
                with self.subTest(value=unexpected), closing(Channel(s)) as q:
                    with self.assertRaises(ValueError):
                        upgrade.leave_old(q, vm)
                    self.assertNotIn(b"QUIT\n", s.sent)

    def test_require_restore_and_probe(self):
        for index in range(-6,0):
            lines = after(False)
            lines[index] = "Q4 BATCH TEST 4991"
            with closing(Channel(Wire(None,lines))) as q:
                with self.assertRaises(ValueError):
                    upgrade.verify_new(q, False, lines[3], 1)

    def test_manifest(self):
        with patch.object(upgrade.switch_small, "candidate") as prior:
            image = b"Q4 BATCH TEST Q4 input probe Q4 GUIDE 1 "
            upgrade.candidate(image)
            prior.assert_called_once_with(image)
            indexed = image + upgrade.INDEX.encode()
            upgrade.candidate(indexed, index=True)
            dots = indexed + b"Q4 DOT LAST "
            upgrade.candidate(dots, dot=True)
            with self.assertRaises(ValueError):
                upgrade.candidate(dots, index=True)
            with self.assertRaises(ValueError):
                upgrade.candidate(indexed, dot=True)
            with self.assertRaises(ValueError):
                upgrade.candidate(image, index=True)
            with self.assertRaises(ValueError):
                upgrade.candidate(indexed)
            for bad in [b"Q4 BATCH ", b"Q4 input probe", b"Q4 BATCH TEST Q4 input probe"]:
                with self.assertRaises(ValueError):
                    upgrade.candidate(bad)


if __name__ == "__main__":
    unittest.main()
