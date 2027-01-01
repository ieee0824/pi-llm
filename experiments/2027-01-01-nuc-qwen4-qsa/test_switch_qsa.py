"""Scripted QSA handoffs and probe checks without a network, weights or keys."""
from contextlib import closing
from pathlib import Path
import sys
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
import switch_qsa
import vm_qsa
from test_switch import Wire, replies
from channel import Channel

FEATURES = ["Q4 LIMITS 32768 1024", "Q4 SMP 2",
            *("Q4 " + name + " 1" for name in
              "Q8 JOINT BLOCK4 EXPERT MIXER DECODE STREAM DENSE LINE STRIDE EMIT".split())]


def previous(vm):
    return replies(True, vm)[:-2] + FEATURES + [
        "Q4 SESSION 1 2", "ERROR Q4 session", "ERROR Q4 command", "BYE",
    ]


def upgraded(vm):
    intro = replies(False, vm)[:-2]
    state, status = intro[3], intro[-1]
    return intro + FEATURES + [
        "Q4 PREFIX 0 0 0 0", "Q4 PREFILL off 0 0", "Q4 SESSION 1 2",
        "Q4 SESSION TEST 66158592", state, "Q4 SESSION CLEARED", status,
        "ERROR Q4 session", "Q4 QSA 7", "ERROR Q4 no stats", state,
    ]


class QsaHandoff(unittest.TestCase):
    def test_from_session_only(self):
        for vm in (True, False):
            old, new = Wire(None, previous(vm)), Wire(None, upgraded(vm))
            with self.subTest(vm=vm), closing(Channel(old)) as q:
                state, wide = switch_qsa.leave_old(q, vm)
                self.assertEqual(old.sent[-4:], [b"Q4 SESSION\n", b"Q4 SESSION LAST\n",
                                                 b"Q4 QSA\n", b"QUIT\n"])
                self.assertEqual(old.sent.count(b"QUIT\n"), 1)
                self.assertNotIn(b"Q4 SESSION CLEAR\n", old.sent)
            with self.subTest(vm=vm), closing(Channel(new)) as q:
                switch_qsa.verify_new(q, vm, state, wide)
                self.assertEqual(new.sent[-4:], [b"Q4 SESSION LAST\n", b"Q4 QSA\n",
                                                 b"Q4 QSA LAST\n", b"VSTATE\n"])

    def test_refuse_to_quit(self):
        for vm in (True, False):
            for expected, other in (
                ("Q4 LIMITS 32768 1024", "Q4 LIMITS 4096 1024"),
                ("Q4 SMP 2", "Q4 SMP 1"), ("Q4 EMIT 1", "ERROR Q4 command"),
                ("Q4 SESSION 1 2", "ERROR Q4 command"),
                ("ERROR Q4 session", "Q4 SESSION LAST 8 0 0"),
                ("ERROR Q4 command", "Q4 QSA 7"),
            ):
                lines = previous(vm)
                lines[lines.index(expected)] = other
                sock = Wire(None, lines)
                with self.subTest(vm=vm, other=other), closing(Channel(sock)) as q:
                    with self.assertRaises(ValueError):
                        switch_qsa.leave_old(q, vm)
                    self.assertNotIn(b"QUIT\n", sock.sent)
                    self.assertNotIn(b"Q4 SESSION CLEAR\n", sock.sent)

    def test_no_quit_before_transfer_or_on_failed_cpu(self):
        for index, other in ((4, replies(False, False)[4]), (3, replies(True, True)[3])):
            lines = previous(False)
            lines[index] = other
            sock = Wire(None, lines)
            with self.subTest(index=index), closing(Channel(sock)) as q:
                with self.assertRaises(ValueError):
                    switch_qsa.leave_old(q, False)
                self.assertNotIn(b"QUIT\n", sock.sent)

    def test_check_new_default_and_state(self):
        for index, other in ((-4, "Q4 SESSION LAST 8"), (-3, "Q4 QSA 0"),
                             (-2, "Q4 QSA LAST 0"), (-1, replies(False, True)[3])):
            lines = upgraded(False)
            lines[index] = other
            with self.subTest(index=index), closing(Channel(Wire(None, lines))) as q:
                with self.assertRaises(ValueError):
                    switch_qsa.verify_new(q, False, lines[3], 1)

    def test_require_both_qsa_markers(self):
        with patch.object(switch_qsa.switch32, "candidate"):
            switch_qsa.candidate(b"Q4 QSA 7 QSA LAST")
            for incomplete in (b"Q4 QSA ", b"QSA LAST"):
                with self.assertRaises(ValueError):
                    switch_qsa.candidate(incomplete)


class QsaProbes(unittest.TestCase):
    def test_serial_checks_extend_existing_32k_probe_once(self):
        for cpu in (vm_qsa.TGL, "corei7_skylake_x"):
            probes = []

            def prior(ask, cpu):
                ask("Q4 CHECK", "Q4 CHECK 80 " + str(int(cpu == vm_qsa.TGL)))
                if cpu == vm_qsa.TGL:
                    for n in (8193, 32768):
                        ask(f"Q4 TEST fast 4 {n}")

            def answer(cmd, expected=None):
                if cmd == "VSTATE":
                    return replies(False, False)[3]
                if expected is not None:
                    return expected
                probes.append(cmd)
                return (cmd + " 42 ids=[0,1,2,3] jobs=1 work=[1,1,1,1] "
                        "entered=[2,2,2,2] restored=[2,2,2,2] ticks=[0,0,0,0,0,0,0] total=0")

            with self.subTest(cpu=cpu), patch.object(vm_qsa.session, "serial_check", prior):
                vm_qsa.serial_check(answer, cpu)
                targets = ("qsa", "qsa32", "2052", "4191", "8193", "32768")
                expected = targets if cpu == vm_qsa.TGL else ()
                self.assertEqual(probes, ["Q4 TEST fast 4 " + key for key in expected])

    def test_guard_balance_and_smp(self):
        cmd = "Q4 TEST fast 4 qsa"
        line = (cmd + " 42 ids=[0,1,2,3] jobs=1 work=[1,1,1,1] "
                "entered=[2,2,2,2] restored=[2,2,2,2] ticks=[0,0,0,0,0,0,0] total=0")
        vm_qsa.check_probe(cmd, line)
        for before, after in (("restored=[2", "restored=[1"), ("42", "0"),
                              ("jobs=1", "jobs=0"), ("work=[1", "work=[0"),
                              ("ids=[0", "ids=[1"), ("4 qsa", "4 8193")):
            with self.subTest(after=after), self.assertRaises(ValueError):
                vm_qsa.check_probe(cmd, line.replace(before, after))

    def test_setting_guards(self):
        calls = []
        vm_qsa.settings(lambda cmd, expected: calls.append((cmd, expected)))
        for mode in range(8):
            cmd = f"Q4 QSA {mode}"
            self.assertIn((cmd, cmd), calls)
            self.assertIn(("Q4 QSA", cmd), calls)
        for bad in ("8", "07", "-1", "0 1", " 0", "7 "):
            i = calls.index(("Q4 QSA " + bad, "ERROR Q4 qsa"))
            self.assertEqual(calls[i+1], ("Q4 QSA", "Q4 QSA 7"))


if __name__ == "__main__":
    unittest.main()
