"""Per-conversation reuse measurements for the dedicated OpenCode launcher."""
import json
import os
import re
import secrets
import sys

from layout import require
from measure import vocab
import terminal
from channel import public_guide, GUIDE_POS


def suffix_ids():
    # This part of reference.cpp's template is tokenized independently of the body.
    suffix = b"<|im_end|>\n<|im_start|>assistant\n<think></think>"
    return tuple(map(int, vocab("raw", suffix).split()))


def body_end(ids, suffix):
    if not suffix or len(ids) <= len(suffix) or tuple(ids[-len(suffix):]) != tuple(suffix):
        return 0
    return len(ids) - len(suffix)


def compare(previous_ids, current_ids, suffix):
    """Count exact input overlap and candidates. No text or IDs in the result."""
    end = body_end(current_ids, suffix)
    before = body_end(previous_ids, suffix)
    lcp = 0
    if end and before:
        for a, b in zip(previous_ids, current_ids):
            if a != b:
                break
            lcp += 1
    point, target = ((n - 1) // 16 * 16 for n in (before, end))
    one = point if 16 < point <= min(lcp, target) else 0
    # If the conversation shrank, the guest may have to resume earlier or
    # start over to construct both of the newly requested checkpoints.
    old = (point, point - 16)
    bound = target - 16 if target > 32 and target - 16 not in old else target
    two = next((p for p in old if 16 < p <= min(lcp, bound)), 0)
    return dict(lcp=lcp, one=one, two=two, body_end=end)


def conversation_id(headers):
    # OpenCode 2.x sends both headers. Never infer identity from the process,
    # work directory or history contents, which can be shared across /new.
    values = []
    for key in ("x-opencode-session-id", "x-opencode-session"):
        fields = (headers.get_all(key, []) if hasattr(headers, "get_all")
                  else [headers[key]] if key in headers else [])
        if len(fields) > 1:
            return None
        values.extend(fields)
    if len(set(values)) == 1 and re.fullmatch(r"ses_[a-zA-Z0-9_-]{8,96}", values[0]):
        return values[0]
    return None


def configured(home, *, automatic=False):
    # Automatic reuse never opts the user into a metrics file.
    if automatic and "NUC_SESSION_CACHE" not in os.environ:
        return Tracker(2, suffix_ids(), None)
    mode = os.environ.get("NUC_SESSION_CACHE", "0")
    require(mode in ("0", "shadow", "1", "2"), "NUC_SESSION_CACHE: 0, shadow, 1, 2")
    if mode != "0":
        return Tracker(0 if mode == "shadow" else int(mode), suffix_ids(),
                       home / "session-stats.jsonl")


class Tracker:
    """A single active conversation. All requests run under the board lock."""

    def __init__(self, slots, suffix, path):
        self.slots = slots
        self.link = None
        self.suffix = suffix
        self.path = path
        self.identity = self.scope = None
        self.previous = self.generated = ()
        self.guide = False

    def clear(self):
        active = self.scope is not None
        self.identity = self.scope = None
        self.previous = self.generated = ()
        if active and self.slots:
            if self.link is None:
                terminal.clear_session()
            else:
                terminal.clear_session(link=self.link)

    def discard(self):
        # Cleanup is best effort after HTTP/guest disconnect. A fresh random
        # scope prevents reuse even if the board is already unreachable.
        try:
            self.clear()
        except (EOFError, ValueError, RuntimeError, OSError) as exc:
            print("NUC session clear:", type(exc).__name__, file=sys.stderr)

    def begin(self, headers, ids):
        end = body_end(ids, self.suffix)
        # The first usable guest checkpoint is 32, strictly before body_end.
        # Without one, keep the normal fixed 16-token prefix instead.
        if self.path is None and end <= 32:
            end = 0
        identity = conversation_id(headers) if end else None
        if identity != self.identity:
            self.clear()
            if identity:
                self.identity = identity
                # This random scope, never the OpenCode session ID, goes on LAN.
                self.scope = secrets.token_hex(16)
        self.stats = compare(self.previous, ids, self.suffix)
        self.stats.update(inputs=len(ids), previous=len(self.previous),
                          generation_match=bool(self.previous and len(self.generated) <= len(ids)
                                                and self.generated == tuple(ids[:len(self.generated)])))
        if self.scope and self.slots:
            request = dict(session=(self.scope, end, self.slots))
            if self.guide and public_guide(ids, end):
                request["guide"] = True
            return request
        return {}

    def accept(self, ids, result, header):
        # The final prediction has not been fed back through the model.
        if self.identity:
            self.previous = tuple(ids)
            self.generated = self.previous + tuple(t[0] for t in result["tokens"][:-1])
        details = result.get("session")
        self.stats.update(outputs=len(result["tokens"]), slots=self.slots,
                          skipped=header[2] if header else 0)
        if "draft" in result:
            _, _, proposed, accepted = result["draft"]
            self.stats.update(draft_proposed=proposed, draft_accepted=accepted)
        if details:
            allowed = self.stats["one" if self.slots == 1 else "two"]
            if details["reason"] == "guide":
                require(self.guide and public_guide(ids, body_end(ids, self.suffix))
                        and details["skipped"] == GUIDE_POS, "unexpected public prefix")
                allowed = GUIDE_POS
            require(self.scope and self.slots and details["skipped"] in (0, allowed),
                    "unexpected session restore")
            self.stats.update(guest_lcp=details["lcp"], skipped=details["skipped"],
                              reason=details["reason"], bytes=details["bytes"])

    def log(self, result, received, encoded, ready, displayed, finished):
        if self.path is None:
            return
        # Timings are elapsed seconds. No user text, raw IDs, credentials, scope
        # or unfiltered wire data. Keep the UI functioning on a full disk.
        ask = result["ask_s"]
        stamps = result["received_s"]
        self.stats.update(encode_s=encoded-received, wait_s=ready-encoded,
                          setup_s=ask-ready, first_s=stamps[0], last_s=stamps[-1],
                          done_s=result["done_s"]-ask,
                          first_http_s=None if displayed is None else displayed-received,
                          http_s=finished-received)
        try:
            flags = os.O_APPEND | os.O_CREAT | os.O_WRONLY | os.O_NOFOLLOW
            with os.fdopen(os.open(self.path, flags, 0o600), "a") as out:
                print(json.dumps(self.stats), file=out)
        except OSError as exc:
            print("NUC session stats:", type(exc).__name__, file=sys.stderr)
