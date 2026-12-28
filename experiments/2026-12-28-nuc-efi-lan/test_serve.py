"""Offline checks of the Mac sender. No device or real pairing is needed."""
from contextlib import redirect_stdout
import hashlib
import io
from pathlib import Path
import struct
import sys
from tempfile import TemporaryDirectory
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parents[2]/"nuc/lanboot"))
import serve


def image():
    data = bytearray(65536)
    data[:2] = b"MZ"
    struct.pack_into("<I", data, 60, 128)
    data[128:134] = b"PE\0\0\x64\x86"
    data[152:154] = b"\x0b\x02"
    data[220:222] = b"\x0a\0"
    marker = b"READY pillm-nuc/1\0NUC RAM waiting for model"
    data[512:512+len(marker)] = marker
    return bytes(data)


def sha(data):
    return hashlib.sha256(data).hexdigest()


class Wire:
    def __init__(self, responses):
        self.responses = responses
        self.written = []

    def settimeout(self, seconds):
        assert 0 < seconds <= 120

    def makefile(self, mode):
        assert mode == "rb"
        return io.BytesIO(self.responses)

    def sendall(self, payload):
        self.written.append(payload)


class SenderTests(unittest.TestCase):
    def setUp(self):
        tmp = TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.keys = Path(tmp.name)/"keys"
        self.file = Path(tmp.name)/"app.efi"
        with redirect_stdout(io.StringIO()):
            serve.create(self.keys)
        self.key = serve.signer(self.keys)
        self.nonce = bytes(range(32))
        self.public = self.key.public_key().public_bytes_raw()
        self.hello = f"READY pillm-lanboot/1 {self.nonce.hex()} {self.public.hex()}\n".encode()

    def test_key_creation_is_exclusive(self):
        with self.assertRaises(FileExistsError):
            serve.create(self.keys)
        self.assertEqual(serve.signer(self.keys).public_key().public_bytes_raw(), self.public)

    def test_key_file_and_directory_permissions(self):
        private = self.keys/"private"
        self.keys.chmod(0o755)
        with self.assertRaisesRegex(ValueError, "directory"):
            serve.signer(self.keys)
        self.keys.chmod(0o700)
        private.chmod(0o640)
        with self.assertRaisesRegex(ValueError, "private signing key"):
            serve.signer(self.keys)
        private.chmod(0o600)
        (self.keys/"public").write_bytes(bytes(32))
        with self.assertRaisesRegex(ValueError, "do not match"):
            serve.signer(self.keys)

    def test_reject_unselected_or_non_application(self):
        data = image()
        self.file.write_bytes(data)
        self.assertEqual(serve.application(self.file, sha(data)), data)
        for digest in ("", "x"*64, "0"*64):
            with self.assertRaises(ValueError):
                serve.application(self.file, digest)
        for pos in (0, 60, 63, 128, 132, 152, 220, 512, 536):
            b = bytearray(data)
            b[pos] ^= 1
            self.file.write_bytes(b)
            with self.subTest(pos=pos), self.assertRaises(ValueError):
                serve.application(self.file, sha(b))
        self.file.write_bytes(data[:100])
        with self.assertRaisesRegex(ValueError, "length"):
            serve.application(self.file, sha(data[:100]))

    def test_accept_challenge_only(self):
        for greet in (self.hello.replace(self.nonce.hex().encode(), b"0"*64),
                      self.hello.replace(self.public.hex().encode(), b"0"*64),
                      self.hello.rstrip()+b" other.efi\n", b"GET /boot.efi\n", b""):
            w = Wire(greet)
            with self.assertRaises(ValueError):
                serve.transfer(w, self.key, image())
            self.assertEqual(w.written, [])

    def test_nothing_beyond_manifest_on_rejection(self):
        w = Wire(self.hello+b"REJECT signature\n")
        with self.assertRaisesRegex(ValueError, "manifest"):
            serve.transfer(w, self.key, image())
        self.assertEqual([len(x) for x in w.written], [100])

    def test_expected_transfer_and_digest(self):
        data = image()
        for digest in (sha(data), "0"*64):
            w = Wire(self.hello+f"SEND efi {len(data)}\nVERIFIED {digest}\n".encode())
            with redirect_stdout(io.StringIO()):
                if digest == sha(data):
                    serve.transfer(w, self.key, data)
                else:
                    with self.assertRaisesRegex(ValueError, "verified"):
                        serve.transfer(w, self.key, data)
            header, payload = w.written
            self.assertEqual(payload, data)
            self.assertEqual(header[:36], struct.pack("<I", len(data))+hashlib.sha256(data).digest())
            self.key.public_key().verify(header[36:], serve.DOMAIN+self.nonce+header[:36])

    def test_resume_does_not_send_image_or_quit(self):
        ready = b"READY pillm-nuc/1\nPONG\nRAM 1\nMODEL QW41 1929527360 1ef377ed pi-block-guide-avx2-pool4\nDETACHED\n"
        conn = Wire(ready)
        with redirect_stdout(io.StringIO()):
            serve.resume(conn)
        self.assertEqual(conn.written, [b"PING\n", b"CAPS\n", b"STATUS\n", b"DETACH\n"])
        w = Wire(ready.replace(b"RAM 1", b"RAM 0"))
        with self.assertRaises(ValueError):
            serve.resume(w)
        self.assertNotIn(b"DETACH\n", w.written)
        for bad in (b"MODEL\x1b", b"MODEL junk", b"MODEL  "):
            with self.assertRaises(ValueError):
                serve.resume(Wire(ready.replace(b"MODEL", bad)))


if __name__ == "__main__":
    unittest.main()
