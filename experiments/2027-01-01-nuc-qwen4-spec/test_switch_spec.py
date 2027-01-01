"""Exercise the SPEC handoff without a device, keys, or model files."""
from contextlib import closing
from pathlib import Path
import sys
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
import switch_spec
import vm_spec
import test_switch_opt as opt
from channel import Channel
from test_switch import Wire, replies


def previous(vm):
    return opt.previous(vm)[:-2] + [
        "Q4 OPT 2 0" if vm else "Q4 OPT 2 770000", "ERROR Q4 command", "BYE",
    ]


def upgraded(vm):
    lines = opt.upgraded(vm)
    return lines + ["Q4 SPEC 0", "Q4 SPEC LAST 0 0 0 0", lines[3]]


class SpecHandoff(unittest.TestCase):
    def test_idle_opt_only(self):
        for vm in (False, True):
            old, new = Wire(None, previous(vm)), Wire(None, upgraded(vm))
            with self.subTest(vm=vm), closing(Channel(old)) as q:
                state, wide = switch_spec.leave_old(q, vm)
                self.assertEqual(old.sent[-6:], [
                    b"Q4 SESSION\n", b"Q4 SESSION LAST\n", b"Q4 QSA\n",
                    b"Q4 OPT\n", b"Q4 SPEC\n", b"QUIT\n",
                ])
                self.assertEqual(old.sent.count(b"QUIT\n"), 1)
                self.assertNotIn(b"Q4 SESSION CLEAR\n", old.sent)
            with self.subTest(vm=vm), closing(Channel(new)) as q:
                switch_spec.verify_new(q, vm, state, wide)
                self.assertEqual(new.sent[-3:], [b"Q4 SPEC\n", b"Q4 SPEC LAST\n", b"VSTATE\n"])

    def test_leave_other_guests_untouched(self):
        for vm in (False, True):
            for expected, wrong in (
                ("Q4 SMP 2", "Q4 SMP 1"), ("Q4 SESSION 1 2", "ERROR Q4 command"),
                ("ERROR Q4 session", "Q4 SESSION LAST 8 0 0"),
                ("Q4 QSA 7", "Q4 QSA 6"), (previous(vm)[-3], "ERROR Q4 command"),
                (previous(vm)[-3], previous(not vm)[-3]), ("ERROR Q4 command", "Q4 SPEC 0"),
            ):
                lines = previous(vm)
                lines[lines.index(expected)] = wrong
                sock = Wire(None, lines)
                with self.subTest(vm=vm, wrong=wrong), closing(Channel(sock)) as q:
                    with self.assertRaises(ValueError):
                        switch_spec.leave_old(q, vm)
                    self.assertNotIn(b"QUIT\n", sock.sent)
                    self.assertNotIn(b"Q4 SESSION CLEAR\n", sock.sent)
                    self.assertFalse(any(s.startswith((b"Q4 QSA ", b"Q4 OPT ", b"Q4 SPEC "))
                                         for s in sock.sent))

    def test_require_resident_model_and_expected_cpu(self):
        for index, bad in ((4, replies(False, False)[4]), (3, replies(True, True)[3])):
            lines = previous(False)
            lines[index] = bad
            sock = Wire(None, lines)
            with self.subTest(index=index), closing(Channel(sock)) as q:
                with self.assertRaises(ValueError):
                    switch_spec.leave_old(q, False)
                self.assertNotIn(b"QUIT\n", sock.sent)

    def test_new_guest_defaults_and_state(self):
        for index, bad in ((-6, "Q4 OPT 2 770000"), (-3, "Q4 SPEC 5"),
                           (-2, "Q4 SPEC LAST 1 0 1 0"), (-2, "ERROR Q4 no stats"),
                           (-1, replies(False, True)[3])):
            lines = upgraded(False)
            lines[index] = bad
            with self.subTest(bad=bad), closing(Channel(Wire(None, lines))) as q:
                with self.assertRaises(ValueError):
                    switch_spec.verify_new(q, False, lines[3], 1)

    def test_both_markers(self):
        with patch.object(switch_spec.switch_opt, "candidate"):
            switch_spec.candidate(b"Q4 SPEC 0 SPEC LAST")
            for incomplete in (b"Q4 SPEC ", b"SPEC LAST"):
                with self.assertRaises(ValueError):
                    switch_spec.candidate(incomplete)


class SpecProbes(unittest.TestCase):
    def test_all_modes_and_invalid_preservation(self):
        calls = []
        vm_spec.settings(lambda cmd, expected: calls.append((cmd, expected)))
        for mode in range(6):
            cmd = f"Q4 SPEC {mode}"
            i = calls.index((cmd, cmd))
            self.assertEqual(calls[i+1:i+3], [("Q4 SPEC", cmd), ("Q4 SPEC LAST", vm_spec.EMPTY)])
        for bad in ("", "6", "10", "05", "-1", "+1", "5 ", " 5", "1 2", "LAST 0", "last"):
            i = calls.index(("Q4 SPEC " + bad, "ERROR Q4 spec"))
            self.assertEqual(calls[i+1], ("Q4 SPEC", "Q4 SPEC 5"))
        self.assertIn(("Q4 ASK 4 0 123", "ERROR Q4 incomplete"), calls)
        self.assertEqual(calls[-3:], [
            ("Q4 SPEC", "Q4 SPEC 0"), ("Q4 OPT", "Q4 OPT 2 0"), ("Q4 QSA", "Q4 QSA 7"),
        ])

    def test_serial_covers_prior_probes_and_restores_state(self):
        for cpu in (vm_spec.TGL, "corei7_skylake_x"):
            calls = []
            state = replies(False, True)[3]

            def ask(cmd, expected=None):
                calls.append((cmd, expected))
                return state if cmd == "VSTATE" else expected

            with self.subTest(cpu=cpu), patch.object(vm_spec.vm_opt, "serial_check") as prior:
                vm_spec.serial_check(ask, cpu)
                prior.assert_called_once_with(ask, cpu)
                self.assertEqual(calls[0], ("VSTATE", None))
                self.assertIn(("Q4 SPEC 5", "Q4 SPEC 5"), calls)
                self.assertEqual(calls[-1], ("VSTATE", state))

    def test_tcp_covers_prior_probes_and_empty_stats(self):
        guest = Wire(None, [])
        calls = []
        guest.ask = lambda cmd, expected: calls.append((cmd, expected))
        with patch.object(vm_spec.vm_opt, "tcp_check") as prior:
            vm_spec.tcp_check(guest)
            prior.assert_called_once_with(guest)
        self.assertIn(("Q4 SPEC 5", "Q4 SPEC 5"), calls)
        self.assertEqual(calls[-2:], [
            ("Q4 SPEC", "Q4 SPEC 0"), ("Q4 SPEC LAST", "Q4 SPEC LAST 0 0 0 0"),
        ])


if __name__ == "__main__":
    unittest.main()
