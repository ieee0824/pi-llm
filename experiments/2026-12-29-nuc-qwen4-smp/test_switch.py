"""Offline handoff tests with scripted peers. No network, paired keys or weights."""
from contextlib import redirect_stdout
import hashlib
import io
from pathlib import Path
import sys
import unittest
from unittest.mock import Mock, patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
import switch
from switch import channel, serve


class Wire:
    def __init__(self, local, lines):
        self.local = local
        self.lines = lines
        self.sent = []
        self.closed = False

    def __enter__(self):
        return self

    def __exit__(self, *_):
        self.closed = True

    def getsockname(self):
        return self.local

    def settimeout(self, seconds):
        assert seconds > 0

    def makefile(self, mode):
        assert mode == "rb"
        return io.BytesIO("".join(s + "\n" for s in self.lines).encode())

    def sendall(self, data):
        self.sent.append(data)


def replies(old, vm):
    n = channel.COUNT if old and not vm else 0
    size = channel.TOTAL if n else 0
    wide = int(not vm)
    state = channel.STATE if not vm else "VSTATE 1 0 1 0 1 543 4 832"
    prefix = f"Q4 STATUS 1 {wide} {n} {channel.COUNT} {size} {channel.TOTAL}"
    ok = prefix + " 1 0"
    lines = ["READY pillm-nuc/1", "PONG", "RAM 1", state,
             ok if n else prefix + " 0 0"]
    if old:
        if not vm:
            lines.append(ok)
        lines.append(f"Q4 MEMORY {n} {(size+4095)//4096*4096} {int(bool(n))} 8192 4096")
    lines.extend([f"Q4 CHECK 80 {wide}", state, ok])
    return lines + (["ERROR Q4 command", "BYE"] if old else ["Q4 SMP 2", "DETACHED"])


class SwitchTests(unittest.TestCase):
    def fixture(self, vm=False, blob=b"test candidate"):
        self.vm = vm
        self.key = serve.Ed25519PrivateKey.generate()
        self.blob = blob
        self.log = io.StringIO()
        self.boot, self.app = Mock(), Mock()
        self.boot.getsockname.return_value = ("127.0.0.1", 8001) if vm else serve.HOST
        self.app.getsockname.return_value = ("127.0.0.1", 8002) if vm else channel.ADDRESS
        self.addr = ("127.0.0.1" if vm else channel.PEER, 54321)
        self.old = Wire(self.app.getsockname(), replies(True, vm))
        self.new = Wire(self.app.getsockname(), replies(False, vm))
        self.app.accept.side_effect = [(self.old, self.addr), (self.new, self.addr)]
        public = self.key.public_key().public_bytes_raw().hex()
        sha = hashlib.sha256(self.blob).hexdigest()
        self.launchers = [
            Wire(self.boot.getsockname(), [
                f"READY pillm-lanboot/1 {nonce*32} {public}",
                f"SEND efi {len(self.blob)}", f"VERIFIED {sha}",
            ]) for nonce in ("01", "02")
        ]
        self.boot.accept.side_effect = [(conn, self.addr) for conn in self.launchers]

    def handoff(self, *events, from_smp1=False, from_smp2=False, from_prefix=False, from_batch=False, from_q8=False, from_joint=False, from_block=False, from_expert=False, from_mixer=False, from_decode=False, from_line=False, from_long=False):
        schedule = [([s] if not isinstance(s, list) else s, [], []) for s in events]
        with patch.object(switch.select, "select", side_effect=schedule), \
                redirect_stdout(io.StringIO()):
            switch.switch(self.boot, self.app, self.key, self.blob, self.log, vm=self.vm,
                          from_smp1=from_smp1, from_smp2=from_smp2, from_prefix=from_prefix,
                          from_batch=from_batch, from_q8=from_q8, from_joint=from_joint, from_block=from_block, from_expert=from_expert, from_mixer=from_mixer, from_decode=from_decode, from_line=from_line, from_long=from_long)

    def test_board_and_vm_handoff_use_one_quit_and_no_weights(self):
        for vm in (False, True):
            with self.subTest(vm=vm):
                self.fixture(vm)
                self.handoff(self.app, self.boot, self.app)
                self.assertEqual(self.old.sent[-2:], [b"Q4 SMP\n", b"QUIT\n"])
                self.assertEqual(self.new.sent[-2:], [b"Q4 SMP\n", b"DETACH\n"])
                wire = self.old.sent + self.new.sent
                self.assertEqual(wire.count(b"QUIT\n"), 1)
                self.assertFalse(any(s.startswith((b"Q4 PUT", b"RESTART", b"LOAD")) for s in wire))
                self.assertTrue(self.old.closed and self.new.closed)
                self.assertEqual(self.launchers[0].sent[-1], self.blob)
                self.assertEqual(self.boot.accept.call_count, 1)
                self.assertIn("Q4_SWITCH_OK", self.log.getvalue())

    def test_explicit_smp_upgrade_rejects_same_or_wrong_revision(self):
        for old in ("ERROR Q4 command", "Q4 SMP 2", "Q4 SMP 1"):
            self.fixture()
            self.old.lines[-2] = old
            if old == "Q4 SMP 1":
                self.handoff(self.app, self.boot, self.app, from_smp1=True)
                self.assertEqual(self.old.sent.count(b"QUIT\n"), 1)
            else:
                with self.assertRaises(ValueError):
                    self.handoff(self.app, from_smp1=True)
                self.assertNotIn(b"QUIT\n", self.old.sent)

    def test_smp2_predecessor_and_prefix_capability(self):
        for before in ("Q4 PREFIX 0 0 0 0", "ERROR Q4 command", "Q4 PREFIX 1 1 16 66813952"):
            self.fixture(blob=b"Q4 PREFIX candidate")
            self.old.lines[-2:-1] = ["Q4 SMP 2", before]
            self.new.lines.insert(-1,"Q4 PREFIX 0 0 0 0")
            if before == "ERROR Q4 command":
                self.handoff(self.app, self.boot, self.app, from_smp2=True)
                self.assertEqual(self.old.sent.count(b"QUIT\n"), 1)
                self.assertEqual(self.new.sent[-2:], [b"Q4 PREFIX\n", b"DETACH\n"])
            else:
                with self.assertRaises(ValueError):
                    self.handoff(self.app, from_smp2=True)
                self.assertNotIn(b"QUIT\n", self.old.sent)
        self.fixture()
        with self.assertRaises(ValueError):
            self.handoff(self.app, from_smp2=True)
        self.assertEqual(self.old.sent, [])

    def test_fixed_header_image_is_checked_before_enabling_prefill(self):
        for state in ("Q4 PREFIX 0 0 0 0", "Q4 PREFIX 1 1 16 66813952",
                      "Q4 PREFIX 1 0 16 0", "ERROR Q4 command"):
            for method in ("Q4 PREFILL off 0 0", "ERROR Q4 command"):
                self.fixture(blob=b"Q4 PREFIX v1 Q4 PREFILL v1")
                self.old.lines[-2:-1]=["Q4 SMP 2",state,method]
                self.new.lines[-1:-1]=["Q4 PREFIX 0 0 0 0","Q4 PREFILL off 0 0"]
                if method=="ERROR Q4 command" and state in (
                        "Q4 PREFIX 0 0 0 0","Q4 PREFIX 1 1 16 66813952"):
                    self.handoff(self.app, self.boot, self.app, from_prefix=True)
                    self.assertEqual(self.old.sent.count(b"QUIT\n"), 1)
                    self.assertEqual(self.new.sent[-2:], [b"Q4 PREFILL\n",b"DETACH\n"])
                else:
                    with self.assertRaises(ValueError):
                        self.handoff(self.app, from_prefix=True)
                    self.assertNotIn(b"QUIT\n",self.old.sent)
        self.fixture(blob=b"Q4 PREFIX candidate")
        with self.assertRaises(ValueError):
            self.handoff(self.app,from_prefix=True)
        self.assertEqual(self.old.sent,[])

    def test_prompt_group_upgrade_requires_both_revisions_before_quit(self):
        blob = b"Q4 PREFIX v1 Q4 PREFILL v1 Q4 Q8 1 Q4 PHASE "
        for mode in ("Q4 PREFILL pair4 1 3", "Q4 PREFILL off 0 0", "Q4 PREFILL bad 0 0"):
            for version in ("ERROR Q4 command", "Q4 Q8 1"):
                self.fixture(blob=blob)
                self.old.lines[-2:-1] = ["Q4 SMP 2", "Q4 PREFIX 1 1 16 66813952", mode, version]
                self.new.lines[-1:-1] = ["Q4 PREFIX 0 0 0 0", "Q4 PREFILL off 0 0", "Q4 Q8 1",
                                         "ERROR Q4 no stats"]
                if version == "ERROR Q4 command" and "bad" not in mode:
                    self.handoff(self.app, self.boot, self.app, from_batch=True)
                    self.assertEqual(self.old.sent.count(b"QUIT\n"), 1)
                else:
                    with self.assertRaises(ValueError):
                        self.handoff(self.app, from_batch=True)
                    self.assertNotIn(b"QUIT\n", self.old.sent)
        self.fixture(blob=blob[:-1])
        with self.assertRaises(ValueError):
            self.handoff(self.app, from_batch=True)
        self.assertEqual(self.old.sent, [])

    def test_q8_revision_precedes_joint_only(self):
        blob = b"Q4 PREFIX v1 Q4 PREFILL v1 Q4 Q8 1 Q4 PHASE Q4 JOINT 1 Q4 JOINT LAST "
        for expected in (True, False):
            self.fixture(blob=blob)
            self.old.lines[-2:-1] = ["Q4 SMP 2", "Q4 PREFIX 0 0 0 0", "Q4 PREFILL proj4 0 0",
                                     "Q4 Q8 1", "ERROR Q4 command" if expected else "Q4 JOINT 1"]
            self.new.lines[-1:-1] = ["Q4 PREFIX 0 0 0 0", "Q4 PREFILL off 0 0", "Q4 Q8 1",
                                     "ERROR Q4 no stats", "Q4 JOINT 1", "ERROR Q4 no stats"]
            if expected:
                self.handoff(self.app, self.boot, self.app, from_q8=True)
                self.assertEqual(self.old.sent.count(b"QUIT\n"), 1)
            else:
                with self.assertRaises(ValueError):
                    self.handoff(self.app, from_q8=True)
                self.assertNotIn(b"QUIT\n", self.old.sent)
        self.fixture(blob=blob[:-1])
        with self.assertRaises(ValueError):
            self.handoff(self.app, from_q8=True)
        self.assertEqual(self.old.sent, [])

    def test_only_a_joint_predecessor_with_a_verified_block_candidate_quits(self):
        blob = b"Q4 PREFIX v1 Q4 PREFILL v1 Q4 Q8 1 Q4 PHASE Q4 JOINT 1 Q4 JOINT LAST Q4 BLOCK4 1"
        for answer in ("ERROR Q4 command", "Q4 BLOCK4 1", "bad"):
            self.fixture(blob=blob)
            self.old.lines[-2:-1] = ["Q4 SMP 2", "Q4 PREFIX 0 0 0 0", "Q4 PREFILL proj4 0 0",
                                     "Q4 Q8 1", "Q4 JOINT 1", answer]
            self.new.lines[-1:-1] = ["Q4 PREFIX 0 0 0 0", "Q4 PREFILL off 0 0", "Q4 Q8 1",
                                     "ERROR Q4 no stats", "Q4 JOINT 1", "ERROR Q4 no stats",
                                     "Q4 BLOCK4 1"]
            if answer == "ERROR Q4 command":
                self.handoff(self.app, self.boot, self.app, from_joint=True)
                self.assertEqual(self.old.sent.count(b"QUIT\n"), 1)
            else:
                with self.assertRaises(ValueError):
                    self.handoff(self.app, from_joint=True)
                self.assertNotIn(b"QUIT\n", self.old.sent)
        self.fixture(blob=blob[:-1])
        with self.assertRaises(ValueError):
            self.handoff(self.app, from_joint=True)
        self.assertEqual(self.old.sent, [])

    def test_only_a_block_predecessor_with_a_verified_expert_candidate_quits(self):
        blob = b"Q4 PREFIX v1 Q4 PREFILL v1 Q4 Q8 1 Q4 PHASE Q4 JOINT 1 Q4 JOINT LAST Q4 BLOCK4 1 Q4 EXPERT 1 Q4 EXPERT LAST "
        for answer in ("ERROR Q4 command", "Q4 EXPERT 1", "bad"):
            self.fixture(blob=blob)
            self.old.lines[-2:-1] = ["Q4 SMP 2", "Q4 PREFIX 0 0 0 0", "Q4 PREFILL both4 1 5",
                                     "Q4 Q8 1", "Q4 JOINT 1", "Q4 BLOCK4 1", answer]
            self.new.lines[-1:-1] = ["Q4 PREFIX 0 0 0 0", "Q4 PREFILL off 0 0", "Q4 Q8 1",
                                     "ERROR Q4 no stats", "Q4 JOINT 1", "ERROR Q4 no stats",
                                     "Q4 BLOCK4 1", "Q4 EXPERT 1", "ERROR Q4 no stats"]
            if answer == "ERROR Q4 command":
                self.handoff(self.app, self.boot, self.app, from_block=True)
                self.assertEqual(self.old.sent.count(b"QUIT\n"), 1)
            else:
                with self.assertRaises(ValueError):
                    self.handoff(self.app, from_block=True)
                self.assertNotIn(b"QUIT\n", self.old.sent)
        self.fixture(blob=blob[:-1])
        with self.assertRaises(ValueError):
            self.handoff(self.app, from_block=True)
        self.assertEqual(self.old.sent, [])

    def test_only_a_expert_predecessor_with_a_verified_mixer_candidate_quits(self):
        blob = b"Q4 PREFIX v1 Q4 PREFILL v1 Q4 Q8 1 Q4 PHASE Q4 JOINT 1 Q4 JOINT LAST Q4 BLOCK4 1 Q4 EXPERT 1 Q4 EXPERT LAST Q4 MIXER 1 Q4 MIXER LAST "
        for answer in ("ERROR Q4 command", "Q4 MIXER 1", "bad"):
            self.fixture(blob=blob)
            self.old.lines[-2:-1] = ["Q4 SMP 2", "Q4 PREFIX 0 0 0 0", "Q4 PREFILL both4 1 5",
                                     "Q4 Q8 1", "Q4 JOINT 1", "Q4 BLOCK4 1", "Q4 EXPERT 1", answer]
            self.new.lines[-1:-1] = ["Q4 PREFIX 0 0 0 0", "Q4 PREFILL off 0 0", "Q4 Q8 1",
                                     "ERROR Q4 no stats", "Q4 JOINT 1", "ERROR Q4 no stats",
                                     "Q4 BLOCK4 1", "Q4 EXPERT 1", "ERROR Q4 no stats",
                                     "Q4 MIXER 1", "ERROR Q4 no stats"]
            if answer == "ERROR Q4 command":
                self.handoff(self.app, self.boot, self.app, from_expert=True)
                self.assertEqual(self.old.sent.count(b"QUIT\n"), 1)
            else:
                with self.assertRaises(ValueError):
                    self.handoff(self.app, from_expert=True)
                self.assertNotIn(b"QUIT\n", self.old.sent)
        self.fixture(blob=blob[:-1])
        with self.assertRaises(ValueError):
            self.handoff(self.app, from_expert=True)
        self.assertEqual(self.old.sent, [])

    def test_only_a_mixer_predecessor_with_a_checked_decode_candidate_quits(self):
        blob = (b"Q4 PREFIX v1 Q4 PREFILL v1 Q4 Q8 1 Q4 PHASE Q4 JOINT 1 Q4 JOINT LAST "
                b"Q4 BLOCK4 1 Q4 EXPERT 1 Q4 EXPERT LAST Q4 MIXER 1 Q4 MIXER LAST "
                b"Q4 DECODE 1 Q4 DECODE LAST ")
        for answer in ("ERROR Q4 command", "Q4 DECODE 1", "bad"):
            self.fixture(blob=blob)
            self.old.lines[-2:-1] = ["Q4 SMP 2", "Q4 PREFIX 1 1 16 66813952", "Q4 PREFILL mix4 1 5",
                                     "Q4 Q8 1", "Q4 JOINT 1", "Q4 BLOCK4 1", "Q4 EXPERT 1",
                                     "Q4 MIXER 1", answer]
            self.new.lines[-1:-1] = ["Q4 PREFIX 0 0 0 0", "Q4 PREFILL off 0 0", "Q4 Q8 1",
                                     "ERROR Q4 no stats", "Q4 JOINT 1", "ERROR Q4 no stats",
                                     "Q4 BLOCK4 1", "Q4 EXPERT 1", "ERROR Q4 no stats",
                                     "Q4 MIXER 1", "ERROR Q4 no stats",
                                     "Q4 DECODE 1", "ERROR Q4 no stats"]
            if answer == "ERROR Q4 command":
                self.handoff(self.app, self.boot, self.app, from_mixer=True)
                self.assertEqual(self.old.sent.count(b"QUIT\n"), 1)
            else:
                with self.assertRaises(ValueError):
                    self.handoff(self.app, from_mixer=True)
                self.assertNotIn(b"QUIT\n", self.old.sent)
        self.fixture(blob=blob[:-1])
        with self.assertRaises(ValueError):
            self.handoff(self.app, from_mixer=True)
        self.assertEqual(self.old.sent, [])

    def test_only_a_decode_predecessor_with_a_checked_stream_candidate_quits(self):
        blob = (b"Q4 PREFIX v1 Q4 PREFILL v1 Q4 Q8 1 Q4 PHASE Q4 JOINT 1 Q4 JOINT LAST "
                b"Q4 BLOCK4 1 Q4 EXPERT 1 Q4 EXPERT LAST Q4 MIXER 1 Q4 MIXER LAST "
                b"Q4 DECODE 1 Q4 DECODE LAST Q4 STREAM 1 Q4 STREAM INFO ")
        for answer in ("ERROR Q4 command", "Q4 STREAM 1", "bad"):
            self.fixture(blob=blob)
            self.old.lines[-2:-1] = ["Q4 SMP 2", "Q4 PREFIX 1 1 16 66813952", "Q4 PREFILL mix4 1 5",
                                     "Q4 Q8 1", "Q4 JOINT 1", "Q4 BLOCK4 1", "Q4 EXPERT 1",
                                     "Q4 MIXER 1", "Q4 DECODE 1", answer]
            self.new.lines[-1:-1] = ["Q4 PREFIX 0 0 0 0", "Q4 PREFILL off 0 0", "Q4 Q8 1",
                                     "ERROR Q4 no stats", "Q4 JOINT 1", "ERROR Q4 no stats",
                                     "Q4 BLOCK4 1", "Q4 EXPERT 1", "ERROR Q4 no stats",
                                     "Q4 MIXER 1", "ERROR Q4 no stats",
                                     "Q4 DECODE 1", "ERROR Q4 no stats",
                                     "Q4 STREAM 1", "Q4 STREAM INFO 0 0"]
            if answer == "ERROR Q4 command":
                self.handoff(self.app, self.boot, self.app, from_decode=True)
                self.assertEqual(self.old.sent.count(b"QUIT\n"), 1)
            else:
                with self.assertRaises(ValueError):
                    self.handoff(self.app, from_decode=True)
                self.assertNotIn(b"QUIT\n", self.old.sent)
        self.fixture(blob=blob[:-1])
        with self.assertRaises(ValueError):
            self.handoff(self.app, from_decode=True)
        self.assertEqual(self.old.sent, [])

    def test_from_line_checks_both_sides_before_quit(self):
        base = (b"Q4 PREFIX v1 Q4 PREFILL v1 Q4 Q8 1 Q4 PHASE Q4 JOINT 1 Q4 JOINT LAST "
                b"Q4 BLOCK4 1 Q4 EXPERT 1 Q4 EXPERT LAST Q4 MIXER 1 Q4 MIXER LAST "
                b"Q4 DECODE 1 Q4 DECODE LAST Q4 STREAM 1 Q4 STREAM INFO ")
        blob = base + b"Q4 DENSE 1 Q4 LINE 1 Q4 STRIDE 1"
        flags = ["Q4 STREAM 1", "Q4 DENSE 1", "Q4 LINE 1", "ERROR Q4 command"]
        for index in range(5):
            got = flags.copy()
            if index < 4:
                got[index] = "ERROR Q4 command" if index < 3 else "Q4 STRIDE 1"
            self.fixture(blob=blob)
            self.old.lines[-2:-1] = ["Q4 SMP 2", "Q4 PREFIX 1 1 16 66813952", "Q4 PREFILL mix4 1 5",
                                     "Q4 Q8 1", "Q4 JOINT 1", "Q4 BLOCK4 1", "Q4 EXPERT 1",
                                     "Q4 MIXER 1", "Q4 DECODE 1", *got]
            if index < 4:
                with self.assertRaises(ValueError):
                    self.handoff(self.app, from_line=True)
                self.assertNotIn(b"QUIT\n", self.old.sent)
                continue
            self.new.lines[-1:-1] = ["Q4 PREFIX 0 0 0 0", "Q4 PREFILL off 0 0", "Q4 Q8 1",
                                     "ERROR Q4 no stats", "Q4 JOINT 1", "ERROR Q4 no stats",
                                     "Q4 BLOCK4 1", "Q4 EXPERT 1", "ERROR Q4 no stats",
                                     "Q4 MIXER 1", "ERROR Q4 no stats",
                                     "Q4 DECODE 1", "ERROR Q4 no stats",
                                     "Q4 STREAM 1", "Q4 STREAM INFO 0 0", "Q4 DENSE 1",
                                     "Q4 DENSE INFO 0", "Q4 LINE 1", "Q4 LINE INFO 0", "Q4 STRIDE 1"]
            self.handoff(self.app, self.boot, self.app, from_line=True)
            self.assertEqual(self.old.sent.count(b"QUIT\n"), 1)
        for bad in range(3):
            self.fixture(blob=blob+b" Q4 EMIT 1 Q4 EMIT LAST Q4 LIMITS 4096 1024")
            extra = ["Q4 STRIDE 1", "Q4 EMIT 1", "Q4 LIMITS 4096 1024"]
            extra[bad] = "ERROR Q4 command"
            self.old.lines[-2:-1] = ["Q4 SMP 2", "Q4 PREFIX 1 1 16 66813952", "Q4 PREFILL mix4 1 5",
                                     "Q4 Q8 1", "Q4 JOINT 1", "Q4 BLOCK4 1", "Q4 EXPERT 1",
                                     "Q4 MIXER 1", "Q4 DECODE 1", *flags[:3], *extra]
            with self.assertRaises(ValueError):
                self.handoff(self.app, from_long=True)
            self.assertIn(("Q4 "+("STRIDE", "EMIT", "LIMITS")[bad]+"\n").encode(), self.old.sent)
            self.assertNotIn(b"QUIT\n", self.old.sent)
        for tag in (b"STREAM", b"DENSE", b"LINE", b"STRIDE"):
            self.fixture(blob=blob.replace(tag, b"missing"))
            with self.assertRaises(ValueError):
                self.handoff(self.app, from_line=True)
            self.assertEqual(self.old.sent, [])

    def test_wrong_old_state_never_quits(self):
        for index, wrong in [
            (3, "VSTATE 1 0 1 0 1 543 4 832"),
            (4, f"Q4 STATUS 1 1 0 {channel.COUNT} 0 {channel.TOTAL} 0 0"),
            (4, replies(True, False)[4][:-1] + "1"),
            (5, replies(True, False)[5][:-3] + "0 0"),
            (6, "Q4 MEMORY 491 0 1 8192 4096"),
            (-5, "Q4 CHECK 79 1"),
            (-4, "VSTATE 1 0 1 0 231 743 229 2688"),
            (-2, "Q4 SMP 1"),
        ]:
            with self.subTest(index=index, wrong=wrong):
                self.fixture()
                self.old.lines[index] = wrong
                with self.assertRaises(ValueError):
                    self.handoff(self.app)
                self.assertNotIn(b"QUIT\n", self.old.sent)
                self.boot.accept.assert_not_called()

    def test_no_bye_no_offer_even_if_launcher_returns(self):
        self.fixture()
        self.old.lines.pop()
        with self.assertRaises(EOFError):
            self.handoff(self.app, self.boot)
        self.assertEqual(self.old.sent.count(b"QUIT\n"), 1)
        self.boot.accept.assert_not_called()

    def test_disallow_mixed_addresses_and_other_clients(self):
        self.fixture()
        self.boot.getsockname.return_value = ("127.0.0.1", 24042)
        with self.assertRaises(ValueError):
            self.handoff(self.app)
        self.app.accept.assert_not_called()
        self.fixture()
        self.app.accept.side_effect = [(self.old, ("10.0.2.16", 50100))]
        with self.assertRaises(ValueError):
            self.handoff(self.app)
        self.assertFalse(self.old.sent)
        self.fixture(True)
        self.app.getsockname.return_value = channel.ADDRESS
        with self.assertRaises(ValueError):
            self.handoff(self.app)
        self.app.accept.assert_not_called()

    def test_exclusive_launcher_can_request_one_identical_retry(self):
        self.fixture()
        self.handoff(self.app, self.boot, self.boot, self.app)
        first, second = (wire.sent for wire in self.launchers)
        self.assertEqual(first[1:], [self.blob])
        self.assertEqual(first[1:], second[1:])
        self.assertNotEqual(first[0], second[0])  # freshly signed challenge
        self.assertEqual(self.old.sent.count(b"QUIT\n"), 1)
        self.fixture()
        with self.assertRaises(ValueError):
            self.handoff(self.app, self.boot, self.boot, self.boot)
        self.assertEqual(self.boot.accept.call_count, 2)

    def test_interrupted_offer_needs_a_new_launcher_not_an_app(self):
        for again in (True, False):
            self.fixture()
            first = self.launchers[0]
            first.sendall = Mock(side_effect=ConnectionResetError())
            if again:
                self.handoff(self.app, self.boot, self.boot, self.app)
                self.assertEqual(self.launchers[1].sent[-1], self.blob)
            else:
                with self.assertRaises(ValueError):
                    self.handoff(self.app, self.boot, self.app)
                self.assertEqual(self.boot.accept.call_count, 1)
            self.assertTrue(first.closed)
            self.assertEqual(self.old.sent.count(b"QUIT\n"), 1)

    def test_eof_before_manifest_response_can_retry_once(self):
        self.fixture()
        self.launchers[0].lines = self.launchers[0].lines[:1]
        self.handoff(self.app, self.boot, self.boot, self.app)
        self.assertEqual(len(self.launchers[0].sent), 1)
        self.assertEqual(self.launchers[1].sent[-1], self.blob)

    def test_rejection_or_ambiguous_next_client_never_retries(self):
        for reject in (False, True):
            self.fixture()
            if reject:
                self.launchers[0].lines[-1] = "REJECT digest"
            with self.assertRaises(ValueError):
                self.handoff(self.app, self.boot, [self.boot, self.app])
            self.assertEqual(self.boot.accept.call_count, 1)
            self.assertFalse(self.new.sent)

    def test_new_app_must_be_empty_checked_and_support_smp(self):
        for index, bad in [(4, replies(True, False)[4]), (5, "ERROR Q4 check"),
                           (-2, "ERROR Q4 command"), (-1, "BYE")]:
            self.fixture()
            self.new.lines[index] = bad
            with self.assertRaises(ValueError):
                self.handoff(self.app, self.boot, self.app)
            self.assertNotIn("Q4_SWITCH_OK", self.log.getvalue())
            self.assertNotIn(b"QUIT\n", self.new.sent)

    def test_local_preflight_does_not_open_sockets(self):
        with patch.object(switch, "prepare", return_value=(object(), b"efi")), \
                patch.object(serve, "listener") as listener, \
                patch.object(sys, "argv", ["switch", "new.efi", "--sha256", "a"*64, "--check"]), \
                redirect_stdout(io.StringIO()):
            switch.main()
            listener.assert_not_called()

    def test_preflight_requires_exact_manifest_smp_and_cache(self):
        table = channel.MANIFEST.read_bytes()
        image = b"Q4 SMP 2" + table
        sha = hashlib.sha256(image).hexdigest()
        with patch.object(serve, "application", return_value=image) as read, \
                patch.object(serve, "signer", return_value="key"), \
                patch.object(switch, "DISK") as disk, patch.object(switch, "CACHE") as cache, \
                patch.object(switch, "parts") as parts:
            disk.is_mount.return_value = True
            cache.stat.return_value.st_dev = disk.stat.return_value.st_dev = 11
            parts.return_value = [(cache, 1, "digest")]
            self.assertEqual(switch.prepare(None, sha), ("key", image))
            with self.assertRaises(ValueError):
                switch.prepare(None, switch.OLD_SHA)
            for invalid in (table, image[:-1], b"Q4 SMP 2", b"Q4 SMP 1" + table):
                read.return_value = invalid
                with self.assertRaises(ValueError):
                    switch.prepare(None, sha)
                with self.assertRaises(ValueError):
                    switch.signed_image(None, sha)
            read.return_value = image
            disk.is_mount.return_value = False
            self.assertEqual(switch.signed_image(None, sha), ("key", image))
            with self.assertRaises(ValueError):
                switch.prepare(None, sha)


if __name__ == "__main__":
    unittest.main()
