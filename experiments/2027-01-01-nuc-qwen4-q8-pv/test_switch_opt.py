"""Check the OPT handoff and VM protocol offline using scripted guests."""
from contextlib import closing
from pathlib import Path
import sys
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
import switch_opt
import vm_opt
import test_switch_qsa as qsa
from channel import Channel
from test_switch import Wire, replies


def previous(vm):
    return qsa.previous(vm)[:-2] + ["Q4 QSA 7", "ERROR Q4 command", "BYE"]


def upgraded(vm):
    lines = qsa.upgraded(vm)
    return lines + ["Q4 OPT 2 0", "ERROR Q4 no stats", lines[3]]


class OptHandoff(unittest.TestCase):
    def test_idle_qsa_only(self):
        for vm in (False, True):
            old, new = Wire(None, previous(vm)), Wire(None, upgraded(vm))
            with self.subTest(vm=vm), closing(Channel(old)) as q:
                state, wide = switch_opt.leave_old(q, vm)
                self.assertEqual(old.sent[-5:], [b"Q4 SESSION\n", b"Q4 SESSION LAST\n",
                                                 b"Q4 QSA\n", b"Q4 OPT\n", b"QUIT\n"])
                self.assertEqual(old.sent.count(b"QUIT\n"), 1)
                self.assertNotIn(b"Q4 SESSION CLEAR\n", old.sent)
            with self.subTest(vm=vm), closing(Channel(new)) as q:
                switch_opt.verify_new(q, vm, state, wide)
                self.assertEqual(new.sent[-3:], [b"Q4 OPT\n", b"Q4 OPT LAST\n", b"VSTATE\n"])

    def test_leave_other_guests_untouched(self):
        for vm in (False, True):
            for expected, wrong in (
                ("Q4 SMP 2", "Q4 SMP 1"), ("Q4 SESSION 1 2", "ERROR Q4 command"),
                ("ERROR Q4 session", "Q4 SESSION LAST 8 0 0"),
                ("Q4 QSA 7", "ERROR Q4 command"), ("Q4 QSA 7", "Q4 QSA 6"),
                ("ERROR Q4 command", "Q4 OPT 2 0"),
            ):
                lines = previous(vm)
                lines[lines.index(expected)] = wrong
                sock = Wire(None, lines)
                with self.subTest(vm=vm, wrong=wrong), closing(Channel(sock)) as q:
                    with self.assertRaises(ValueError):
                        switch_opt.leave_old(q, vm)
                    self.assertNotIn(b"QUIT\n", sock.sent)
                    self.assertNotIn(b"Q4 SESSION CLEAR\n", sock.sent)
                    self.assertFalse(any(s.startswith(b"Q4 QSA ") for s in sock.sent))

    def test_require_resident_model_and_expected_cpu(self):
        for index, bad in ((4, replies(False, False)[4]), (3, replies(True, True)[3])):
            lines = previous(False)
            lines[index] = bad
            sock = Wire(None, lines)
            with self.subTest(index=index), closing(Channel(sock)) as q:
                with self.assertRaises(ValueError):
                    switch_opt.leave_old(q, False)
                self.assertNotIn(b"QUIT\n", sock.sent)

    def test_new_guest_defaults_and_state(self):
        for index, bad in ((-6, "Q4 QSA 0"), (-3, "Q4 OPT 0 0"), (-3, "Q4 OPT 2 1"),
                           (-2, "Q4 OPT LAST 1"), (-1, replies(False, True)[3])):
            lines = upgraded(False)
            lines[index] = bad
            with self.subTest(bad=bad), closing(Channel(Wire(None, lines))) as q:
                with self.assertRaises(ValueError):
                    switch_opt.verify_new(q, False, lines[3], 1)

    def test_both_markers(self):
        with patch.object(switch_opt.switch_qsa, "candidate"):
            switch_opt.candidate(b"Q4 OPT 2 0 OPT LAST")
            for incomplete in (b"Q4 OPT ", b"OPT LAST"):
                with self.assertRaises(ValueError):
                    switch_opt.candidate(incomplete)


LINE_STATS = (" 960 ids=[0,1,2,3] jobs=5 work=[30,30,30,30] "
              "entered=[10,5,5,5] restored=[10,5,5,5] ticks=[0,0,0,0,0,0,0] total=0 "
              "shape=[1,2,3,4,5] prep=42")


class OptProbes(unittest.TestCase):
    def test_all_settings_and_invalid_preservation(self):
        calls = []
        vm_opt.settings(lambda cmd, expected: calls.append((cmd, expected)))
        for pv in range(3):
            for q8 in range(8):
                cmd = f"Q4 OPT {pv} {q8}"
                i = calls.index((cmd, cmd))
                self.assertEqual(calls[i+1], ("Q4 OPT", cmd))
        self.assertIn(("Q4 OPT 2 333333", "Q4 OPT 2 3"), calls)
        self.assertIn(("Q4 OPT 0 000001", "Q4 OPT 0 000001"), calls)
        for bad in ("3 0", "0 8", "1 07", "1  2", "1 12345", "1 1234567", "1 123458"):
            i = calls.index(("Q4 OPT " + bad, "ERROR Q4 opt"))
            self.assertEqual(calls[i+1], ("Q4 OPT", "Q4 OPT 2 751234"))
        self.assertEqual(calls[-3], ("Q4 OPT", "Q4 OPT 2 0"))

    def test_require_all_five_shapes_and_cpu_restoration(self):
        line = vm_opt.LINE + LINE_STATS
        vm_opt.check_line(line)
        for old, bad in (("960", "320"), ("restored=[10", "restored=[5"),
                         ("work=[30", "work=[0"), ("3,4,5]", "3,4]"), ("4,5]", "4,0]")):
            with self.subTest(bad=bad), self.assertRaises(ValueError):
                vm_opt.check_line(line.replace(old, bad))

    def test_serial_coverage_and_restored_default(self):
        # Run the actual QSA wrapper over a stub of the slower legacy suite.
        def legacy(ask, cpu):
            ask("Q4 CHECK", f"Q4 CHECK 80 {int(cpu == vm_opt.TGL)}")
            if cpu == vm_opt.TGL:
                for length in (8193, 32768):
                    ask(f"Q4 TEST fast 4 {length}")

        for cpu in (vm_opt.TGL, "corei7_skylake_x"):
            probes = []
            selected = vm_opt.DEFAULT

            def ask(cmd, expected=None):
                nonlocal selected
                if cmd == "VSTATE":
                    return replies(False, False)[3]
                if cmd == "Q4 OPT":
                    self.assertEqual(expected, selected)
                if cmd.startswith("Q4 OPT ") and expected.startswith("Q4 OPT "):
                    selected = expected
                if expected is not None:
                    return expected
                probes.append((cmd, selected))
                return cmd + LINE_STATS

            with self.subTest(cpu=cpu), patch.object(vm_opt.session, "serial_check", legacy):
                vm_opt.serial_check(ask, cpu)
                self.assertEqual(selected, vm_opt.DEFAULT)
                want = [(vm_opt.PV, "Q4 OPT 1 0")]
                want += [(vm_opt.LINE, f"Q4 OPT 2 {q8}") for q8 in range(1, 8)]
                want += [("Q4 TEST fast 4 " + s, vm_opt.DEFAULT) for s in
                         ("qsa", "qsa32", "2052", "4191", "8193", "32768")]
                self.assertEqual(probes, want if cpu == vm_opt.TGL else [])


if __name__ == "__main__":
    unittest.main()
