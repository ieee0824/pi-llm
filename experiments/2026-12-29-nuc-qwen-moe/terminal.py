"""Mac text client for the resident CPU-only Qwen4 image. No upload or reset."""
import argparse
import codecs
from contextlib import contextmanager
from functools import cache
import io
from pathlib import Path
import re
import struct
import sys

sys.path.insert(0,str(Path(__file__).resolve().parent))
from measure import vocab, timing
from channel import MAX_CTX, MAX_OUTPUT, client, COUNT, VOCAB, EOG, valid_question, valid_session
from layout import require

DEFAULT_PLAN = 'pfast'
DEFAULT_PREFILL = 'pair4'
Q8_IMPL = ("pfast", "vfast", "tfast", "ffast", "tvfast", "fvfast")
JOINT = tuple(prefix + plan for plan in Q8_IMPL for prefix in ("r-", "j-"))
EXPERT_GROUPS = ("g-tvfast", "p-tvfast", "kg-tvfast", "kp-tvfast")
EXPERT_PLANS = ("k-tvfast", *EXPERT_GROUPS)
# Keep the 23 pre-DECODE options explicit for offline replay of older images.
Q8_PLANS = (*Q8_IMPL, *JOINT, *EXPERT_PLANS)
DECODE_PLANS = tuple(p+"-tvfast" for p in ("z","b","zb","h","zh","bh","x2","x"))
STREAM_PLANS = tuple(p+"-tvfast" for p in ("d16","w16","u16","du16","wu16"))
DENSE_PLANS = tuple(f"{p}-{x}-tvfast" for p in ("fc", "bc")
                    for x in ("x", "u16", "du16", "wu16"))
LINE_PREFIXES = ("co", "ar", "car", "nt", "nt-co", "nt-ar", "nt-car")
LINE_PLANS = {f"{flag}-{base}": (flag, base) for flag in LINE_PREFIXES
              for base in ("x-tvfast", *STREAM_PLANS, *DENSE_PLANS)}
STRIDE_PREFIXES = ("q3", "q4", "qs", "qp")
STRIDE_PLANS = {f"{tag}-{base}": base for tag in STRIDE_PREFIXES
                for base in ("x-tvfast", *STREAM_PLANS, *DENSE_PLANS, *LINE_PLANS)
                if LINE_PLANS.get(base, ("",))[0] in ("", "ar", "nt", "nt-ar")}
EMIT_PLANS = {"tx-"+p: p for p in (*DENSE_PLANS, *LINE_PLANS, *STRIDE_PLANS)
              if p.endswith(("fc-du16-tvfast", "bc-du16-tvfast"))}
SINGLE_PLANS = (*DECODE_PLANS, *STREAM_PLANS, *DENSE_PLANS, *LINE_PLANS, *STRIDE_PLANS, *EMIT_PLANS)
ALL_PLANS = (*Q8_PLANS, *SINGLE_PLANS)
# Only independent confirmations can change these per-revision defaults.
Q8_DEFAULT = ("tvfast", "proj4")
JOINT_DEFAULT = ("tvfast", "proj4")
BLOCK_DEFAULT = ("tvfast", "both4")
EXPERT_DEFAULT = ("kp-tvfast", "both4")
MIX_DEFAULT = ("kp-tvfast", "mix4")
DECODE_DEFAULT = ("x-tvfast", "mix4")
# Highest preference first. A mode here may use only already-built views.
RESIDENT_PLANS = ("nt-ar-bc-du16-tvfast", "fc-du16-tvfast")
# Verified on the NUC against 4/0, including full scores and routing.
# See experiments/2027-01-01-nuc-qwen4-input/holdout.json.
INPUT_DEFAULT = (16, 127)
MIX_PREFILL = ("mixq4", "mixb4", "mix4")
BLOCK_PREFILL = ("share4", "quad4", "both4")
EXTRA_PREFILL = ("qkv4", "proj4", *BLOCK_PREFILL, *MIX_PREFILL)
PREFILL = ("off","order2","order4","reuse2","reuse4","pair2","pair4", *EXTRA_PREFILL)
SPEC_MODES = ("off", "pair", "auto", "strict")
# Older SMP 2 guests do not have the shared Q8 offset or prefix support.
SEEDED = {"sfast":"pfast", "s8fast":"p8fast", "srfast":"rfast"}
PACKED = frozenset((*SEEDED, *ALL_PLANS, "p8", "p16", "pall", "prows", "pgates", "pfast", "p8fast", "p16fast", "rfast"))
ACTIVATIONS = frozenset(("hc", "silu", "gates", "fast"))
PLANS = frozenset(("base", "rows", "cached", "dense", "swap", "gdn", "kv", "quant",
                   "experts", "no-gdn", "no-kv"))
PANEL_BYTES = 2_585_591_808
PANEL_COUNT = 415
PACK_RECEIPT = f"Q4 PACK {PANEL_BYTES} {PANEL_COUNT}"
ROUTER_BYTES = 41_943_040
EXPERT_BYTES = 18_622_709_760
DENSE_BYTES = 351_797_248
LINE_BYTES = 2_233_794_560


def layouts(plan):
    """Derived bytes needed by a specific mode. Original weights stay intact."""
    plan = EMIT_PLANS.get(plan, plan)
    plan = STRIDE_PLANS.get(plan, plan)
    plan = LINE_PLANS.get(plan, ("", plan))[1]
    stem = plan.split("-")[-2] if plan in SINGLE_PLANS else ""
    return (ROUTER_BYTES if stem in ("u16", "du16", "wu16") else 0,
            EXPERT_BYTES if stem in ("d16", "w16", "du16", "wu16") else 0,
            DENSE_BYTES if plan in DENSE_PLANS else 0)


def line_size(plan):
    plan = EMIT_PLANS.get(plan, plan)
    flags = LINE_PLANS.get(plan, ("", plan))[0]
    return LINE_BYTES if flags.split("-")[-1] in ("co", "car") else 0


def supports_extra(ask, plan):
    """Accept a missing extension only as a signal to try an older default."""
    compute = EMIT_PLANS.get(plan, plan)
    anchor = STRIDE_PLANS.get(compute, compute)
    layout = LINE_PLANS.get(anchor, ("", anchor))[1]
    for name, needed in (("STREAM", layout in (*STREAM_PLANS, *DENSE_PLANS)),
                         ("DENSE", layout in DENSE_PLANS),
                         ("LINE", anchor in LINE_PLANS),
                         ("STRIDE", compute in STRIDE_PLANS),
                         ("EMIT", plan in EMIT_PLANS)):
        if needed:
            cmd = "Q4 " + name
            reply = ask(cmd)
            if reply == "ERROR Q4 command":
                return False
            require(reply == cmd + " 1", f"{name} の機能を確認できません")
    return True


def views_ready(ask, plan):
    """A zero is a valid cold state. Other unrecognized sizes are errors."""
    router, expert, dense = layouts(plan)
    if router or expert:
        cmd = "Q4 STREAM INFO"
        match = re.fullmatch(cmd + f" (0|{ROUTER_BYTES}) (0|{EXPERT_BYTES})", ask(cmd))
        require(match, "専門家の追加配置を確認できません")
        r, e = map(int, match.groups())
        if r < router or e < expert:
            return False
    for key, size in (("DENSE", dense), ("LINE", line_size(plan))):
        if size:
            cmd = f"Q4 {key} INFO"
            reply = ask(cmd)
            if reply == cmd + " 0":
                return False
            require(reply == f"{cmd} {size}", f"{key} の追加配置を確認できません")
    return True


def preferred_decode(q):
    # Limit caching to this read-only handshake. Never cache across connections.
    ask = cache(q.ask)
    for plan in RESIDENT_PLANS:
        if supports_extra(ask, plan) and views_ready(ask, plan):
            return plan, DECODE_DEFAULT[1]
    return DECODE_DEFAULT


def extra_panels(q, plan, prepare):
    """Never construct an unused view. Also accept already resident views."""
    router, expert, dense = layouts(plan)
    size = router + expert + dense + line_size(plan)
    if not prepare:
        require(views_ready(q.ask, plan), "継続生成用の重みの配置が不足しています")
        return size
    if router or expert:
        actions = [k for k, v in (("ROUTERS", router), ("EXPERTS", expert)) if v]
        for key in actions:
            cmd = "Q4 STREAM " + key
            match = re.fullmatch(cmd + f" (0|{ROUTER_BYTES}) (0|{EXPERT_BYTES})", q.ask(cmd))
            require(match, "専門家の追加配置を確認できません")
            r, e = map(int, match.groups())
            require((key == "EXPERTS" or r >= router) and (key == "ROUTERS" or e >= expert),
                    "読み出し用の重みが不足しています")
        require(r >= router and e >= expert, "専門家の配置が変化しました")
    if dense:
        cmd = "Q4 DENSE PACK"
        require(q.ask(cmd) == f"{cmd} {dense}", "BF16の追加配置を確認できません")
    if line_size(plan):
        cmd = "Q4 LINE PACK"
        require(q.ask(cmd) == f"{cmd} {LINE_BYTES}", "Q8の連続配置を確認できません")
    return size


def cpu_mode(q):
    """Read the resident configuration. Only the pre-SMP image lacks MODE."""
    version = q.ask("Q4 SMP")
    if version == "ERROR Q4 command":
        return 0, ("base", 1, 0)
    require(version in ("Q4 SMP 1", "Q4 SMP 2"), "Q4 SMP の応答が不正です")
    level = int(version[-1])
    match = re.fullmatch(r"Q4 MODE ([a-z][a-z0-9-]*) ([124]) ([01])", q.ask("Q4 MODE"))
    require(match, "Q4 MODE の応答が不正です")
    plan, width, audit = match.groups()
    require((plan in PLANS or (level == 2 and plan in PACKED | ACTIVATIONS))
            and (plan != "base" or width == "1") and (plan not in (*JOINT, *EXPERT_PLANS, *SINGLE_PLANS) or width == "4"),
            "未対応のCPU設定です")
    return level, (plan, int(width), int(audit))


def header_state(q, command=""):
    line = q.ask("Q4 PREFIX" + (" " + command if command else ""))
    if line == "ERROR Q4 command":
        return None
    match = re.fullmatch(r"Q4 PREFIX ([01]) ([01]) (0|16) (0|66813952)", line)
    require(match, "共通部分の状態を確認できません")
    enabled, ready, skipped, size = map(int, match.groups())
    require(ready == bool(size) and (not skipped or ready)
            and (not command or bool(enabled) == (command == "ON")), "共通部分の状態が不正です")
    return enabled, ready, skipped, size


def prompt_groups(q, method=None):
    if method is not None:
        require(method in PREFILL, "未対応の入力方式です")
    line = q.ask("Q4 PREFILL" + (" " + method if method else ""))
    if line == "ERROR Q4 command":
        return None
    m = re.fullmatch(r"Q4 PREFILL ([a-z0-9]+) (0|[1-9][0-9]{0,3}) (0|[1-9][0-9]{0,3})", line)
    require(m and m[1] in PREFILL, "入力方式の応答が不正です")
    name, two, four = m[1], int(m[2]), int(m[3])
    require(2*two+4*four < MAX_CTX and (not four or name.endswith("4"))
            and (not two or name != "off") and (not name.endswith("4") or two <= 1)
            and (method is None or (method == name and two == four == 0)), "入力の分担数が不正です")
    return name, two, four


def q8_selection(q, requested=None, method=None):
    """Negotiate capabilities before asking the guest to change any state."""
    support = q.ask("Q4 Q8")
    if support == "ERROR Q4 command":
        require(requested in (None, "pfast") and method not in EXTRA_PREFILL,
                "新しいQ8方式には対応するEFIが必要です")
        return DEFAULT_PLAN, method or DEFAULT_PREFILL
    require(support == "Q4 Q8 1", "Q8機能を確認できません")
    joint = q.ask("Q4 JOINT")
    require(joint in ("ERROR Q4 command", "Q4 JOINT 1"), "行列のまとめ処理を確認できません")
    selected, prefill = Q8_DEFAULT
    blocks = experts = mixer = False
    if joint == "Q4 JOINT 1":
        reply = q.ask("Q4 BLOCK4")
        require(reply in ("ERROR Q4 command", "Q4 BLOCK4 1"), "4位置のまとめ処理を確認できません")
        blocks = reply == "Q4 BLOCK4 1"
        selected, prefill = BLOCK_DEFAULT if blocks else JOINT_DEFAULT
        if blocks:
            reply = q.ask("Q4 EXPERT")
            require(reply in ("ERROR Q4 command", "Q4 EXPERT 1"), "専門家のまとめ処理を確認できません")
            experts = reply == "Q4 EXPERT 1"
            if experts:
                reply = q.ask("Q4 MIXER")
                require(reply in ("ERROR Q4 command", "Q4 MIXER 1"), "HC のまとめ処理を確認できません")
                mixer = reply == "Q4 MIXER 1"
                selected, prefill = MIX_DEFAULT if mixer else EXPERT_DEFAULT
    require(mixer or method not in MIX_PREFILL, "HC のまとめ処理には対応するEFIが必要です")
    require(blocks or method not in BLOCK_PREFILL, "この入力方式には4位置対応版のEFIが必要です")
    if mixer and requested is None:
        reply = q.ask("Q4 DECODE")
        require(reply in ("ERROR Q4 command", "Q4 DECODE 1"), "継続生成の機能を確認できません")
        if reply == "Q4 DECODE 1":
            selected, prefill = preferred_decode(q)
    plan = requested or selected
    if requested and plan in SINGLE_PLANS:
        require(mixer and q.ask("Q4 DECODE") == "Q4 DECODE 1",
                "継続生成用の方式には対応するEFIが必要です")
        require(supports_extra(q.ask, plan), "選択した継続生成方式には対応するEFIが必要です")
    require(plan in ALL_PLANS and (plan not in JOINT or joint == "Q4 JOINT 1"),
            "行列のまとめ処理には対応するEFIが必要です")
    require(experts or plan not in EXPERT_PLANS, "この方式には専門家のまとめ処理に対応したEFIが必要です")
    prefill = method or prefill
    if plan in (*EXPERT_GROUPS, *SINGLE_PLANS) and prefill not in ("share4", "both4", *MIX_PREFILL):
        require(not requested, "専門家のまとめ処理には share4、both4 または HC の入力方式が必要です")
        plan = BLOCK_DEFAULT[0]
    return plan, prefill


def projection_settings(q):
    reply = q.ask("Q4 OPT")
    if reply == "ERROR Q4 command":
        return None
    match = re.fullmatch(r"Q4 OPT ([0-2]) ([0-7](?:[0-7]{5})?)", reply)
    require(match, "VとQ8の設定を確認できません")
    return match.groups()


def spec_setting(q):
    reply = q.ask("Q4 SPEC")
    if reply == "ERROR Q4 command":
        return None
    m = re.fullmatch(r"Q4 SPEC ([0-5])", reply)
    require(m, "先読み設定を確認できません")
    return int(m[1])


@contextmanager
def question_spec(q, previous, requested):
    """Change SPEC around decode, outside its SESSION USE / ASK sequence."""
    if previous == requested:
        yield
        return

    def select(mode):
        cmd = f"Q4 SPEC {mode}"
        require(q.ask(cmd) == cmd, "先読み設定の切り替えを確認できません")

    try:
        select(requested)
        yield
    except (OSError, EOFError, KeyboardInterrupt):
        # No resync or replay on a broken or interrupted socket.
        raise
    except Exception:
        # Preserve the original failure if the guest is no longer responsive.
        try:
            select(previous)
        except (OSError, EOFError, ValueError):
            pass
        raise
    else:
        select(previous)


def prefer_large_projections(q):
    # Changing OPT discards the guest's session. Leave experiments and
    # existing checkpoints alone, and never send setters to legacy images.
    if projection_settings(q) != ("2", "0"):
        return
    if q.ask("Q4 QSA") != "Q4 QSA 7" or q.ask("Q4 SESSION LAST") != "ERROR Q4 session":
        return
    cmd = "Q4 OPT 2 770000"
    require(q.ask(cmd) == cmd and projection_settings(q) == ("2", "770000"),
            "Q8の行列分割を確認できません")


def input_plan(q):
    line = q.ask("Q4 BATCH")
    if line == "ERROR Q4 command":
        return None
    m = re.fullmatch(r"Q4 BATCH (4|8|16) (0|[1-9][0-9]{0,2})", line)
    require(m and int(m[2]) < 192, "入力処理の設定を確認できません")
    return int(m[1]), int(m[2])


def prefer_input_plan(q):
    # Like OPT, a changed input configuration invalidates saved positions.
    # Never evict another session or overwrite an explicitly tuned plan.
    if INPUT_DEFAULT is None or input_plan(q) != (4, 0):
        return
    if (projection_settings(q) != ("2", "770000") or q.ask("Q4 QSA") != "Q4 QSA 7"
            or q.ask("Q4 SESSION LAST") != "ERROR Q4 session"):
        return
    width, flags = INPUT_DEFAULT
    # The original BATCH guest supported flags 0..63 only. Its accelerator
    # plan is still usable when paired streaming is unavailable.
    if flags >= 64 and q.guide_state() is None:
        flags &= 63
    cmd = f"Q4 BATCH {width} {flags}"
    require(q.ask(cmd) == cmd and input_plan(q) == (width, flags), "入力処理の設定が一致しません")


def configure(q, threads=None, baseline=False, *, q8=None, prefill=None, auto_opt=False):
    """Select a generation mode without disturbing a legacy session by default."""
    automatic = auto_opt and q8 is None and prefill is None
    level, current = cpu_mode(q)
    require(not q8 or (level == 2 and not baseline and threads in (None, 4)),
            "Q8方式の指定には4スレッド対応のEFIが必要です")
    if level < 2:
        require(threads in (None, 1), "2・4スレッドの指定には Q4 SMP 2 が必要です")
        if threads is None and not baseline:
            return level, prefill
    target = ("base", 1, 0) if baseline or level < 2 else (DEFAULT_PLAN, threads or 4, 0)
    plan, width, _ = target
    if level == 2 and width == 4 and (plan == "pfast" or q8):
        plan, prefill = q8_selection(q, q8, prefill)
        target = (plan, width, 0)
    if plan in SEEDED and header_state(q) is None:
        plan = SEEDED[plan]
        target = (plan, width, 0)
    if plan in PACKED:
        # The first request builds the workspace. Later ones verify it cheaply.
        require(q.ask("Q4 PACK") == PACK_RECEIPT, "重みの配置を確認できません")
        extra_panels(q, plan, prepare=q8 is not None)
    if current != target:
        cmd = f"Q4 MODE {plan} {width} 0"
        require(q.ask(cmd) == cmd, "CPU設定の切り替えを確認できません")
    if automatic and target == ("nt-ar-bc-du16-tvfast", 4, 0) and prefill == "mix4":
        prefer_large_projections(q)
        prefer_input_plan(q)
    return level, prefill


def display(text):
    # Treat generated bytes as text only. Strip no printable code but
    # prevent terminal controls from changing the display or clipboard.
    return "".join(c if c in "\n\t" or c.isprintable() else ascii(c)[1:-1] for c in text)


def vocabulary():
    require(set(map(int,vocab("eog").split()))==EOG,"unexpected stop IDs")
    stream=io.BytesIO(vocab("pieces"))
    pieces=[]
    for _ in range(VOCAB):
        (n,)=struct.unpack("<I",stream.read(4))
        piece=stream.read(n)
        require(n<=8192 and len(piece)==n,"bad token piece")
        pieces.append(piece)
    require(not stream.read(1),"extra token pieces")
    return pieces


def encode_question(prompt,limit):
    require(prompt.strip() and len(prompt.encode())<262144,"question length")
    ids=list(map(int,vocab("encode",prompt.encode()).split()))
    valid_question(ids,limit)
    return ids


class OpenCodeLink:
    """One private launcher, serialized by the HTTP server's board lock."""
    def __init__(self, timeout=10):
        self.timeout = timeout
        self._open = self._busy = False
        self._owner = self._channel = self._hello = None

    def __enter__(self):
        require(not self._open, "OpenCode link already open")
        self._open = True
        return self

    def __exit__(self, *error):
        self._open = False
        if error[0] is not None or self._channel is None:
            self._close(*error)
            return
        try:
            self._channel.sock.settimeout(self.timeout)
            self._close(*error)
        except (EOFError, OSError):
            # The guest may already have closed an idle socket. There is
            # no outstanding request here. Do not reconnect just to detach.
            self._close(*sys.exc_info())

    def _close(self, *error):
        owner = self._owner
        self._owner = self._channel = self._hello = None
        if owner is not None:
            # client() sends DETACH only on normal exit. Never write another
            # command to a socket which may have unread reply frames.
            owner.__exit__(*error)

    def _probe(self, timeout):
        q = self._channel
        pages, state, wide = self._hello
        previous = q.sock.gettimeout()
        try:
            # Bound an idle check without shortening the inference timeout.
            q.sock.settimeout(timeout)
            q.ask("PING", "PONG")
            q.state(state)
            require(q.status() == (pages, wide, 1), "モデルの常駐状態が変わりました")
        finally:
            q.sock.settimeout(previous)

    @contextmanager
    def connection(self, timeout=None):
        require(self._open and not self._busy, "OpenCode link closed or busy")
        timeout = self.timeout if timeout is None else timeout
        self._busy = True
        try:
            if self._owner is not None:
                try:
                    self._probe(timeout)
                except (EOFError, OSError):
                    # The guest expires idle connections. Recover only here,
                    # before any request or session reservation is sent.
                    self._close(*sys.exc_info())
            if self._owner is None:
                owner = client(timeout=timeout)
                self._channel = owner.__enter__()
                self._owner = owner
                self._hello = self._channel.hello()
                require(self._hello[0] == COUNT, "Qwen4 upload incomplete")
            yield self._channel, self._hello
        except BaseException:
            self._close(*sys.exc_info())
            raise
        finally:
            self._busy = False


@contextmanager
def connection(link, timeout, log=None):
    if link is not None:
        require(log is None, "OpenCode link requires wire logging disabled")
        with link.connection(timeout=timeout) as pair:
            yield pair
        return
    kwargs = {} if log is None else {"log": log}
    if timeout is not None:
        kwargs["timeout"] = timeout
    with client(**kwargs) as q:
        yield q, q.hello()


def generate(ids,limit,pieces,emit,*,threads=None,baseline=False,no_prefix=False,prefill=None,
             q8=None,log=None,timeout=None,progress=None,session=None,spec=None,drafter=None,link=None,guide=False):
    valid_question(ids,limit)
    if drafter is not None:
        require(spec is None and not baseline and threads in (None, 4)
                and prefill in (None, "mix4"), "小型モデルの先読みには4スレッドと mix4 が必要です")
        # Leave automatic prefill selection intact for the Q8 projection
        # optimizer. Validate the negotiated method before issuing the ASK.
        if q8 is not None:
            prefill = "mix4"
    requested = None
    if spec is not None:
        require(spec in SPEC_MODES and not baseline and threads in (None, 4)
                and prefill in (None, "mix4"), "先読みには4スレッドと mix4 が必要です")
        requested = SPEC_MODES.index(spec)
    if session is not None:
        valid_session(session, len(ids))
        require(log is None and not baseline and not no_prefix and threads in (None, 4),
                "会話の再利用にはログなしの4スレッド設定が必要です")
    decoder=codecs.getincrementaldecoder("utf-8")(errors="replace")
    def render(t):
        emit(display(decoder.decode(pieces[t])))
    with connection(link, timeout, log) as (channel, (pages, state, wide)):
        require(pages==COUNT,"Qwen4 upload incomplete")
        previous = spec_setting(channel) if spec is not None else None
        require(spec is None or previous is not None, "先読みに対応したEFIが必要です")
        level,prefill=configure(channel,threads,baseline,q8=q8,prefill=prefill,auto_opt=log is None)
        header = groups = None
        if level == 2 and not baseline and threads in (None, 4):
            header = header_state(channel, "OFF" if no_prefix else "ON")
            if header is not None:
                groups = prompt_groups(channel, prefill or DEFAULT_PREFILL)
        require(groups is not None or prefill in (None, "off"), "入力のまとめ処理に対応したEFIが必要です")
        # An output callback can fail while frames remain in the socket.
        # For temporary modes, finish reading the reply before restoring SPEC.
        callback_error = None

        def deferred(callback):
            def invoke(*args):
                nonlocal callback_error
                if callback_error is None:
                    try:
                        callback(*args)
                    except Exception as exc:
                        callback_error = exc
            return invoke

        if previous != requested or drafter is not None:
            render = deferred(render)
            if progress is not None:
                progress = deferred(progress)
        options = {} if progress is None else {"progress": progress}
        if session is not None:
            options["session"] = session
            if guide:
                options["guide"] = True
        if drafter is not None:
            options["drafter"] = drafter
        if spec is not None or drafter is not None:
            require(groups and groups[0] == "mix4", "先読みには mix4 が必要です")
        with question_spec(channel, previous, requested):
            result,_=channel.decode(ids,limit,False,wide=wide,show=render,**options)
        if drafter is not None:
            result["draft"] = spec_counts(channel)
        if header is not None:
            header = header_state(channel)
            require(header is not None and header[0] == int(not no_prefix)
                    and header[2] < len(ids) and (not no_prefix or not header[2]),
                    "共通部分の設定が変化しました")
        if groups is not None:
            method = groups[0]
            # A session reservation replaces, never augments, the fixed header.
            # On older guests decode falls back to ordinary header accounting.
            receipt = result.get("session")
            require(receipt is None or header[2] == 0, "会話と固定部分の重複がありました")
            skipped = receipt["skipped"] if receipt is not None else header[2]
            remaining = len(ids)-1-skipped
            fours, rest = divmod(remaining,4) if method.endswith("4") else (0,remaining)
            twos = rest//2 if method!="off" else 0
            require(prompt_groups(channel)==(method,twos,fours), "入力の分担数が一致しません")
        channel.state(state)
    if callback_error is not None:
        raise callback_error
    emit(display(decoder.decode(b"",final=True)))
    return result,header


def clear_session(timeout=10, *, link=None):
    """Release only the conversation checkpoints; False means legacy EFI."""
    with connection(link, timeout) as (q, (pages, state, wide)):
        require(pages == COUNT, "Qwen4 upload incomplete")
        cleared = q.clear_session()
        q.state(state)
        require(q.status() == (COUNT, wide, 1), "モデルの常駐状態が変わりました")
        return cleared


def ask(prompt,limit,pieces,*,threads=None,baseline=False,no_prefix=False,prefill=None,q8=None,log=None,spec=None):
    ids=encode_question(prompt,limit)
    result,header=generate(ids,limit,pieces,lambda text:print(text,end="",flush=True),
                           threads=threads,baseline=baseline,no_prefix=no_prefix,prefill=prefill,q8=q8,log=log,spec=spec)
    print(flush=True)
    t=timing(result)
    speed="—" if t["tps"] is None else f'{t["tps"]:.2f}'
    suffix = f"　共通 {header[2]} 個を再利用" if header and header[2] else ""
    print(f'初回 {t["first_s"]:.2f} 秒　継続 {speed} tok/s　表示 {t["visible"]} 個{suffix}',file=sys.stderr)
    return result


def clear_prefix():
    """Discard only the optional fixed-header snapshot, never the resident weights."""
    with client() as q:
        pages, state, wide = q.hello()
        require(pages == COUNT, "Qwen4 upload incomplete")
        level, _ = cpu_mode(q)
        require(level == 2 and header_state(q) is not None, "共通部分の保存に対応したEFIが必要です")
        require(header_state(q, "CLEAR") == (0, 0, 0, 0), "共通部分を消去できません")
        q.state(state)
        require(q.status() == (COUNT, wide, 1), "モデルの常駐状態が変わりました")
    print("固定のヘッダーと対応するツール説明の保存領域を解放しました。モデルはRAMに残っています。")


def last_counts(q, name, size):
    command = f"Q4 {name} LAST"
    line = q.ask(command)
    if line == "ERROR Q4 no stats":
        return None
    # Up to 80 mixer projections per position, including speculative work.
    digits = 7 if name == "BATCH" else 6 if name in ("MIXER", "EXPERT") else 5
    require(re.fullmatch(command + rf"(?: (?:0|[1-9][0-9]{{0,{digits}}})){{{size}}}", line),
            f"{name} の集計が不正です")
    return tuple(map(int, line.split()[3:]))


def spec_counts(q):
    counts = last_counts(q, "SPEC", 4)
    require(counts is not None, "先読みの集計を確認できません")
    pairs, quads, proposed, accepted = counts
    require(proposed == pairs + 3*quads and accepted <= proposed
            and pairs + quads + accepted < MAX_OUTPUT, "先読みの集計が不正です")
    return counts


def input_counts(q, groups, settings):
    """PREFILL retains equivalent quads. BATCH counts physical traversals."""
    if settings is None or not groups or groups[0] != "mix4":
        return None
    counts = last_counts(q, "BATCH", 6)
    if counts is None:
        return None
    width, flags = settings
    eight, sixteen, sends, exact, packed, offsets = counts
    _, twos, fours = groups
    positions = 2*twos + 4*fours
    require(sends < MAX_CTX and (width >= 8 or not eight) and (width >= 16 or not sixteen)
            and 2*eight + 4*sixteen <= fours and exact <= 80*positions
            and packed <= 320*positions and offsets <= 140*4*fours
            and (flags & 8 or not exact) and (flags & (16|64|128) or not packed)
            and (flags & 32 or not offsets), "入力処理の集計が不正です")
    return counts


def batch_status(q, plan, groups, spec=None, actual=None):
    """Inspect only the counters supported by the currently active modes."""
    if not groups:
        return []
    method, twos, fours = groups
    if method == "mix4" and spec is not None:
        # Expert and HC work includes rejected proposals. PREFILL does not.
        twos += spec[0]
        fours += spec[1]
    batches, positions = twos + fours, 2*twos + 4*fours
    info = []
    if plan in JOINT:
        counts = last_counts(q, "JOINT", 3)
        if counts is not None:
            prepared, bundles, saved = counts
            require(0 < bundles <= 51*MAX_CTX and bundles <= saved <= 2*bundles
                    and prepared > 0 and prepared+saved <= 303*MAX_CTX, "Q8 の入力変換数が不正です")
            label = "入力と作業指示を共用" if plan.startswith("j-") else "入力を共用"
            info.append(f"前回の複数行列　{bundles:,} 組で{label}　入力変換を {saved:,} 回削減")
    if plan in (*EXPERT_GROUPS, *SINGLE_PLANS) and method in ("share4", "both4", *MIX_PREFILL):
        counts = last_counts(q, "EXPERT", 3)
        if counts is not None:
            jobs, n, pairs = counts
            # HC still processes quartets. Experts run once per full
            # traversal, but verification remains paired or four-wide.
            extra = actual[0] + 3*actual[1] if actual else 0
            require(jobs == 40*(batches-extra) and n == 40*positions and pairs <= 4*n,
                    "専門家の組数が不正です")
            label = "2 位置ずつ同時" if plan in ("p-tvfast", "kp-tvfast", *SINGLE_PLANS) else "同じ CPU で順次"
            info.append(f"前回の専門家　同じ ID の {pairs:,} 組を {label}に計算")
    if method in MIX_PREFILL:
        counts = last_counts(q, "MIXER", 4)
        if counts is not None:
            expected = (80*batches, 80*positions)
            require(counts[:2] == (expected if method != "mixb4" else (0, 0))
                    and counts[2:] == (expected if method != "mixq4" else (0, 0)),
                    "HC の集計が不正です")
            q8, _, bf16, _ = counts
            info.append(f"前回の HC　Q8 で {q8:,} 回、BF16 で {bf16:,} 回の行列処理を集約")
    return info


def status():
    with client() as q:
        n,_,wide=q.hello()
        context, output = q.limits()
        level,(plan,width,audit)=cpu_mode(q)
        mem=q.memory(n)
        if level == 2:
            packed = q.ask("Q4 PACKED")
            ready = packed == f"Q4 PACKED {PANEL_BYTES} {PANEL_COUNT}"
            require(ready or packed == "Q4 PACKED 0 0", "追加配置のサイズが不正です")
            require((not ready or n == COUNT) and (plan not in PACKED or ready),
                    "重みとCPU設定が一致しません")
            extra = extra_panels(q, plan, False)
            header = header_state(q)
            require(header is not None or plan not in SEEDED, "方式とEFIが一致しません")
            groups = prompt_groups(q) if header is not None else None
            require(not groups or groups[0]=="off" or (width == 4 and (
                    plan in ALL_PLANS or (plan == "sfast" and groups[0] not in EXTRA_PREFILL))),
                    "入力方式とCPU設定が一致しません")
            spec = spec_setting(q) if context == MAX_CTX else None
            counts = spec_counts(q) if spec is not None else None
            setting = input_plan(q) if plan == "nt-ar-bc-du16-tvfast" else None
            public = q.guide_state() if setting is not None else None
            indexed = public is not None and q.indexed_sessions()
            actual = input_counts(q, groups, setting)
            batches = batch_status(q, plan, groups, counts, actual)
            opt = projection_settings(q) if plan == "nt-ar-bc-du16-tvfast" else None
    state="生成可能" if n==COUNT else "転送待ち"
    print(f"Qwen4-35B-A3B  {state}  {n}/{COUNT}  VNNI {wide}")
    print(f"コンテキスト {context:,}位置  最大出力 {output:,}トークン")
    version=f"SMP {level}" if level else "従来版"
    print(f"CPU {width}スレッド  方式 {plan}  {version}  詳細検査 {'あり' if audit else 'なし'}")
    print(f"重み {mem['model_bytes']/(1<<30):.3f} GiB  "
          f"UEFIの空き {mem['free_bytes']/(1<<30):.3f} GiB")
    if level == 2:
        if ready:
            active = "使用中" if plan in PACKED else "待機中"
            print(f"重みの追加配置 {PANEL_BYTES/(1<<30):.3f} GiB  {PANEL_COUNT}行列  {active}")
            if extra:
                print(f"継続生成用に使用中の追加配置 {extra/(1<<30):.3f} GiB")
        else:
            print("重みの追加配置なし")
        if header is not None:
            enabled, cached, skipped, size = header
            print(f"共通部分の再利用 {'有効' if enabled else '無効'}  "
                  f"{size/(1<<20):.2f} MiB  前回 {skipped} 個")
        if public is not None:
            print("OpenCode固定説明の256トークン  " + ("保存済み" if public else "未保存"))
            print("会話の長文用索引  " + ("先頭から保持" if indexed else "要求の長さに応じて切り替え"))
        if setting is not None:
            print(f"入力処理の設定  最大{setting[0]}位置  フラグ{setting[1]}")
        if actual is not None:
            eights, sixteens, sends = actual[:3]
            fours = groups[2] - 2*eights - 4*sixteens
            print(f"入力の計算方式 {groups[0]}  前回 2位置×{groups[1]}組、4位置×{fours}組、"
                  f"8位置×{eights}組、16位置×{sixteens}組  進捗送信{sends:,}回")
        elif groups is not None:
            print(f"入力の計算方式 {groups[0]}  前回 2位置×{groups[1]}組、4位置×{groups[2]}組")
        if opt is not None:
            print(f"Vの選択方式 {opt[0]}  Q8の行列分割 {opt[1]}")
        if spec is not None:
            name = (*SPEC_MODES, "診断2位置", "診断4位置")[spec]
            pairs, quads, proposed, accepted = counts
            print(f"先読み設定 {name}  前回 2位置×{pairs}組、4位置×{quads}組  候補{proposed}個中{accepted}個採択")
        for line in batches:
            print(line)


def main():
    p = argparse.ArgumentParser(
        prog="NUC-Qwen4.command",
        description="NUCのRAMにあるQwen4に質問します。無指定で対話を開始します。",
        formatter_class=argparse.RawDescriptionHelpFormatter,
        epilog=(
            "4スレッドの行列計算（--q8）\n"
            f"  基本       {' '.join(Q8_IMPL)}\n"
            f"  入力共用   {' '.join(JOINT[::2])}\n"
            f"  指示も共用 {' '.join(JOINT[1::2])}\n"
            f"  専門家     {' '.join(EXPERT_PLANS)}\n"
            f"  継続生成   {' '.join(DECODE_PLANS)}\n"
            f"  専門家配置 {' '.join(STREAM_PLANS)}\n"
            f"  BF16変換   {' '.join(DENSE_PLANS)}\n"
            "  16行の専門家配置を選ぶと初回に約17.34 GiBを追加で使用します。\n\n"
            f"  追加設定   {' '.join(LINE_PREFIXES)} を x-tvfast、専門家配置、BF16変換の前に付けます。\n"
            "  例は --q8 nt-car-x-tvfast。co と car は連続配置に約2.08 GiBを追加します。\n\n"
            f"  Q8試験用   {' '.join(STRIDE_PREFIXES)} を先頭に付けます。co や car との併用はできません。\n\n"
            "  送信試験用 fc-du16-tvfast、bc-du16-tvfast の系統に tx- を前置します。\n\n"
            "入力の処理（--prefill）\n"
            f"  基本       {' '.join(v for v in PREFILL if v not in EXTRA_PREFILL)}\n"
            f"  射影と共有 {' '.join(v for v in EXTRA_PREFILL if v not in MIX_PREFILL)}\n"
            f"  残差の混合 {' '.join(MIX_PREFILL)}\n\n"
            "省略時はUEFIの対応機能と準備済みの重み配置から選びます。\n"
            f"  p 版で追加配置済み  --q8 {RESIDENT_PLANS[0]} --prefill {DECODE_DEFAULT[1]}\n"
            "  初回に専門家・ルータ・BF16を追加配置するには上の方式を明示します（約17.71 GiB）。\n"
            f"  n 版の既定   --q8 {DECODE_DEFAULT[0]} --prefill {DECODE_DEFAULT[1]}\n"
            f"  m 版の既定   --q8 {MIX_DEFAULT[0]} --prefill {MIX_DEFAULT[1]}\n"
            "  高速化前     --q8 pfast --prefill pair4\n"
            "専門家を組にするには share4、both4、残差の混合のいずれかが必要です。\n"
            "方式の詳細は nuc/QWEN4.md を参照してください。"
        ),
    )
    p.add_argument("--limit",type=int,help="最大予測数（既定64、上限1024）")
    inspect=p.add_mutually_exclusive_group()
    inspect.add_argument("--status",action="store_true",help="CPU・メモリ・前回の行列処理を確認して終了")
    inspect.add_argument("--clear-prefix",action="store_true",help="固定のヘッダーと対応するツール説明の保存領域を解放して終了")
    cpu=p.add_mutually_exclusive_group()
    cpu.add_argument("--threads",type=int,choices=(1,2,4),help="高速版のスレッド数（SMP 2では既定4）")
    cpu.add_argument("--baseline",action="store_true",help="従来の1スレッド方式を使用")
    p.add_argument("--no-prefix", action="store_true", help="共通の先頭16トークンも毎回計算する")
    p.add_argument("--q8", metavar="MODE", choices=ALL_PLANS, help="4スレッドの行列計算方式。追加配置を要求する方式では初回にRAMを使います")
    p.add_argument("--prefill", metavar="MODE", choices=PREFILL, help="4スレッドでの入力処理（off で逐次）")
    p.add_argument("--spec", choices=SPEC_MODES,
                   help="質問ごとの先読み（4スレッド、mix4）。off は逐次、pair は2位置、auto は2・4位置、strict は候補を絞ります")
    p.add_argument("prompt", nargs="?", help="質問文。対話の終了は /detach")
    a=p.parse_args()
    if a.limit is not None:
        require(1<=a.limit<=MAX_OUTPUT,"limit 1..1024")
    if a.q8 and (a.baseline or a.threads in (1,2) or a.status or a.clear_prefix):
        p.error("--q8 は4スレッドの生成に使えます。")
    if a.prefill not in (None, "off") and (a.baseline or a.threads in (1,2)):
        p.error("--prefill のまとめ処理は4スレッドで使えます。")
    if a.spec is not None and (a.baseline or a.threads in (1,2) or a.status or a.clear_prefix
                               or a.prefill not in (None, "mix4")):
        p.error("--spec は4スレッド、mix4 の生成に使えます。")
    if a.clear_prefix:
        if (a.prompt is not None or a.threads or a.baseline or a.prefill is not None
                or a.no_prefix or a.limit is not None):
            p.error("--clear-prefix は単独で指定してください。")
        clear_prefix()
        return
    if a.status:
        if a.prompt is not None:
            p.error("--status と質問は同時に指定できません。")
        status()
        return
    if a.limit is None:
        a.limit = 64
    pieces=vocabulary()
    options = dict(threads=a.threads, baseline=a.baseline, no_prefix=a.no_prefix,
                   prefill=a.prefill, q8=a.q8)
    if a.spec is not None:
        options["spec"] = a.spec
    if a.prompt is not None:
        ask(a.prompt,a.limit,pieces,**options)
        return
    print("Qwen4-35B-A3B　各行が独立した質問です。/detach で終了します。",file=sys.stderr)
    while True:
        try:
            text=input("> ")
        except EOFError:
            return
        if text.strip() in ("/quit","/detach"):
            return
        if text.strip():
            try:
                ask(text,a.limit,pieces,**options)
            except ValueError as e:
                if str(e) not in ("question length", "question bounds"):
                    raise
                print("入力と出力が接続先の上限に収まるよう、質問を短くしてください。",file=sys.stderr)


if __name__=="__main__":
    try:
        main()
    except KeyboardInterrupt:
        print("\n接続を終了しました。",file=sys.stderr)
        sys.exit(130)
    except TimeoutError:
        sys.exit("NUCの応答がありません。電源、直結LAN、他のクライアントの接続を確認してください。")
    except (OSError, EOFError, RuntimeError, ValueError) as e:
        sys.exit("Qwen4を利用できません。"+display(str(e)))
