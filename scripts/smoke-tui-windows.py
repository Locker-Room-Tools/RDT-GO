import ctypes
import msvcrt
from pathlib import Path
import subprocess
import sys
import tempfile
import time
from typing import TextIO

from winpty import PtyProcess


def console_mode(stream: TextIO) -> int:
    handle = ctypes.c_void_p(msvcrt.get_osfhandle(stream.fileno()))
    mode = ctypes.c_uint32()
    if not ctypes.windll.kernel32.GetConsoleMode(handle, ctypes.byref(mode)):
        raise ctypes.WinError()
    return mode.value


def console_probe(binary: Path) -> None:
    subprocess.run([binary], stdin=subprocess.DEVNULL, check=True, timeout=5)
    redirected = subprocess.check_output([binary], timeout=5)
    assert redirected.startswith(b"Usage:")

    before = (console_mode(sys.stdin), console_mode(sys.stdout))
    subprocess.run([binary], check=True, timeout=15)
    assert before == (console_mode(sys.stdin), console_mode(sys.stdout))
    assert not list(Path.cwd().iterdir())
    print("RDT_CONSOLE_RESTORED", flush=True)
    assert input() == "console input"
    print("RDT_CONSOLE_OK", flush=True)
    input()


def expect(process: PtyProcess, marker: str) -> None:
    output = ""
    deadline = time.monotonic() + 10
    while marker not in output and time.monotonic() < deadline:
        try:
            output += process.read()
        except (EOFError, TimeoutError) as error:
            raise AssertionError(f"Expected {marker!r}, received {output!r}") from error
    assert marker in output, f"Expected {marker!r}, received {output!r}"


def smoke(binary: Path) -> None:
    for cancel in ("\x1b", "\x03"):
        with tempfile.TemporaryDirectory() as project:
            process = PtyProcess.spawn(
                [sys.executable, str(Path(__file__).resolve()), str(binary), "--console"],
                cwd=project,
            )
            try:
                process.fileobj.settimeout(10)
                expect(process, "Presets")
                process.write(cancel)
                expect(process, "RDT_CONSOLE_RESTORED")
                process.write("console input\r")
                expect(process, "RDT_CONSOLE_OK")
                process.write("\r")
            finally:
                process.close()


if __name__ == "__main__":
    executable = Path(sys.argv[1]).resolve()
    if sys.argv[2:] == ["--console"]:
        console_probe(executable)
    else:
        smoke(executable)
