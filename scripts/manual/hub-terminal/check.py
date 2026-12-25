#!/usr/bin/env python3
"""Watcher for the manual checks #40 and #41 of docs/dev/manual-test/ (section 4).

run.sh (in this folder) starts it before the hub. It moves into its own
session (so a Ctrl-C in the terminal, or closing the terminal, does not reach
it), waits for the hub to become ready, checks the processes, asks the user
for the one manual action, and then checks what is left. It writes a report
with one line per check and an overall PASS or FAIL.

It reads nothing secret: the config of these checks has no [secrets], and the
token is a dummy value.
"""
import argparse
import os
import re
import shutil
import subprocess
import time


def say(tty, text):
    """Write a line to the terminal of run.sh (best effort)."""
    try:
        with open(tty, "w") as f:
            f.write(text + "\n")
    except OSError:
        pass


def read(path):
    try:
        with open(path, errors="replace") as f:
            return f.read()
    except OSError:
        return ""


def wait_for(cond, timeout, step=0.1):
    end = time.time() + timeout
    while time.time() < end:
        v = cond()
        if v:
            return v
        time.sleep(step)
    return cond()


def alive(pid):
    try:
        os.kill(pid, 0)
        return True
    except ProcessLookupError:
        return False
    except PermissionError:
        return True


def ps_row(pid):
    """Return (ppid, pgid, tt, stat) of pid, or None."""
    out = subprocess.run(
        ["ps", "-o", "ppid=,pgid=,tt=,stat=", "-p", str(pid)],
        capture_output=True, text=True).stdout.split()
    if len(out) < 4:
        return None
    return int(out[0]), int(out[1]), out[2], out[3]


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--case", choices=["40", "41"], required=True)
    ap.add_argument("--dir", required=True)
    ap.add_argument("--tty", required=True)
    ap.add_argument("--report", required=True)
    a = ap.parse_args()

    # Leave the terminal's session: fork, then setsid in the child.
    if os.fork() != 0:
        os._exit(0)
    os.setsid()
    devnull = os.open(os.devnull, os.O_RDWR)
    for fd in (0, 1, 2):
        os.dup2(devnull, fd)

    d = a.dir
    log_path = os.path.join(d, "hub.log")
    sock = os.path.join(d, "s", "h.sock")
    want_signal = "interrupt" if a.case == "40" else "hangup"
    results = []  # (ok, name, detail)

    def check(ok, name, detail=""):
        results.append((bool(ok), name, detail))

    def finish():
        ok_all = all(r[0] for r in results)
        lines = ["manual check #%s (docs/dev/manual-test/ section 4)" % a.case, ""]
        for ok, name, detail in results:
            lines.append("%s  %s%s" % ("PASS" if ok else "FAIL", name,
                                        ("  [" + detail + "]") if detail else ""))
        lines += ["", "RESULT: " + ("PASS" if ok_all else "FAIL"), ""]
        lines.append("--- hub.log ---")
        lines.append(read(log_path).rstrip())
        text = "\n".join(lines) + "\n"
        for p in (a.report, os.path.join(d, "report.txt")):
            try:
                with open(p, "w") as f:
                    f.write(text)
            except OSError:
                pass
        with open(os.path.join(d, "report.done"), "w") as f:
            f.write("done\n")
        say(a.tty, "")
        say(a.tty, "[check] RESULT: %s  (report: %s)" % ("PASS" if ok_all else "FAIL", a.report))

    # 1. The hub becomes ready.
    def ready():
        return 'msg="hub is ready"' in read(log_path)
    rc_path = os.path.join(d, "hub.rc")
    wait_for(lambda: ready() or os.path.exists(rc_path), 90)
    if not ready():
        check(False, "hub is ready within 90 s",
              "the hub exited with code %s" % read(rc_path).strip() if os.path.exists(rc_path) else "timeout")
        finish()
        return
    check(True, "hub is ready")

    m = re.search(r'msg="upstream process started".*?\bpid=(\d+)', read(log_path))
    if not m:
        check(False, "the log has the pid of the upstream child")
        finish()
        return
    child = int(m.group(1))
    row = ps_row(child)
    if not row:
        check(False, "the upstream child is running", "pid %d" % child)
        finish()
        return
    hub = row[0]

    # 2. A request reaches the child through the hub.
    out = subprocess.run(
        ["curl", "-s", "-o", os.devnull, "-D", "-", "--max-time", "20",
         "--unix-socket", sock, "-X", "POST",
         "-H", "Content-Type: application/json",
         "-H", "Accept: application/json, text/event-stream",
         "-d", '{"jsonrpc":"2.0","id":1,"method":"ping"}', "http://hub/mcp"],
        capture_output=True, text=True).stdout
    first = out.splitlines()[0].strip() if out else "(no answer)"
    check(first.startswith("HTTP/1.1 200") and "x-relay-error" not in out.lower(),
          "a request through the hub gets 200 without X-Relay-Error", first)

    # 3. The child is in its own session, without the terminal; the hub is in
    #    the foreground of the terminal.
    my_tt = os.path.basename(a.tty)
    my_tt = my_tt[3:] if my_tt.startswith("tty") else my_tt  # ttys003 -> s003
    _, cpgid, ctt, cstat = row
    check(ctt == "??", "the child has no controlling terminal", "TT=%s" % ctt)
    check(cpgid == child, "the child leads its own process group", "PGID=%d pid=%d" % (cpgid, child))
    check("s" in cstat, "the child is a session leader", "STAT=%s" % cstat)
    hrow = ps_row(hub)
    if hrow:
        _, _, htt, hstat = hrow
        check(htt == my_tt, "the hub is on this terminal", "TT=%s terminal=%s" % (htt, my_tt))
        check("+" in hstat, "the hub is in the foreground", "STAT=%s" % hstat)
    else:
        check(False, "the hub is running", "pid %d" % hub)

    # 4. The one manual action. sim.py waits for the text of these lines.
    say(a.tty, "")
    if a.case == "40":
        say(a.tty, "[check] >>> Press Ctrl-C now (in this terminal).")
    else:
        say(a.tty, "[check] >>> Close this terminal window now.")
        say(a.tty, "[check]     (if asked whether to terminate the running processes, choose Terminate)")
        say(a.tty, "[check]     the report will be in: %s" % a.report)

    gone = wait_for(lambda: not alive(hub), 300, 0.2)
    check(gone, "the hub exits after the action (within 300 s)", "hub pid %d" % hub)

    # 5. Nothing is left.
    check(wait_for(lambda: not alive(child), 15, 0.2), "the upstream child is gone", "pid %d" % child)
    check(wait_for(lambda: not os.listdir(os.path.join(d, "s")), 5, 0.2),
          "the socket is removed", "left: %s" % ",".join(os.listdir(os.path.join(d, "s"))))

    # 6. The log tells the right story.
    time.sleep(0.5)
    log = read(log_path)
    lines = log.splitlines()

    def find(pat):
        for i, line in enumerate(lines):
            if re.search(pat, line):
                return i, line
        return -1, ""

    i_sig, _ = find(r'msg="stopping on a signal".*\bsignal=%s\b' % want_signal)
    check(i_sig >= 0, 'the hub logged "stopping on a signal" signal=%s' % want_signal)
    i_hub, _ = find(r'msg="stopping the hub"')
    check(i_hub >= 0, 'the hub logged "stopping the hub"')
    i_stop, _ = find(r'msg="stopping upstream process".*\bpid=%d\b' % child)
    check(i_stop >= 0, 'the hub logged "stopping upstream process" for the child')
    i_exit, l_exit = find(r'msg="upstream process exited".*\bpid=%d\b' % child)
    check(i_exit >= 0, 'the hub logged "upstream process exited" for the child')
    if i_exit >= 0:
        check("level=INFO" in l_exit and "requested=true" in l_exit,
              "the child's exit was requested by the hub (level=INFO requested=true)", l_exit.split("msg=")[-1])
        check("group_empty=true" in l_exit, "the child's process group is empty", "")
        check('code=0' in l_exit and 'signal=""' in l_exit,
              'the child ended by itself on the hub\'s SIGTERM (code=0 signal="")', "")
        check(0 <= i_stop < i_exit, '"stopping upstream process" comes before the child\'s exit')

    # 7. The hub's exit code (#40 only: in #41 the shell that would record it
    #    dies with the terminal).
    if a.case == "40":
        rc = wait_for(lambda: read(os.path.join(d, "hub.rc")).strip(), 10)
        check(rc == "0", "the hub's exit code is 0", "exit code %s" % (rc or "not recorded"))

    # 8. The recording stub of op was never called.
    calls = read(os.path.join(d, "stubop", "calls.log"))
    check(calls == "", "op was never called (recording stub)", "%d call(s)" % len(calls.splitlines()))

    finish()
    if a.case == "41":
        # run.sh died with the terminal: remove the work directory here.
        shutil.rmtree(d, ignore_errors=True)


if __name__ == "__main__":
    main()
