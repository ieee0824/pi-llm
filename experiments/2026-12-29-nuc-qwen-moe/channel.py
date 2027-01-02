"""Strict, one-client Qwen4 protocol for the directly attached NUC and QEMU."""
import contextlib
import hashlib
from itertools import islice
import math
from pathlib import Path
import re
import socket
import struct
import sys
import time

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
sys.path.insert(0, str(HERE))
from chunks import CHUNK, COUNT, FRAME, TOTAL, lengths, page
from layout import require

ADDRESS = ("10.0.2.100", 24041)
PEER = "10.0.2.15"
STATE = "VSTATE 1 0 1 0 231 743 228 2688"
MANIFEST = ROOT / "nuc/src/qwen4/pages.sha256"
VOCAB = 248320
EOG = frozenset((248044, 248046, 248063, 248064, 248065))
MAX_CTX = 32768
MAX_OUTPUT = 1024
SESSION_INDEX = "Q4 INDEX 1 2051"
LEGACY = (2048, 128)
# FP32 GDN state and convolution in 30 layers, plus the PLE history.
# The live K/V and QSA index stay in the decoder, shared across these slots.
SESSION_BYTES = (30 * (32*128*128 + 8192*3) + 9*8192) * 4


def as_float(u):
    return struct.unpack("!f", bytes.fromhex(u))[0]


def top_two(data):
    require(len(data) == 4*VOCAB, "score length")
    values = memoryview(data).cast("f")
    a, b = -1, -1
    for i, v in enumerate(values):
        require(math.isfinite(v), "nonfinite score")
        if a < 0 or v > values[a]:
            b, a = a, i
        elif b < 0 or v > values[b]:
            b = i
    return (a, b, *(struct.pack("!f", values[i]).hex() for i in (a,b)))


def valid_question(ids, limit):
    require(type(limit) is int and 1 <= limit <= MAX_OUTPUT and 1 <= len(ids) <= MAX_CTX+1-limit, "question bounds")
    require(all(type(t) is int and 0 <= t < VOCAB for t in ids), "invalid prompt id")


def valid_session(session, length):
    require(isinstance(session, tuple) and len(session) == 3, "invalid session request")
    scope, body_end, slots = session
    require(isinstance(scope, str) and re.fullmatch("[0-9a-f]{32}", scope)
            and type(body_end) is int and 1 <= body_end <= length
            and type(slots) is int and slots in (1, 2), "invalid session request")


# SHA256 of 272 little-endian u32s for the fixed, local OpenCode tool
# description. The firmware independently pins this prefix before reuse.
GUIDE_CHECK = 272
GUIDE_POS = 256
GUIDE_HASH = "10419a952046aef34c9cf88948bfa0b9b8de1dd2af8f40a8decccb14d868fc36"


def public_guide(ids, end):
    if not GUIDE_CHECK < end <= len(ids):
        return False
    return hashlib.sha256(struct.pack(f"<{GUIDE_CHECK}I", *ids[:GUIDE_CHECK])).hexdigest() == GUIDE_HASH


class _Draft:
    """One request. Only the target's committed predictions become history."""
    def __init__(self, drafter):
        self.drafter = drafter
        self.pending = ()
        self.error = None

    def committed(self, channel, pos, predictions, remaining):
        if self.pending and predictions[-1][0] == self.pending[0]:
            # Another candidate or the target's bonus token follows.
            self.pending = self.pending[1:]
            return
        # The first token, a correction or a bonus ends the current batch.
        self.pending = ()
        if remaining < 2:
            return
        channel.line(f"Q4 DRAFT {pos} {remaining}")
        if self.error is None:
            try:
                history = [p[0] for p in predictions]
                ids = tuple(islice(self.drafter.propose(history, remaining), 4))
                require(len(ids) in (0, 1, 3) and len(ids) < remaining
                        and all(type(t) is int and 0 <= t < VOCAB for t in ids),
                        "invalid draft offer")
                self.pending = ids
            except Exception as exc:
                # Keep answering with scalar offers until the guest drains.
                self.error = exc
        channel.send(f"Q4 OFFER {pos}" + "".join(f" {t}" for t in self.pending))
        if self.error is None:
            try:
                ahead = getattr(self.drafter, "ahead", None)
                if ahead is not None:
                    ahead()  # Enqueue only. The guest is verifying this offer.
            except Exception as exc:
                self.error = exc


class Channel:
    def __init__(self, sock, log=None):
        self.sock = sock
        self.stream = sock.makefile("rb")
        self.log = log

    def close(self):
        self.stream.close()

    def line(self, expected=None, *, record=True):
        raw = self.stream.readline(8192)
        if not raw:
            raise EOFError("unexpected end of stream")
        require(raw[-1:] == b"\n" and b"\r" not in raw, "malformed line")
        text = raw[:-1].decode("ascii")
        if record and self.log:
            print(text, file=self.log, flush=True)
        if expected is not None:
            require(text == expected, f"expected {expected[:110]!r}, got {text[:110]!r}")
        return text

    def send(self, cmd):
        cap = 32767
        for prefix in ("Q4 ASK ", "Q4 DRAFT ASK "):
            if cmd.startswith(prefix):
                cap = len(prefix + "1024 1") + 7*MAX_CTX
                break
        require("\n" not in cmd and "\r" not in cmd and len(cmd) <= cap, "outgoing frame")
        if self.log:
            print(">", cmd, file=self.log, flush=True)
        self.sock.sendall(cmd.encode("ascii")+b"\n")

    def ask(self, cmd, expected=None):
        self.send(cmd)
        return self.line(expected)

    def state(self, expected=STATE):
        line = self.ask("VSTATE", expected)
        require(re.fullmatch(r"VSTATE(?: \d+){8}", line), "bad CPU state")
        return line

    def status(self, vm=False):
        s = self.ask("Q4 STATUS")
        m = re.fullmatch(r"Q4 STATUS 1 ([01]) (\d+) (\d+) (\d+) (\d+) ([01]) ([01])", s)
        require(m, "unsupported Q4 session")
        wide, n, count, size, total, checked, failed = map(int, m.groups())
        require(n <= COUNT and count == COUNT and total == TOTAL and size == min(TOTAL, n*CHUNK),
                "page count or offset")
        require(vm or wide, "expected NUC VNNI")
        require(not failed, "guest failed a computation or CPU state check")
        return n, wide, checked

    def memory(self, expected):
        line = self.ask("Q4 MEMORY")
        m = re.fullmatch(r"Q4 MEMORY (\d+) (\d+) ([01]) (\d+) (\d+)", line)
        require(m, "bad memory snapshot")
        n, reserved, active, free, largest = map(int, m.groups())
        require(n == expected and n <= COUNT and (not active or n == COUNT), "memory state")
        actual = min(TOTAL, n*CHUNK)
        require(reserved == (actual+4095)//4096*4096, "padded page size")
        require(free % 4096 == largest % 4096 == 0 and largest <= free, "free memory")
        return dict(chunks=n, model_bytes=actual, allocated_bytes=reserved, runtime=bool(active),
                    free_bytes=free, largest_bytes=largest)

    def hello(self, *, vm=False, run_check=True):
        self.line("READY pillm-nuc/1")
        self.ask("PING", "PONG")
        self.ask("CAPS", "RAM 1")
        cpu = self.state(None if vm else STATE)
        n, wide, checked = self.status(vm)
        if run_check:
            self.ask("Q4 CHECK", f"Q4 CHECK 80 {wide}")
            self.state(cpu)
            require(self.status(vm) == (n,wide,1), "check changed upload state")
        return n, cpu, wide

    def upload(self, index, data, *, rejected=False):
        size = lengths(index)
        require(len(data) == size, "wrong page length")
        self.ask(f"Q4 PUT {index}", f"Q4 SEND {index} {size}")
        total = index*CHUNK
        for at in range(0,size,FRAME):
            view = memoryview(data)[at:at+FRAME]
            self.sock.sendall(view)
            total += len(view)
            self.line(f"Q4 RECEIVED {total}")
        self.line("ERROR Q4 checksum" if rejected else f"Q4 STORED {index} {total}")

    def limits(self):
        reply = self.ask("Q4 LIMITS")
        if reply == "ERROR Q4 command":
            return LEGACY
        if reply == "Q4 LIMITS 4096 1024":
            return 4096, 1024
        require(reply == f"Q4 LIMITS {MAX_CTX} {MAX_OUTPUT}", "unsupported Q4 limits")
        return MAX_CTX, MAX_OUTPUT

    def session_supported(self):
        reply = self.ask("Q4 SESSION")
        if reply == "ERROR Q4 command":
            return False
        require(reply == "Q4 SESSION 1 2", "unsupported Q4 session cache")
        return True

    def indexed_sessions(self):
        """Capability only. Never invalidate a live session to query it."""
        reply = self.ask("Q4 INDEX")
        require(reply in ("ERROR Q4 command", SESSION_INDEX), "unknown session index policy")
        return reply == SESSION_INDEX

    def clear_session(self):
        if not self.session_supported():
            return False
        self.ask("Q4 SESSION CLEAR", "Q4 SESSION CLEARED")
        return True

    def guide_state(self, clear=False):
        reply = self.ask("Q4 GUIDE CLEAR" if clear else "Q4 GUIDE")
        if reply == "ERROR Q4 command":
            return None
        require(reply in ("Q4 GUIDE 1 256 0", "Q4 GUIDE 1 256 1") and (not clear or reply.endswith(" 0")),
                "invalid public guide reply")
        return reply.endswith(" 1")

    def session_last(self, length, body_end, slots, *, guide=False):
        reply = self.ask("Q4 SESSION LAST")
        match = re.fullmatch(r"Q4 SESSION LAST" + r" (0|[1-9][0-9]{0,4})"*4
                             + r" (0|[1-9][0-9]{0,8}) (hit|guide|cold|scope|config|memory|short|miss|unsupported)",
                             reply)
        require(match, "invalid session receipt")
        lcp, skipped, newest, second, size = map(int, match.groups()[:5])
        reason = match[6]
        public = reason == "guide"
        require(not public or (guide and body_end > GUIDE_CHECK and skipped == GUIDE_POS),
                "unexpected public restore")
        require(lcp <= length and skipped <= newest and (public or skipped <= lcp)
                and skipped < length and skipped % 16 == 0
                and (skipped == 0 or skipped > 16) and (reason in ("hit", "guide")) == bool(skipped)
                and (not lcp or reason not in ("cold", "scope", "short", "unsupported")),
                "inconsistent session hit")
        end = (body_end - 1) // 16 * 16
        points = [p for p in (end, end-16)[:slots] if p > 16]
        if reason in ("memory", "unsupported"):
            points = []
        else:
            require((reason == "short") == (not points), "inconsistent session length")
        require([newest, second] == points + [0]*(2-len(points))
                and size == len(points)*SESSION_BYTES, "inconsistent session checkpoints")
        return dict(lcp=lcp, skipped=skipped, points=points, bytes=size, reason=reason)

    def decode(self, ids, limit, scores, *, wide=True, show=None, progress=None, session=None,
               drafter=None, guide=False):
        valid_question(ids, limit)
        require(not guide or session is not None, "public guide requires session")
        if session is not None:
            valid_session(session, len(ids))
            # Full wire logs include the scope and prompt IDs, even on legacy fallback.
            require(self.log is None, "session cache requires wire logging disabled")
        if limit > LEGACY[1] or len(ids)+limit-1 > LEGACY[0]:
            ctx, output = self.limits()
            require(limit <= output and len(ids)+limit-1 <= ctx, "question bounds")
        draft = None
        if drafter is not None:
            self.ask("Q4 DRAFT", "Q4 DRAFT 1 3")
            draft = _Draft(drafter)
            prime = getattr(drafter, "prime", None)
            if prime is not None:
                prime(list(ids))
        ask = "Q4 DRAFT ASK" if draft else "Q4 ASK"
        cmd = f"{ask} {limit} {int(scores)} " + " ".join(map(str,ids))
        # A reservation applies only to the very next ASK on this connection.
        # Finish all capability/limit queries first. Never replay a failed ASK.
        reserved = session is not None and self.session_supported()
        if reserved:
            scope, body_end, slots = session
            guide = guide and public_guide(ids, body_end) and self.guide_state() is not None
            extra = " GUIDE" if guide else ""
            self.ask(f"Q4 SESSION USE {scope} {body_end} {slots}{extra}", "Q4 SESSION READY")
        start = time.monotonic()
        self.ask(cmd, f"Q4 START {len(ids)} {limit}")
        for pos in range(len(ids)-1):
            self.line(f"Q4 INPUT {pos}")
            if progress is not None:
                progress()
        predictions = []
        stamps = []
        for pos in range(len(ids)-1, len(ids)+limit-1):
            response = self.line()
            received = time.monotonic()
            m = re.fullmatch(r"Q4 TOKEN (\d+) (\d+) (\d+) ([0-9a-f]{8}) ([0-9a-f]{8})", response)
            require(m, f"invalid token frame {response[:90]!r}")
            step, a, b, u, v = m.groups()
            a, b = int(a), int(b)
            require(int(step)==pos and a!=b and max(a,b)<VOCAB, "invalid token IDs")
            x, y = map(as_float, (u,v))
            require(math.isfinite(x) and math.isfinite(y) and (x>y or x==y and a<b), "ranking")
            predictions.append((a,b,u,v))
            stamps.append(received-start)
            if a in EOG:
                break
            if show:
                show(a)
            if draft:
                draft.committed(self, pos+1, predictions, limit-len(predictions))
        ended = predictions[-1][0] in EOG
        line = self.line()
        total = time.monotonic()-start
        match = re.fullmatch(r"Q4 END (\d+) ([01]) (\d+)", line)
        require(match and int(match[1])==len(predictions) and int(match[2])==ended,
                "bad completion")
        calls = int(match[3])
        require((calls>0)==bool(wide), "vector call count")
        data = bytearray()
        if scores:
            for offset in range(0,VOCAB,512):
                row = self.line(record=False)
                prefix = f"Q4 SCORES {offset} "
                n = min(VOCAB-offset,512)
                require(row.startswith(prefix) and re.fullmatch("[a-f0-9]{"+str(8*n)+"}",row[len(prefix):]),
                        "score row")
                for value, in struct.iter_unpack(">I",bytes.fromhex(row[len(prefix):])):
                    data.extend(struct.pack("<I",value))
            require(top_two(data)==predictions[0],"score dump and emitted token differ")
        self.line("Q4 DONE")
        result = dict(input=ids,limit=limit,tokens=predictions,eog=ended,received_s=stamps,
                      total_s=total,calls=calls,ask_s=start,done_s=time.monotonic())
        if reserved:
            result["session"] = self.session_last(len(ids), body_end, slots, guide=guide)
        if draft and draft.error is not None:
            raise draft.error
        return result, data


@contextlib.contextmanager
def client(timeout=90, log=None):
    # Accept exactly the expected peer, only on the private cabled address.
    with socket.socket() as s:
        s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR,1)
        s.bind(ADDRESS)
        s.listen(1)
        s.settimeout(timeout)
        conn, remote = s.accept()
        with conn:
            require(remote[0]==PEER, "unexpected peer")
            conn.settimeout(180)
            conn.setsockopt(socket.IPPROTO_TCP,socket.TCP_NODELAY,1)
            with contextlib.closing(Channel(conn,log)) as q:
                yield q
                q.ask("DETACH","DETACHED")


def transfer(folder, log, timeout):
    digests=MANIFEST.read_bytes()
    require(len(digests)==32*COUNT,"wrong page manifest size")
    t0=time.monotonic()
    first=0
    # A broken TCP connection never promotes a partial page. A new socket
    # asks the same running image where to resume. Do not retry failures of
    # the checksum, protocol, CPU guard, memory allocation or input files.
    for attempt in range(4):
        try:
            with client(timeout,log) as q:
                n,cpu,_=q.hello()
                require(n>=first,"lost verified RAM chunks")
                first=n
                print("memory before",q.memory(n),flush=True)
                print(f"starting at page {n}/{COUNT}",flush=True)
                for i in range(n,COUNT):
                    q.upload(i,page(folder,i,digests))
                    first=i+1
                    elapsed=time.monotonic()-t0
                    size=min(first*CHUNK,TOTAL)
                    if first%10==0 or first==COUNT or i==n:
                        print(f"stored {first}/{COUNT} {size}/{TOTAL} bytes in {elapsed:.3f}s",flush=True)
                q.state(cpu)
                require(q.status()==(COUNT,1,1),"incomplete transfer")
                print("memory after",q.memory(COUNT),flush=True)
            return
        except (ConnectionError,EOFError,TimeoutError) as e:
            if attempt==3:
                raise
            print(f"disconnected at page {first}, verifying resume point, {type(e).__name__}",flush=True)
