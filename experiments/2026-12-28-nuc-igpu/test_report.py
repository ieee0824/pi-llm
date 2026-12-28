"""In-memory protocol tests. They do not run a device or create result logs."""
import contextlib
import io
import unittest
from unittest.mock import patch
import report as r
import board


def probe():
    return ["PILLM-GPU/1 NUC", "FIXTURES_OK bytes=65680",
            "PCI 0000:00:02.0 8086:9a78 i915 renderD128",
            'GPU name="test-only" vendor=0x8086 type=0x4 fp=0x4 driver="test"',
            *[f"PROBE width={w} first={at} rows={n} checked={n*w} gpu_ns=1"
              for w in range(1,5) for at,n in [(0,160),(7,141),(159,1)]],
            "PROBE_OK launches=12 checked=3020 rejected=5",f"SEND_MODEL bytes={board.LENGTH}"]


class Peer:
    def __init__(self, lines, ip=board.PEER):
        self.address = ip
        self.data = ("\n".join(lines)+"\n").encode()
        self.output = bytearray()

    def getpeername(self):
        return self.address, 17

    def settimeout(self, seconds):
        pass

    def makefile(self, mode):
        return io.BytesIO(self.data)

    def sendall(self, data):
        self.output.extend(data)


def synthetic(q):
    yield from probe()
    yield f"MODEL_OK bytes={board.LENGTH} sha256={board.MODEL}"
    yield f"PACK_OK bytes={board.LENGTH} pack_us=10"
    yield "RESIDENT bytes=194478080 upload_us=7"
    for task, label in [(1,"LOCK"), (8,"CONFIRM")]:
        for w in range(1,5):
            for trial in range(6):
                for i in range(5):
                    a = (trial+i)%5
                    ns = (10 if a==q else 20) + trial
                    yield (f"MICRO task={task} width={w} trial={trial} q={a} cpu={r.FIRST[a]} "
                           f"gpu={r.ROWS-r.FIRST[a]} checked={r.ROWS*w} wall_ns={ns} gpu_ns={a}")
            for a in range(5):
                ns = 10 if a==q else 20
                yield (f"RANGE task={task} width={w} q={a} min_ns={ns+1} "
                       f"median_ns={ns+3} max_ns={ns+5}")
        yield f"{label} q={q} cpu_ns=92 selected_ns=52"
    yield "SETTINGS zswap pool4 soft wide 3 40 dep-80-70-70"
    for task in (1,8):
        for trial in range(4):
            for a in ((q,0) if trial==2 else (0,q)):
                total = 16*r.ROWS if a else 0
                yield (f"FULL task={task} trial={trial} q={a} tokens=16 ttft_ns=9 next_ns=14 "
                       f"calls={16 if a else 0} outputs={total} checked={total if trial==0 else 0} "
                       f"proposed=5 accepted=4 overlap=1 entries=10 restored=10 sha256={r.CASES[task]}")
    yield "PRIMARY_OK"
    yield probe()[3]
    yield "ALGORITHM integer-dot"
    yield from probe()[4:-1]
    for task in (1,8):
        for w in range(1,5):
            for a in sorted({q,4}):
                for trial in range(6):
                    for arm in (trial%2,1-trial%2):
                        yield (f"DOT task={task} width={w} trial={trial} q={a} arm={arm} "
                               f"checked={r.ROWS*w} wall_ns={10-arm} gpu_ns=4")
    yield "DOT_OK"
    yield "LAB_OK"


class ProtocolTests(unittest.TestCase):
    def test_model_never_sent_to_wrong_peer_or_incomplete_probe(self):
        messages = probe()
        for peer in [Peer(messages,"10.0.2.16"),Peer(["PILLM-GPU/1 VM"]),Peer(messages[:1]+messages[-1:]),
                     Peer([s.replace("0x4 fp","0x2 fp") for s in messages]), Peer(messages[:4]+messages[5:]),
                     Peer([s.replace("0x8086","0x1234") for s in messages]),
                     Peer([s.replace("fp=0x4","fp=0x2") for s in messages]),
                     Peer(messages[:3]+["warning"]+messages[3:]),Peer(["x"*5000])]:
            with self.assertRaises(ValueError), contextlib.redirect_stdout(io.StringIO()):
                board.serve(peer,io.BytesIO(),b"fixtures",io.BytesIO(b"forbidden model"))
            self.assertNotIn(b"forbidden",peer.output)

    def test_fixed_transfer(self):
        with patch.object(board,"LENGTH",3), contextlib.redirect_stdout(io.StringIO()):
            lines = list(synthetic(3))
            conn, log = Peer(lines),io.BytesIO()
            board.serve(conn,log,b"fixtures",io.BytesIO(b"abcEXCESS"))
            self.assertEqual(conn.output,b"fixturesabc")
            self.assertEqual(log.getvalue(),conn.data)
            for s in [lines[:19]+["LAB_OK"], lines[:-2]+["LAB_OK"],
                      lines[:-1]+["ALGORITHM gate16","LAB_OK"],
                      lines[:18]+[lines[17]], lines[:-1]]:
                conn = Peer(s)
                with self.assertRaises(ValueError):
                    board.serve(conn,io.BytesIO(),b"fixtures",io.BytesIO(b"abcEXCESS"))
                self.assertEqual(conn.output,b"fixturesabc")

    def test_pair_order_and_tampering(self):
        with contextlib.redirect_stdout(io.StringIO()):
            for q in (1,2,3,4):
                lines = list(synthetic(q))
                r.hardware(lines)
            r.hardware(lines[:lines.index("ALGORITHM integer-dot")+1]+["DOT_UNAVAILABLE build: test","LAB_OK"])
            for old, new in [("median_ns=23","median_ns=22"),("checked=3020","checked=0"),
                             ("LOCK q=4","LOCK q=2"),("restored=10","restored=9"),
                             (r.CASES[8],"0"*64),("arm=0","arm=1"),("LAB_OK","")]:
                bad = "\n".join(lines).replace(old,new,1).splitlines()
                self.assertNotEqual(lines,bad)
                with self.assertRaises((ValueError,StopIteration)):
                    r.hardware(bad)

    def test_prefill_order_and_rejection(self):
        primary = list(synthetic(2))[:-1] + [probe()[3],"ALGORITHM gate16"]
        lines = primary + ["GATES_RESIDENT layers=36 bytes=507248640 setup_us=55"]
        for task,n,calls in ((2,128,288),(7,157,324)):
            for trial in range(4):
                for arm in ((1,0) if trial==2 else (0,1)):
                    count = arm*calls
                    checked = count*16*11008 if trial==0 else 0
                    lines.append(f"PREFILL task={task} trial={trial} gpu={arm} inputs={n} calls={count} "
                                 f"checked={checked} ttft_ns={500-50*arm} sha256={r.PREFILL[task]}")
        lines += ["PREFILL_OK","LAB_OK"]
        with contextlib.redirect_stdout(io.StringIO()) as output:
            r.hardware(lines)
            self.assertIn("H4 supported",output.getvalue())
            r.hardware(primary+["GATES_UNAVAILABLE build: test","LAB_OK"])
            for old, new in (("calls=288","calls=0"),("checked=57065472","checked=1"),
                             ("trial=2 gpu=1","trial=2 gpu=0"),("ALGORITHM gate16","ALGORITHM head"),
                             (r.PREFILL[7],"0"*64),("PREFILL_OK",""),("LAB_OK","LAB_OK\nextra")):
                bad = "\n".join(lines).replace(old,new,1).splitlines()
                self.assertNotEqual(lines,bad)
                with self.assertRaises((ValueError,StopIteration)):
                    r.hardware(bad)

    def test_fixed_file_identity(self):
        with open(__file__, "rb") as stream, self.assertRaises(ValueError):
            board.check_model(stream)


if __name__=="__main__":
    unittest.main()
