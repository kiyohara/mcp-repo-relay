#!/usr/bin/env python3
"""Run run.sh (in this folder) on a pseudo terminal and do the manual action itself.

usage: scripts/manual/hub-terminal/sim.py 40|41

#40: writes Ctrl-C (0x03) to the terminal, so the kernel sends SIGINT to the
     foreground process group, as a real terminal does.
#41: closes the terminal (the master side), so the kernel sends SIGHUP, as
     closing a terminal window does.

This checks run.sh and check.py, and the kernel's part of the story. It does
not replace the run in a real terminal application. It exits with 0 when the
report says "RESULT: PASS", and with 1 otherwise.
"""
import os
import pty
import select
import sys
import time

if len(sys.argv) != 2 or sys.argv[1] not in ("40", "41"):
    sys.stderr.write("usage: %s 40|41\n" % sys.argv[0])
    sys.exit(64)
case = sys.argv[1]
here = os.path.dirname(os.path.abspath(__file__))
root = os.path.dirname(os.path.dirname(os.path.dirname(here)))
# The same place as REPORT in run.sh.
report = os.path.join(root, "bin", "manual", "hub-terminal", "report-%s.txt" % case)
# Do not read a report of an earlier run if run.sh stops before it removes it.
if os.path.exists(report):
    os.remove(report)

pid, master = pty.fork()
if pid == 0:
    os.execv("/bin/bash", ["bash", os.path.join(here, "run.sh"), case])

buf = b""
acted = False
closed = False
deadline = time.time() + 240
while time.time() < deadline:
    if not closed:
        r, _, _ = select.select([master], [], [], 0.2)
        if r:
            try:
                data = os.read(master, 4096)
            except OSError:
                data = b""
            if not data:
                break
            buf += data
            sys.stdout.write(data.decode(errors="replace"))
            sys.stdout.flush()
    else:
        time.sleep(0.2)
        if os.path.exists(report):
            time.sleep(1)
            break
    if not acted and (b"Press Ctrl-C now" in buf or b"Close this terminal window now" in buf):
        time.sleep(1)
        acted = True
        if case == "40":
            os.write(master, b"\x03")
            print("\n[sim] wrote Ctrl-C to the terminal", flush=True)
        else:
            os.close(master)
            closed = True
            print("\n[sim] closed the terminal", flush=True)

if case == "41":
    print(open(report).read() if os.path.exists(report) else "[sim] no report")
try:
    os.waitpid(pid, 0)
except ChildProcessError:
    pass

text = open(report).read() if os.path.exists(report) else ""
print("[sim] report: %s" % report)
sys.exit(0 if "\nRESULT: PASS\n" in text else 1)
