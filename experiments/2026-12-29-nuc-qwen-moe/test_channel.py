"""Offline protocol tests. Synthetic pages, no model or live connection."""
import hashlib
import io
from pathlib import Path
import struct
import sys
import tempfile
import unittest
from unittest.mock import Mock, patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
import channel
import chunks
import measure


class Fake:
    def __init__(self,*lines):
        self.f=io.BytesIO(("\n".join(lines)+"\n").encode())
        self.sent=[]
    def makefile(self,mode):
        assert mode=="rb"
        return self.f
    def sendall(self,data):
        self.sent.append(data if type(data) is bytes else len(data))


def token(pos, a):
    return f"Q4 TOKEN {pos} {a} 1 40000000 3f800000"


class TestGuide(unittest.TestCase):
    def test_session_index_query_and_legacy_guests(self):
        for reply, enabled in [("ERROR Q4 command", False), ("Q4 INDEX 1 2051", True)]:
            sock = Fake(reply)
            self.assertIs(channel.Channel(sock).indexed_sessions(), enabled)
            self.assertEqual(sock.sent, [b"Q4 INDEX\n"])
        for reply in ("Q4 INDEX 0 2051", "Q4 INDEX 1 2048", "Q4 INDEX 1 2051 "):
            with self.assertRaises(ValueError):
                channel.Channel(Fake(reply)).indexed_sessions()

    def test_public_prefix_pin_and_length(self):
        ids = [23]*285
        with patch.object(channel,"GUIDE_HASH",channel.hashlib.sha256(
                channel.struct.pack("<272I",*ids[:272])).hexdigest()):
            self.assertTrue(channel.public_guide(ids,278))
            self.assertFalse(channel.public_guide(ids,272))
            ids[272] += 1
            self.assertTrue(channel.public_guide(ids,278))
            ids[271] += 1
            self.assertFalse(channel.public_guide(ids,278))

    def test_public_restore_receipt_is_explicit_and_bounded(self):
        size = 2*channel.SESSION_BYTES
        for n, enabled in [(0,True), (240,True), (256,False), (272,True), (256,True)]:
            conn = channel.Channel(Fake(f"Q4 SESSION LAST 0 {n} 272 256 {size} guide"))
            if n == 256 and enabled:
                self.assertEqual(conn.session_last(285,278,2,guide=enabled)["reason"],"guide")
            else:
                with self.assertRaises(ValueError):
                    conn.session_last(285,278,2,guide=enabled)

    def test_decline_unknown_legacy_and_avoid_query_on_nonmatch(self):
        ids = [23]*285
        for supported,match in [(False,True),(True,False),(True,True)]:
            session = ("a"*32,278,2)
            lines = ["Q4 SESSION 1 2"]
            if match:
                lines.append("Q4 GUIDE 1 256 1" if supported else "ERROR Q4 command")
            receipt = "256 272 256 132317184 guide" if supported and match else "0 272 256 132317184 cold"
            wire = Fake(*lines,"Q4 SESSION READY","Q4 START 285 1",
                        *(f"Q4 INPUT {i}" for i in range(284)),token(284,3),
                        "Q4 END 1 0 5","Q4 DONE", "Q4 SESSION LAST 0 "+receipt)
            with patch.object(channel, "public_guide",return_value=match):
                result, _ = channel.Channel(wire).decode(ids,1,False,session=session,guide=True)
            self.assertEqual(b"Q4 GUIDE\n" in wire.sent,match)
            self.assertEqual(wire.sent[1+int(match)].endswith(b" GUIDE\n"),supported and match)
            self.assertEqual(result["session"]["skipped"], 256 if supported and match else 0)
            self.assertEqual(len([v for v in wire.sent if v.startswith(b"Q4 ASK ")]),1)

    def test_no_session_no_public_guide(self):
        wire=Fake()
        with self.assertRaises(ValueError):
            channel.Channel(wire).decode([2],1,False,guide=True)
        self.assertEqual(wire.sent,[])


class TestDraft(unittest.TestCase):
    def test_offer_after_bonus_correction_and_scalar(self):
        scope = "a"*32
        wire = ["Q4 DRAFT 1 3", "Q4 SESSION 1 2", "Q4 SESSION READY",
                "Q4 START 2 11", "Q4 INPUT 0", token(1, 8),
                "Q4 DRAFT 2 10", token(2, 9), token(3, 10), token(4, 11), token(5, 12),
                "Q4 DRAFT 6 6", token(6, 14), token(7, 17),
                "Q4 DRAFT 8 4", token(8, 21),
                "Q4 DRAFT 9 3", token(9, 22), token(10, 23), token(11, 24),
                "Q4 END 11 0 8", "Q4 DONE", "Q4 SESSION LAST 0 0 0 0 0 short"]
        sock = Fake(*wire)
        drafter = Mock()
        at_prime, at_ahead = [], []
        drafter.prime.side_effect = lambda ids: at_prime.append((ids, sock.sent[:]))
        drafter.propose.side_effect = [iter([9,10,11]), [14,16,18], (), [22]]
        drafter.ahead.side_effect = lambda: at_ahead.append(sock.sent[-1])
        shown = []
        result, _ = channel.Channel(sock).decode([55,66], 11, False, show=shown.append,
                                                session=(scope, 2, 1), drafter=drafter)
        self.assertEqual(at_prime, [([55,66], [b"Q4 DRAFT\n"])])
        self.assertEqual(shown, [8,9,10,11,12,14,17,21,22,23,24])
        self.assertEqual([t[0] for t in result["tokens"]], shown)
        self.assertEqual([c.args for c in drafter.propose.call_args_list],
                         [(shown[:n], 11-n) for n in [1,5,7,8]])
        self.assertEqual(at_ahead, [b"Q4 OFFER 2 9 10 11\n", b"Q4 OFFER 6 14 16 18\n",
                                    b"Q4 OFFER 8\n", b"Q4 OFFER 9 22\n"])
        self.assertEqual(sock.sent, [b"Q4 DRAFT\n", b"Q4 SESSION\n",
                                     f"Q4 SESSION USE {scope} 2 1\n".encode(),
                                     b"Q4 DRAFT ASK 11 0 55 66\n", *at_ahead, b"Q4 SESSION LAST\n"])

    def test_offer_eog_and_request_isolation(self):
        sock = Fake("Q4 DRAFT 1 3", "Q4 START 1 8", token(0, 8),
                    "Q4 DRAFT 1 7", token(1, 248046), "Q4 END 2 1 8", "Q4 DONE",
                    "Q4 START 1 1", token(0, 8), "Q4 END 1 0 8", "Q4 DONE")
        c = channel.Channel(sock)
        d = Mock(spec=["propose"])
        d.propose.return_value = [0, 248319, 9]
        answer, _ = c.decode([55], 8, False, drafter=d)
        self.assertTrue(answer["eog"])
        c.decode([66], 1, False)
        self.assertEqual(sock.sent, [b"Q4 DRAFT\n", b"Q4 DRAFT ASK 8 0 55\n",
                                     b"Q4 OFFER 1 0 248319 9\n", b"Q4 ASK 1 0 66\n"])

    def test_capability_prime_and_bad_draft_requests(self):
        for reply in ["ERROR Q4 command", "Q4 DRAFT 1 2", "Q4 DRAFT 1 3"]:
            sock = Fake(reply)
            d = Mock()
            d.prime.side_effect = ValueError("broken prompt")
            with self.assertRaises(ValueError):
                channel.Channel(sock).decode([7], 4, False, session=("a"*32, 1, 1), drafter=d)
            self.assertEqual(d.prime.called, reply == "Q4 DRAFT 1 3")
            self.assertEqual(sock.sent, [b"Q4 DRAFT\n"])
        for frame in ("Q4 DRAFT 2 3", "Q4 DRAFT 1 2", "Q4 DRAFT 01 3", token(1, 8)):
            sock = Fake("Q4 DRAFT 1 3", "Q4 START 1 4", token(0, 8), frame)
            with self.assertRaises(ValueError):
                channel.Channel(sock).decode([7], 4, False, drafter=Mock())
            self.assertEqual(sock.sent, [b"Q4 DRAFT\n", b"Q4 DRAFT ASK 4 0 7\n"])

    def test_invalid_offers_drain_and_raise(self):
        for ids in ([-1], [248320], [True], [2,3], [2,3,4], [2,3,4,5]):
            sock = Fake("Q4 DRAFT 1 3", "Q4 START 1 4", token(0, 8),
                        "Q4 DRAFT 1 3", token(1, 9), "Q4 DRAFT 2 2", token(2, 10),
                        token(3, 11), "Q4 END 4 0 8", "Q4 DONE", "PONG")
            d = Mock()
            d.propose.return_value = ids
            c = channel.Channel(sock)
            with self.subTest(ids=ids), self.assertRaisesRegex(ValueError, "invalid draft offer"):
                c.decode([7], 4, False, drafter=d)
            d.propose.assert_called_once_with([8], 3)
            d.ahead.assert_not_called()
            self.assertEqual(sock.sent[-2:], [b"Q4 OFFER 1\n", b"Q4 OFFER 2\n"])
            c.ask("PING", "PONG")

    def test_failed_proposal_discards_partial_ids_and_reraises(self):
        def broken():
            yield 2
            raise RuntimeError("draft crashed")
        sock = Fake("Q4 DRAFT 1 3", "Q4 START 1 5", token(0, 8),
                    "Q4 DRAFT 1 4", token(1, 9), "Q4 DRAFT 2 3", token(2, 248046),
                    "Q4 END 3 1 8", "Q4 DONE", "PONG")
        c = channel.Channel(sock)
        d = Mock()
        d.propose.return_value = broken()
        with self.assertRaisesRegex(RuntimeError, "draft crashed"):
            c.decode([7], 5, False, drafter=d)
        self.assertEqual(sock.sent[-2:], [b"Q4 OFFER 1\n", b"Q4 OFFER 2\n"])
        d.propose.assert_called_once_with([8], 4)
        c.ask("PING", "PONG")

    def test_failed_ahead_drains_pending_batch_and_receipt(self):
        sock = Fake("Q4 DRAFT 1 3", "Q4 SESSION 1 2", "Q4 SESSION READY", "Q4 START 1 5",
                    token(0, 8), "Q4 DRAFT 1 4", token(1, 9), token(2, 11),
                    "Q4 DRAFT 3 2", token(3, 12), token(4, 13), "Q4 END 5 0 8", "Q4 DONE",
                    "Q4 SESSION LAST 0 0 0 0 0 short", "PONG")
        d = Mock()
        d.propose.return_value = [9]
        d.ahead.side_effect = RuntimeError("drafter stopped")
        c = channel.Channel(sock)
        with self.assertRaisesRegex(RuntimeError, "drafter stopped"):
            c.decode([7], 5, False, session=("a"*32, 1, 1), drafter=d)
        self.assertEqual(sock.sent[-3:], [b"Q4 OFFER 1 9\n", b"Q4 OFFER 3\n", b"Q4 SESSION LAST\n"])
        d.propose.assert_called_once_with([8], 4)
        c.ask("PING", "PONG")


class TestChannel(unittest.TestCase):
    def test_valid_offsets_cross_four_gib(self):
        for n in [0,1,64,65,channel.COUNT-1,channel.COUNT]:
            size=min(n*channel.CHUNK,channel.TOTAL)
            status=f"Q4 STATUS 1 1 {n} {channel.COUNT} {size} {channel.TOTAL} 1 0"
            c=channel.Channel(Fake(status))
            self.assertEqual(c.status(),(n,1,1))
            if size>=1<<32:
                bad=status.replace(f" {size} ",f" {size & 0xffffffff} ",1)
                with self.assertRaises(ValueError):
                    channel.Channel(Fake(bad)).status()
        for n in [-1,channel.COUNT,1<<64]:
            with self.assertRaises(ValueError):
                channel.lengths(n)

    def test_reject_protocol_drift(self):
        for line in ["Q4 STATUS 2 1 0 491 0 32897838496 1 0",
                     "Q4 STATUS 1 1 0 491 0 32897838496 1 1",
                     "Q4 STATUS 1 0 0 491 0 32897838496 1 0",
                     "Q4 STATUS 1 1 492 491 32897838496 32897838496 1 0"]:
            with self.assertRaises(ValueError):
                channel.Channel(Fake(line)).status()
        with self.assertRaises(ValueError):
            channel.Channel(Fake("")).send("Q4 STATUS\nQUIT")

    def test_shard_crossing_and_damage(self):
        with tempfile.TemporaryDirectory() as temp:
            p=Path(temp)
            data=b""
            files=[]
            for i,s in enumerate([5,41,32],1):
                b=bytes([i])*s
                files.append((s,hashlib.sha256(b).hexdigest()))
                (p/chunks.name(i)).write_bytes(b)
                data+=b
            digest=b"".join(hashlib.sha256(data[i:i+16]).digest() for i in range(0,len(data),16))
            with patch.multiple(chunks,CHUNK=16,FILES=files,FRAME=4,COUNT=5,TOTAL=len(data)):
                for i in range(5):
                    self.assertEqual(bytes(chunks.page(p,i,digest)),data[16*i:16*i+16])
                with (p/chunks.name(2)).open("r+b") as f:
                    f.write(b"!")
                with self.assertRaises(ValueError):
                    chunks.page(p,0,digest)

    def test_large_page_ack_and_truncated_count(self):
        index=channel.COUNT-1
        n=channel.lengths(index)
        self.assertEqual(n,14495136)
        start=index*channel.CHUNK
        ack=[f"Q4 RECEIVED {start+min(n,j+channel.FRAME)}" for j in range(0,n,channel.FRAME)]
        lines=[f"Q4 SEND {index} {n}",*ack,f"Q4 STORED {index} {channel.TOTAL}"]
        data=bytes(n)
        sock=Fake(*lines)
        channel.Channel(sock).upload(index,data)
        self.assertEqual(sum(sock.sent[1:]),n)
        lines[2]=f"Q4 RECEIVED {(start+2*channel.FRAME)&0xffffffff}"
        with self.assertRaises(ValueError):
            channel.Channel(Fake(*lines)).upload(index,data)

    def test_memory_units_and_padding(self):
        rounded = (channel.TOTAL+4095)//4096*4096
        for n,size,active in [(0,0,0), (1,channel.CHUNK,0),
                              (channel.COUNT,rounded,1)]:
            message=f"Q4 MEMORY {n} {size} {active} 8192 4096"
            info=channel.Channel(Fake(message)).memory(n)
            self.assertEqual(info["model_bytes"],min(channel.TOTAL,n*channel.CHUNK))
            self.assertEqual(info["allocated_bytes"],size)
            self.assertEqual(info["runtime"],bool(active))
            with self.assertRaises(ValueError):
                channel.Channel(Fake(message)).memory(n+1)
        for invalid in ["Q4 MEMORY 0 0 1 4096 4096", "Q4 MEMORY 0 0 0 2048 0",
                        "Q4 MEMORY 0 0 0 0 4096","Q4 MEMORY 0 4096 0 8192 4096"]:
            with self.assertRaises(ValueError):
                channel.Channel(Fake(invalid)).memory(0)

    def test_32k_frames_and_previous_guest(self):
        self.assertEqual(channel.Channel(Fake("Q4 LIMITS 32768 1024")).limits(), (32768, 1024))
        old = Fake("Q4 LIMITS 4096 1024")
        with self.assertRaisesRegex(ValueError, "question bounds"):
            channel.Channel(old).decode([1]*4097, 1, False)
        self.assertEqual(old.sent, [b"Q4 LIMITS\n"])
        c = channel.Channel(Fake())
        for prefix in ("Q4 ASK", "Q4 DRAFT ASK"):
            frame = prefix + " 1 0" + " 248319"*32768
            c.send(frame)
            for cmd in (frame+" 248319", "x"*32768, frame+"\n"):
                with self.assertRaisesRegex(ValueError, "outgoing frame"):
                    c.send(cmd)

    def test_guest_limits(self):
        self.assertEqual(channel.Channel(Fake("Q4 LIMITS 4096 1024")).limits(), (4096, 1024))
        with self.assertRaises(ValueError):
            channel.Channel(Fake("Q4 LIMITS 4096 0")).limits()
        for ids, limit in (([1],129), ([1]*2048,2)):
            sock = Fake("ERROR Q4 command")
            with self.assertRaisesRegex(ValueError, "question bounds"):
                channel.Channel(sock).decode(ids, limit, False)
            self.assertEqual(sock.sent, [b"Q4 LIMITS\n"])

    def test_session_limits_before_reservation_and_stats_after_done(self):
        scope = "0123456789abcdef"*2
        n = 4182
        ids = [248319]*n
        wire = ["Q4 LIMITS 32768 1024", "Q4 SESSION 1 2", "Q4 SESSION READY",
                f"Q4 START {n} 1", *(f"Q4 INPUT {i}" for i in range(n-1)),
                f"Q4 TOKEN {n-1} 3 1 40000000 3f800000", "Q4 END 1 0 5", "Q4 DONE",
                "Q4 SESSION LAST 4059 4048 4176 4160 132317184 hit"]
        sock = Fake(*wire)
        result, _ = channel.Channel(sock).decode(ids, 1, False, session=(scope, 4177, 2))
        self.assertEqual(sock.sent, [b"Q4 LIMITS\n", b"Q4 SESSION\n",
                                     f"Q4 SESSION USE {scope} 4177 2\n".encode(),
                                     b"Q4 ASK 1 0" + b" 248319"*n + b"\n", b"Q4 SESSION LAST\n"])
        self.assertEqual(result["session"], dict(lcp=4059, skipped=4048, points=[4176,4160],
                                                 bytes=132317184, reason="hit"))
        self.assertGreaterEqual(result["done_s"]-result["ask_s"], result["total_s"])

    def test_session_opt_in_legacy_and_bad_reservation(self):
        session = ("a"*32, 1, 1)
        reply = ["Q4 START 1 1", "Q4 TOKEN 0 3 1 40000000 3f800000", "Q4 END 1 0 5", "Q4 DONE"]
        for extras, options in (([], {}), (["ERROR Q4 command"], dict(session=session))):
            sock = Fake(*extras, *reply)
            result, _ = channel.Channel(sock).decode([17], 1, False, **options)
            self.assertNotIn("session", result)
            self.assertEqual(sock.sent, ([b"Q4 SESSION\n"] if options else []) + [b"Q4 ASK 1 0 17\n"])
        for replies in (["Q4 SESSION 2 2"], ["Q4 SESSION 1 2", "ERROR Q4 session"],
                        ["Q4 SESSION 1 2", "Q4 SESSION READY", "ERROR Q4 question"]):
            sock = Fake(*replies)
            with self.assertRaises(ValueError):
                channel.Channel(sock).decode([17], 1, False, session=session)
            self.assertEqual(len(sock.sent), len(replies))  # no fallback or retry on protocol errors

    def test_invalid_session_never_sends_an_ask_or_logs_identifiers(self):
        scope = "ab"*16
        sock = Fake()
        for session in ((scope, 0, 1), (scope, 2, 2), (scope, True, 1), (scope, 1, True),
                        (scope, 1, 3), (scope[:31], 1, 1), (scope.upper(), 1, 2),
                        (scope+"\n", 1, 1), (scope, 1), "unknown"):
            with self.assertRaisesRegex(ValueError, "invalid session request"):
                channel.Channel(sock).decode([17], 1, False, session=session)
        log = io.StringIO()
        with self.assertRaisesRegex(ValueError, "logging disabled"):
            channel.Channel(sock, log).decode([17], 1, False, session=(scope, 1, 1))
        self.assertEqual(log.getvalue(), "")
        self.assertEqual(sock.sent, [])

    def test_session_slot_alignment_and_miss_receipts(self):
        for body, slots, line, points in [
            (32, 2, "0 0 0 0 0 short", []),
            (33, 2, "0 0 32 0 66158592 cold", [32]),
            (48, 1, "0 0 32 0 66158592 scope", [32]),
            (49, 1, "31 0 48 0 66158592 miss", [48]),
            (49, 2, "32 0 48 32 132317184 config", [48,32]),
            (49, 2, "32 0 0 0 0 memory", []),
            (49, 2, "0 0 0 0 0 unsupported", []),
            (32768, 2, "32768 32752 32752 32736 132317184 hit", [32752,32736]),
        ]:
            c = channel.Channel(Fake("Q4 SESSION LAST "+line))
            self.assertEqual(c.session_last(body, body, slots)["points"], points)
        for line in ("0 0 0 0 0 short", "32 16 48 32 132317184 hit", "31 32 48 32 132317184 hit",
                     "33 33 48 32 132317184 hit", "32 32 48 32 132317184 miss", "50 0 48 32 132317184 miss",
                     "32 0 48 32 132317184 scope", "0 0 48 0 66158592 cold", "0 0 32 48 132317184 cold",
                     "0 0 48 32 132317184 unknown", "0 0 48 32 0 cold", "00 0 48 32 132317184 cold"):
            with self.subTest(line=line), self.assertRaises(ValueError):
                channel.Channel(Fake("Q4 SESSION LAST "+line)).session_last(49, 49, 2)

    def test_session_clear_uses_separate_command_and_checks_reply(self):
        sock = Fake("Q4 SESSION 1 2", "Q4 SESSION CLEARED")
        self.assertTrue(channel.Channel(sock).clear_session())
        self.assertEqual(sock.sent, [b"Q4 SESSION\n", b"Q4 SESSION CLEAR\n"])
        self.assertFalse(channel.Channel(Fake("ERROR Q4 command")).clear_session())
        with self.assertRaises(ValueError):
            channel.Channel(Fake("Q4 SESSION 1 2", "ERROR Q4 session")).clear_session()

    def test_prompt_boundaries(self):
        for tokens,limit in [([0],128),([0]*2048,1),([0]*4096,1),([0]*3073,1024),([0]*31745,1024),([248319]*32768,1),([248319],1)]:
            channel.valid_question(tokens,limit)
        for tokens,limit in [([],8),([0],0),([0],True),([0],1025),([0]*31746,1024),([248320],1),([-1],2),([0]*32768,2),([0]*32769,1),([False],2)]:
            with self.assertRaises(ValueError):
                channel.valid_question(tokens,limit)

    def test_prompt_first_position_scores_and_eog(self):
        data=bytearray(4*channel.VOCAB)
        struct.pack_into("<f",data,4,1.)
        struct.pack_into("<f",data,12,2.)
        rows=[]
        for start in range(0,len(data),2048):
            vals=struct.iter_unpack("<I",data[start:start+2048])
            rows.append(f"Q4 SCORES {start//4} "+"".join(f"{v:08x}" for v, in vals))
        wire=["Q4 START 2 3","Q4 INPUT 0","Q4 TOKEN 1 3 1 40000000 3f800000",
              "Q4 TOKEN 2 248046 1 40000000 3f800000","Q4 END 2 1 1024",*rows,"Q4 DONE"]
        progress = []
        result,scores=channel.Channel(Fake(*wire)).decode([0,1],3,True,progress=lambda: progress.append(1))
        self.assertEqual(progress, [1])
        self.assertEqual(scores,data)
        self.assertTrue(result["eog"])
        self.assertIsNone(measure.timing(result)["tps"])
        for i,wrong in [(0,"Q4 START 3 3"),(2,"Q4 TOKEN 1 3 1 7fc00000 3f800000"),
                         (3,"Q4 TOKEN 2 248046 248046 40000000 3f800000"),
                         (4,"Q4 END 2 1 0"),(5,"Q4 SCORES 0 00")]:
            with self.assertRaises(ValueError):
                channel.Channel(Fake(*wire[:i],wrong)).decode([0,1],3,True)

    def test_ordinary_generation_and_nonfinite_scores(self):
        lines=["Q4 START 1 2","Q4 TOKEN 0 3 1 40000000 3f800000",
               "Q4 TOKEN 1 2 9 40000000 40000000","Q4 END 2 0 5","Q4 DONE"]
        answer,data=channel.Channel(Fake(*lines)).decode([0],2,False)
        self.assertEqual(data,b"")
        self.assertEqual(measure.timing(answer)["visible"],2)
        with self.assertRaises(ValueError):
            channel.top_two(struct.pack("<I",0x7fc00000)+bytes(channel.VOCAB*4-4))


if __name__=="__main__":
    unittest.main()
