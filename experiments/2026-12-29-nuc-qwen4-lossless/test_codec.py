"""Synthetic round trips and rejection tests. No model data is used."""
from pathlib import Path
import random
import sys
import unittest
sys.path.insert(0,str(Path(__file__).resolve().parent))
import archive as a


class Checks(unittest.TestCase):
    def test_codec(self):
        codec=a.Codec()
        rng=random.Random(35256)
        for k,stride in enumerate(a.BLOCK):
            for n in (1,17,1027):
                size=stride*n
                for raw in [bytes(size),bytes([255])*size,rng.randbytes(size),
                            bytes(i%256 for i in range(size))]:
                    for m in a.OPTIONS[k]:
                        packed=codec.compress(k,m,raw)
                        self.assertEqual(codec.decompress(k,m,packed,size),raw)
                        self.assertEqual(packed,codec.compress(k,m,raw))
                        for bad in (packed[:-1],packed+b"\0"):
                            with self.assertRaises(ValueError):
                                codec.decompress(k,m,bad,size)

    def test_bad_table(self):
        codec=a.Codec()
        raw=bytes([0,4,2,1,255,0,9,254])*18
        packed=bytearray(codec.compress(5,'C',raw))
        off=4+int.from_bytes(packed[:4],"little")
        for point in (off,len(packed)-4):
            bad=packed.copy()
            bad[point:point+4]=bytes([255])*4
            with self.assertRaises(ValueError):
                codec.decompress(5,'C',bytes(bad),len(raw))
        with self.assertRaises(ValueError):
            codec.compress(5,'D',raw[:-1])
        with self.assertRaises(ValueError):
            codec.compress(3,'D',raw)

    def test_archive(self):
        # No model dependency: mock only the fixed layout and expected hashes.
        import contextlib
        from hashlib import sha256
        import io
        import tempfile
        from unittest.mock import patch

        rng=random.Random(606)
        blobs=[b"content"*123, rng.randbytes(18*2000), bytes(144*2048)]
        entries=[(len(b),sha256(b).hexdigest()) for b in blobs]
        plan=[a.Frame(i,0,len(b),k,"",0) for i,(b,k) in enumerate(zip(blobs,[0,4,5]),1)]
        with tempfile.TemporaryDirectory() as root, contextlib.redirect_stdout(io.StringIO()), \
            patch.multiple(a,FILES=entries,TOTAL=sum(map(len,blobs)),frames=lambda path:plan):
            root=Path(root)
            source=root/"source"
            source.mkdir()
            for i,b in enumerate(blobs,1): (source/a.name(i)).write_bytes(b)
            path=root/"archive"
            result=a.pack(source,path)
            self.assertEqual(result["bytes"],path.stat().st_size)
            self.assertEqual(result["frames"],3)
            with self.assertRaises(ValueError):
                a.pack(source,path)
            source.rename(root/"offline")
            restored=root/"restore"
            a.verify(path,restored)
            for i,b in enumerate(blobs,1):
                self.assertEqual(b,(restored/a.name(i)).read_bytes())
            with self.assertRaises(ValueError):
                a.verify(path,restored)
            packed=path.read_bytes()
            corrupt=bytearray(packed)
            corrupt[-1]^=8
            for payload in [packed[1:],packed[:-1],packed+b"extra",corrupt]:
                bad=root/"bad"
                bad.write_bytes(payload)
                with self.assertRaises(ValueError):
                    a.verify(bad)
            with patch.object(a,"FILES",[(n,"f"*64) for n,h in entries]):
                with self.assertRaises(ValueError):a.verify(path)

if __name__=="__main__":
    unittest.main()
