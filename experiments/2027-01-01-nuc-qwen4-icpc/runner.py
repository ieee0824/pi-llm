"""Local macOS judge for generated Python 3. Compare expected output in the caller.

Seatbelt is applied inside a trusted, isolated interpreter so even exec of the
interpreter itself can stay denied. Never fall back to an unsandboxed run.
The RSS guard samples, so it can miss transient peaks. Use a dedicated VM for
hostile submissions. Only the source and the current case go to this process.
"""

import ctypes
import math
import os
import selectors
import signal
import subprocess
import sys
import tempfile
import time

MEMORY_LIMIT = 512 * 1024**2
OUTPUT_LIMIT = 8 * 1024**2

_CHILD = r'''
import ctypes as c, json, os, resource, site, sys, types

status, length, cpu = map(int, sys.argv[1:])
for kind, value in ((resource.RLIMIT_CPU, cpu), (resource.RLIMIT_CORE, 0),
                    (resource.RLIMIT_FSIZE, 0), (resource.RLIMIT_NOFILE, 32),
                    (resource.RLIMIT_NPROC, 0)):
    resource.setrlimit(kind, (value, value))

stdlib = os.path.realpath(os.__file__).rsplit("/", 1)[0]
profile = f"""(version 1)
(deny default)
(allow file-read* file-map-executable
    (subpath "/usr/lib")
    (subpath "/System/Library/Frameworks")
    (subpath {json.dumps(stdlib)}))
(deny file-read* file-map-executable (subpath {json.dumps(stdlib + "/site-packages")}))"""
apply = c.CDLL("/usr/lib/libsandbox.1.dylib").sandbox_init
apply.argtypes = [c.c_char_p, c.c_uint64, c.POINTER(c.c_char_p)]
error = c.c_char_p()
if apply(profile.encode(), 0, c.byref(error)) != 0:
    raise RuntimeError(error.value or "sandbox_init failed")
site.setquit()  # Restore exit()/quit() with -S, without loading site-packages.
os.write(status, b"R")

# Consume exactly the source prefix, leaving fd 0 at the first input byte.
source = bytearray()
while len(source) < length:
    data = os.read(0, min(65536, length - len(source)))
    if not data:
        raise EOFError("missing source")
    source.extend(data)
try:
    code = compile(source, "main.py", "exec")
except (SyntaxError, ValueError, OverflowError, RecursionError):
    os.write(status, b"C")
    sys.exit(1)
os.write(status, b"X")
os.close(status)
sys.argv = ["main.py"]
main = sys.modules["__main__"] = types.ModuleType("__main__")
main.__file__ = sys.argv[0]
exec(code, vars(main))
'''


def _resident(process, read):
    # <sys/proc_info.h> PROC_PIDTASKINFO. Second uint64_t is pti_resident_size.
    info = (ctypes.c_uint64 * 12)()
    size = ctypes.sizeof(info)
    if read(process.pid, 4, ctypes.c_uint64(0), info, size) != size:
        # Darwin may tear down the task just before waitpid observes its exit.
        try:
            process.wait(timeout=0.05)
        except subprocess.TimeoutExpired as exc:
            raise RuntimeError("cannot monitor child memory") from exc
        return 0
    return info[1]


def _monitor(process, control, payload, seconds):
    proc_pidinfo = ctypes.CDLL("/usr/lib/libproc.dylib").proc_pidinfo
    started = time.monotonic()
    deadline = started + 5
    status, output, errors = bytearray(), bytearray(), bytearray()
    with selectors.DefaultSelector() as events:
        for stream, buffer in ((control, status), (process.stdout, output), (process.stderr, errors)):
            events.register(stream, selectors.EVENT_READ, buffer)
        os.set_blocking(process.stdin.fileno(), False)
        while events.get_map() or process.poll() is None:
            now = time.monotonic()
            if now >= deadline:
                if not status:
                    raise RuntimeError("sandbox startup timed out")
                return "TLE", b"", now - started
            if process.poll() is None and _resident(process, proc_pidinfo) > MEMORY_LIMIT:
                return "RE", b"", now - started
            for key, event in events.select(min(0.01, deadline - now)):
                if event & selectors.EVENT_WRITE:
                    try:
                        payload = payload[os.write(key.fd, payload[:65536]):]
                    except BlockingIOError:
                        continue
                    except BrokenPipeError:
                        payload = b""
                    if not payload:
                        events.unregister(process.stdin)
                        process.stdin.close()
                    continue
                chunk = os.read(key.fd, 65536)
                if not chunk:
                    events.unregister(key.fileobj)
                    continue
                if key.fileobj is control and not status and chunk.startswith(b"R"):
                    started = time.monotonic()
                    deadline = started + seconds
                    events.register(process.stdin, selectors.EVENT_WRITE)
                key.data.extend(chunk)
                if len(output) + len(errors) > OUTPUT_LIMIT:
                    return "OLE", b"", time.monotonic() - started
    elapsed = time.monotonic() - started
    if status == b"RC":
        return "CE", b"", elapsed
    if status != b"RX":
        raise RuntimeError(f"sandbox failed ({process.returncode}): {bytes(errors[:512])!r}")
    if process.returncode in (-signal.SIGXCPU, -signal.SIGKILL) and elapsed >= seconds:
        return "TLE", b"", elapsed
    return ("OK" if process.returncode == 0 else "RE"), bytes(output), elapsed


def run(source: str, stdin: bytes, *, seconds=10) -> tuple[str, bytes, float]:
    """Return OK/CE/RE/TLE/OLE, stdout and seconds from launch of the submission."""
    if sys.platform != "darwin":
        raise RuntimeError("requires macOS Seatbelt")
    if not (0 < seconds < math.inf):
        raise ValueError("seconds must be positive and finite")
    encoded = source.encode("utf-8")
    with tempfile.TemporaryDirectory(dir="/private/tmp") as directory:
        reader, writer = os.pipe()
        with os.fdopen(reader, "rb") as control, os.fdopen(writer, "wb") as marker:
            command = [sys.executable, "-I", "-S", "-B", "-X", "utf8", "-c", _CHILD,
                       str(writer), str(len(encoded)), str(math.ceil(seconds) + 1)]
            with subprocess.Popen(
                command, env={"LC_ALL": "C"}, cwd=directory, start_new_session=True,
                stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                pass_fds=(writer,), bufsize=0,
            ) as process:
                marker.close()
                try:
                    return _monitor(process, control, memoryview(encoded + stdin), seconds)
                finally:
                    if process.poll() is None:
                        process.kill()
                    process.wait()
