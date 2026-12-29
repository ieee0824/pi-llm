"""Offline terminal protocol tests. No LAN, model, or tokenizer required."""
from contextlib import nullcontext, redirect_stderr, redirect_stdout
import io
from pathlib import Path
import sys
import unittest
from unittest.mock import Mock, call, patch

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "2026-12-29-nuc-qwen-moe"))
import terminal

LEGACY = "ERROR Q4 command"
DEPLOYED_PLAN = terminal.DEFAULT_PLAN
BASE = "Q4 MODE base 1 0"
PACK = "Q4 PACK 2585591808 415"


class TerminalTest(unittest.TestCase):
    def setUp(self):
        self.q = Mock()
        self.q.hello.return_value = (terminal.COUNT, "cpu-state", 1)
        self.q.memory.return_value = dict(model_bytes=2**35, free_bytes=2**34)
        self.pieces = [b"OK\x1b"]
        self.client = self.replace("client", Mock(return_value=nullcontext(self.q)))
        self.replace("vocab", Mock(return_value=b"123"))
        self.vocabulary = self.replace("vocabulary", Mock(return_value=self.pieces))
        self.replace("DEFAULT_PLAN", "experts")

    def replace(self, name, value):
        p = patch.object(terminal, name, value)
        self.addCleanup(p.stop)
        return p.start()

    def commands(self, *expected):
        self.assertEqual(self.q.ask.call_args_list, [call(cmd) for cmd in expected])
        self.q.ask.reset_mock()

    def cli(self, *args):
        out, err = io.StringIO(), io.StringIO()
        with patch.object(sys, "argv", ["terminal.py", *args]), redirect_stdout(out), redirect_stderr(err):
            terminal.main()
        return out.getvalue(), err.getvalue()

    def test_pre_smp_never_sends_mode(self):
        for kwargs in ({}, {"threads": 1}, {"baseline": True}):
            self.q.ask.side_effect = [LEGACY]
            terminal.configure(self.q, **kwargs)
            self.commands("Q4 SMP")

    def test_smp1_preserves_current_mode_unless_single_requested(self):
        old = ["Q4 SMP 1", "Q4 MODE rows 2 1"]
        self.q.ask.side_effect = old
        terminal.configure(self.q)
        self.commands("Q4 SMP", "Q4 MODE")
        for kwargs in ({"threads": 1}, {"baseline": True}):
            self.q.ask.side_effect = old + [BASE]
            terminal.configure(self.q, **kwargs)
            self.commands("Q4 SMP", "Q4 MODE", BASE)

    def test_explicit_parallel_request_rejected_on_older_images(self):
        for replies in ([LEGACY], ["Q4 SMP 1", BASE]):
            for width in (2, 4):
                self.q.ask.side_effect = replies
                with self.assertRaises(ValueError):
                    terminal.configure(self.q, threads=width)
                self.commands(*["Q4 SMP", "Q4 MODE"][:len(replies)])

    def test_smp2_default_and_widths(self):
        for width in (None, 1, 2, 4):
            mode = f"Q4 MODE experts {width or 4} 0"
            self.q.ask.side_effect = ["Q4 SMP 2", BASE, mode]
            terminal.configure(self.q, threads=width)
            self.commands("Q4 SMP", "Q4 MODE", mode)

    def test_only_change_mode_if_needed(self):
        mode = "Q4 MODE experts 4 0"
        self.q.ask.side_effect = ["Q4 SMP 2", mode]
        terminal.configure(self.q)
        self.commands("Q4 SMP", "Q4 MODE")
        self.q.ask.side_effect = ["Q4 SMP 2", "Q4 MODE experts 4 1", mode]
        terminal.configure(self.q)
        self.commands("Q4 SMP", "Q4 MODE", mode)

    def test_packed_plans_prepare_then_recheck_without_mode_write(self):
        for plan in ("p8", "p16", "pall", "prows", "pgates", "pfast", "p8fast", "p16fast", "rfast"):
            with self.subTest(plan=plan), patch.object(terminal, "DEFAULT_PLAN", plan):
                mode = f"Q4 MODE {plan} 4 0"
                self.q.ask.side_effect = ["Q4 SMP 2", BASE, PACK, mode]
                terminal.configure(self.q)
                self.commands("Q4 SMP", "Q4 MODE", "Q4 PACK", mode)
                self.q.ask.side_effect = ["Q4 SMP 2", mode, PACK]
                terminal.configure(self.q)
                self.commands("Q4 SMP", "Q4 MODE", "Q4 PACK")
                self.q.ask.side_effect = ["Q4 SMP 2", mode, BASE]
                terminal.configure(self.q, baseline=True)
                self.commands("Q4 SMP", "Q4 MODE", BASE)

    def test_new_unpacked_plans_do_not_request_extra_space(self):
        for plan in ("hc","silu","gates","fast"):
            with self.subTest(plan=plan), patch.object(terminal, "DEFAULT_PLAN", plan):
                mode = f"Q4 MODE {plan} 4 0"
                self.q.ask.side_effect = ["Q4 SMP 2", BASE, mode]
                terminal.configure(self.q)
                self.commands("Q4 SMP", "Q4 MODE", mode)
                self.q.ask.side_effect = ["Q4 SMP 2", mode]
                terminal.configure(self.q)
                self.commands("Q4 SMP", "Q4 MODE")
                self.q.ask.side_effect = ["Q4 SMP 1", mode]
                with self.assertRaises(ValueError):
                    terminal.configure(self.q)
                self.commands("Q4 SMP", "Q4 MODE")

    def test_invalid_pack_receipt_stops_before_mode_and_decode(self):
        self.replace("DEFAULT_PLAN", "pall")
        for reply in ("ERROR Q4 panel preparation", "Q4 PACK 0 0", "Q4 PACK 2585591809 415",
                      "Q4 PACK 2585591808 414", PACK + " extra", PACK + " "):
            self.q.ask.side_effect = ["Q4 SMP 2", BASE, reply]
            with self.subTest(reply=reply), self.assertRaises(ValueError):
                self.cli("hello")
            self.commands("Q4 SMP", "Q4 MODE", "Q4 PACK")
            self.q.decode.assert_not_called()

    def test_bad_protocol_or_unconfirmed_mode_prevents_generation(self):
        cases = (["ERROR Q4 halted"], ["Q4 SMP 3"], ["Q4 SMP 1", "Q4 MODE p8 1 0"],
                 ["Q4 SMP 2", "Q4 MODE other 4 0"], ["Q4 SMP 2", "Q4 MODE base 2 0"],
                 ["Q4 SMP 2", "Q4 MODE rows 3 0"], ["Q4 SMP 2", "Q4 MODE rows 2 2"],
                 ["Q4 SMP 2", BASE + " "], ["Q4 SMP 2", BASE, "Q4 MODE experts 2 0"])
        for replies in cases:
            self.q.ask.side_effect = replies
            with self.subTest(replies=replies), self.assertRaises(ValueError):
                self.cli("hello")
            self.q.decode.assert_not_called()

    def test_status_is_read_only_including_packed_mode(self):
        for replies, plan, width in (([LEGACY], "base", 1),
                                     (["Q4 SMP 1", "Q4 MODE rows 2 1"], "rows", 2),
                                     (["Q4 SMP 2", "Q4 MODE prows 4 0", "Q4 PACKED 2585591808 415"], "prows", 4),
                                     (["Q4 SMP 2", "Q4 MODE fast 4 0", "Q4 PACKED 0 0"], "fast", 4),
                                     (["Q4 SMP 2", BASE, "Q4 PACKED 2585591808 415"], "base", 1)):
            self.q.ask.side_effect = replies + ([LEGACY] if len(replies) == 3 else [])
            out, _ = self.cli("--status", "--baseline")
            self.assertIn(f"CPU {width}スレッド", out)
            self.assertIn(f"方式 {plan}", out)
            self.commands(*["Q4 SMP", "Q4 MODE", "Q4 PACKED", "Q4 PREFIX"][:4 if len(replies)==3 else len(replies)])
            if len(replies) == 3:
                self.assertIn({"prows":"使用中","fast":"追加配置なし","base":"待機中"}[plan], out)
        self.vocabulary.assert_not_called()
        self.q.decode.assert_not_called()

    def test_status_rejects_inconsistent_panel_state(self):
        for line in ("Q4 PACKED 0 0","Q4 PACKED 2585591809 415","Q4 PACKED 2585591808 414"):
            self.q.ask.side_effect = ["Q4 SMP 2", "Q4 MODE pfast 4 0", line]
            with self.assertRaises(ValueError):
                self.cli("--status")
            self.commands("Q4 SMP", "Q4 MODE", "Q4 PACKED")

    def test_invalid_arguments_never_open_the_connection(self):
        for args in (("--threads", "1", "--baseline"), ("--threads", "3"), ("--status", "hello")):
            with self.assertRaises(SystemExit) as error:
                self.cli(*args)
            self.assertEqual(error.exception.code, 2)
        self.client.assert_not_called()
        self.vocabulary.assert_not_called()

    def test_incomplete_upload_never_changes_mode(self):
        self.q.hello.return_value = (terminal.COUNT - 1, "cpu-state", 1)
        with self.assertRaisesRegex(ValueError, "upload incomplete"):
            self.cli("hello")
        self.q.ask.assert_not_called()
        self.q.decode.assert_not_called()

    def test_prompt_generation_uses_selected_width_and_checks_state(self):
        mode = "Q4 MODE experts 2 0"
        self.q.ask.side_effect = ["Q4 SMP 2", BASE, mode]

        def decode(ids, limit, scores, *, wide, show):
            self.assertEqual((ids, limit, scores, wide), ([123], 1, False, 1))
            show(0)
            return dict(tokens=[(0, 1, "0", "0")], eog=False, received_s=[0.2], total_s=0.3), b""

        self.q.decode.side_effect = decode
        out, err = self.cli("--threads", "2", "--limit", "1", "hello")
        self.commands("Q4 SMP", "Q4 MODE", mode)
        self.q.state.assert_called_once_with("cpu-state")
        self.assertEqual(out, "OK\\x1b\n")
        self.assertIn("初回 0.20 秒", err)

    def test_smp2_prefix_and_optional_seed_fallback(self):
        self.replace("DEFAULT_PLAN", "sfast")
        for receipt, chosen in ((LEGACY, "pfast"), ("Q4 PREFIX 1 1 16 66813952", "sfast")):
            cmd = f"Q4 MODE {chosen} 4 0"
            self.q.ask.side_effect = ["Q4 SMP 2", BASE, receipt, PACK, cmd]
            terminal.configure(self.q)
            self.commands("Q4 SMP", "Q4 MODE", "Q4 PREFIX", "Q4 PACK", cmd)

    def test_read_only_cache_and_malformed_reply(self):
        mode = "Q4 MODE pfast 4 0"
        before = ["Q4 SMP 2", mode, PACK.replace("PACK ", "PACKED ")]
        self.q.ask.side_effect = before + ["Q4 PREFIX 1 1 16 66813952", LEGACY]
        out, _ = self.cli("--status")
        self.assertIn("63.72 MiB", out)
        self.assertIn("前回 16 個", out)
        self.commands("Q4 SMP", "Q4 MODE", "Q4 PACKED", "Q4 PREFIX", "Q4 PREFILL")
        for reply in ("Q4 PREFIX 1 0 16 0", "Q4 PREFIX 2 1 0 66813952",
                      "Q4 PREFIX 1 1 0 0", "Q4 PREFIX 0 0 0 0 junk"):
            self.q.ask.side_effect = [reply]
            with self.assertRaises(ValueError):
                terminal.header_state(self.q)

    def test_clear_prefix_only_discards_the_snapshot(self):
        self.q.ask.side_effect = ["Q4 SMP 2", "Q4 MODE pfast 4 0",
                                  "Q4 PREFIX 1 1 16 66813952", "Q4 PREFIX 0 0 0 0"]
        self.q.status.return_value = (terminal.COUNT, 1, 1)
        out, _ = self.cli("--clear-prefix")
        self.assertIn("RAM", out)
        self.commands("Q4 SMP", "Q4 MODE", "Q4 PREFIX", "Q4 PREFIX CLEAR")
        self.q.state.assert_called_once_with("cpu-state")
        self.q.decode.assert_not_called()
        self.vocabulary.assert_not_called()

    def test_clear_prefix_checks_capability_confirmation_and_residency(self):
        mode = ["Q4 SMP 2", "Q4 MODE pfast 4 0"]
        cached = "Q4 PREFIX 1 1 16 66813952"
        for replies in ([LEGACY], mode + [LEGACY], mode + [cached, "Q4 PREFIX 0 1 0 66813952"],
                        mode + [cached, "Q4 PREFIX 0 0 0 0"]):
            self.q.ask.side_effect = replies
            self.q.status.return_value = (0, 1, 1)
            with self.assertRaises(ValueError):
                self.cli("--clear-prefix")
        self.q.decode.assert_not_called()

    def test_clear_prefix_is_standalone(self):
        for extra in (["--status"], ["--prefill", "off"], ["--no-prefix"], ["--baseline"],
                      ["--threads", "4"], ["--limit", "64"], ["prompt"]):
            with self.assertRaises(SystemExit):
                self.cli("--clear-prefix", *extra)
        self.client.assert_not_called()

    def test_prefix_toggle_and_hit(self):
        def decode(ids, limit, scores, *, wide, show):
            show(0)
            return dict(tokens=[(0, 1, "0", "0")], eog=False, received_s=[.3], total_s=.4), b""
        self.q.decode.side_effect = decode
        terminal.vocab.return_value = b'123 ' * 20
        for args, flag, skipped in (([], "ON",16), (["--no-prefix"],"OFF",0)):
            state = f"Q4 PREFIX {int(flag=='ON')} 1"
            self.q.ask.side_effect = ["Q4 SMP 2","Q4 MODE experts 4 0",state+" 0 66813952",LEGACY,
                                      f"{state} {skipped} 66813952"]
            _, err = self.cli(*args, "--limit","1","hello")
            self.assertEqual("共通 16 個を再利用" in err, bool(skipped))
            self.commands("Q4 SMP","Q4 MODE","Q4 PREFIX "+flag,"Q4 PREFILL "+terminal.DEFAULT_PREFILL,"Q4 PREFIX")

    def test_prefill_bounds_and_method_echo(self):
        for response in ("Q4 PREFILL off 1 0", "Q4 PREFILL order4 2 0", "Q4 PREFILL reuse2 0 1",
                         "Q4 PREFILL pair4 0 512","Q4 PREFILL order2 -1 0","Q4 PREFILL bad 0 0"):
            self.q.ask.side_effect=[response]
            with self.assertRaises(ValueError):
                terminal.prompt_groups(self.q)
        self.q.ask.side_effect=["Q4 PREFILL order4 0 0"]
        with self.assertRaises(ValueError):
            terminal.prompt_groups(self.q,"pair4")
        with self.assertRaises(SystemExit):
            self.cli("--threads","2","--prefill","reuse2","hello")
        self.client.assert_not_called()

    def test_grouped_prompt_after_a_hit(self):
        self.replace("DEFAULT_PLAN","pfast")
        mode="Q4 MODE pfast 4 0"
        self.q.ask.side_effect=["Q4 SMP 2",mode,PACK,"Q4 PREFIX 1 1 0 66813952","Q4 PREFILL pair4 0 0",
                                "Q4 PREFIX 1 1 16 66813952","Q4 PREFILL pair4 1 5"]
        terminal.vocab.return_value=b'123 '*40
        self.q.decode.return_value=(dict(tokens=[(0,1,"0","0")],eog=False,received_s=[.4],total_s=.5),b"")
        self.cli("--prefill","pair4","hello")
        self.commands("Q4 SMP","Q4 MODE","Q4 PACK","Q4 PREFIX ON","Q4 PREFILL pair4","Q4 PREFIX","Q4 PREFILL")

    def test_selected_four_thread_defaults_and_cold_header(self):
        self.assertEqual((DEPLOYED_PLAN, terminal.DEFAULT_PREFILL), ("pfast", "pair4"))
        self.replace("DEFAULT_PLAN", DEPLOYED_PLAN)
        mode = "Q4 MODE pfast 4 0"
        self.q.ask.side_effect = ["Q4 SMP 2", BASE, PACK, mode, "Q4 PREFIX 1 0 0 0",
                                  "Q4 PREFILL pair4 0 0", "Q4 PREFIX 1 1 0 66813952",
                                  "Q4 PREFILL pair4 1 9"]
        terminal.vocab.return_value = b"123 " * 40
        self.q.decode.return_value = (dict(tokens=[(0, 1, "0", "0")], eog=False,
                                           received_s=[.4], total_s=.5), b"")
        _, err = self.cli("hello")
        self.assertNotIn("再利用", err)
        self.commands("Q4 SMP", "Q4 MODE", "Q4 PACK", mode, "Q4 PREFIX ON",
                      "Q4 PREFILL pair4", "Q4 PREFIX", "Q4 PREFILL")

    def test_bad_group_count_after_successful_prediction_fails_closed(self):
        self.replace("DEFAULT_PLAN", DEPLOYED_PLAN)
        self.q.ask.side_effect = ["Q4 SMP 2", "Q4 MODE pfast 4 0", PACK, "Q4 PREFIX 1 1 0 66813952",
                                  "Q4 PREFILL pair4 0 0", "Q4 PREFIX 1 1 16 66813952",
                                  "Q4 PREFILL pair4 1 9"]
        terminal.vocab.return_value = b"123 " * 40
        self.q.decode.return_value = (dict(tokens=[(0, 1, "0", "0")], eog=False,
                                           received_s=[.4], total_s=.5), b"")
        with self.assertRaisesRegex(ValueError, "分担数"):
            self.cli("hello")

    def test_explicit_groups_on_old_firmware_do_not_decode(self):
        self.q.ask.side_effect=["Q4 SMP 2","Q4 MODE experts 4 0","Q4 PREFIX 1 0 0 0",LEGACY]
        with self.assertRaises(ValueError):
            self.cli("--prefill","order2","hello")
        self.q.decode.assert_not_called()

    def test_interactive_baseline_and_detach(self):
        with patch.object(terminal, "ask") as ask, patch("builtins.input", side_effect=["hello", "/detach"]):
            self.cli("--baseline")
        ask.assert_called_once_with("hello", 64, self.pieces, threads=None, baseline=True, no_prefix=False, prefill=None)


if __name__ == "__main__":
    unittest.main()
