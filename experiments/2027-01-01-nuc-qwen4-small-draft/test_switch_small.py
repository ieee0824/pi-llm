"""Exercise the SPEC-to-DRAFT handoff without a device, keys, or model files."""
from contextlib import closing
from pathlib import Path
import sys
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
import switch_small
import vm_small
import test_switch_spec as spec
from channel import Channel
from test_switch import Wire, replies


def previous(vm):
    return spec.previous(vm)[:-2] + ["Q4 SPEC 0", "ERROR Q4 command", "BYE"]


PROBES = [
    ("Q4 DRAFT", "Q4 DRAFT 1 3"),
    ("Q4 DRAFT ASK 4 0 123", "ERROR Q4 incomplete"),
    ("Q4 SPEC", "Q4 SPEC 0"),
    ("Q4 SPEC LAST", "Q4 SPEC LAST 0 0 0 0"),
]
EXCHANGES = [
    ("Q4 DRAFT TEST", "Q4 DRAFT 4182 4"),
    ("Q4 OFFER 4182 11 12 13", "Q4 DRAFT TEST 3"),
    ("Q4 DRAFT TEST", "Q4 DRAFT 4182 4"),
    ("Q4 OFFER 4182", "Q4 DRAFT TEST 0"),
]


def upgraded(vm):
    lines = spec.upgraded(vm)
    return lines + [answer for _, answer in PROBES] + [lines[3]]


class SmallHandoff(unittest.TestCase):
    def test_idle_spec_only(self):
        for vm in (False, True):
            old, new = Wire(None, previous(vm)), Wire(None, upgraded(vm))
            with self.subTest(vm=vm), closing(Channel(old)) as q:
                state, wide = switch_small.leave_old(q, vm)
                self.assertEqual(old.sent[-7:], [
                    b"Q4 SESSION\n", b"Q4 SESSION LAST\n", b"Q4 QSA\n",
                    b"Q4 OPT\n", b"Q4 SPEC\n", b"Q4 DRAFT\n", b"QUIT\n",
                ])
                self.assertEqual(old.sent.count(b"QUIT\n"), 1)
                self.assertNotIn(b"Q4 SESSION CLEAR\n", old.sent)
            with self.subTest(vm=vm), closing(Channel(new)) as q:
                switch_small.verify_new(q, vm, state, wide)
                self.assertEqual(new.sent[-5:], [(cmd+"\n").encode() for cmd, _ in PROBES]
                                 + [b"VSTATE\n"])

    def test_leave_other_guests_untouched(self):
        for vm in (False, True):
            for expected, wrong in (
                ("Q4 SMP 2", "Q4 SMP 1"), ("Q4 SESSION 1 2", "ERROR Q4 command"),
                ("ERROR Q4 session", "Q4 SESSION LAST 8 0 0"),
                ("Q4 QSA 7", "Q4 QSA 6"), (previous(vm)[-4], "ERROR Q4 command"),
                (previous(vm)[-4], previous(not vm)[-4]),
                ("Q4 SPEC 0", "ERROR Q4 command"), ("Q4 SPEC 0", "Q4 SPEC 3"),
                ("ERROR Q4 command", "Q4 DRAFT 1 3"),
            ):
                lines = previous(vm)
                lines[lines.index(expected)] = wrong
                sock = Wire(None, lines)
                with self.subTest(vm=vm, wrong=wrong), closing(Channel(sock)) as q:
                    with self.assertRaises(ValueError):
                        switch_small.leave_old(q, vm)
                    self.assertNotIn(b"QUIT\n", sock.sent)
                    self.assertNotIn(b"Q4 SESSION CLEAR\n", sock.sent)
                    self.assertFalse(any(s.startswith((b"Q4 QSA ", b"Q4 OPT ", b"Q4 SPEC ", b"Q4 DRAFT "))
                                         for s in sock.sent))

    def test_require_resident_model_and_expected_cpu(self):
        for index, bad in ((4, replies(False, False)[4]), (3, replies(True, True)[3])):
            lines = previous(False)
            lines[index] = bad
            sock = Wire(None, lines)
            with self.subTest(index=index), closing(Channel(sock)) as q:
                with self.assertRaises(ValueError):
                    switch_small.leave_old(q, False)
                self.assertNotIn(b"QUIT\n", sock.sent)

    def test_new_guest_requires_exact_protocol_and_state(self):
        for index, wrong in ((-5, "Q4 DRAFT 1 2"), (-4, "ERROR Q4 command"),
                             (-3, "Q4 SPEC 1"), (-2, "Q4 SPEC LAST 1 0 1 0"),
                             (-1, replies(False, True)[3])):
            lines = upgraded(False)
            lines[index] = wrong
            with self.subTest(bad=wrong), closing(Channel(Wire(None, lines))) as q:
                with self.assertRaises(ValueError):
                    switch_small.verify_new(q, False, lines[3], 1)

    def test_candidate(self):
        with patch.object(switch_small.switch_spec, "candidate") as prior:
            image = b"Q4 DRAFT 1 3 Q4 invalid offer"
            switch_small.candidate(image)
            prior.assert_called_once_with(image)
            for incomplete in (b"Q4 DRAFT 1 3", b"Q4 invalid offer", b"Q4 DRAFT 1 2 Q4 invalid offer"):
                with self.assertRaises(ValueError):
                    switch_small.candidate(incomplete)


class SmallProbes(unittest.TestCase):
    def test_serial_checks_state_after_protocol(self):
        for cpu in (vm_small.TGL, "corei7_skylake_x"):
            calls = []
            state = replies(False, True)[3]

            def ask(cmd, expected=None):
                calls.append((cmd, expected))
                return state if cmd == "VSTATE" else expected

            with self.subTest(cpu=cpu), patch.object(vm_small.vm_spec, "serial_check") as prior:
                vm_small.serial_check(ask, cpu)
                prior.assert_called_once_with(ask, cpu)
                self.assertEqual(calls, [("VSTATE", None), *PROBES, *EXCHANGES, ("VSTATE", state)])

    def test_tcp_includes_spec_and_draft(self):
        guest = Wire(None, [])
        calls = []
        guest.ask = lambda cmd, expected: calls.append((cmd, expected))
        with patch.object(vm_small.vm_spec, "tcp_check") as prior:
            vm_small.tcp_check(guest)
            prior.assert_called_once_with(guest)
        self.assertEqual(calls, PROBES + EXCHANGES)


if __name__ == "__main__":
    unittest.main()
