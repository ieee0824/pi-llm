"""Mac transport checks, no boot-variable access, no network or real keys."""
from contextlib import redirect_stdout
from io import BytesIO, StringIO
from pathlib import Path
import sys
import unittest
from unittest.mock import Mock, patch

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent/"2026-12-29-nuc-igpu-panel-share"))
sys.path.insert(0, str(HERE.parents[1]/"nuc/lanboot"))
import board_share
import restart
import serve

KEY = serve.Ed25519PrivateKey.generate()
PUB = KEY.public_key().public_bytes_raw().hex()
NONCE = bytes(range(32)).hex()
READY = ("READY pillm-nuc/1\nPONG\nRAM 1\nSESSION id=24 max=24 ready=1\n"
         "RESTART id=24 idle=1 current=0007 first=0007 next=none\n")
Q = f"CHALLENGE cold id=24 boot=0007 first=0007 nonce={NONCE} key={PUB}\n"


def fake_exchange(data, expected, conn, address=serve.NUC, observed=None):
    inp = BytesIO(data.encode())
    conn.makefile.return_value = inp
    conn.__enter__ = lambda c:c
    conn.__exit__ = lambda *args:None
    server = Mock()
    server.accept.return_value = conn,(address,23)
    with redirect_stdout(StringIO()):
        restart.on_listener(server,expected,KEY,5,observed)
    server.accept.assert_called_once()
    return [arg.args[0] for arg in conn.sendall.call_args_list]


class TestRestart(unittest.TestCase):
    def test_authenticate_last_slot(self):
        sent = fake_exchange(READY+Q+"RESTARTING cold id=24\n",24,Mock())
        self.assertEqual(sent[:-1],[b"PING\n",b"CAPS\n",b"IGPU SESSION\n",
                                  b"RESTART STATUS\n",b"RESTART COLD 24\n"])
        KEY.public_key().verify(sent[-1],restart.DOMAIN+bytes.fromhex(NONCE)+bytes([24,7,0,7,0]))

    def test_observed_auto_boot_must_match_exactly(self):
        ready = READY.replace("first=0007","first=0004")
        challenge = Q.replace("first=0007","first=0004")
        pair = "0007/0004"
        sent = fake_exchange(ready+challenge+"RESTARTING cold id=24\n",24,Mock(),observed=pair)
        self.assertEqual(sent[-2], b"RESTART COLD 24 OBSERVED 0007/0004\n")
        KEY.public_key().verify(sent[-1],restart.DOMAIN+bytes.fromhex(NONCE)+bytes([24,7,0,4,0]))
        for state,observed in [(ready,None), (ready,"0004/0007"), (ready,"0007/0003"),
                               (ready.replace("next=none","next=0007"),pair), (READY,pair)]:
            c=Mock()
            with self.subTest(observed=observed), self.assertRaises(ValueError):
                fake_exchange(state+"DETACHED\n",24,c,observed=observed)
            self.assertFalse(any(v.args[0].startswith(b"RESTART COLD") for v in c.sendall.call_args_list))
        for wrong in [Q, challenge.replace("0007","0001"),challenge.replace("first=0004 ","")]:
            c=Mock()
            with self.assertRaises(ValueError):
                fake_exchange(ready+wrong,24,c,observed=pair)
            self.assertEqual(c.sendall.call_count,5)

    def test_mismatches_and_read_only(self):
        sent = fake_exchange(READY+"DETACHED\n",None,Mock())
        self.assertEqual(sent[-1],b"IGPU DETACH\n")
        self.assertEqual(len(sent),5)
        for before,after,expected in [
            ("0007","0007",23), ("idle=1","idle=0",24),
            ("first=0007","first=0008",24), ("next=none","next=0001",24),
            ("ready=1","ready=0",24), ("RESTART id=24","RESTART id=23",24),
            ("RESTART id=24","ERROR reserved",24),
        ]:
            c=Mock()
            with self.subTest(bad=after), self.assertRaises(ValueError):
                fake_exchange(READY.replace(before,after)+"DETACHED\n",expected,c)
            self.assertFalse(any(v.args[0].startswith(b"RESTART COLD") for v in c.sendall.call_args_list))
        c=Mock()
        with self.assertRaises(ValueError):
            fake_exchange(READY,24,c,"127.0.0.1")
        c.sendall.assert_not_called()

    def test_challenge_and_no_retry(self):
        for before,after in [(NONCE,"00"*32),(PUB,"01"*32),("id=24","id=12"),
                             ("0007","000a"),("CHALLENGE","OTHER")]:
            c=Mock()
            with self.subTest(bad=after), self.assertRaises(ValueError):
                fake_exchange(READY+Q.replace(before,after),24,c)
            self.assertEqual(c.sendall.call_count,5)
        c=Mock()
        with self.assertRaises(ValueError):
            fake_exchange(READY+Q,24,c)
        self.assertEqual(c.sendall.call_count,6)

    def test_command_line_guards(self):
        for args in [["--restart","25"],["--restart","-1"],["--restart","1","--next-efi","missing"],
                     ["--restart-status","--restart","24"],["--restart-status","--observed-boot","0005/0004"],
                     ["--restart","1","--observed-boot","5/4"]]:
            with patch.object(sys,"stderr",StringIO()), self.assertRaises(SystemExit):
                restart.main(args)
        for args in [["--attach","x","--restart-from","1"],["--boot","x","--restart-from","25"],
                     ["--boot","x","--observed-boot","0005/0004"],
                     ["--boot","x","--restart-from","1","--observed-boot","5/4"]]:
            with patch.object(sys,"stderr",StringIO()), self.assertRaises(SystemExit):
                board_share.main(args)

    def test_old_boot_has_no_reset(self):
        app, boot = Mock(), Mock()
        with patch.object(serve,"listener") as listener, patch.object(serve,"signer",return_value=KEY), \
             patch.object(serve,"respond") as send, patch.object(restart,"on_listener") as reset, \
             patch.object(serve.select,"select",side_effect=[([app],[],[]),([boot],[],[]),([app],[],[])]), \
             redirect_stdout(StringIO()):
            listener.return_value.__enter__.return_value=boot
            board_share.session.boot(serve,app,b"image",120)
            reset.assert_not_called()
            send.assert_called_once()
            send.reset_mock()
            board_share.session.boot(serve,app,b"image",120,restart_from=24,observed_boot="0005/0004")
            reset.assert_called_once_with(app,24,KEY,120,"0005/0004")
            send.assert_called_once()

    def test_restart_reoffers_only_the_same_image_once(self):
        app, boot = Mock(), Mock()
        listener_events = [([boot],[],[]),([boot],[],[]),([app],[],[])]
        with patch.object(serve,"listener") as listener, patch.object(serve,"signer",return_value=KEY), \
             patch.object(serve,"respond") as send, patch.object(restart,"on_listener") as reset, \
             patch.object(serve.select,"select",side_effect=listener_events), redirect_stdout(StringIO()):
            listener.return_value.__enter__.return_value=boot
            board_share.session.boot(serve,app,b"same",120,restart_from=1)
            reset.assert_called_once_with(app,1,KEY,120,None)
            self.assertEqual(send.call_count,2)
            for call in send.call_args_list:
                self.assertEqual(call.args[:4],([boot],serve.NUC,KEY,b"same"))

    def test_dont_retry_after_uncertain_reset(self):
        with patch.object(serve,"listener"), patch.object(serve,"signer",return_value=KEY), \
             patch.object(serve,"respond") as send, patch.object(restart,"on_listener") as reset, \
             patch.object(serve.select,"select",return_value=([],[],[])), \
             redirect_stdout(StringIO()), self.assertRaises(ValueError):
            try:
                board_share.session.boot(serve,Mock(),b"image",120,restart_from=1)
            finally:
                reset.assert_called_once()
                send.assert_not_called()


if __name__=="__main__":
    unittest.main()
