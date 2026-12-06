#!/usr/bin/env python3
"""Run run.sh (in this folder) on pseudo terminals against the mock host, and answer for the user.

usage: scripts/manual/host-probe/sim.py --work DIR [--python-bin-dir DIR] [SCENARIO ...]
       (default: all scenarios; run.sh uses /usr/bin/python3 unless --python-bin-dir
       names the folder of another python3, put after the stubs and before /usr/bin)

Each scenario gets a new folder under DIR, made exclusively (BASE, reports,
the mock host's counters); nothing that exists is removed or reused. DIR
must keep clear of ~/mcp-host-probe-check and bin/manual/host-probe (not
them, not inside, not above them, compared by file identity).
The hosts are simhost.sh (it writes the environment it got, then runs
simhost.py), given to run.sh by absolute path (--sim-host).
Recording stubs named claude, codex, cursor, agent, cursor-agent and op are
first in PATH: they must never run. Cursor (IDE) is "opened" by this driver
itself, as the user would. The stop helper of stage 2 runs on a second pseudo
terminal, as the user's second terminal.

Checks per scenario: the stubs never ran, the rounds ended as expected, no
probe process is left, the reports hold no user name, HOME or the random part
of TMPDIR, and the environment the mock host got equals the one given to
run.sh, except PWD, OLDPWD, SHLVL, _ and the round's variables, compared
NUL separated (the terminal exports HERE, PY and __host_probe_name, a value
with newlines and an empty value). Plus: run.sh refuses without a terminal,
walk.resolve_host_name refuses in the simulation, and unit checks of the
removal guard, the path checks, the stop limit and the version filter.
Scenarios beyond the normal runs: a second terminal on the same BASE (lock),
the refused mock host and folders (paths), a probe of another BASE that must
not be listed or signalled (initialize), the stop helper closed and run
again (initialize), the repeated B closed before its questions (resume), a
launch outside the script between the last confirm of D and its start, and
`stop` before D starts (dblocked), a probe of this BASE left from an earlier
round (leftover), B stopped while its host ran (bend), B without a run
(bnorun), another account's HOME passed by a host (discover). The guidance
of run.sh is Japanese: typed answers in Japanese, with no LANG (initialize)
and with LANG=C (discover), must reach the state and the reports intact;
full-width answers (an IME left on: y/n, numbers, the pid, DELETE) must
count, and a wrong y/n or number answer is asked again with a line saying
what to type (noreturn, initialize). A Cursor (IDE) that starts no probe:
done again right away (cursornow); not then, and stage1 again after stage 1,
with cursor-agent's records split off cursor.jsonl first, plus the reason
of the variants round (cursorlater); after stage 2, then the Cursor (IDE)
stop round alone (cursorafter2); from a state shaped like the one the
script wrote before it could do a round again (cursorcopy); the variants
round and the stage 2 stop round that start no probe, the stop round done
again by stage2 after stage 2 (cursorgui); a cursor-agent.jsonl already
there stops the redo before anything changes (cursorlater). Codex closed
before the stop helper ran (no stop sent): done again right away
(codexnow); not then, and stage2 again after stage 2 (codexlater); the
terminal closed with the round launched, then stage2 again (codexcut); the
stop helper left running at its question, and the redo waits until it
has ended (codexleft). The report keeps the summary blocks of an earlier
attempt (the codex ones).

This checks the scripts, not the hosts: what a real host shows, asks and
sends is only known from the real run.
"""
import argparse
import codecs
import json
import os
import pty
import re
import select
import shlex
import signal
import subprocess
import sys
import tempfile
import time

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(os.path.dirname(os.path.dirname(HERE)))
RUN = os.path.join(HERE, "run.sh")
SIMHOST = os.path.join(HERE, "simhost.sh")
PROBE = os.path.join(ROOT, "bin", "mcp-host-probe")
TRAPS = ("claude", "codex", "cursor", "agent", "cursor-agent", "op")
PROMPT = re.compile(r"\[q:([^\]]+)\] (choose 1-\d+|y/n|text|enter): ")
STOP_MARK = re.compile(r"\[host-probe\]\s+(\S*run\.sh .*?)\s+\[act:stop-helper\]")
HOST_OPEN = re.compile(r"simhost\(([a-z-]+)\): \d+ server\(s\) started; type /exit to quit")

def sim_path(traps, pybin):
    """The terminal's PATH: the recording stubs first, then the chosen python3, then /usr/bin."""
    return ":".join([traps] + ([pybin] if pybin else []) + ["/usr/bin", "/bin", "/usr/sbin", "/sbin"])

DEFAULT_ANSWERS = {
    "continue": "y", "claude-before": "n", "build": "n", "codex-prompt": "n", "since-b": "n",
    "redo-b": "y", "model-call": "n", "version": "0.0.0-sim", "d-without-b": "y",
    "protocol": "", "notes": "", "screen-note": "", "delete-base": "DELETE",
    "restore": "2", "restore-how": "reconnect in /mcp", "no-probe": "2",
    "interrupted-*": "1", "leftover": "1", "kill-which": "1", "d-kill": "1", "d-first": "1",
    "use-*": "y", "which-*": "1",
}
# Typed answers in Japanese (the user may type them so): they must reach the state and the reports intact.
JA_NOTES = "確認の画面が2回出た（日本語のメモ）"
JA_SCREEN = "切断と表示された"
JA_HOW = "/mcp の probe の行で再接続"


def to_fullwidth(s):
    """ASCII letters and digits as an IME left on types them (U+FF01..FF5E)."""
    return "".join(chr(ord(c) + 0xFEE0) if "!" <= c <= "~" else c for c in s)


class Term:
    def __init__(self, argv, env, cwd, transcript):
        self.pid, self.fd = pty.fork()
        if self.pid == 0:
            os.chdir(cwd)
            os.execve(argv[0], argv, env)
        self.buf = ""
        self.recent = ""
        self.out = open(transcript, "a", encoding="utf-8")
        # The guidance is Japanese: a character may be split across two reads.
        self.decoder = codecs.getincrementaldecoder("utf-8")(errors="replace")
        self.closed = False

    def pump(self, timeout=0.2):
        if self.closed:
            time.sleep(timeout)
            return False
        r, _, _ = select.select([self.fd], [], [], timeout)
        if not r:
            return True
        try:
            data = os.read(self.fd, 65536)
        except OSError:
            data = b""
        if not data:
            self.closed = True
            return False
        text = self.decoder.decode(data)
        self.buf += text
        self.recent = (self.recent + text)[-20000:]
        self.out.write(text)
        self.out.flush()
        return True

    def send(self, text):
        os.write(self.fd, text.encode())

    def hangup(self):
        os.close(self.fd)
        self.closed = True

    def wait(self):
        try:
            _, st = os.waitpid(self.pid, 0)
            return os.waitstatus_to_exitcode(st) if hasattr(os, "waitstatus_to_exitcode") else st
        except ChildProcessError:
            return None


def new_dir(work, name):
    """A new folder under work, made exclusively (another name if one exists); nothing
    that exists is ever removed or reused."""
    return tempfile.mkdtemp(prefix=name + "-", dir=work)


class Sim:
    def __init__(self, name, work, cfg, pybin):
        self.name, self.cfg = name, cfg
        self.dir = new_dir(work, name)
        self.base = os.path.join(self.dir, "base")
        self.check = os.path.join(self.base, "check")
        self.reports = os.path.join(self.dir, "reports")
        self.traps = os.path.join(self.dir, "traps")
        self.counters = os.path.join(self.dir, "simhost")
        self.envdir = os.path.join(self.dir, "env")
        for d in (self.traps, self.counters, self.envdir):
            os.makedirs(d)
        for t in TRAPS:
            p = os.path.join(self.traps, t)
            with open(p, "w") as f:
                f.write("#!/bin/sh\necho \"%s $*\" >> \"%s/traps.log\"\nexit 97\n" % (t, self.traps))
            os.chmod(p, 0o755)
        self.scenario = os.path.join(self.dir, "scenario.json")
        with open(self.scenario, "w") as f:
            json.dump({"dir": self.counters, "hosts": cfg.get("hosts", {})}, f)
        tmp = subprocess.run(["getconf", "DARWIN_USER_TEMP_DIR"], capture_output=True, text=True).stdout.strip()
        self.env = {"HOME": os.environ["HOME"], "USER": os.environ.get("USER", ""),
                    "LOGNAME": os.environ.get("LOGNAME", os.environ.get("USER", "")),
                    "PATH": sim_path(self.traps, pybin), "SHELL": "/bin/zsh",
                    "TERM": "xterm-256color", "TMPDIR": tmp or "/tmp/",
                    "MCP_HOST_PROBE_SIM_SCENARIO": self.scenario,
                    # Names a launcher might use for itself: the hosts must get these values.
                    "HERE": "/terminal/value/of/HERE", "PY": "/terminal/value/of/PY",
                    "__host_probe_name": "terminal value",
                    # Values that a line-based copy would break.
                    "HOST_PROBE_SIM_MULTILINE": "first line\nsecond line=with equals\n",
                    "HOST_PROBE_SIM_EMPTY": ""}
        if not cfg.get("no_lang"):
            self.env["LANG"] = cfg.get("lang", "en_US.UTF-8")
        self.opts = ["--base", self.base, "--sim-host", SIMHOST, "--report-dir", self.reports,
                     "--sim-wait", str(cfg.get("wait", 1))]
        self.transcript = os.path.join(self.dir, "transcript.txt")
        self.gui = None
        self.failures = []
        self.answers = dict(DEFAULT_ANSWERS)
        self.answers.update(cfg.get("answers", {}))
        self.host_opens = {}
        self.on_prompt = {}  # qid -> callable, run once before that prompt is answered
        self.helper_interrupt = cfg.get("helper_interrupt")

    def fail(self, text):
        self.failures.append(text)
        print("[sim] FAIL %s: %s" % (self.name, text), flush=True)

    def answer(self, qid, kind, term):
        if qid == "pid":
            pid = self.pick_pid(term.recent)
            # Typed with an IME left on: full-width digits, a full-width space around them.
            return "　" + to_fullwidth(pid) + "　" if self.cfg.get("fullwidth_pid") else pid
        if qid.startswith("gui-start-"):
            return ("", "gui-open")
        if qid == "gui-quit":
            return ("", "gui-close")
        if qid == "gui-reopen":
            return ("", "gui-reopen")
        if qid.startswith("gui-done-"):
            return ("", "gui-close")
        for k in (qid, qid.split("-")[0] + "-*"):
            if k in self.answers:
                a = self.answers[k]
                if isinstance(a, list):
                    # Answers in turn (a wrong one first, then the asked-again prompt); the last stays.
                    return a.pop(0) if len(a) > 1 else a[0]
                return a
        if kind.startswith("choose"):
            return "1"
        if kind == "y/n":
            return "y"
        return ""

    def pick_pid(self, recent):
        i = recent.rfind("== 止める: ")
        part = recent[i:] if i >= 0 else recent
        m = re.findall(r"label が '([^']*)' の行", part)
        want = m[-1] if m else ""
        rows = re.findall(r"pid (\d+)\s+label (.*?)\s+log (\S+)", part)
        for pid, label, _ in reversed(rows):
            if label.strip() == want:
                return pid
        return rows[-1][0] if rows else ""

    def gui_open(self):
        hold = os.path.join(self.dir, "gui.quit")
        ready = os.path.join(self.dir, "gui.ready")
        for p in (hold, ready):
            if os.path.exists(p):
                os.remove(p)
        self.gui = subprocess.Popen([SIMHOST, "--as", "cursor-ide", hold, ready], cwd=self.check,
                                    env=self.env_in_check(), stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL)
        end = time.time() + 30
        while not os.path.exists(ready) and time.time() < end:
            time.sleep(0.1)

    def gui_close(self):
        if self.gui:
            open(os.path.join(self.dir, "gui.quit"), "w").close()
            self.gui.wait(30)
            self.gui = None

    def drive(self, term, interrupt=None, timeout=600, pause=False):
        """pause: return "paused" at the first question, unanswered (the terminal stays open)."""
        stop_cmd = None
        end = time.time() + timeout
        while time.time() < end:
            alive = term.pump()
            found = [(m.start(), kind, m) for kind, m in (
                ("stop", STOP_MARK.search(term.buf)), ("open", HOST_OPEN.search(term.buf)),
                ("prompt", PROMPT.search(term.buf))) if m]
            found.sort(key=lambda x: x[0])
            kind_m = found[0][1] if found else None
            m = found[0][2] if found else None
            if kind_m == "stop":
                stop_cmd = m.group(1)
                term.buf = term.buf[m.end():]
                continue
            if kind_m == "open":
                key = m.group(1)
                term.buf = term.buf[m.end():]
                self.host_opens[key] = self.host_opens.get(key, 0) + 1
                if interrupt and interrupt == (key, self.host_opens[key]):
                    time.sleep(1)
                    print("\n[sim] closing the terminal while %s is open" % key, flush=True)
                    term.hangup()
                    return "interrupted"
                if stop_cmd and (key, self.host_opens[key]) in self.cfg.get("linger_helper", []):
                    # The user starts the stop helper, leaves it at its first question and
                    # closes the host (the helper keeps running in the second terminal).
                    print("\n[sim] leaving the stop helper at its first question; closing %s" % key, flush=True)
                    self.leave_helper(stop_cmd)
                    stop_cmd = None
                if stop_cmd and (key, self.host_opens[key]) in self.cfg.get("skip_helper", []):
                    # The user closes the host before running the stop helper.
                    print("\n[sim] closing %s before the stop helper" % key, flush=True)
                    stop_cmd = None
                if stop_cmd:
                    self.helper(stop_cmd)
                    stop_cmd = None
                time.sleep(0.3)
                term.send("/exit\n")
                continue
            if kind_m == "prompt":
                qid, kind = m.group(1), m.group(2)
                term.buf = term.buf[m.end():]
                if interrupt == ("prompt", qid):
                    print("\n[sim] closing the terminal at the prompt %s" % qid, flush=True)
                    term.hangup()
                    return "interrupted"
                if pause:
                    return "paused"
                hook = self.on_prompt.pop(qid, None)
                if hook:
                    hook()
                a = self.answer(qid, kind, term)
                if isinstance(a, tuple):
                    if a[1] == "gui-close":
                        self.gui_close()
                    if a[1] == "gui-reopen":
                        self.gui_close()
                        self.gui_open()
                    term.send("\n")
                    if a[1] == "gui-open":
                        time.sleep(0.3)
                        self.gui_open()
                else:
                    term.send(a + "\n")
                continue
            if not alive:
                return "exited"
        self.fail("timeout in %s" % term.out.name)
        term.hangup()
        return "timeout"

    def helper(self, cmd):
        argv = ["/bin/bash"] + shlex.split(cmd)
        if self.helper_interrupt:
            # The user closes the second terminal at this prompt, then runs the helper again.
            want, self.helper_interrupt = self.helper_interrupt, None
            t = Term(argv, self.env, self.dir, self.transcript)
            r = self.drive(t, interrupt=want)
            t.wait()
            if r != "interrupted":
                self.fail("the stop helper was not interrupted at %s" % (want,))
            print("\n[sim] ===== %s: the stop helper again =====" % self.name, flush=True)
        t = Term(argv, self.env, self.dir, self.transcript)
        self.drive(t)
        t.wait()

    def leave_helper(self, cmd):
        """The stop helper started and left at its first question (it keeps the stop lock);
        closed (the second terminal hung up) when the walk asks for that."""
        t = Term(["/bin/bash"] + shlex.split(cmd), self.env, self.dir, self.transcript)
        if self.drive(t, timeout=60, pause=True) != "paused":
            self.fail("the stop helper left running did not reach a question")
        self.left_helper = t

        def close():
            print("\n[sim] closing the second terminal (the stop helper left running)", flush=True)
            self.left_helper = None
            t.hangup()
            t.wait()
            time.sleep(1)
        self.on_prompt["stop-helper-left"] = close

    def side(self, command, opts=None):
        """Another terminal, while the main one waits: run it to its end; (rc, output)."""
        print("\n[sim] ===== %s: run.sh %s (another terminal) =====" % (self.name, command), flush=True)
        t = Term(["/bin/bash", RUN] + (self.opts if opts is None else opts) + [command],
                 self.env, self.dir, self.transcript)
        r = self.drive(t, timeout=120)
        out = t.recent
        rc = t.wait()
        return rc, out, r

    def run(self, command, interrupt=None):
        print("\n[sim] ===== %s: run.sh %s =====" % (self.name, command), flush=True)
        t = Term(["/bin/bash", RUN] + self.opts + [command], self.env, self.dir, self.transcript)
        r = self.drive(t, interrupt=interrupt)
        rc = t.wait()
        if r == "interrupted":
            time.sleep(2)
        if self.gui:
            self.gui_close()
        return rc

    def extra_claude(self):
        print("\n[sim] ===== %s: a Claude Code launch outside the script =====" % self.name, flush=True)
        subprocess.run([SIMHOST, "--as", "claude"], cwd=self.check, env=self.env_in_check(),
                       input="/exit\n", text=True, stdout=subprocess.DEVNULL)

    def env_in_check(self):
        """The driver's own launches (Cursor (IDE), the extra launch): as from a shell in CHECK."""
        env = dict(self.env)
        env["PWD"] = self.check
        return env

    def state(self):
        with open(os.path.join(self.base, "walkthrough-state.json"), encoding="utf-8") as f:
            return json.load(f)

    def transcript_text(self):
        with open(self.transcript, encoding="utf-8") as f:
            return f.read()

    def report_text(self, stage):
        p = os.path.join(self.reports, "report-%d.txt" % stage)
        if not os.path.exists(p):
            return None
        with open(p, encoding="utf-8") as f:
            return f.read()

    def checks(self):
        if getattr(self, "left_helper", None):
            self.fail("the walk never asked to end the stop helper left running")
            self.left_helper.hangup()
            self.left_helper.wait()
        tl = os.path.join(self.traps, "traps.log")
        if os.path.exists(tl):
            self.fail("a stub ran: %s" % open(tl).read().strip())
        left = [l for l in subprocess.run(["ps", "-axww", "-o", "pid=,command="], capture_output=True,
                                          text=True).stdout.splitlines()
                if (PROBE + " serve ") in l and self.base in l]
        if left:
            self.fail("probe processes left: %s" % left)
        user = os.environ.get("USER", "")
        tmp = self.env["TMPDIR"]
        secret_bits = [os.environ["HOME"]]
        if user:
            secret_bits.append(user)
        m = re.match(r"^/var/folders/([^/]+)/([^/]+)/", tmp)
        if m:
            secret_bits += [m.group(1) + "/" + m.group(2)]
        secret_bits += self.cfg.get("extra_secrets", [])
        for stage in (1, 2):
            name = "report-%d.txt" % stage
            text = self.report_text(stage)
            if text is None:
                continue
            for bit in secret_bits:
                if bit and bit in text:
                    self.fail("%s holds %r" % (name, bit[:4] + "..."))
        self.check_env()

    def check_env(self):
        allowed = {"PWD", "OLDPWD", "SHLVL", "_", "MCP_SDK_GENERATION", "MCP_PROTOCOL_NEGOTIATION"}
        n = 0
        for f in sorted(os.listdir(self.envdir)):
            got = {}
            with open(os.path.join(self.envdir, f), "rb") as fh:
                for item in fh.read().split(b"\0"):  # env -0: values may hold newlines
                    k, sep, v = item.decode(errors="replace").partition("=")
                    if sep:
                        got[k] = v
            n += 1
            diff = sorted(k for k in set(got) | set(self.env)
                          if k not in allowed and got.get(k) != self.env.get(k))
            if diff:
                self.fail("%s: the environment differs from the terminal's in %s" % (f, diff))
            if got.get("PWD") != self.check:
                self.fail("%s: PWD is not the check folder" % f)
        print("[sim] %s: checked %d environment dump(s) of the mock host" % (self.name, n), flush=True)

    def expect_round(self, st, rid, status, note=None):
        rec = st["rounds"].get(rid)
        if not rec:
            self.fail("round %s missing" % rid)
            return None
        if rec["status"] != status:
            self.fail("round %s is %s, not %s" % (rid, rec["status"], status))
        if note and not any(note in n for n in rec["notes"]):
            self.fail("round %s has no note with %r (%s)" % (rid, note, rec["notes"]))
        return rec

    def expect_report(self, stage, text):
        if text not in (self.report_text(stage) or ""):
            self.fail("report-%d.txt has no %r" % (stage, text))

    def expect_transcript(self, text, what):
        if text not in self.transcript_text():
            self.fail("%s (the transcript has no %r)" % (what, text))


def first(rec, label):
    for b in rec["runs"]:
        if b["label"] == label:
            return b["fields"].get("first message", "")
    return "(none)"


def import_walk():
    sys.path.insert(0, HERE)
    sys.dont_write_bytecode = True  # no __pycache__ in the repository
    import walk  # noqa: E402
    return walk


def start_foreign(s):
    """A probe of another BASE (same probe binary and label, another log folder)."""
    d = os.path.join(s.dir, "foreign", "log")
    os.makedirs(d)
    return subprocess.Popen([PROBE, "serve", "--log", os.path.join(d, "claude-code.jsonl"),
                             "--label", "claude-code"], stdin=subprocess.PIPE,
                            stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)


def check_foreign(s, p):
    walk = import_walk()

    class C:
        probe = PROBE
        logdir = os.path.join(s.base, "log")
    if any(x["pid"] == p.pid for x in walk.probe_processes(C())):
        s.fail("a probe of another BASE was listed")
    if walk.send_signal(C(), p.pid, "TERM"):
        s.fail("send_signal sent to a probe of another BASE")
    if p.poll() is not None:
        s.fail("the probe of another BASE was stopped")
    if re.search(r"pid %d\s" % p.pid, s.transcript_text()):
        s.fail("the probe of another BASE was shown to the user")


def sc_initialize(s):
    s.run("stage1")
    foreign = start_foreign(s)
    try:
        s.run("stage2")
        check_foreign(s, foreign)
        initialize_checks(s)
        s.run("cleanup")
        check_foreign(s, foreign)
    finally:
        foreign.kill()
        foreign.wait()
    if os.path.exists(s.base):
        s.fail("cleanup did not remove BASE")


def initialize_checks(s):
    st = s.state()
    for rid in ("claude-A", "claude-B", "codex", "cursor-ide", "cursor-agent", "claude-D",
                "codex-stop", "cursor-ide-stop"):
        s.expect_round(st, rid, "done")
    s.expect_round(st, "codex-variants", "not-run")
    s.expect_round(st, "cursor-ide-variants", "not-run")
    s.expect_round(st, "claude-D2", "not-run", "no server started with server/discover")
    sess = st["rounds"]["codex-stop"].get("stop_sessions", [])
    if [x.get("mode") for x in sess] != ["normal", "sigkill-first"]:
        s.fail("codex-stop sessions: %s" % [x.get("mode") for x in sess])
    if [x.get("prior_stops") for x in sess] != [0, 1]:
        s.fail("codex-stop: the stops of the round were not carried over: %s"
               % [x.get("prior_stops") for x in sess])
    if len(st["rounds"]["codex-stop"]["runs"]) != 2:
        s.fail("codex-stop: %d runs, not 2" % len(st["rounds"]["codex-stop"]["runs"]))
    per_step = [len(x.get("runs", [])) for x in st["rounds"]["codex-stop"]["steps"]]
    if per_step != [1, 1]:
        s.fail("codex-stop: runs per launch %s, not [1, 1]" % per_step)
    cur = st["rounds"]["cursor-ide-stop"]["stop_sessions"][0]["stops"]
    if [(x["label"], x["signal"]) for x in cur] != [("cursor", "TERM"), ("cursor notype", "KILL")]:
        s.fail("cursor-ide-stop stops: %s" % [(x["label"], x["signal"]) for x in cur])
    cl = st["rounds"]["claude-D"]["stop_sessions"][0]["stops"]
    # The helper was closed at "screen" of the first stop and run again: it must go on
    # observing that SIGTERM, not send another one.
    if [x["signal"] for x in cl] != ["TERM", "KILL"] or cl[0]["label"] != "claude-code":
        s.fail("claude-D stops: %s" % [(x["label"], x["signal"]) for x in cl])
    if cl and sorted(cl[0].get("watch", {})) != ["after-screen", "model", "screen", "wait-1", "wait-2"]:
        s.fail("claude-D first stop, stages: %s" % cl[0].get("watch"))
    s.expect_transcript("続きから: この回でこれまでに止めたもの（1 回。上限 5 回）",
                        "the resumed helper did not show the stop sent before")
    if not os.path.exists(os.path.join(s.base, "log", "cursor-agent.jsonl")):
        s.fail("cursor-agent.jsonl was not split off")
    a = st["rounds"]["claude-A"]["steps"][0]
    if a.get("servers") != ["probe"] or a.get("runs") != [st["rounds"]["claude-A"]["runs"][0]["run"]] \
            or not a.get("host_version", "").startswith("simhost-claude"):
        s.fail("the section 6.1 record of A: %s" % {k: a.get(k) for k in ("servers", "runs", "host_version")})
    s.expect_report(1, "round D counts from round B: due before")
    s.expect_report(1, "== section 6.1: the launches")
    s.expect_report(1, "21 env TMPDIR:")
    s.expect_report(2, "SIGKILL")
    # Japanese typed answers, with no LANG (this scenario): kept as typed in the state and reports.
    if st["rounds"]["claude-A"]["answers"].get("notes") != JA_NOTES:
        s.fail("the Japanese note in the state: %r" % st["rounds"]["claude-A"]["answers"].get("notes"))
    s.expect_report(1, "notes=" + JA_NOTES)
    if cl and cl[0].get("screen_note") != JA_SCREEN:
        s.fail("the Japanese screen note in the state: %r" % cl[0].get("screen_note"))
    s.expect_report(2, JA_SCREEN)


def sc_discover(s):
    s.run("stage1")
    s.run("stage2")
    st = s.state()
    s.expect_round(st, "codex-variants", "done")
    s.expect_round(st, "cursor-ide-variants", "done")
    s.expect_round(st, "cursor-agent", "done", "no variant round for cursor-agent")
    b = st["rounds"]["claude-B"]
    for label in ("claude-code", "claude-code 32022", "claude-code 32603"):
        if not first(b, label).startswith("server/discover"):
            s.fail("B %s: %s" % (label, first(b, label)))
    d2 = s.expect_round(st, "claude-D2", "done")
    if d2 and not first(d2, "claude-code").startswith("initialize"):
        s.fail("D2 claude-code: %s" % first(d2, "claude-code"))
    plan = st["rounds"]["claude-D"]["stop_sessions"][0]["plan"]
    if plan["first"] != "claude-code" or len(plan["controls"]) != 1:
        s.fail("D plan: %s" % plan)
    stops = st["rounds"]["codex-stop"]["stop_sessions"][0]["stops"]
    if [x["signal"] for x in stops] != ["TERM", "KILL"] or not stops[0].get("restarted"):
        s.fail("codex-stop stops: %s" % [(x["label"], x["signal"], x.get("restarted")) for x in stops])
    if not os.path.exists(os.path.join(s.base, "log", "cursor-ide-variants.jsonl")):
        s.fail("cursor-ide-variants.jsonl missing")
    restore = st["rounds"]["cursor-ide-stop"]["stop_sessions"][0].get("restore") or {}
    if restore.get("result") != "done" or "new_runs" not in restore:
        s.fail("step 7 (b) was not recorded: %s" % restore)
    # A Japanese answer with LANG=C (this scenario), through the JSON of 7 (b) in the report.
    if restore.get("how") != JA_HOW:
        s.fail("the Japanese answer of 7 (b) in the state: %r" % restore.get("how"))
    s.expect_report(2, '"how": "%s"' % JA_HOW)
    s.expect_report(2, "== round D and round D2")
    s.expect_report(1, "5  -32022: codex 32022: answered with error -32022; next: initialize")


def sc_noreturn(s):
    s.run("stage1")
    st = s.state()
    # The full-width answers counted (y, n, Y, 1), and a wrong y/n answer was asked again
    # with a line saying what to type (twice: "maybe", then "はい").
    if st.get("claude_loaded_before") is not False or not all(h.get("use") for h in st["hosts"].values()):
        s.fail("full-width y/n answers: loaded before %r, hosts %s" % (st.get("claude_loaded_before"), st["hosts"]))
    a = st["rounds"].get("claude-A", {}).get("answers", {})
    if a.get("trust") != "allowed":
        s.fail("the full-width number answer: trust %r" % a.get("trust"))
    if s.transcript_text().count("y か n を入力してください") != 2:
        s.fail("a wrong y/n answer was not followed by the line saying what to type (twice)")
    s.expect_transcript("1 から 4 の数字を入力してください", "a wrong number answer was not asked again")
    s.expect_round(st, "codex-variants", "done")
    s.expect_report(1, "codex 32603: answered with error -32603; next: nothing")
    s.expect_report(1, "claude-code 32022: answered with error -32022; next: nothing")


def sc_nostart(s):
    s.run("stage1")
    st = s.state()
    s.expect_round(st, "claude-A", "not-run", "had loaded this probe before")
    s.expect_round(st, "codex", "done", "the optional prompt")
    s.expect_round(st, "codex-variants", "not-run")
    r = s.expect_round(st, "cursor-agent-interactive", "done")
    if r and not r["runs"]:
        s.fail("the interactive cursor-agent recorded no run")
    s.expect_report(1, "(no run of the probe was recorded)")
    s.run("status")
    s.expect_transcript("段 1: 20", "status did not show stage 1 as finished")


def sc_prepare(s):
    s.run("stage1", interrupt=("prompt", "use-codex"))
    st = s.state()
    if st.get("prepared"):
        s.fail("the state says prepared after an interrupted preparation")
    s.run("stage1")
    st = s.state()
    s.expect_round(st, "claude-A", "done")
    s.expect_round(st, "cursor-agent", "done")
    if not all(h.get("use") for h in st["hosts"].values()):
        s.fail("hosts after the resumed preparation: %s" % st["hosts"])


def sc_resume(s):
    s.run("stage1", interrupt=("claude", 1))
    s.run("stage1", interrupt=("codex", 1))
    s.run("stage1")
    s.run("stage1")
    st = s.state()
    a = s.expect_round(st, "claude-A", "done", "not repeated")
    if a and len(a["steps"]) != 1:
        s.fail("claude-A was launched %d times" % len(a["steps"]))
    s.expect_round(st, "codex", "done")
    s.expect_transcript("段 1 は済んでいます", "the last stage1 did not say it was complete")
    s.extra_claude()
    # The repeated B is closed, then the terminal is closed at its first question.
    s.run("stage2", interrupt=("prompt", "trust"))
    st = s.state()
    s.expect_round(st, "claude-B-redo", "launched")
    s.run("status")
    s.run("stage2")
    st = s.state()
    r = s.expect_round(st, "claude-B-redo", "done", "collected later, not repeated")
    if r and len(r["steps"]) != 1:
        s.fail("claude-B-redo was launched %d times" % len(r["steps"]))
    d = s.expect_round(st, "claude-D", "done")
    if d and d.get("b_round") != "claude-B-redo":
        s.fail("D counted from %s, not the repeated B" % d.get("b_round"))
    if not any("Claude Code run(s) of the probe after round B" in n for n in st["notes"]):
        s.fail("the extra launch was not noticed: %s" % st["notes"])
    s.expect_transcript("B の回（もう一度）から 7 日です", "status did not count the deadline from the repeated B")
    s.expect_report(2, "round D counts from round B (again)")


def sc_lock(s):
    """A second terminal on the same BASE while stage 1 waits to start A."""
    res = {}

    def others():
        for c in ("stage1", "stage2", "cleanup"):
            res[c] = s.side(c)
    s.on_prompt["start-claude-A"] = others
    s.run("stage1")
    for c, (rc, out, r) in sorted(res.items()):
        if rc != 1 or "が実行中です。ここでは何も起動していません" not in out:
            s.fail("%s in a second terminal: rc %s, %r" % (c, rc, out[-200:]))
    st = s.state()
    a = s.expect_round(st, "claude-A", "done")
    if a and len(a["steps"]) != 1:
        s.fail("claude-A was launched %d times" % len(a["steps"]))
    rc, out, _ = s.side("stop")
    if rc != 1 or "実行中の段はありません" not in out:
        s.fail("stop with no stage running: rc %s, %r" % (rc, out[-200:]))


def sc_paths(s):
    """The simulation refuses a host other than simhost.sh, and folders of the real run,
    before it writes anything."""
    home = os.environ["HOME"]
    real_base = os.path.join(home, "mcp-host-probe-check")
    real_rep = os.path.join(ROOT, "bin", "manual", "host-probe")
    ok = ["--sim-host", SIMHOST]
    in_repo = os.path.join(ROOT, "host-probe-sim-base-must-not-be-made")
    keep = "と重ならない場所で行います"  # the refusal: keep clear of the real run's folders
    cases = [
        ("another host", ["--base", s.base, "--sim-host", "/bin/echo", "--report-dir", s.reports],
         "--sim-host は"),
        ("BASE = the real BASE", ["--base", real_base] + ok + ["--report-dir", s.reports], keep),
        ("BASE inside the real BASE", ["--base", os.path.join(real_base, "sim")] + ok
         + ["--report-dir", s.reports], keep),
        ("BASE above the real BASE", ["--base", home] + ok + ["--report-dir", s.reports], keep),
        ("reports = the real ones", ["--base", s.base] + ok + ["--report-dir", real_rep], keep),
        ("reports inside the real ones", ["--base", s.base] + ok
         + ["--report-dir", os.path.join(real_rep, "x")], keep),
        ("reports above the real ones", ["--base", s.base] + ok
         + ["--report-dir", os.path.join(ROOT, "bin")], keep),
        ("BASE in the repository", ["--base", in_repo] + ok + ["--report-dir", s.reports],
         "BASE には、/、HOME とその上、リポジトリの中は使えません"),
        ("reports = the real ones, in other case", ["--base", s.base] + ok
         + ["--report-dir", os.path.join(ROOT, "BIN", "Manual", "Host-Probe")], keep),
        ("BASE = the real BASE, in other case", ["--base", os.path.join(home, "MCP-HOST-PROBE-CHECK")]
         + ok + ["--report-dir", s.reports], keep),
    ]
    watched = [real_base, os.path.join(real_base, "sim"), real_rep, os.path.join(real_rep, "x"),
               s.base, s.reports, in_repo]
    before = [(p, os.path.lexists(p), os.listdir(p) if os.path.isdir(p) else None) for p in watched]
    for name, opts, want in cases:
        rc, out, r = s.side("stage1", opts=opts)
        if rc != 1 or want not in out:
            s.fail("%s: rc %s, %r" % (name, rc, out[-200:]))
    after = [(p, os.path.lexists(p), os.listdir(p) if os.path.isdir(p) else None) for p in watched]
    if before != after:
        s.fail("something was written: %s" % [a for a, b in zip(after, before) if a != b])


def sc_dblocked(s):
    """A Claude Code launch outside the script after the last confirm of D, before Enter:
    D must not start; the way back is offered, then D counts from the repeated B."""
    s.run("stage1")
    early = {}

    def before_d():
        # The stop helper is refused while D waits for its Enter (no host yet).
        early["stop"] = s.side("stop")
        s.extra_claude()
    s.on_prompt["start-claude-D"] = before_d
    s.run("stage2")
    rc, out, _ = early.get("stop", (None, "", None))
    if rc != 1 or "待っている段 2 の host はありません" not in out:
        s.fail("stop before the D launch: rc %s, %r" % (rc, out[-200:]))
    st = s.state()
    if not any(n.startswith("right before D: ") and "not its own" in n for n in st["notes"]):
        s.fail("the late extra launch was not caught right before D: %s" % st["notes"])
    r = s.expect_round(st, "claude-B-redo", "done", "the way back")
    if r and len(r["steps"]) != 1:
        s.fail("claude-B-redo was launched %d times" % len(r["steps"]))
    d = s.expect_round(st, "claude-D", "done")
    if d and (d.get("b_round") != "claude-B-redo" or len(d["steps"]) != 1):
        s.fail("D: counted from %s, %d launch(es)" % (d.get("b_round"), len(d["steps"])))
    if os.path.exists(os.path.join(s.base, "walkthrough-stop-session.json")):
        s.fail("a stop session was left")


def sc_leftover(s):
    """A probe of this BASE left running from an earlier round (same label and log as the
    one to stop): never listed as a target, never signalled; shown and reported."""
    s.run("stage1")
    left = subprocess.Popen([PROBE, "serve", "--log", os.path.join(s.base, "log", "codex.jsonl"),
                             "--label", "codex"], stdin=subprocess.PIPE,
                            stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    try:
        time.sleep(0.5)
        s.run("stage2")
        if left.poll() is not None:
            s.fail("the probe left from before was stopped")
        st = s.state()
        rec = s.expect_round(st, "codex-stop", "done")
        if rec:
            sess = rec.get("stop_sessions", [])
            pids = [x["pid"] for ss in sess for x in ss.get("stops", [])]
            if left.pid in pids:
                s.fail("a stop was sent to the probe left from before")
            if not sess or not any(x["pid"] == left.pid for x in sess[0].get("exclude", [])):
                s.fail("the probe left from before was not excluded: %s" % [x.get("exclude") for x in sess])
            if [x.get("mode") for x in sess] != ["normal", "sigkill-first"]:
                s.fail("codex-stop sessions: %s (step 7 (a) must not pick the left probe)"
                       % [x.get("mode") for x in sess])
        s.expect_report(2, "probes already running before this launch (not targets): pid %d (codex)" % left.pid)
        s.expect_transcript("起動の前からの残りで、止める相手にしません: pid %d" % left.pid,
                            "the probe left from before was not shown to the user")
    finally:
        left.kill()
        left.wait()


def sc_bend(s):
    """B stopped while Claude Code ran (its end not saved): before D the user is asked
    whether all runs until the collection were B's own; "no" leads to the way back."""
    s.run("stage1", interrupt=("claude", 2))
    s.run("stage1")
    st = s.state()
    b = s.expect_round(st, "claude-B", "done", "its end was not saved")
    if b and not b.get("end_unknown"):
        s.fail("B's end was not marked unknown")
    s.run("stage2")
    st = s.state()
    if st["rounds"]["claude-B"].get("end_unknown_all_b") is not False:
        s.fail("the answer about B's runs was not kept")
    if not any("the end of round B was not saved" in n for n in st["notes"]):
        s.fail("the unknown end of B did not block D: %s" % st["notes"])
    s.expect_round(st, "claude-B-redo", "done", "the way back")
    d = s.expect_round(st, "claude-D", "done")
    if d and d.get("b_round") != "claude-B-redo":
        s.fail("D counted from %s" % d.get("b_round"))


def sc_bnorun(s):
    s.run("stage1")
    s.run("stage2")
    st = s.state()
    s.expect_round(st, "claude-D", "not-run", "recorded no run, and D was declined")
    s.expect_round(st, "claude-D2", "not-run")
    if not any("recorded no run; going on with D: no" in n for n in st["notes"]):
        s.fail("the answer about B without runs was not kept: %s" % st["notes"])


def log_size(s, name):
    p = os.path.join(s.base, "log", name)
    return os.path.getsize(p) if os.path.exists(p) else None


def runs_after_launch(s, rec):
    """Every run of the round started at or after its launch (none of an earlier round's)."""
    walk = import_walk()
    t0 = walk.parse_iso(rec.get("launched_at"))
    return bool(rec["runs"]) and all(walk.parse_iso(b["time"]) >= t0 for b in rec["runs"])


def agent_runs(st):
    return [b["run"] for r in ("cursor-agent", "cursor-agent-interactive")
            for b in (st["rounds"].get(r) or {}).get("runs", [])]


def check_ide_redone(s, before, why):
    """After a stage 1 redo of Cursor (IDE) that started the probe: the first attempt kept,
    the other rounds untouched, the cursor-agent records split off unchanged."""
    st = s.state()
    rec = s.expect_round(st, "cursor-ide", "done")
    if not rec:
        return st
    att = rec.get("attempts", [])
    if len(att) != 1 or att[0]["runs"] or att[0].get("launched_at") != before["rounds"]["cursor-ide"]["launched_at"] \
            or att[0].get("answers") != before["rounds"]["cursor-ide"]["answers"] or why not in att[0].get("redone_why", ""):
        s.fail("cursor-ide: the first attempt was not kept as it was: %s" % att)
    if not runs_after_launch(s, rec):
        s.fail("cursor-ide: the redo has no run, or a run from before its launch")
    if rec.get("log") != "cursor-ide.jsonl" or not log_size(s, "cursor-ide.jsonl"):
        s.fail("cursor-ide: the redo's log is %s" % rec.get("log"))
    if st.get("stage1_done") != before.get("stage1_done") or st.get("stage2_done") != before.get("stage2_done"):
        s.fail("the time stage 1 or stage 2 was done changed")
    for rid in ("claude-A", "claude-B", "codex", "codex-variants", "cursor-agent", "cursor-agent-interactive",
                "claude-D", "claude-D2", "codex-stop"):
        a, b = before["rounds"].get(rid), st["rounds"].get(rid)
        if a and b and (len(a.get("steps", [])) != len(b.get("steps", []))
                        or [x["run"] for x in a["runs"]] != [x["run"] for x in b["runs"]]):
            s.fail("%s changed in the redo" % rid)
    if agent_runs(before):
        if log_size(s, "cursor.jsonl") is not None or log_size(s, "cursor-agent.jsonl") != before["_sizes"]["cursor.jsonl"]:
            s.fail("cursor.jsonl (cursor-agent's records) was not split off whole: cursor.jsonl %s, "
                   "cursor-agent.jsonl %s, before %s" % (log_size(s, "cursor.jsonl"), log_size(s, "cursor-agent.jsonl"),
                                                       before["_sizes"]["cursor.jsonl"]))
        if agent_runs(st) != agent_runs(before):
            s.fail("the cursor-agent runs changed")
        if (st["rounds"].get("cursor-agent-interactive") or {}).get("log") not in (None, "cursor-agent.jsonl"):
            s.fail("cursor-agent-interactive still names %s" % st["rounds"]["cursor-agent-interactive"]["log"])
    s.expect_transcript("Cursor（IDE）の回をやり直しますか？", "the redo was not asked")
    s.expect_report(1, "cursor-ide #1 ")
    s.expect_report(1, "-- round cursor-ide, attempt 1 of 2: done")
    return st


def snapshot(s):
    st = s.state()
    st["_sizes"] = {n: log_size(s, n) for n in ("cursor.jsonl", "cursor-agent.jsonl")}
    return st


def sc_cursornow(s):
    """(i) Cursor (IDE) starts no probe; the round is done again right away."""
    s.run("stage1")
    st = s.state()
    rec = s.expect_round(st, "cursor-ide", "done")
    if rec:
        att = rec.get("attempts", [])
        if len(att) != 1 or att[0]["runs"] or att[0]["status"] != "done" or "right away" not in att[0].get("redone_why", ""):
            s.fail("cursor-ide: the first attempt: %s" % att)
        if not runs_after_launch(s, rec):
            s.fail("cursor-ide: the attempt done again has no run")
    s.expect_round(st, "cursor-ide-variants", "not-run", "no first message of cursor or cursor notype")
    s.expect_transcript("Cursor（IDE）は、この回で probe を一度も起動しませんでした（起動 0 回）",
                        "the round with no launch was not told")
    s.expect_transcript("前の答え（0.0.0-sim）のままにします", "the version was not asked again")
    s.expect_report(1, "-- round cursor-ide, attempt 1 of 2: done; done again at ")
    s.expect_report(1, "version: client simhost-cursor-ide")


def sc_cursorlater(s):
    """(ii) and (iv): no redo then; stage 1 ends (cursor-agent writes cursor.jsonl after it);
    stage1 again does it again, with cursor-agent's records split off first."""
    s.run("stage1")
    st = s.state()
    s.expect_round(st, "cursor-ide", "done", "0 runs")
    s.expect_round(st, "cursor-ide-variants", "not-run", "never started in the base round")
    s.expect_report(1, "note: the probe never started in the base round (cursor-ide): not measured")
    s.expect_transcript("もとの回（cursor-ide）で、probe が起動しませんでした（測っていません）",
                        "the variants reason was not shown in Japanese")
    if not agent_runs(st) or not log_size(s, "cursor.jsonl"):
        s.fail("the scenario needs cursor-agent runs in cursor.jsonl")
    s.run("status")
    s.expect_transcript("Cursor（IDE）の回（cursor-ide）は、やり直せます", "status did not say it can be done again")
    # A cursor-agent.jsonl already there: the redo stops before anything changes.
    blocker = os.path.join(s.base, "log", "cursor-agent.jsonl")
    with open(blocker, "w") as f:
        f.write("")
    st0 = s.state()
    s.run("stage1")
    if s.state() != st0 or log_size(s, "cursor.jsonl") is None:
        s.fail("the redo changed something although cursor-agent.jsonl was there")
    s.expect_transcript("cursor-agent.jsonl の中身を確かめて、別の名前に変えてから", "the stop did not say what to do")
    os.remove(blocker)
    before = snapshot(s)
    s.run("stage1")
    st = check_ide_redone(s, before, "after stage 1")
    var = s.expect_round(st, "cursor-ide-variants", "not-run", "no first message of cursor or cursor notype")
    if var and [a["status"] for a in var.get("attempts", [])] != ["not-run"]:
        s.fail("cursor-ide-variants: the earlier record was not kept: %s" % var.get("attempts"))
    s.run("stage1")
    s.expect_transcript("）。次: ", "the last stage1 did not say it was complete")


def sc_cursorafter2(s):
    """(iii) Stage 2 ran first (the Cursor (IDE) stop round not run); stage 1 is done again;
    then stage2 does the Cursor (IDE) stop round only."""
    s.run("stage1")
    s.run("stage2")
    st = s.state()
    s.expect_round(st, "cursor-ide-stop", "not-run", "never started the probe in stage 1")
    before = snapshot(s)
    s.run("stage1")
    st2 = check_ide_redone(s, before, "after stage 1")
    s.expect_transcript("Cursor（IDE）の止める回は、次で行えます", "the next step was not the stop round")
    before = snapshot(s)
    s.run("stage2")
    st = s.state()
    rec = s.expect_round(st, "cursor-ide-stop", "done")
    if rec:
        if [a["status"] for a in rec.get("attempts", [])] != ["not-run"]:
            s.fail("cursor-ide-stop: the not-run record was not kept: %s" % rec.get("attempts"))
        if not runs_after_launch(s, rec) or not rec.get("stop_sessions"):
            s.fail("cursor-ide-stop: no run or no stop session")
    for rid in ("claude-D", "claude-D2", "codex-stop"):
        a, b = before["rounds"].get(rid), st["rounds"].get(rid)
        if a != b:
            s.fail("%s changed in the stop round of Cursor (IDE)" % rid)
    if st.get("stage1_done") != st2.get("stage1_done") or st.get("stage2_done") != before.get("stage2_done"):
        s.fail("the time stage 1 or stage 2 was done changed")
    s.expect_transcript("Cursor（IDE）の止める回を行いますか？", "the stop round was not asked")
    s.expect_report(2, "cursor-ide-stop #1 ")
    s.expect_report(2, "cursor-ide-stop #2 ")


def sc_cursorgui(s):
    """The other Cursor (IDE) rounds that start no probe: the variants round (done again right
    away), the stage 2 stop round (done again right away, again no probe, not then), then the
    stop round done again by stage2 after stage 2."""
    s.run("stage1")
    st = s.state()
    var = s.expect_round(st, "cursor-ide-variants", "done")
    if var and (len(var.get("attempts", [])) != 1 or not runs_after_launch(s, var)):
        s.fail("cursor-ide-variants: attempts %s, runs %d" % (var.get("attempts"), len(var["runs"])))
    if not log_size(s, "cursor-ide-variants.jsonl"):
        s.fail("cursor-ide-variants.jsonl missing")
    s.run("stage2")
    st1 = s.state()
    rec = s.expect_round(st1, "cursor-ide-stop", "done", "0 runs")
    if rec and (rec["runs"] or len(rec.get("attempts", [])) != 1):
        s.fail("cursor-ide-stop after stage 2: runs %d, attempts %d" % (len(rec["runs"]), len(rec.get("attempts", []))))
    s.run("status")
    s.expect_transcript("Cursor（IDE）の止める回は、やり直せます", "status did not say the stop round can be done again")
    s.run("stage2")
    st = s.state()
    rec = s.expect_round(st, "cursor-ide-stop", "done")
    if rec:
        att = rec.get("attempts", [])
        if len(att) != 2 or any(a["runs"] for a in att) or "in a later stage2" not in att[1].get("redone_why", ""):
            s.fail("cursor-ide-stop: attempts %s" % [(len(a["runs"]), a.get("redone_why")) for a in att])
        if not runs_after_launch(s, rec) or not rec.get("stop_sessions"):
            s.fail("cursor-ide-stop: no run or no stop session after the redo")
    for rid in ("claude-D", "claude-D2", "codex-stop"):
        if st1["rounds"].get(rid) != st["rounds"].get(rid):
            s.fail("%s changed in the stop round of Cursor (IDE)" % rid)
    if st.get("stage2_done") != st1.get("stage2_done"):
        s.fail("the time stage 2 was done changed")
    if os.path.exists(os.path.join(s.base, "walkthrough-stop-session.json")):
        s.fail("a stop session was left")
    s.expect_transcript("Cursor（IDE）の止める回をやり直しますか？", "the stop round was not offered again")
    s.expect_report(2, "-- round cursor-ide-stop, attempt 2 of 3: done")


def check_codex_redone(s, st, before, first_note):
    """codex-stop done again after a first attempt with no stop: the attempt kept, the new
    attempt with its own runs and stops, the Claude Code rounds untouched."""
    rec = s.expect_round(st, "codex-stop", "done")
    if not rec:
        return
    att = rec.get("attempts", [])
    if len(att) != 1 or any(x.get("stops") for x in att[0].get("stop_sessions", [])) \
            or not any(first_note in n for n in att[0]["notes"] + [att[0].get("redone_why", "")]):
        s.fail("codex-stop: the first attempt: %s" % [(a["status"], a["notes"], a.get("redone_why")) for a in att])
    sess = rec.get("stop_sessions", [])
    if not sess or not sess[0].get("stops") or sess[0].get("prior_stops") != 0:
        s.fail("codex-stop: the attempt done again sent no stop: %s" % [(x.get("mode"), x.get("prior_stops")) for x in sess])
    if not runs_after_launch(s, rec) or (att and (not att[0]["runs"] or set(b["run"] for b in att[0]["runs"])
                                                  & set(b["run"] for b in rec["runs"]))):
        s.fail("codex-stop: the runs of the two attempts are mixed")
    for rid in ("claude-D", "claude-D2", "claude-B-redo"):
        a, b = before["rounds"].get(rid), st["rounds"].get(rid)
        if a != b:
            s.fail("%s changed when codex-stop was done again" % rid)
    s.expect_report(2, "codex-stop #1 ")
    s.expect_report(2, "-- round codex-stop, attempt 1 of 2: done")
    # The summary blocks of the earlier attempt too, under its own name.
    s.expect_report(2, "--- codex-stop #1 (codex.jsonl) ---")
    s.expect_report(2, "--- codex-stop #2 (codex.jsonl) ---")
    s.expect_transcript("2つ目のターミナルに「済みました」と出るまで、Codex を閉じないでください",
                        "the stop round did not say to keep the host open first")
    s.expect_transcript("<- いま止めるのは、この行", "the row of the pid to type was not marked")


def claude_rounds(s):
    st = s.state()
    return {"rounds": {r: st["rounds"].get(r) for r in ("claude-D", "claude-D2", "claude-B-redo")}}


def sc_codexnow(s):
    """(v) Codex closed before the stop helper ran: done again right away."""
    s.run("stage1")
    s.run("stage2")
    st = s.state()
    before = {"rounds": {r: st["rounds"].get(r) for r in ("claude-D", "claude-D2", "claude-B-redo")}}
    check_codex_redone(s, st, before, "right away")
    s.expect_transcript("codex-stop: この回では、probe を一度も止めていません（止めた回数 0）",
                        "the round with no stop was not told")


def sc_codexleft(s):
    """The stop helper started and left at its question, Codex closed (no stop), done again
    right away: the redo waits until that helper has ended, before Codex starts again."""
    s.run("stage1")
    s.run("stage2")
    st = s.state()
    before = {"rounds": {r: st["rounds"].get(r) for r in ("claude-D", "claude-D2", "claude-B-redo")}}
    check_codex_redone(s, st, before, "right away")
    # (Not asked to end it, the helper is still open at the end: checks() fails then.)
    s.expect_transcript("前の止める手順（run.sh stop）が、まだ動いています",
                        "the redo did not wait for the stop helper left running")


def sc_codexlater(s):
    """(vi) Not done again then; stage 2 ends; stage2 again does codex-stop again (alone)."""
    s.run("stage1")
    s.run("stage2")
    st = s.state()
    s.expect_round(st, "codex-stop", "done", "no stop was sent")
    if not st.get("stage2_done"):
        s.fail("stage 2 did not end")
    s.run("status")
    s.expect_transcript("Codex の止める回（止めた回数 0、または途中で止まった回）は、やり直せます",
                        "status did not say codex-stop can be done again")
    before = claude_rounds(s)
    cur = st["rounds"].get("cursor-ide-stop")
    s.run("stage2")
    st2 = s.state()
    check_codex_redone(s, st2, before, "no stop was sent")
    if st2["rounds"].get("cursor-ide-stop") != cur or st2.get("stage2_done") != st.get("stage2_done"):
        s.fail("the Cursor (IDE) stop round or the time stage 2 was done changed")


def sc_codexcut(s):
    """(vii) The terminal closed with codex-stop launched (no stop sent; the shape of the real
    run); stage2 again asks, then does it again."""
    s.run("stage1")
    s.run("stage2", interrupt=("prompt", "stop-redo-codex-stop"))
    st = s.state()
    rec = s.expect_round(st, "codex-stop", "launched")
    if rec and ([x.get("status") for x in rec.get("stop_sessions", [])] != ["waiting"]
                or rec["stop_sessions"][0].get("stops")):
        s.fail("codex-stop is not shaped like the real run: %s" % rec.get("stop_sessions"))
    before = claude_rounds(s)
    s.run("stage2")
    st = s.state()
    check_codex_redone(s, st, before, "interrupted after the launch")
    s.expect_round(st, "cursor-ide-stop", "done")
    if not st.get("stage2_done"):
        s.fail("stage 2 did not end")


# The keys of the state after stage 1 of the real run (2026-12-06), names only: the redo
# must work from a state written by the script before it could do one.
COPY_TOP = {"base", "claude_loaded_before", "configs", "created", "hosts", "marker", "notes", "prepared",
            "probe", "rounds", "sim", "stage1_done"}
COPY_ROUND = {"answers", "ended_at", "host", "id", "launched_at", "log", "notes", "runs", "stage", "status", "steps"}
COPY_NOT_RUN = {"answers", "host", "id", "notes", "runs", "stage", "status", "steps"}


def sc_cursorcopy(s):
    """From a state shaped like the one after stage 1 of the real run (written before the
    redo existed: no attempts, the old variants reason, no split of cursor.jsonl)."""
    s.run("stage1")
    path = os.path.join(s.base, "walkthrough-state.json")
    st = s.state()
    ide, var = st["rounds"]["cursor-ide"], st["rounds"]["cursor-ide-variants"]
    ide["notes"] = [n for n in ide["notes"] if not n.startswith("no launch of the probe")]
    var["notes"] = ["no first message of cursor or cursor notype was server/discover"]
    for k in [k for k in st if k not in COPY_TOP]:
        del st[k]
    for rid, rec in st["rounds"].items():
        rec.pop("attempts", None)
        want = COPY_NOT_RUN if rec["status"] == "not-run" else COPY_ROUND
        if set(rec) != want:
            s.fail("%s does not have the keys of the copy: %s" % (rid, sorted(set(rec) ^ want)))
    if set(st) != COPY_TOP or ide["notes"] != ["cursor.jsonl does not exist; nothing renamed"] \
            or "ended" in ide["steps"][0] or set(st["hosts"]) != {"claude", "codex", "cursor-ide", "cursor-agent"}:
        s.fail("the state is not shaped like the copy: %s, %s" % (sorted(st), ide["notes"]))
    with open(path, "w", encoding="utf-8") as f:
        json.dump(st, f, indent=1, sort_keys=True)
    before = snapshot(s)
    s.run("stage1")
    st = check_ide_redone(s, before, "after stage 1")
    var = st["rounds"]["cursor-ide-variants"]
    if [a["notes"] for a in var.get("attempts", [])] != [["no first message of cursor or cursor notype was server/discover"]]:
        s.fail("cursor-ide-variants: the old record was not kept: %s" % var.get("attempts"))
    if st["hosts"]["cursor-ide"].get("version") != "0.0.1-sim":
        s.fail("the version asked again was not kept: %s" % st["hosts"]["cursor-ide"])


# A Cursor (IDE) that starts no probe (simhost "start": false), then one that does.
NO_START_THEN_START = [{"start": False}, {}]
AGENT_LATE = [{"start": False}, {"start": False}, {}]  # only the interactive cursor-agent starts it

SCENARIOS = {
    "initialize": ({"no_lang": True, "helper_interrupt": ("prompt", "screen"), "fullwidth_pid": True,
                    "answers": {"notes": JA_NOTES, "screen-note": JA_SCREEN,
                                "delete-base": "　" + to_fullwidth("DELETE")}}, sc_initialize),
    "discover": ({"hosts": {
        "claude": [{}, {"first": "discover"}, {"first": "discover"},
                   {"first": "discover", "first_by": {"probe": "initialize"}}],
        "codex": [{"first": "discover", "server_env": {"HOME": "/opt/accounts/simotheruser"}},
                  {"first": "discover"}, {"first": "discover", "restart": 1}],
        "cursor-ide": [{"first": "discover"}],
        "cursor-agent": [{"first": "discover"}],
    }, "answers": {"d-kill": "1", "restore": "1", "restore-how": JA_HOW}, "lang": "C",
        "extra_secrets": ["simotheruser"]}, sc_discover),
    "noreturn": ({"hosts": {
        "claude": [{}, {"first": "discover", "noreturn": [-32022, -32603]}],
        "codex": [{"first": "discover"}, {"first": "discover", "noreturn": [-32603]}],
    }, "answers": {
        # An IME left on: full-width answers, and an answer that is neither y nor n first.
        "continue": ["maybe", "はい", "　" + to_fullwidth("y")], "claude-before": to_fullwidth("n"),
        "use-*": to_fullwidth("Y") + "　", "trust": ["x", to_fullwidth("1")],
    }}, sc_noreturn),
    "nostart": ({"hosts": {
        "codex": [{"start": False}],
        "cursor-agent": [{"start": False}, {"start": False}, {}],
    }, "answers": {"claude-before": "y"}}, sc_nostart),
    "resume": ({"answers": {"interrupted-codex": "2"}}, sc_resume),
    "prepare": ({}, sc_prepare),
    "lock": ({}, sc_lock),
    "paths": ({}, sc_paths),
    "dblocked": ({}, sc_dblocked),
    "leftover": ({}, sc_leftover),
    "bend": ({"answers": {"b-end-unknown": "n"}}, sc_bend),
    "bnorun": ({"hosts": {"claude": [{}, {"start": False}]}, "answers": {"d-without-b": "n"}}, sc_bnorun),
    # Every redo question has its answer here (an unknown y/n is answered "y"), and each
    # Cursor (IDE) list ends with one that starts the probe.
    "cursornow": ({"hosts": {"cursor-ide": NO_START_THEN_START},
                   "answers": {"gui-redo-cursor-ide": "y"}}, sc_cursornow),
    "cursorlater": ({"hosts": {"cursor-ide": NO_START_THEN_START, "cursor-agent": AGENT_LATE},
                     "answers": {"gui-redo-cursor-ide": "n", "redo-cursor-ide": "y"}}, sc_cursorlater),
    "cursorafter2": ({"hosts": {"cursor-ide": NO_START_THEN_START},
                      "answers": {"gui-redo-cursor-ide": "n", "redo-cursor-ide": "y",
                                  "redo-cursor-ide-stop": "y"}}, sc_cursorafter2),
    "cursorcopy": ({"hosts": {"cursor-ide": NO_START_THEN_START, "cursor-agent": AGENT_LATE,
                              "codex": [{"first": "discover"}]},
                    "answers": {"gui-redo-cursor-ide": "n", "redo-cursor-ide": "y",
                                "version": ["", "0.0.1-sim"]}}, sc_cursorcopy),
    "cursorgui": ({"hosts": {"cursor-ide": [{"first": "discover"}, {"start": False}, {"first": "discover"},
                                            {"start": False}, {"start": False}, {}]},
                   "answers": {"gui-redo-cursor-ide-variants": "y", "gui-redo-cursor-ide-stop": ["y", "n"],
                               "redo-cursor-ide-stop": "y"}}, sc_cursorgui),
    # Codex closed before the stop helper (the 2nd Codex launch is codex-stop).
    "codexnow": ({"skip_helper": [("codex", 2)], "answers": {"stop-redo-codex-stop": "y"}}, sc_codexnow),
    "codexlater": ({"skip_helper": [("codex", 2)],
                    "answers": {"stop-redo-codex-stop": "n", "redo-codex-stop": "y"}}, sc_codexlater),
    "codexcut": ({"skip_helper": [("codex", 2)], "answers": {"redo-codex-stop": "y"}}, sc_codexcut),
    "codexleft": ({"linger_helper": [("codex", 2)], "answers": {"stop-redo-codex-stop": "y"}}, sc_codexleft),
}


def check_no_tty(work, pybin):
    """run.sh must start nothing without a terminal (the real mode's guard)."""
    d = new_dir(work, "notty")
    traps = os.path.join(d, "traps")
    os.makedirs(traps)
    for t in TRAPS:
        p = os.path.join(traps, t)
        with open(p, "w") as f:
            f.write("#!/bin/sh\necho \"%s $*\" >> \"%s/traps.log\"\nexit 97\n" % (t, traps))
        os.chmod(p, 0o755)
    env = {"HOME": os.path.join(d, "home"), "PATH": sim_path(traps, pybin)}
    os.makedirs(env["HOME"])
    bad = []
    for args in (["stage1"], ["stage2"], ["stop"], ["cleanup"]):
        p = subprocess.run(["/bin/bash", RUN] + args, env=env, stdin=subprocess.DEVNULL,
                           capture_output=True, encoding="utf-8", errors="replace")
        if p.returncode != 1 or "端末ではありません" not in p.stderr:
            bad.append("%s: rc %s %s" % (args, p.returncode, p.stderr.strip()))
    if os.path.exists(os.path.join(traps, "traps.log")) or os.listdir(env["HOME"]):
        bad.append("something ran or was written")
    return bad


def check_guard():
    walk = import_walk()

    class C:
        sim = True
        host_env = {"PATH": "/usr/bin"}
    try:
        walk.resolve_host_name(C(), "claude")
    except walk.SimGuard:
        return []
    return ["resolve_host_name did not refuse in the simulation"]


def refused(walk, fn, *args):
    try:
        fn(*args)
    except walk.Abort:
        return True
    return False


def check_units(work):
    """check_removable, the --work check and the version filter, without a terminal."""
    walk = import_walk()
    bad = []
    home = os.environ["HOME"]
    real_base = os.path.join(home, "mcp-host-probe-check")
    real_rep = os.path.join(ROOT, "bin", "manual", "host-probe")
    for p in (real_base, os.path.join(real_base, "x"), real_rep, os.path.join(real_rep, "x"),
              home, os.path.join(ROOT, "bin")):
        if not refused(walk, walk.check_sim_paths, [p], home):
            bad.append("--work %s was not refused" % p)
    if refused(walk, walk.check_sim_paths, [work], home):
        bad.append("--work %s was refused" % work)

    d = new_dir(work, "units")
    # A path that differs only in case (the Mac's disk ignores case) is still the same folder.
    if not refused(walk, walk.check_sim_paths, [os.path.join(home, "MCP-Host-Probe-Check", "x")], home):
        bad.append("a case variant of the real BASE was not refused")
    if not walk.within(os.path.join(d, "a", "b"), d) or walk.within(d, os.path.join(d, "a")):
        bad.append("within() got a plain case wrong")

    # The stops of a round: the limit of 5 counts the earlier sessions too, and a stop
    # left "sending" is unknown, counted, and not sent again.
    class S:
        session_path = os.path.join(d, "session.json")
    plan = {"first": "codex", "sigkill_allowed": True, "controls": [], "stopped_labels": [],
            "kill_candidates": None}
    s = {"host": "codex", "mode": "sigkill-first", "prior_stops": 5, "stops": [], "notes": [], "log": "x"}
    if walk.next_stop(S(), s, plan) is not None:
        bad.append("a sixth stop in the round was allowed")
    s = {"host": "codex", "mode": "normal", "prior_stops": 4, "notes": [], "log": "x",
         "stops": [{"label": "codex", "pid": 1, "signal": "KILL", "at": "x", "restarted": True}]}
    if walk.next_stop(S(), s, plan) is not None:
        bad.append("the limit of 5 did not count the earlier sessions")
    s = {"host": "codex", "mode": "normal", "notes": [], "log": "x",
         "stops": [{"label": "codex", "pid": 1, "signal": "TERM", "at": "x", "state": "sending"}]}
    walk.resume_stops(S(), s)
    if s["stops"][0].get("state") != "unknown" or not s.get("stops_finished") or len(s["stops"]) != 1:
        bad.append("a stop left sending was not taken as unknown: %s" % s)

    def base_with_state(name, state_base):
        b = os.path.join(d, name)
        os.makedirs(b)
        with open(os.path.join(b, walk.STATE_NAME), "w") as f:
            json.dump({"marker": walk.MARKER, "base": state_base or b}, f)
        return b
    good = base_with_state("good", None)
    if refused(walk, walk.check_removable, good, home, os.path.join(good, walk.STATE_NAME)):
        bad.append("check_removable refused a BASE of its own")
    other = base_with_state("other", good)
    if not refused(walk, walk.check_removable, other, home, os.path.join(other, walk.STATE_NAME)):
        bad.append("check_removable took the state of another folder")
    linked = os.path.join(d, "linked")
    os.makedirs(linked)
    os.symlink(os.path.join(good, walk.STATE_NAME), os.path.join(linked, walk.STATE_NAME))
    if not refused(walk, walk.check_removable, linked, home, os.path.join(linked, walk.STATE_NAME)):
        bad.append("check_removable took a linked state")
    os.symlink(good, os.path.join(d, "base-link"))
    link = os.path.join(d, "base-link")
    if not refused(walk, walk.check_removable, link, home, os.path.join(link, walk.STATE_NAME)):
        bad.append("check_removable took a linked BASE")
    for p in ("/", home, ROOT, os.path.dirname(ROOT)):
        if not refused(walk, walk.check_removable, p, home, os.path.join(p, walk.STATE_NAME)):
            bad.append("check_removable did not refuse %s" % p)

    # send_signal on a probe of "this BASE": only with its own label and log.
    logdir = os.path.join(d, "sigbase", "log")
    os.makedirs(logdir)
    p = subprocess.Popen([PROBE, "serve", "--log", os.path.join(logdir, "x.jsonl"), "--label", "lab one"],
                         stdin=subprocess.PIPE, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    try:
        time.sleep(0.5)

        class C:
            probe = PROBE

        C.logdir = logdir
        listed = [x for x in walk.probe_processes(C()) if x["pid"] == p.pid]
        if listed != [{"pid": p.pid, "label": "lab one", "log": "x.jsonl"}]:
            bad.append("probe_processes: %s" % listed)
        if walk.send_signal(C(), p.pid, "TERM", label="lab two", log="x.jsonl") or \
                walk.send_signal(C(), p.pid, "TERM", label="lab one", log="y.jsonl"):
            bad.append("send_signal sent with another label or log")
        if p.poll() is not None:
            bad.append("the probe stopped before the matching signal")
        if not walk.send_signal(C(), p.pid, "TERM", label="lab one", log="x.jsonl"):
            bad.append("send_signal did not send with the matching label and log")
        else:
            p.wait(10)
    finally:
        if p.poll() is None:
            p.kill()
            p.wait()

    for line in ("2.1.3 (Claude Code)", "codex-cli 0.46.0", "simhost-claude 0.0.0 (mock host)",
                 "2025.09.18-7ae6800"):
        if not walk.VERSION_LINE.match(line):
            bad.append("the version line %r was not kept" % line)
    for line in ("fetch https://user:token@example.com/v1.2 failed", "error in /opt/x/1.2",
                 "user@host 1.2", "", "1.2 " + "x" * 100):
        if walk.VERSION_LINE.match(line):
            bad.append("the line %r was taken as a version" % line)
    return bad


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--work", required=True)
    ap.add_argument("--python-bin-dir", help="absolute path of the folder whose python3 run.sh "
                    "uses (put after the stubs, before /usr/bin); default: /usr/bin")
    ap.add_argument("names", nargs="*")
    a = ap.parse_args()
    if not os.access(PROBE, os.X_OK):
        print("[sim] build the probe first: tools/mcp-host-probe/build-darwin.sh")
        return 1
    pybin = a.python_bin_dir
    if pybin and (not os.path.isabs(pybin) or not os.access(os.path.join(pybin, "python3"), os.X_OK)):
        print("[sim] --python-bin-dir must be an absolute path holding python3")
        return 2
    v = subprocess.run([os.path.join(pybin or "/usr/bin", "python3"), "--version"],
                       capture_output=True, text=True)
    print("[sim] run.sh uses %s (%s)" % (os.path.join(pybin or "/usr/bin", "python3"),
                                        (v.stdout + v.stderr).strip()), flush=True)
    work = os.path.abspath(a.work)
    walk = import_walk()
    try:
        # Before anything is written: not the real BASE or reports, nor in or above them.
        walk.check_sim_paths([work], os.environ["HOME"])
    except walk.Abort as e:
        print("[sim] %s" % e)
        return 2
    os.makedirs(work, exist_ok=True)
    results = []
    bad = check_no_tty(work, pybin) + check_guard()
    results.append(("no-tty and name-lookup guards", bad))
    results.append(("unit checks (removal, paths, stops, version)", check_units(work)))
    for name in a.names or list(SCENARIOS):
        cfg, fn = SCENARIOS[name]
        s = Sim(name, work, cfg, pybin)
        try:
            fn(s)
        except Exception as e:  # report and go on with the next scenario
            s.fail("%s: %s" % (type(e).__name__, e))
        s.checks()
        results.append((name, s.failures))
    print("\n[sim] ===== results =====")
    for name, fails in results:
        print("[sim] %-32s %s" % (name, "PASS" if not fails else "FAIL (%d)" % len(fails)))
        for f in fails:
            print("[sim]     %s" % f)
    return 0 if all(not f for _, f in results) else 1


if __name__ == "__main__":
    signal.signal(signal.SIGPIPE, signal.SIG_DFL)
    sys.exit(main())
