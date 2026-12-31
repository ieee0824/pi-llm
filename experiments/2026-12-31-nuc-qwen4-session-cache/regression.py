"""Post-benchmark Q4 session regression. Requires an idle, prepared guest.

Run explicitly with --board. Uses the archived 40-token synthetic input.
No model transfer, reboot, chat input, wire log or generated text output.
"""
import argparse
from contextlib import contextmanager
import json
from pathlib import Path
import secrets
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent))
from board import COUNT, METHOD, PLAN, STATE, SUFFIX, bench, client, require, set_mode, terminal


def clear(q):
    require(q.clear_session(), "session clear failed")
    q.ask("Q4 SESSION LAST", "ERROR Q4 session")
    terminal.header_state(q, "CLEAR")
    terminal.header_state(q, "ON")
    set_mode(q, False)
    q.state(STATE)


@contextmanager
def connection(reconnect=False):
    """Return control through a normal DETACH even after a failed assertion."""
    failure = None
    with client(timeout=30) as q:
        ready = False
        try:
            if reconnect:
                # Do not send PING, Q4 CHECK or even a status request here:
                # each would itself cancel a reservation and mask a lingering USE.
                q.line("READY pillm-nuc/1")
            else:
                require(q.hello() == (COUNT, STATE, 1) and q.limits() == (32768, 1024)
                        and q.session_supported(), "missing session guest")
                require(terminal.cpu_mode(q) == (2, (PLAN, 4, 0))
                        and terminal.prompt_groups(q)[0] == METHOD, "unexpected production mode")
            ready = True
            yield q
        except BaseException as exc:
            failure = exc
            if ready:
                clear(q)
    if failure is not None:
        raise failure


def run():
    ids = bench.originals()["twice"]["input"]
    end = len(ids) - len(SUFFIX)
    require(end == 33 and ids[end:] == SUFFIX, "fixture changed")
    scope = secrets.token_hex(16)
    use = f"Q4 SESSION USE {scope}"
    rows = []
    prediction = audited = None

    def check(q, label, reason=None, *, audit=False, method=METHOD, fixed=0):
        nonlocal prediction, audited
        # A short, plain decode sends ASK as its first command, including after
        # PING, a rejected ASK or DETACH. Never call any helper before it.
        request = (scope, end, 1) if reason else None
        result, _ = q.decode(ids, 1, False, session=request)
        if reason:
            info = result["session"]
            skip = 32 if reason == "hit" else 0
            require(info["reason"] == reason and info["skipped"] == skip
                    and info["lcp"] == (0 if reason == "cold" else len(ids))
                    and info["points"] == [32], "session receipt")
        else:
            q.ask("Q4 SESSION LAST", "ERROR Q4 session")
            skip = fixed
        require(terminal.header_state(q)[2] == fixed, "legacy prefix accounting")
        remaining = len(ids) - 1 - skip
        require(terminal.prompt_groups(q) == (method, remaining % 4 // 2, remaining // 4),
                "wrong prefill groups")
        q.state(STATE)
        prefix = f"Q4 LAST {PLAN} 4 "
        reply = q.ask("Q4 LAST")
        require(reply.startswith(prefix), "unexpected plan")
        stats = bench.stats(reply[len(prefix):], 4, audit)
        require(sum(stats["entered"]) == result["calls"] and all(stats["entered"]), "SIMD count")
        if prediction is None:
            prediction = result["tokens"]
        require(result["tokens"] == prediction, "prediction mismatch")
        if audit:
            if audited is None:
                audited = (stats["logits"], stats["routes"])
            require(audited == (stats["logits"], stats["routes"]), "audit mismatch")
        rows.append(dict(check=label, skipped=skip, first_s=result["received_s"][0],
                         simd_restored=sum(stats["restored"])))

    with connection() as q:
        require(q.clear_session(), "initial clear")
        terminal.header_state(q, "CLEAR")
        q.ask(f"{use} {end} 1", "Q4 SESSION READY")
        q.ask("PING", "PONG")
        check(q, "cancel_ping")
        q.ask(f"{use} {len(ids)+1} 1", "Q4 SESSION READY")
        q.ask("Q4 ASK 1 0 " + " ".join(map(str, ids)), "ERROR Q4 session")
        check(q, "cancel_invalid_end")
        q.ask(f"{use} {end} 1", "Q4 SESSION READY")
        # The client context sends DETACH. No other intervening command.
    with connection(reconnect=True) as q:
        check(q, "cancel_detach")
        check(q, "cold", "cold")
        set_mode(q, False)
        check(q, "same_mode", "hit")
        terminal.prompt_groups(q, "mixq4")
        check(q, "changed_prefill", "config", method="mixq4")
        terminal.prompt_groups(q, METHOD)
        check(q, "restore_prefill", "config")
        set_mode(q, True)
        check(q, "audit_on", "config", audit=True)
        set_mode(q, True)
        check(q, "audit_hit", "hit", audit=True)
        set_mode(q, False)
        check(q, "audit_off", "config")
        check(q, "ordinary_ask")
        check(q, "ordinary_invalidated_previous", "cold")
        clear(q)
        check(q, "fixed_capture")
        check(q, "fixed_hit", fixed=16)
        require(q.status() == (COUNT, 1, 1) and terminal.cpu_mode(q) == (2, (PLAN, 4, 0)),
                "guest not restored")
    return dict(inputs=len(ids), requests=len(rows), checks=rows)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("--board", action="store_true", required=True)
    parser.parse_args()
    try:
        print(json.dumps(run(), indent=2, allow_nan=False))
    except Exception as exc:
        # Channel errors can include raw responses. Keep diagnostics aggregate-only.
        raise SystemExit(f"SESSION_REGRESSION_FAILED ({type(exc).__name__})") from None
