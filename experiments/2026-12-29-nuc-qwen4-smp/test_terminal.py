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
        self.q.limits.return_value = (4096, 1024)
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

    def test_help_lists_all_modes_without_contacting_the_guest(self):
        out = io.StringIO()
        with patch.object(sys, "argv", ["terminal.py", "--help"]), redirect_stdout(out):
            with self.assertRaises(SystemExit) as end:
                terminal.main()
        self.assertEqual(end.exception.code, 0)
        listing = out.getvalue()
        self.assertIn("--q8 kp-tvfast --prefill mix4", listing)
        self.assertIn("--q8 pfast --prefill pair4", listing)
        for value in (*terminal.Q8_PLANS, *terminal.PREFILL):
            self.assertIn(value, listing.split())
        self.client.assert_not_called()
        self.vocabulary.assert_not_called()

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
                response = [LEGACY] if plan == "pfast" else []
                probe = ["Q4 Q8"] if plan == "pfast" else []
                self.q.ask.side_effect = ["Q4 SMP 2", BASE, *response, PACK, mode]
                terminal.configure(self.q)
                self.commands("Q4 SMP", "Q4 MODE", *probe, "Q4 PACK", mode)
                self.q.ask.side_effect = ["Q4 SMP 2", mode, *response, PACK]
                terminal.configure(self.q)
                self.commands("Q4 SMP", "Q4 MODE", *probe, "Q4 PACK")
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
            self.assertIn("コンテキスト 4,096位置  最大出力 1,024トークン", out)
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
                         "Q4 PREFILL pair4 0 8192","Q4 PREFILL order2 -1 0","Q4 PREFILL bad 0 0"):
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
        self.q.ask.side_effect=["Q4 SMP 2",mode,LEGACY,PACK,"Q4 PREFIX 1 1 0 66813952","Q4 PREFILL pair4 0 0",
                                "Q4 PREFIX 1 1 16 66813952","Q4 PREFILL pair4 1 5"]
        terminal.vocab.return_value=b'123 '*40
        self.q.decode.return_value=(dict(tokens=[(0,1,"0","0")],eog=False,received_s=[.4],total_s=.5),b"")
        self.cli("--prefill","pair4","hello")
        self.commands("Q4 SMP","Q4 MODE","Q4 Q8","Q4 PACK","Q4 PREFIX ON","Q4 PREFILL pair4","Q4 PREFIX","Q4 PREFILL")

    def test_conversation_counts_replace_fixed_header_only_on_capable_guest(self):
        ids = [123]*80
        session = ("a"*32, 73, 2)
        for legacy, fixed_skip, fours, error in [(False, 0, 3, None), (True, 16, 15, None),
                                                  (False, 16, 3, "重複"), (False, 0, 19, "分担数")]:
            self.q.ask.side_effect = [
                "Q4 SMP 2", "Q4 MODE experts 4 0", "Q4 PREFIX 1 1 0 66813952",
                "Q4 PREFILL pair4 0 0", f"Q4 PREFIX 1 1 {fixed_skip} 66813952",
                f"Q4 PREFILL pair4 1 {fours}"]
            result = {} if legacy else {"session": dict(skipped=64)}
            self.q.decode.return_value = result, b""
            with self.subTest(legacy=legacy, fixed_skip=fixed_skip, fours=fours):
                if error:
                    with self.assertRaisesRegex(ValueError, error):
                        terminal.generate(ids, 1, self.pieces, print, session=session)
                else:
                    data, header = terminal.generate(ids, 1, self.pieces, lambda _: None, session=session)
                    self.assertIs(data, result)
                    self.assertEqual(header[2], fixed_skip)
                self.assertEqual(self.q.decode.call_args.kwargs["session"], session)

    def test_conversation_clear_checks_model_and_guest_state(self):
        self.q.clear_session.return_value = True
        self.q.status.return_value = terminal.COUNT, 1, 1
        self.assertTrue(terminal.clear_session(timeout=15))
        self.client.assert_called_once_with(timeout=15)
        self.q.state.assert_called_once_with("cpu-state")
        self.q.clear_session.assert_called_once_with()
        self.q.status.return_value = 0, 1, 1
        with self.assertRaisesRegex(ValueError, "常駐"):
            terminal.clear_session()

    def test_no_session_with_raw_logs_or_incompatible_mode(self):
        for kwargs in (dict(log=io.StringIO()), dict(threads=2), dict(no_prefix=True), dict(baseline=True)):
            with self.assertRaises(ValueError):
                terminal.generate([1], 1, self.pieces, print, session=("a"*32, 1, 1), **kwargs)
        self.client.assert_not_called()

    def test_selected_four_thread_defaults_and_cold_header(self):
        self.assertEqual((DEPLOYED_PLAN, terminal.DEFAULT_PREFILL), ("pfast", "pair4"))
        self.replace("DEFAULT_PLAN", DEPLOYED_PLAN)
        mode = "Q4 MODE pfast 4 0"
        self.q.ask.side_effect = ["Q4 SMP 2", BASE, LEGACY, PACK, mode, "Q4 PREFIX 1 0 0 0",
                                  "Q4 PREFILL pair4 0 0", "Q4 PREFIX 1 1 0 66813952",
                                  "Q4 PREFILL pair4 1 9"]
        terminal.vocab.return_value = b"123 " * 40
        self.q.decode.return_value = (dict(tokens=[(0, 1, "0", "0")], eog=False,
                                           received_s=[.4], total_s=.5), b"")
        _, err = self.cli("hello")
        self.assertNotIn("再利用", err)
        self.commands("Q4 SMP", "Q4 MODE", "Q4 Q8", "Q4 PACK", mode, "Q4 PREFIX ON",
                      "Q4 PREFILL pair4", "Q4 PREFIX", "Q4 PREFILL")

    def test_bad_group_count_after_successful_prediction_fails_closed(self):
        self.replace("DEFAULT_PLAN", DEPLOYED_PLAN)
        self.q.ask.side_effect = ["Q4 SMP 2", "Q4 MODE pfast 4 0", LEGACY, PACK, "Q4 PREFIX 1 1 0 66813952",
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

    def test_block_setting_matches_the_independent_measurement(self):
        self.assertEqual(terminal.BLOCK_DEFAULT, ("tvfast", "both4"))
        self.assertEqual(terminal.JOINT_DEFAULT, ("tvfast", "proj4"))

    def test_expert_setting_matches_the_independent_measurement(self):
        self.assertEqual(terminal.EXPERT_DEFAULT, ("kp-tvfast", "both4"))

    def test_mixer_setting_matches_the_independent_measurement(self):
        self.assertEqual(terminal.MIX_DEFAULT, ("kp-tvfast", "mix4"))
        self.assertEqual(terminal.DECODE_DEFAULT, ("x-tvfast", "mix4"))

    def test_q8_capability_before_changing_state(self):
        self.replace("DEFAULT_PLAN", "pfast")
        for replies, defaults in (([LEGACY], ("pfast", "pair4")),
                                  (["Q4 Q8 1", LEGACY], terminal.Q8_DEFAULT),
                                  (["Q4 Q8 1", "Q4 JOINT 1", LEGACY], terminal.JOINT_DEFAULT),
                                  (["Q4 Q8 1", "Q4 JOINT 1", "Q4 BLOCK4 1", LEGACY], terminal.BLOCK_DEFAULT),
                                  (["Q4 Q8 1", "Q4 JOINT 1", "Q4 BLOCK4 1", "Q4 EXPERT 1", LEGACY],
                                   terminal.EXPERT_DEFAULT),
                                  (["Q4 Q8 1", "Q4 JOINT 1", "Q4 BLOCK4 1", "Q4 EXPERT 1", "Q4 MIXER 1", LEGACY],
                                   terminal.MIX_DEFAULT),
                                  (["Q4 Q8 1", "Q4 JOINT 1", "Q4 BLOCK4 1", "Q4 EXPERT 1",
                                    "Q4 MIXER 1", "Q4 DECODE 1", LEGACY], terminal.DECODE_DEFAULT)):
            self.q.ask.side_effect = replies
            self.assertEqual(terminal.q8_selection(self.q), defaults)
        self.q.ask.side_effect = ["Q4 Q8 1", "Q4 JOINT 1", LEGACY]
        self.assertEqual(terminal.q8_selection(self.q, "j-vfast", "proj4"),
                         ("j-vfast", "proj4"))
        self.q.ask.reset_mock()
        for replies in ([LEGACY], ["Q4 Q8 0"], ["Q4 Q8 1", LEGACY], ["Q4 Q8 1", "Q4 JOINT 2"]):
            self.q.ask.side_effect = ["Q4 SMP 2", BASE, *replies]
            with self.assertRaises(ValueError):
                self.cli("--q8", "j-tvfast", "hello")
            self.assertNotIn(call("Q4 PACK"), self.q.ask.call_args_list)
        self.q.decode.assert_not_called()

    def test_block_prefill_requires_an_explicit_capability_before_packing(self):
        for method in ("share4", "quad4", "both4"):
            self.q.ask.side_effect = ["Q4 Q8 1", "Q4 JOINT 1", "Q4 BLOCK4 1", LEGACY]
            self.assertEqual(terminal.q8_selection(self.q, "tvfast", method), ("tvfast", method))
            for responses in ([LEGACY], ["Q4 Q8 1", LEGACY], ["Q4 Q8 1", "Q4 JOINT 1", LEGACY],
                              ["Q4 Q8 1", "Q4 JOINT 1", "Q4 BLOCK4 2"]):
                self.q.ask.side_effect = ["Q4 SMP 2", BASE, *responses]
                with self.assertRaises(ValueError):
                    self.cli("--prefill", method, "hello")
        self.assertNotIn(call("Q4 PACK"), self.q.ask.call_args_list)
        self.q.decode.assert_not_called()

    def test_expert_selection_needs_new_firmware_and_shared_prefill(self):
        caps = ["Q4 Q8 1", "Q4 JOINT 1", "Q4 BLOCK4 1"]
        for name in terminal.EXPERT_PLANS:
            for reply in (LEGACY, "Q4 EXPERT 2"):
                self.q.ask.side_effect = [*caps, reply]
                with self.assertRaises(ValueError):
                    terminal.q8_selection(self.q, name, "both4")
            self.q.ask.side_effect = [*caps, "Q4 EXPERT 1", LEGACY]
            self.assertEqual(terminal.q8_selection(self.q, name, "share4"), (name, "share4"))
        for name in terminal.EXPERT_GROUPS:
            self.q.ask.side_effect = [*caps, "Q4 EXPERT 1", LEGACY]
            with self.assertRaises(ValueError):
                terminal.q8_selection(self.q, name, "proj4")
        self.replace("EXPERT_DEFAULT", ("kp-tvfast", "both4"))
        self.q.ask.side_effect = [*caps, "Q4 EXPERT 1", LEGACY]
        self.assertEqual(terminal.q8_selection(self.q, method="off"), ("tvfast", "off"))
        self.q.ask.side_effect = [*caps, "Q4 EXPERT 1", LEGACY]
        self.assertEqual(terminal.q8_selection(self.q, "k-tvfast", "off"), ("k-tvfast", "off"))

    def test_mixer_needs_explicit_support_before_changing_the_guest(self):
        caps = ["Q4 Q8 1", "Q4 JOINT 1", "Q4 BLOCK4 1", "Q4 EXPERT 1"]
        for method in ("mixq4", "mixb4", "mix4"):
            for replies in ([LEGACY], [*caps[:2], LEGACY], [*caps[:3], LEGACY],
                            [*caps, LEGACY], [*caps, "Q4 MIXER 2"]):
                self.q.ask.side_effect = ["Q4 SMP 2", BASE, *replies]
                with self.assertRaises(ValueError):
                    self.cli("--prefill", method, "hello")
            for mode in terminal.Q8_PLANS:
                self.q.ask.side_effect = [*caps, "Q4 MIXER 1"]
                self.assertEqual(terminal.q8_selection(self.q, mode, method), (mode, method))
        self.assertNotIn(call("Q4 PACK"), self.q.ask.call_args_list)
        self.q.decode.assert_not_called()

    def test_decode_plan_requires_correct_capabilities_and_expert_prefill(self):
        caps = ["Q4 Q8 1", "Q4 JOINT 1", "Q4 BLOCK4 1", "Q4 EXPERT 1", "Q4 MIXER 1"]
        for mode in terminal.DECODE_PLANS:
            for replies in ([*caps[:-1], LEGACY], [*caps, LEGACY], [*caps, "Q4 DECODE 2"]):
                self.q.ask.side_effect = replies
                with self.assertRaises(ValueError):
                    terminal.q8_selection(self.q, mode)
            for method in ("share4", "both4", "mix4"):
                self.q.ask.side_effect = [*caps, "Q4 DECODE 1"]
                self.assertEqual(terminal.q8_selection(self.q, mode, method), (mode, method))
            self.q.ask.side_effect = [*caps, "Q4 DECODE 1"]
            with self.assertRaises(ValueError):
                terminal.q8_selection(self.q, mode, "off")
        self.assertNotIn(call("Q4 PACK"), self.q.ask.call_args_list)
        self.q.decode.assert_not_called()

    def test_mixer_defaults_preserve_expert_fallbacks(self):
        caps = ["Q4 Q8 1", "Q4 JOINT 1", "Q4 BLOCK4 1", "Q4 EXPERT 1"]
        self.replace("MIX_DEFAULT", ("kp-tvfast", "mix4"))
        self.q.ask.side_effect = [*caps, LEGACY]
        self.assertEqual(terminal.q8_selection(self.q), terminal.EXPERT_DEFAULT)
        for method, chosen in ((None, ("kp-tvfast", "mix4")), ("both4", ("kp-tvfast", "both4")),
                               ("mixq4", ("kp-tvfast", "mixq4")), ("off", ("tvfast", "off"))):
            self.q.ask.side_effect = [*caps, "Q4 MIXER 1", LEGACY]
            self.assertEqual(terminal.q8_selection(self.q, method=method), chosen)

    def test_decode_fallback_and_explicit_older_control(self):
        caps = ["Q4 Q8 1", "Q4 JOINT 1", "Q4 BLOCK4 1", "Q4 EXPERT 1", "Q4 MIXER 1"]
        for method, plan in (("off", "tvfast"), ("proj4", "tvfast"), ("both4", "x-tvfast"),
                             ("mix4", "x-tvfast")):
            self.q.ask.side_effect = [*caps, "Q4 DECODE 1", LEGACY]
            self.assertEqual(terminal.q8_selection(self.q, method=method), (plan, method))
        self.q.ask.side_effect = [*caps, "Q4 DECODE 2"]
        with self.assertRaises(ValueError):
            terminal.q8_selection(self.q)
        self.q.ask.side_effect = caps
        self.assertEqual(terminal.q8_selection(self.q, "kp-tvfast"), ("kp-tvfast","mix4"))
        self.assertNotIn(call("Q4 PACK"), self.q.ask.call_args_list)

    def test_automatic_decode_uses_only_resident_weights(self):
        self.replace("DEFAULT_PLAN", "pfast")
        self.replace("RESIDENT_PLANS", ("co-bc-du16-tvfast", "bc-du16-tvfast"))
        caps = ["Q4 " + c + " 1" for c in
                ("Q8", "JOINT", "BLOCK4", "EXPERT", "MIXER", "DECODE", "STREAM", "DENSE")]
        stream = f"Q4 STREAM INFO {terminal.ROUTER_BYTES} {terminal.EXPERT_BYTES}"
        dense = f"Q4 DENSE INFO {terminal.DENSE_BYTES}"
        line = f"Q4 LINE INFO {terminal.LINE_BYTES}"
        for info, choice in (([LEGACY, stream, dense], "bc-du16-tvfast"),
                             (["Q4 LINE 1", stream, dense, "Q4 LINE INFO 0"], "bc-du16-tvfast"),
                             (["Q4 LINE 1", stream, dense, line], "co-bc-du16-tvfast"),
                             (["Q4 LINE 1", stream, "Q4 DENSE INFO 0"], "x-tvfast"),
                             (["Q4 LINE 1", "Q4 STREAM INFO 0 0"], "x-tvfast")):
            self.q.reset_mock()
            verify = [stream, dense] if choice != "x-tvfast" else []
            if choice.startswith("co-"):
                verify.append(line)
            self.q.ask.side_effect = ["Q4 SMP 2", BASE, *caps, *info, PACK,
                                      *verify, f"Q4 MODE {choice} 4 0"]
            self.assertEqual(terminal.configure(self.q), (2, "mix4"))
            self.assertEqual(self.q.ask.call_args_list.count(call("Q4 STREAM")), 1)
            for cmd in ("Q4 STREAM ROUTERS", "Q4 STREAM EXPERTS", "Q4 DENSE PACK", "Q4 LINE PACK"):
                self.assertNotIn(call(cmd), self.q.ask.call_args_list)

    def test_default_on_p_never_builds_an_optional_panel(self):
        self.replace("DEFAULT_PLAN", "pfast")
        chosen = "nt-ar-bc-du16-tvfast"
        self.assertEqual(terminal.RESIDENT_PLANS, (chosen, "fc-du16-tvfast"))
        read = {"Q4 " + name: "Q4 " + name + " 1" for name in
                ("Q8", "JOINT", "BLOCK4", "EXPERT", "MIXER", "DECODE", "STREAM", "DENSE", "LINE")}
        read.update({"Q4 SMP": "Q4 SMP 2", "Q4 MODE": BASE, "Q4 PACK": PACK,
                     "Q4 STREAM INFO": f"Q4 STREAM INFO {terminal.ROUTER_BYTES} {terminal.EXPERT_BYTES}",
                     "Q4 DENSE INFO": f"Q4 DENSE INFO {terminal.DENSE_BYTES}"})
        # Only the regular PACK and the expected MODE write are allowed.
        # Reuse this guest across requests to catch stale negotiation.
        for override, plan in (({}, chosen), ({"Q4 LINE": LEGACY}, "fc-du16-tvfast"),
                               ({"Q4 STREAM INFO": "Q4 STREAM INFO 0 0"}, "x-tvfast"),
                               ({"Q4 DENSE INFO": "Q4 DENSE INFO 0"}, "x-tvfast")):
            self.q.reset_mock()
            cmd = f"Q4 MODE {plan} 4 0"
            self.q.ask.side_effect = (read | override | {cmd: cmd}).__getitem__
            self.assertEqual(terminal.configure(self.q), (2, "mix4"))
            self.assertEqual(self.q.ask.call_args_list[-1], call(cmd))
            self.assertEqual(self.q.ask.call_args_list.count(call("Q4 STREAM")), 1)
            self.assertNotIn(call("Q4 LINE INFO"), self.q.ask.call_args_list)

    def test_automatic_decode_rejects_malformed_and_disappearing_views(self):
        self.replace("DEFAULT_PLAN", "pfast")
        self.replace("RESIDENT_PLANS", ("bc-du16-tvfast",))
        caps = ["Q4 " + c + " 1" for c in
                ("Q8", "JOINT", "BLOCK4", "EXPERT", "MIXER", "DECODE", "STREAM")]
        stream = f"Q4 STREAM INFO {terminal.ROUTER_BYTES} {terminal.EXPERT_BYTES}"
        dense = f"Q4 DENSE INFO {terminal.DENSE_BYTES}"
        for tail in (["Q4 DENSE 2"], ["Q4 DENSE 1", "Q4 STREAM INFO 123 0"],
                     ["Q4 DENSE 1", stream, "Q4 DENSE INFO 1"],
                     ["Q4 DENSE 1", stream, dense, PACK, "Q4 STREAM INFO 0 0"]):
            self.q.ask.side_effect = ["Q4 SMP 2", BASE, *caps, *tail]
            with self.assertRaises(ValueError):
                terminal.configure(self.q)
        self.assertNotIn(call("Q4 MODE bc-du16-tvfast 4 0"), self.q.ask.call_args_list)

    def test_opt_preserves_legacy_explicit_and_active_guests(self):
        default = "Q4 OPT 2 0"
        for replies in ([LEGACY], ["Q4 OPT 2 770000"], ["Q4 OPT 0 0"],
                        ["Q4 OPT 2 3"], [default, "Q4 QSA 0"],
                        [default, "Q4 QSA 7", "Q4 SESSION LAST 0 0 16 0 66158592 cold"]):
            self.q.ask.side_effect = replies
            terminal.prefer_large_projections(self.q)
            self.commands(*["Q4 OPT", "Q4 QSA", "Q4 SESSION LAST"][:len(replies)])

    def test_opt_requires_exact_echo_and_readback(self):
        queries = ["Q4 OPT 2 0", "Q4 QSA 7", "ERROR Q4 session"]
        target = "Q4 OPT 2 770000"
        for bad in (["Q4 OPT 2 08"], ["Q4 OPT 3 0"], [*queries, LEGACY],
                    [*queries, target, "Q4 OPT 2 0"]):
            self.q.ask.side_effect = bad
            with self.assertRaises(ValueError):
                terminal.prefer_large_projections(self.q)
        self.q.ask.reset_mock()
        self.q.ask.side_effect = [*queries, target, target]
        terminal.prefer_large_projections(self.q)
        self.commands("Q4 OPT", "Q4 QSA", "Q4 SESSION LAST", target, "Q4 OPT")

    def test_opt_only_for_automatic_resident_plan(self):
        self.replace("DEFAULT_PLAN", "pfast")
        apply = self.replace("prefer_large_projections", Mock())
        batch = self.replace("prefer_input_plan", Mock())
        select = self.replace("q8_selection", Mock())
        self.replace("extra_panels", Mock())
        for kwargs, plan, wanted in (
                ({}, "nt-ar-bc-du16-tvfast", False),
                ({"auto_opt": True}, "nt-ar-bc-du16-tvfast", True),
                ({"auto_opt": True, "prefill": "mix4"}, "nt-ar-bc-du16-tvfast", False),
                ({"auto_opt": True, "q8": "nt-ar-bc-du16-tvfast"}, "nt-ar-bc-du16-tvfast", False),
                ({"auto_opt": True}, "x-tvfast", False)):
            apply.reset_mock()
            batch.reset_mock()
            select.return_value = (plan, "mix4")
            self.q.ask.side_effect = ["Q4 SMP 2", f"Q4 MODE {plan} 4 0", PACK]
            terminal.configure(self.q, **kwargs)
            self.assertEqual(apply.call_args_list, [call(self.q)] if wanted else [])
            self.assertEqual(batch.call_args_list, apply.call_args_list)

    def test_prompt_plans_never_evict_a_session_or_change_legacy_guests(self):
        self.replace("INPUT_DEFAULT", (16, 47))
        default = "Q4 BATCH 4 0"
        opt = "Q4 OPT 2 770000"
        for replies in ([LEGACY], ["Q4 BATCH 8 1"], ["Q4 BATCH 16 47"],
                        [default, "Q4 OPT 1 0"], [default, opt, "Q4 QSA 3"],
                        [default, opt, "Q4 QSA 7", "Q4 SESSION LAST 0 0 32 0 66158592 cold"]):
            self.q.ask.side_effect = replies
            terminal.prefer_input_plan(self.q)
            self.commands(*["Q4 BATCH", "Q4 OPT", "Q4 QSA", "Q4 SESSION LAST"][:len(replies)])

    def test_prompt_plan_validates_echo_readback_and_bounds(self):
        self.replace("INPUT_DEFAULT", (16, 47))
        queries = ["Q4 BATCH 4 0", "Q4 OPT 2 770000", "Q4 QSA 7", "ERROR Q4 session"]
        target = "Q4 BATCH 16 47"
        for bad in (["Q4 BATCH 32 4"], ["Q4 BATCH 4 192"], ["Q4 BATCH 8 01"],
                    [*queries, LEGACY], [*queries, target, "Q4 BATCH 4 0"]):
            self.q.ask.side_effect = bad
            with self.assertRaises(ValueError):
                terminal.prefer_input_plan(self.q)
        self.q.ask.reset_mock()
        self.q.ask.side_effect = [*queries, target, target]
        terminal.prefer_input_plan(self.q)
        self.commands("Q4 BATCH", "Q4 OPT", "Q4 QSA", "Q4 SESSION LAST", target, "Q4 BATCH")

    def test_packed_pair_version_falls_back_on_first_input_image(self):
        self.replace("INPUT_DEFAULT", (16, 191))
        for supported, bits in ((None,63), (True,191), (False,191)):
            self.q.guide_state.return_value = supported
            target = f"Q4 BATCH 16 {bits}"
            self.q.ask.side_effect = ["Q4 BATCH 4 0", "Q4 OPT 2 770000", "Q4 QSA 7",
                                      "ERROR Q4 session", target, target]
            terminal.prefer_input_plan(self.q)
            self.commands("Q4 BATCH", "Q4 OPT", "Q4 QSA", "Q4 SESSION LAST", target, "Q4 BATCH")

    def test_wide_expert_count_and_quartet_mixers_with_verification(self):
        # Input 16+8+4+2 and verify 4+2 -> 6 expert groups, 10 HC groups.
        self.q.ask.side_effect = ["Q4 BATCH LAST 1 1 4 2400 1120 3920",
                                  "Q4 EXPERT LAST 240 1440 1780",
                                  "Q4 MIXER LAST 800 2880 800 2880"]
        groups = ("mix4", 1, 7)
        actual = terminal.input_counts(self.q, groups, (16, 63))
        lines = terminal.batch_status(self.q, "nt-ar-bc-du16-tvfast", groups, (1,1,4,0), actual)
        self.assertEqual(len(lines), 2)
        self.commands("Q4 BATCH LAST", "Q4 EXPERT LAST", "Q4 MIXER LAST")
        self.q.ask.side_effect = ["Q4 BATCH LAST 0 2047 2047 2620160 10480640 4585280"]
        self.assertEqual(terminal.input_counts(self.q, ("mix4", 0, 8188), (16,63))[1], 2047)

    def test_invalid_input_counts_are_rejected(self):
        for data in ("0 2 1 0 0 0", "0 0 32768 0 0 0", "0 0 0 1 0 0",
                     "0 0 0 0 1 0", "0 0 0 0 0 1", "-1 0 1 0 0 0"):
            self.q.ask.side_effect = ["Q4 BATCH LAST " + data]
            with self.assertRaises(ValueError):
                terminal.input_counts(self.q, ("mix4", 0, 4), (16,1))

    def test_new_q8_generation_checks_method_and_mode(self):
        m = "Q4 MODE j-tvfast 4 0"
        self.q.ask.side_effect = ["Q4 SMP 2", BASE, "Q4 Q8 1", "Q4 JOINT 1", LEGACY, PACK, m,
                                  "Q4 PREFIX 1 1 0 66813952", "Q4 PREFILL proj4 0 0",
                                  "Q4 PREFIX 1 1 16 66813952", "Q4 PREFILL proj4 1 5"]
        terminal.vocab.return_value = b"123 " * 40
        self.q.decode.return_value = (dict(tokens=[(0,1,"0","0")],eog=False,
                                           received_s=[.4],total_s=.5), b"")
        self.cli("--q8", "j-tvfast", "--prefill", "proj4", "hello")
        self.commands("Q4 SMP", "Q4 MODE", "Q4 Q8", "Q4 JOINT", "Q4 BLOCK4", "Q4 PACK", m,
                      "Q4 PREFIX ON", "Q4 PREFILL proj4", "Q4 PREFIX", "Q4 PREFILL")
        self.q.state.assert_called_once_with("cpu-state")

    def test_q8_requires_four_lanes_and_bounded_names(self):
        for flags in (("--threads","2"), ("--baseline",), ("--status",), ("--clear-prefix",)):
            with self.assertRaises(SystemExit):
                self.cli("--q8", "tvfast", *flags)
        self.client.assert_not_called()
        for bad in ("j-r-vfast 4", "j-base 4", "j-tvfast 2", "r-sfast 4", "k-tvfast 2", "r-kp-tvfast 4"):
            self.q.ask.side_effect = ["Q4 SMP 2", f"Q4 MODE {bad} 0"]
            with self.assertRaises(ValueError):
                terminal.cpu_mode(self.q)

    def test_new_q8_status_only_reads(self):
        self.q.ask.side_effect = ["Q4 SMP 2", "Q4 MODE r-vfast 4 0",
                                  "Q4 PACKED 2585591808 415", "Q4 PREFIX 1 1 16 66813952",
                                  "Q4 PREFILL qkv4 1 5", "Q4 JOINT LAST 10097 1820 2000"]
        out, _ = self.cli("--status")
        self.assertIn("r-vfast", out)
        self.assertIn("qkv4", out)
        self.assertIn("1,820 組で入力を共用", out)
        self.assertIn("2,000 回削減", out)
        self.commands("Q4 SMP", "Q4 MODE", "Q4 PACKED", "Q4 PREFIX", "Q4 PREFILL",
                      "Q4 JOINT LAST")

    def test_status_identifies_pairing_and_mixer_calls(self):
        self.q.ask.side_effect = ["Q4 SMP 2", "Q4 MODE kp-tvfast 4 0",
                                  "Q4 PACKED 2585591808 415", "Q4 PREFIX 1 1 16 66813952",
                                  "Q4 PREFILL mix4 1 5", "Q4 EXPERT LAST 240 880 1729",
                                  "Q4 MIXER LAST 480 1760 480 1760"]
        out, _ = self.cli("--status")
        self.assertIn("1,729 組を 2 位置ずつ同時に計算", out)
        self.assertIn("Q8 で 480 回、BF16 で 480 回", out)
        self.commands("Q4 SMP", "Q4 MODE", "Q4 PACKED", "Q4 PREFIX", "Q4 PREFILL",
                      "Q4 EXPERT LAST", "Q4 MIXER LAST")
        self.q.decode.assert_not_called()
        self.vocabulary.assert_not_called()

    def test_status_distinguishes_sequential_and_unsupported(self):
        self.q.ask.side_effect = ["Q4 EXPERT LAST 240 880 1729", "Q4 MIXER LAST 0 0 480 1760",
                                  "Q4 JOINT LAST 14273 2476 2656", "ERROR Q4 no stats"]
        lines = terminal.batch_status(self.q, "kg-tvfast", ("mixb4", 1, 5))
        self.assertIn("同じ CPU で順次", lines[0])
        self.assertIn("Q8 で 0 回", lines[1])
        self.assertIn("入力と作業指示", terminal.batch_status(self.q, "j-tvfast", ("proj4", 1, 9))[0])
        self.assertEqual(terminal.batch_status(self.q, "j-tvfast", ("off", 0, 0)), [])
        self.assertEqual(terminal.batch_status(self.q, "tvfast", ("both4", 1, 5)), [])
        self.assertEqual(terminal.batch_status(self.q, "sfast", None), [])
        self.commands("Q4 EXPERT LAST", "Q4 MIXER LAST", "Q4 JOINT LAST", "Q4 JOINT LAST")

    def test_status_rejects_inconsistent_or_truncated_batch_counts(self):
        for plan, method, reply in (
            ("kp-tvfast", "both4", "Q4 EXPERT LAST 240 880 3521"),
            ("g-tvfast", "both4", "Q4 EXPERT LAST 240 879 22"),
            ("p-tvfast", "both4", "Q4 EXPERT LAST 240 880"),
            ("tvfast", "mix4", "Q4 MIXER LAST 480 1760 480 1759"),
            ("tvfast", "mixq4", "Q4 MIXER LAST 480 1760 480 1760"),
            ("r-tvfast", "off", "Q4 JOINT LAST 1 20 50"),
            ("j-tvfast", "off", "Q4 JOINT LAST 1999999 2 4"),
            ("j-tvfast", "off", "Q4 JOINT LAST 203 1 2 extra"),
        ):
            self.q.ask.side_effect = [reply]
            with self.assertRaises(ValueError):
                terminal.batch_status(self.q, plan, (method, 1, 5))

    def test_interactive_baseline_and_detach(self):
        with patch.object(terminal, "ask") as ask, patch("builtins.input", side_effect=["hello", "/detach"]):
            self.cli("--baseline")
        ask.assert_called_once_with("hello", 64, self.pieces, threads=None, baseline=True, no_prefix=False, prefill=None, q8=None)


if __name__ == "__main__":
    unittest.main()
