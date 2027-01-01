"""Optional Mac drafter for one private OpenCode server, under its board lock."""
from concurrent.futures import ThreadPoolExecutor
from contextlib import ExitStack, contextmanager
import os
from pathlib import Path
import sys

from layout import require

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "2027-01-01-nuc-qwen4-small-draft"))
from small import DEFAULT_HELPER, DEFAULT_MODEL, SmallDraft

# Fast launchers can hide helper startup behind the target's prompt pass.
OVERLAP_DEFAULT = True


def configured():
    policy = os.environ.get("NUC_DRAFT", "utility")
    require(policy in ("off", "utility", "pipeline"), "NUC_DRAFT: off, utility, pipeline")
    if policy != "off":
        return OpenCodeDraft(policy)


class OpenCodeDraft:
    def __init__(self, policy):
        self.policy = policy
        self.target = None
        self.enabled = False
        self.overlap = False

    def disable(self, reason):
        self.enabled = False
        print(f"NUC: 0.5B先読みを停止し、通常生成を使います（{reason}）。", file=sys.stderr)

    def probe(self, q):
        reply = q.ask("Q4 DRAFT")
        if reply == "ERROR Q4 command":
            return self.disable("未対応のEFI")
        require(reply == "Q4 DRAFT 1 3", "先読み機能を確認できません")
        if not DEFAULT_HELPER.is_file() or not os.access(DEFAULT_HELPER, os.X_OK):
            return self.disable("Macのヘルパーがありません")
        if not DEFAULT_MODEL.is_file():
            return self.disable("Cacheの小型モデルがありません")
        self.enabled = True
        print(f"NUC: Qwen2.5-Coder-0.5B 先読み有効 ({self.policy})", file=sys.stderr)

    @contextmanager
    def request(self):
        # Only the vocabulary mapping is cached. Close the model and discard
        # all draft KV between turns, even when an HTTP reader disconnects.
        if not self.enabled:
            yield None
            return
        if self.overlap:
            # Join before releasing the helper, including when the target
            # fails before its first offer or ends immediately.
            with ExitStack() as cleanup, ThreadPoolExecutor(max_workers=1) as pool:
                yield _Starting(self, cleanup, pool)
        else:
            with self._open() as worker:
                yield worker

    @contextmanager
    def _open(self):
        stack = ExitStack()
        try:
            try:
                self.worker = stack.enter_context(
                    SmallDraft(DEFAULT_HELPER, DEFAULT_MODEL, self.policy, quiet=True, target=self.target))
            except Exception as exc:
                self.disable(type(exc).__name__)
            # Never catch a target/transport error or retry an issued ASK.
            yield self if self.enabled else None
        finally:
            try:
                stack.close()
            except Exception as exc:
                if self.enabled:
                    self.disable(type(exc).__name__)
            self.worker = None

    def _local(self, fn, *args):
        if self.enabled:
            try:
                return fn(*args)
            except Exception as exc:
                # Continue the same DRAFT ASK with empty offers. Only Qwen4
                # predictions are visible to the SSE stream and tool parser.
                self.disable(type(exc).__name__)

    def prime(self, ids):
        self._local(self.worker.prime, ids)

    def propose(self, committed, remaining):
        return self._local(self.worker.propose, committed, remaining) or []

    def ahead(self):
        self._local(self.worker.ahead)


class _Starting:
    """Only helper startup runs in the worker. Never share the NUC socket."""

    def __init__(self, owner, cleanup, pool):
        self.owner = owner
        self.cleanup = cleanup
        self.pool = pool
        self.pending = self.ready = None

    def _prepare(self, ids):
        drafter = self.cleanup.enter_context(self.owner._open())
        if drafter is not None:
            drafter.prime(ids)
        return drafter

    def prime(self, ids):
        require(self.pending is None, "draft already started")
        try:
            self.pending = self.pool.submit(self._prepare, list(ids))
        except RuntimeError as exc:
            self.owner.disable(type(exc).__name__)

    def propose(self, committed, remaining):
        if self.pending is None or not self.pending.done():
            return []
        self.ready = self.pending.result()
        if self.ready is None:
            return []
        return self.ready.propose(committed, remaining)

    def ahead(self):
        if self.ready is not None:
            self.ready.ahead()
