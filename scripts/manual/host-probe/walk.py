#!/usr/bin/env python3
"""The steps of the MCP host probe (docs/host-protocol-probe.md), stage 1 and 2.

run.sh (in this folder) starts it; see there for the usage. Stage 1 is the
minimal round of section 1.1 (Claude Code A and B, Codex, Cursor (IDE),
cursor-agent, and the variant rounds the records call for). Stage 2 is the
follow-up round (Claude Code D with the manual stop of section 4.7, D2, and
the manual stop for Codex and Cursor (IDE)). The flag rounds and the "all"
round are not here.

What it does, and does not do:
- It starts each host from the check folder, with the environment of the
  terminal unchanged plus only the variables the procedure sets for that
  round, in the form `cd "$CHECK" && [VARS] host`.
- It records facts (the summary lines, what the user saw) and draws no
  conclusion (which case of the M2 memo applies is for the orchestrator).
- It keeps its state in BASE, so a stage can be resumed. Round A of Claude
  Code is never repeated; B is repeated only as the procedure's way back.
- It sends a signal only to a probe of this BASE: the command line starts with
  the probe's absolute path and " serve ", and its --log is in BASE/log; in
  the manual stop, also only to the label being stopped (section 1.1, 4.7).
  Probes that already ran before the host's launch (left from an earlier
  round) are never stop targets; the limit of 5 stops counts the whole round.
- One stage 1, stage 2 or cleanup at a time per BASE (a lock in BASE); the
  stop helper joins only after a stage-2 host was started.
- In the simulation (--sim-host), the host is simhost.sh of this folder and
  nothing else; no host is ever looked up by name (resolve_host_name raises),
  and BASE and the reports must keep clear of the real ones.
"""
import argparse
import datetime
import fcntl
import json
import os
import pwd
import re
import shutil
import signal
import stat
import subprocess
import sys
import time

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(os.path.dirname(os.path.dirname(HERE)))
TAG = "[host-probe]"
MARKER = "mcp-host-probe walkthrough state (scripts/manual/host-probe)"
STATE_NAME = "walkthrough-state.json"
SESSION_NAME = "walkthrough-stop-session.json"
DEFAULT_BASE_NAME = "mcp-host-probe-check"
SAFE_PATH = re.compile(r"^/[A-Za-z0-9/_.-]+$")
ROUND_VAR_NAMES = ("MCP_SDK_GENERATION", "MCP_PROTOCOL_NEGOTIATION")
SEVEN_DAYS = datetime.timedelta(days=7)
# A host's --version line: a short line with a dotted version and no URL or path.
VERSION_LINE = re.compile(r"^(?=.{1,100}$)(?!.*(?:://|@|/))[A-Za-z0-9 ._()+-]{0,80}\d+\.\d+[A-Za-z0-9 ._()+-]{0,80}$")
MAX_STOPS = 5

HOSTS = {
    "claude": {"title": "Claude Code (CLI)", "names": ["claude"], "log": "claude-code.jsonl",
               "label": "claude-code", "section": "4.1"},
    "codex": {"title": "Codex (CLI)", "names": ["codex"], "log": "codex.jsonl",
              "label": "codex", "section": "4.2"},
    "cursor-ide": {"title": "Cursor (IDE)", "names": ["cursor"], "log": "cursor.jsonl",
                   "label": "cursor", "section": "4.3"},
    "cursor-agent": {"title": "cursor-agent (CLI)", "names": ["agent", "cursor-agent"],
                     "log": "cursor.jsonl", "label": "cursor", "section": "4.4"},
}
HOST_ORDER = ["claude", "codex", "cursor-ide", "cursor-agent"]

# Stage 1 in the order of section 4 (4.1 A and B, 4.2, 4.3, 4.4). Section 1.1
# allows the other hosts between B and D.
STAGE1_ROUNDS = ["claude-A", "claude-B", "codex", "codex-variants", "cursor-ide",
                 "cursor-ide-variants", "cursor-agent"]
STAGE2_ROUNDS = ["claude-D", "claude-D2", "codex-stop", "cursor-ide-stop"]


class Abort(Exception):
    pass


class SimGuard(Exception):
    """A host was about to be looked up by name in the simulation."""


# ---------------------------------------------------------------- output, input

def say(text=""):
    print((TAG + " " + text) if text else "", flush=True)


def head(text):
    print("\n" + TAG + " == " + text, flush=True)


def act(text):
    print(TAG + " >>> " + text, flush=True)


def _read(prompt):
    try:
        return input(prompt)
    except EOFError:
        raise Abort("no more input")


def ask_choice(qid, question, choices):
    print(TAG + " ? " + question, flush=True)
    for i, (_, text) in enumerate(choices, 1):
        print("      %d) %s" % (i, text), flush=True)
    while True:
        a = _read("%s [q:%s] choose 1-%d: " % (TAG, qid, len(choices))).strip()
        if a.isdigit() and 1 <= int(a) <= len(choices):
            return choices[int(a) - 1][0]
        say("type a number from 1 to %d" % len(choices))


def ask_yes(qid, question):
    while True:
        a = _read("%s ? %s [q:%s] y/n: " % (TAG, question, qid)).strip().lower()
        if a in ("y", "yes"):
            return True
        if a in ("n", "no"):
            return False


def ask_text(qid, question):
    return _read("%s ? %s [q:%s] text: " % (TAG, question, qid)).strip()


def wait_enter(qid, text):
    _read("%s >>> %s [q:%s] enter: " % (TAG, text, qid))


# ------------------------------------------------------------------------- time

def now_utc():
    return datetime.datetime.now(datetime.timezone.utc)


def iso(dt):
    return dt.strftime("%Y-%m-%dT%H:%M:%S.%fZ")


def parse_iso(s):
    if not s:
        return None
    m = re.match(r"^(\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d)(?:\.(\d+))?Z$", s)
    if not m:
        return None
    frac = (m.group(2) or "0")[:6].ljust(6, "0")
    dt = datetime.datetime.strptime(m.group(1), "%Y-%m-%dT%H:%M:%S")
    return dt.replace(microsecond=int(frac), tzinfo=datetime.timezone.utc)


def local(dt):
    return dt.astimezone().strftime("%Y-%m-%d %H:%M %Z")


# ---------------------------------------------------------------------- context

def split_existing(p):
    """The deepest existing folder on the way to p, and the names below it."""
    p, rest = os.path.abspath(p), []
    while not os.path.exists(p):
        p, tail = os.path.split(p)
        rest.insert(0, tail)
    return p, rest


def within(x, y):
    """x is y or inside y. The existing parts are compared by file identity
    (os.path.samefile), so a path that differs only in case on a case-insensitive
    disk, or through a link, is still caught; the names below the deepest existing
    folder are compared without case (refusing more, never less)."""
    ye, yrest = split_existing(y)
    yrest = [s.lower() for s in yrest]
    c, below = os.path.abspath(x), []
    while True:
        if os.path.exists(c) and os.path.samefile(c, ye) and \
                [s.lower() for s in below[:len(yrest)]] == yrest:
            return True
        parent, tail = os.path.split(c)
        if parent == c:
            return False
        below.insert(0, tail)
        c = parent


def overlaps(a, b):
    """True when a and b are the same folder, or one is inside the other."""
    return within(a, b) or within(b, a)


SIM_HOST = os.path.join(HERE, "simhost.sh")


def real_outputs(home):
    """The folders the real run writes to; the simulation must keep clear of them."""
    return [os.path.join(home, DEFAULT_BASE_NAME), os.path.join(ROOT, "bin", "manual", "host-probe")]


def check_sim_paths(paths, home):
    """Refuse a simulation folder that is, holds, or is inside a folder of the real run."""
    for p in paths:
        for q in real_outputs(home):
            if overlaps(p, q):
                raise Abort("the simulation must keep clear of %s (got %s)" % (q, p))


class Ctx:
    def __init__(self, a, env_pairs):
        self.sim = a.sim_host is not None
        home = os.environ.get("HOME") or pwd.getpwuid(os.getuid()).pw_dir
        self.home = home
        self.default_base = os.path.join(home, DEFAULT_BASE_NAME)
        self.real_report_dir = os.path.join(ROOT, "bin", "manual", "host-probe")
        self.host_env = build_host_env(env_pairs)
        if self.sim:
            # Only the mock of this folder: never a host binary given by path.
            if not (os.path.isfile(a.sim_host) and os.path.samefile(a.sim_host, SIM_HOST)):
                raise Abort("--sim-host must be %s" % SIM_HOST)
            if not a.base or not a.report_dir:
                raise Abort("the simulation needs --base and --report-dir")
            self.sim_host = SIM_HOST
            self.base = os.path.abspath(a.base)
            self.report_dir = os.path.abspath(a.report_dir)
            check_sim_paths([self.base, self.report_dir], home)
            self.wait_s = a.sim_wait if a.sim_wait is not None else 1.0
        else:
            if a.report_dir or a.sim_wait is not None:
                raise Abort("--report-dir and --sim-wait are for the simulation only")
            self.sim_host = None
            self.base = os.path.abspath(a.base) if a.base else self.default_base
            self.report_dir = self.real_report_dir
            self.wait_s = 60.0
        self.check = os.path.join(self.base, "check")
        self.logdir = os.path.join(self.base, "log")
        self.state_path = os.path.join(self.base, STATE_NAME)
        self.session_path = os.path.join(self.base, SESSION_NAME)
        self.probe = os.path.join(ROOT, "bin", "mcp-host-probe")
        opts = []
        if a.base or self.sim:
            opts += ["--base", self.base]
        if self.sim:
            opts += ["--sim-host", self.sim_host, "--report-dir", self.report_dir,
                     "--sim-wait", str(self.wait_s)]
        self.run_sh = os.path.join(HERE, "run.sh")
        self.opts = opts
        self.locks = []

    def command_line(self, command):
        return " ".join([self.run_sh] + self.opts + [command])

    def log(self, name):
        return os.path.join(self.logdir, name)


ENV_END = b"__HOST_PROBE_ENV_END__=1"


def build_host_env(env_pairs):
    """The environment of the terminal: what run.sh's bash gives its children (env -0),
    not os.environ (the python3 shim of macOS and Python itself add or change
    variables at startup). "_" is left out: bash sets it to the command it runs
    (here /usr/bin/env), and the host gets the one its own launch sets."""
    return {k: v for k, v in env_pairs if k != "_"}


class EnvUnread(Exception):
    pass


def read_env_pairs():
    """NAME=VALUE items, NUL separated, on fd 3 (run.sh), ending with the end mark.
    None when fd 3 is not open; EnvUnread when the end mark is missing."""
    try:
        f = os.fdopen(3, "rb")
    except OSError:
        return None
    with f:
        raw = f.read()
    items = raw.split(b"\0")
    if items and items[-1] == b"":
        items.pop()
    if not items or items[-1] != ENV_END:
        raise EnvUnread()
    pairs = []
    for item in items[:-1]:
        name, sep, value = item.partition(b"=")
        if not sep or not name:
            raise EnvUnread()
        pairs.append((os.fsdecode(name), os.fsdecode(value)))
    return pairs


def resolve_host_name(ctx, name):
    """The only place that looks a host up by name, like `command -v` (nothing is run)."""
    if ctx.sim:
        raise SimGuard("the simulation must not look up %r by name" % name)
    return shutil.which(name, path=ctx.host_env.get("PATH", ""))


def host_command(ctx, store, key):
    if ctx.sim:
        return [ctx.sim_host, "--as", key]
    path = store.data["hosts"][key].get("path")
    if not path or not os.path.isabs(path):
        raise Abort("no absolute path for %s" % HOSTS[key]["title"])
    return [path]


# ------------------------------------------------------------------------ state

class Store:
    def __init__(self, ctx, data):
        self.ctx = ctx
        self.data = data

    @staticmethod
    def load(ctx):
        if not os.path.lexists(ctx.state_path):
            return None
        data = read_state(ctx.base, ctx.state_path)
        if bool(data.get("sim")) != ctx.sim:
            raise Abort("this BASE belongs to the %s" % ("simulation" if data.get("sim") else "real run"))
        return Store(ctx, data)

    def reload(self):
        with open(self.ctx.state_path) as f:
            self.data = json.load(f)

    def save(self):
        tmp = "%s.tmp.%d" % (self.ctx.state_path, os.getpid())
        with open(tmp, "w") as f:
            json.dump(self.data, f, indent=1, sort_keys=True)
        os.replace(tmp, self.ctx.state_path)

    def round(self, rid):
        return self.data["rounds"].get(rid)

    def new_round(self, rid, key, stage):
        rec = {"id": rid, "host": key, "stage": stage, "status": "pending", "steps": [],
               "answers": {}, "runs": [], "notes": []}
        self.data["rounds"][rid] = rec
        return rec


def read_state(base, state_path):
    """The state of BASE: a regular file (not a link) directly in BASE, written by this
    script for this very folder."""
    st = os.lstat(state_path)
    if not stat.S_ISREG(st.st_mode):
        raise Abort("%s is not a regular file (a link?); not used" % state_path)
    with open(state_path) as f:
        data = json.load(f)
    if data.get("marker") != MARKER:
        raise Abort("%s was not written by this script" % state_path)
    if not data.get("base") or os.path.realpath(data["base"]) != os.path.realpath(base):
        raise Abort("%s belongs to another folder (%s); not used" % (state_path, data.get("base")))
    return data


def check_removable(base, home, state_path):
    """Section 7, before removing BASE: refuse /, HOME and what holds it, the repository
    and what holds or is inside it, a link, and a folder whose state is not its own."""
    if os.path.islink(base) or not os.path.isdir(base):
        raise Abort("%s is a link or not a folder; it is not removed" % base)
    if not base_location_ok(base, home):
        raise Abort("refusing to remove %s (the root, HOME, or the repository)" % base)
    read_state(base, state_path)
    return os.path.realpath(base)


def base_location_ok(base, home):
    """Not /, not HOME or above it, not the repository, inside it or above it."""
    return not (overlaps(base, ROOT) or within(home, base) or within("/", base))


LOCK_NAME = "walkthrough.lock"
STOP_LOCK_NAME = "walkthrough-stop.lock"


def open_lock(ctx, name):
    return os.open(os.path.join(ctx.base, name), os.O_RDWR | os.O_CREAT | os.O_NOFOLLOW, 0o600)


def take_lock(ctx, name, busy):
    """flock on a file in BASE, kept until the process ends (the fd is not inherited)."""
    fd = open_lock(ctx, name)
    try:
        fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
    except OSError:
        os.close(fd)
        raise Abort(busy)
    ctx.locks.append(fd)


def lock_is_held(ctx, name):
    if not os.path.exists(os.path.join(ctx.base, name)):
        return False
    fd = open_lock(ctx, name)
    try:
        fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
    except OSError:
        return True
    finally:
        os.close(fd)
    return False


def lock_base(ctx):
    take_lock(ctx, LOCK_NAME, "another terminal is running stage 1, stage 2 or cleanup for %s; "
                              "nothing was started here" % ctx.base)


def read_session(ctx):
    if not os.path.exists(ctx.session_path):
        return None
    with open(ctx.session_path) as f:
        return json.load(f)


def write_session(ctx, s):
    tmp = "%s.tmp.%d" % (ctx.session_path, os.getpid())
    with open(tmp, "w") as f:
        json.dump(s, f, indent=1, sort_keys=True)
    os.replace(tmp, ctx.session_path)


# ---------------------------------------------------------------------- configs

ERROR_DATA = '{"supported":["2025-11-25"],"requested":"2026-07-28"}'


def claude_config(ctx, variants):
    log = ctx.log("claude-code.jsonl")
    envargs = ["--record-env", "MCP_PROTOCOL_NEGOTIATION", "--record-env", "MCP_SDK_GENERATION"]
    servers = {"probe": {"command": ctx.probe,
                         "args": ["serve", "--log", log, "--label", "claude-code"] + envargs}}
    if variants:
        servers["probe-32022"] = {"command": ctx.probe, "args": [
            "serve", "--log", log, "--label", "claude-code 32022"] + envargs + [
            "--discover-error-code", "-32022", "--discover-error-message",
            "unsupported protocol version", "--discover-error-data", ERROR_DATA]}
        servers["probe-32603"] = {"command": ctx.probe, "args": [
            "serve", "--log", log, "--label", "claude-code 32603"] + envargs + [
            "--discover-error-code", "-32603", "--discover-error-message", "Internal error"]}
    return json.dumps({"mcpServers": servers}, indent=2) + "\n"


def _tq(s):
    return '"' + s.replace("\\", "\\\\").replace('"', '\\"') + '"'


def codex_config(ctx, variants):
    p, log = _tq(ctx.probe), _tq(ctx.log("codex.jsonl"))
    lines = ["[mcp_servers.probe]", "command = " + p,
             'args = ["serve", "--log", %s, "--label", "codex"]' % log]
    if variants:
        lines += ["", "[mcp_servers.probe-32022]", "command = " + p,
                  'args = ["serve", "--log", %s, "--label", "codex 32022",' % log,
                  '        "--discover-error-code", "-32022",',
                  '        "--discover-error-message", "unsupported protocol version",',
                  "        \"--discover-error-data\", '%s']" % ERROR_DATA,
                  "", "[mcp_servers.probe-32603]", "command = " + p,
                  'args = ["serve", "--log", %s, "--label", "codex 32603",' % log,
                  '        "--discover-error-code", "-32603", "--discover-error-message", "Internal error"]']
    return "\n".join(lines) + "\n"


def cursor_config(ctx, variants):
    log = ctx.log("cursor.jsonl")
    servers = {
        "probe": {"type": "stdio", "command": ctx.probe,
                  "args": ["serve", "--log", log, "--label", "cursor"]},
        "probe-notype": {"command": ctx.probe,
                         "args": ["serve", "--log", log, "--label", "cursor notype"]},
    }
    if variants:
        servers["probe-32022"] = {"type": "stdio", "command": ctx.probe, "args": [
            "serve", "--log", log, "--label", "cursor 32022", "--discover-error-code", "-32022",
            "--discover-error-message", "unsupported protocol version",
            "--discover-error-data", ERROR_DATA]}
        servers["probe-32603"] = {"type": "stdio", "command": ctx.probe, "args": [
            "serve", "--log", log, "--label", "cursor 32603", "--discover-error-code", "-32603",
            "--discover-error-message", "Internal error"]}
    return json.dumps({"mcpServers": servers}, indent=2) + "\n"


CONFIG_FILES = {"claude": ".mcp.json", "codex": os.path.join(".codex", "config.toml"),
                "cursor": os.path.join(".cursor", "mcp.json")}
CONFIG_MAKERS = {"claude": claude_config, "codex": codex_config, "cursor": cursor_config}


def write_config(ctx, store, which, variants):
    path = os.path.join(ctx.check, CONFIG_FILES[which])
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "w") as f:
        f.write(CONFIG_MAKERS[which](ctx, variants))
    store.data["configs"][which] = "variants" if variants else "probe only"
    store.save()
    say("wrote %s (%s)" % (path, store.data["configs"][which]))


# ---------------------------------------------------------------------- records

def summary_blocks(ctx, log):
    if not os.path.exists(log):
        return []
    p = subprocess.run([ctx.probe, "summary", log], capture_output=True, text=True,
                       stdin=subprocess.DEVNULL)
    if p.returncode != 0:
        if "has no records" in p.stderr:
            return []
        raise Abort("mcp-host-probe summary failed: %s" % p.stderr.strip())
    return parse_summary(p.stdout)


def parse_summary(text):
    blocks, cur = [], None
    for line in text.splitlines():
        m = re.match(r"^run (\S+)$", line)
        if m:
            run = m.group(1)
            pid, _, t = run.partition("@")
            cur = {"run": run, "pid": int(pid) if pid.isdigit() else 0, "time": t,
                   "fields": {}, "lines": [line]}
            blocks.append(cur)
            continue
        if cur is None or not line.strip():
            continue
        cur["lines"].append(line)
        m = re.match(r"^  (.+?):\s+(.*)$", line)
        if m and m.group(1) not in cur["fields"]:
            cur["fields"][m.group(1)] = m.group(2)
    for b in blocks:
        b["label"] = b["fields"].get("label", "")
    return blocks


def record_env_values(log):
    """The values of MCP_SDK_GENERATION and MCP_PROTOCOL_NEGOTIATION, from the start records."""
    out = {}
    if not os.path.exists(log):
        return out
    with open(log, errors="replace") as f:
        for line in f:
            if '"event":"start"' not in line:
                continue
            try:
                e = json.loads(line)
            except ValueError:
                continue
            env = ((e.get("start") or {}).get("env")) or {}
            out[e.get("run", "")] = {n: env[n] for n in ROUND_VAR_NAMES if n in env}
    return out


def first_message(b):
    return b["fields"].get("first message", "")


def starts_discover(b):
    return first_message(b).startswith("server/discover")


def starts_other(b):
    fm = first_message(b)
    return bool(fm) and not fm.startswith(("server/discover", "initialize", "(none"))


def blocks_between(ctx, log, t0, t1):
    out = []
    for b in summary_blocks(ctx, log):
        t = parse_iso(b["time"])
        if t and t >= t0 and (t1 is None or t <= t1):
            out.append(b)
    return out


def collect(ctx, store, rid, log_name):
    rec = store.round(rid)
    t0 = parse_iso(rec["launched_at"])
    t1 = parse_iso(rec.get("ended_at"))
    log = ctx.log(log_name)
    # No slack after the end: a probe of this round starts before its host exits, and a run
    # just after it would be another launch (it must not count as this round's own run).
    blocks = blocks_between(ctx, log, t0, t1)
    env_values = record_env_values(log)
    for b in blocks:
        b["record_env"] = env_values.get(b["run"], {})
    terminal_of = {}
    steps = rec["steps"]
    for i, st in enumerate(steps):
        s0, s1 = parse_iso(st.get("started")), parse_iso(st.get("ended"))
        nxt = parse_iso(steps[i + 1].get("started")) if i + 1 < len(steps) else None
        if nxt and (s1 is None or nxt < s1):
            s1 = nxt  # a run belongs to one launch only
        if s0:
            st["runs"] = [b["run"] for b in blocks if parse_iso(b["time"]) and parse_iso(b["time"]) >= s0
                          and (s1 is None or parse_iso(b["time"]) <= s1)]
            for r in st["runs"]:
                terminal_of[r] = st.get("terminal_env")
    for b in blocks:
        # Compared with the terminal of the launch, and kept: a report written later, from
        # another terminal, does not change it.
        b["env_compare"] = {name: compare_env(ctx, b, name, terminal_of.get(b["run"]))
                            for name in ENV_COMPARED}
    rec["runs"] = blocks
    rec["log"] = log_name
    store.save()
    head("the record of this round (%s, %d run(s))" % (log_name, len(blocks)))
    if not blocks:
        say("no run of the probe was recorded in this round: the host did not start the probe,")
        say("or the probe failed to start (section 4, \"when the log does not grow\").")
    for b in blocks:
        say("run %s  label %r" % (b["run"], b["label"]))
        for name in ("first message", "server/discover", "initialize", "exit"):
            if name in b["fields"]:
                say("    %-16s %s" % (name + ":", b["fields"][name]))
    return blocks


def rename_no_clobber(ctx, store, rid, src, dst):
    """mv -n: keep dst when it exists (the records are then mixed)."""
    s, d = ctx.log(src), ctx.log(dst)
    note = None
    if not os.path.exists(s):
        note = "%s does not exist; nothing renamed" % src
    elif os.path.exists(d):
        note = "%s already exists; %s was kept (the records are mixed)" % (dst, src)
    else:
        os.rename(s, d)
        note = "renamed %s to %s" % (src, dst)
    rec = store.round(rid)
    rec["notes"].append(note)
    if rec.get("log") == src and note.startswith("renamed"):
        rec["log"] = dst
    store.save()
    say(note)


# ----------------------------------------------------------------- the launches

def _noop(signum, frame):
    pass


def launch(ctx, store, key, args, round_vars):
    """Start a host in the doc's form: cd "$CHECK" && [VARS] host [args]."""
    cmd = host_command(ctx, store, key) + list(args)
    env = dict(ctx.host_env)
    env.update(round_vars)
    shell = ["/bin/sh", "-c", 'cd "$1" || exit 125; shift; exec "$@"', "sh", ctx.check] + cmd
    # Ctrl-C and Ctrl-\ go to the whole foreground group: a handler (not
    # "ignore", which the host would inherit) keeps this script alive.
    old_int = signal.signal(signal.SIGINT, _noop)
    old_quit = signal.signal(signal.SIGQUIT, _noop)
    try:
        return subprocess.call(shell, env=env)
    finally:
        signal.signal(signal.SIGINT, old_int)
        signal.signal(signal.SIGQUIT, old_quit)


def display_command(key, args, round_vars, store=None):
    name = {"claude": "claude", "codex": "codex", "cursor-agent": "agent"}.get(key, key)
    path = ((store.data["hosts"].get(key) or {}).get("path") if store else None) or ""
    if path and not store.data.get("sim"):
        name = os.path.basename(path)  # agent or cursor-agent, as chosen
    parts = ['cd "${CHECK:?}" &&'] + ["%s=%s" % kv for kv in round_vars.items()] + [name] + list(args)
    return " ".join(parts)


def config_servers(ctx, key):
    """The server names in the host's config file in the check folder, as it is now."""
    which = {"claude": "claude", "codex": "codex"}.get(key, "cursor")
    try:
        with open(os.path.join(ctx.check, CONFIG_FILES[which])) as f:
            text = f.read()
    except OSError:
        return []
    if which == "codex":
        return re.findall(r"(?m)^\[mcp_servers\.([^\]]+)\]", text)
    try:
        return list(json.loads(text).get("mcpServers", {}))
    except (ValueError, AttributeError):
        return []


def host_version_note(store, key):
    h = store.data["hosts"].get(key) or {}
    if not h.get("version"):
        return "(not obtained)"
    return "%s (taken at %s UTC, not at this launch)" % (h["version"], (h.get("version_at") or "?")[:19])


def launch_record(ctx, store, key, args, round_vars, command=None):
    """Section 6.1: when, with which host version, and which servers were registered."""
    return {"command": command or display_command(key, args, round_vars, store),
            "vars": dict(round_vars), "started": iso(now_utc()),
            "host_version": host_version_note(store, key),
            "servers": config_servers(ctx, key),
            # The terminal's values at the launch, for row 21 (compared when collected).
            "terminal_env": {n: ctx.host_env[n] for n in ENV_COMPARED if n in ctx.host_env},
            # Probes of this BASE already running before this launch (left from an earlier
            # round): never a stop target of this round.
            "probes_before": left_probes(ctx)}


def left_probes(ctx):
    procs = probe_processes(ctx)
    if procs:
        say("%d probe(s) of this BASE already run before this launch (left from an earlier round): %s"
            % (len(procs), ", ".join("pid %d (%s)" % (p["pid"], p["label"]) for p in procs)))
        say("they are not stop targets of this round.")
    return procs


def take_version(ctx, store, key):
    """Once per host, in stage 1 (before its first round). A later round reuses it: the
    host may have updated itself since, so the launch records name the time it was taken."""
    h = store.data["hosts"][key]
    h["version"] = host_version(ctx, store, key)
    h["version_at"] = iso(now_utc())


def host_version(ctx, store, key):
    if key == "cursor-ide":
        v = ask_text("version", "The version of Cursor (menu Cursor > About Cursor; empty to skip)")
        return v or "(not given)"
    cmd = host_command(ctx, store, key) + ["--version"]
    try:
        p = subprocess.run(cmd, capture_output=True, text=True, env=ctx.host_env,
                           stdin=subprocess.DEVNULL, timeout=120, errors="replace")
    except (OSError, subprocess.TimeoutExpired) as e:
        return "(not obtained: %s)" % type(e).__name__
    # Only a successful run's first stdout line that looks like a version is kept;
    # stderr (a wrapper's diagnostics, maybe with a URL) is never copied.
    lines = p.stdout.strip().splitlines()
    first = lines[0].strip() if lines else ""
    if p.returncode != 0 or not VERSION_LINE.match(first):
        return "(not obtained; exit code %d)" % p.returncode
    return first


def check_round_vars_unset(ctx):
    found = [n for n in ROUND_VAR_NAMES if n in ctx.host_env]
    if found:
        raise Abort("%s is set in this terminal. The rounds set these variables themselves "
                    "(round A needs neither). Unset it in this terminal (unset %s) and run again."
                    % (", ".join(found), " ".join(found)))


def cli_round(ctx, store, rid, key, stage, steps, log_name, questions=True, precheck=None,
              on_launch=None):
    """steps: list of (args, round_vars, instructions). The round is recorded as
    launched before the first host starts; precheck (if any) runs right before that,
    on_launch(step record) right before each host starts."""
    rec = store.round(rid) or store.new_round(rid, key, stage)
    for i, (args, round_vars, lines) in enumerate(steps):
        head("%s: %s" % (rid, display_command(key, args, round_vars, store)))
        for line in lines:
            say(line)
        wait_enter("start-%s" % rid, "Press Enter to start the host (in %s)" % ctx.check)
        if i == 0:
            if precheck:
                precheck()
            rec["status"] = "launched"
            rec["launched_at"] = iso(now_utc())
        rec["steps"].append(launch_record(ctx, store, key, args, round_vars))
        store.save()
        if on_launch:
            on_launch(rec["steps"][-1])
        rc = launch(ctx, store, key, args, round_vars)
        store.reload()
        rec = store.round(rid)
        rec["steps"][-1]["exit_code"] = rc
        rec["steps"][-1]["ended"] = iso(now_utc())
        store.save()
        say("the host exited with code %d" % rc)
    rec["ended_at"] = iso(now_utc())
    store.save()
    collect(ctx, store, rid, log_name)
    if questions:
        rec = store.round(rid)
        rec["answers"].update(ask_observations(key))
    return store.round(rid)


def gui_round(ctx, store, rid, stage, lines, inline=None):
    """Cursor (IDE): the user opens the folder; inline runs while it is open."""
    rec = store.round(rid) or store.new_round(rid, "cursor-ide", stage)
    head("%s: open %s in Cursor (IDE)" % (rid, ctx.check))
    for line in lines:
        say(line)
    wait_enter("gui-start-%s" % rid, "Press Enter, then open the folder in Cursor")
    rec["status"] = "launched"
    rec["launched_at"] = iso(now_utc())
    rec["steps"].append(launch_record(ctx, store, "cursor-ide", [], {},
                                      command="Cursor: File > Open Folder > %s" % ctx.check))
    store.save()
    if inline:
        inline()
        store.reload()
        rec = store.round(rid)
    wait_enter("gui-done-%s" % rid, "Quit Cursor (the whole app), then press Enter")
    rec["ended_at"] = iso(now_utc())
    store.save()
    collect(ctx, store, rid, HOSTS["cursor-ide"]["log"])
    rec = store.round(rid)
    rec["answers"].update(ask_observations("cursor-ide"))
    return rec


def ask_observations(key):
    a = {}
    a["trust"] = ask_choice("trust", "Did the host ask whether to trust the folder?", [
        ("allowed", "yes, and I allowed it"), ("refused", "yes, and I did not allow it"),
        ("no", "no"), ("unsure", "not sure")])
    a["approval"] = ask_choice("approval", "Did it ask to approve (or enable) the probe servers?", [
        ("approved", "yes, and I approved"), ("refused", "yes, and I did not approve"),
        ("enabled-by-me", "no, but I enabled them in the settings"),
        ("no", "no"), ("unsure", "not sure")])
    if key in ("cursor-ide", "cursor-agent"):
        a["mcp_status"] = ask_choice("mcp-status", "Did probe_ping show for probe and probe-notype?", [
            ("both", "yes, for both"), ("probe", "only for probe"), ("notype", "only for probe-notype"),
            ("error", "an error was shown"), ("not-listed", "the servers were not listed"),
            ("not-looked", "I did not look / could not find it")])
    else:
        a["mcp_status"] = ask_choice("mcp-status", "What did the host's MCP status (/mcp) show for probe?", [
            ("connected", "connected"), ("failed", "failed or an error"),
            ("pending", "pending / waiting for approval"), ("not-listed", "probe was not listed"),
            ("not-looked", "I did not look / could not find it")])
    if key == "claude":
        a["protocol"] = ask_text("protocol", "The Protocol line in the details of probe in /mcp (empty if none)")
    a["notes"] = ask_text("notes", "Anything else you saw (messages, prompts); empty to skip")
    return a


# ------------------------------------------------------------------ preparation

NOTICE = [
    "Before you start (section 1.1 of docs/host-protocol-probe.md):",
    "- Run this from the main checkout, not from a worktree that may be removed: the config",
    "  files hold this checkout's probe path, and stage 2 and cleanup use it.",
    "- The hosts also load YOUR user-side MCP servers, hooks, plugins and connectors in the",
    "  check folder. A server or hook that calls op can open a 1Password approval. Look at",
    "  your user-side MCP servers and hooks first.",
    "- The hosts write user-side state (trust, approvals, recent folders, history) with the",
    "  check folder's path. Cleanup (run.sh cleanup) cannot undo all of it.",
    "- Do not send prompts: open the host, look at the MCP status, close it. A prompt calls",
    "  the model (usage or cost). Close each host soon; an idle host may still use tokens.",
    "- Claude Code round A counts only the very first time Claude Code loads this probe.",
    "  This script never repeats A.",
    "- After round B, start Claude Code in the check folder only through this script.",
    "  Stage 2 starts with round D, within 7 days of B (safest: the same day, right away).",
    "- Each host starts with this terminal's environment, unchanged, plus only the",
    "  variables the procedure sets for that round.",
]


def check_paths(ctx):
    for name, path in (("the probe", ctx.probe), ("BASE", ctx.base)):
        if not SAFE_PATH.match(path):
            raise Abort("the path of %s may hold only letters, digits, '/', '-', '_' and '.' "
                        "(section 3.1): %s" % (name, path))


def ensure_probe(ctx):
    if os.access(ctx.probe, os.X_OK):
        return
    say("the probe is not built: %s" % ctx.probe)
    build = os.path.join(ROOT, "tools", "mcp-host-probe", "build-darwin.sh")
    if ctx.sim:
        raise Abort("build it first: %s" % build)
    say("it is built in the dev container (Docker) with: %s" % build)
    if not ask_yes("build", "Build it now?"):
        raise Abort("build it with %s, then run this again" % build)
    rc = subprocess.call([build], stdin=subprocess.DEVNULL, env=ctx.host_env, cwd=ROOT)
    if rc != 0 or not os.access(ctx.probe, os.X_OK):
        raise Abort("the build failed (exit code %d)" % rc)


def prepare(ctx):
    """Section 3: the folders, the git repository and the config files. Returns the store."""
    check_paths(ctx)
    ensure_probe(ctx)
    p = subprocess.run([ctx.probe, "help"], capture_output=True, text=True, stdin=subprocess.DEVNULL)
    if "Usage:" not in (p.stdout + p.stderr):
        raise Abort("%s help did not print its usage" % ctx.probe)
    if not base_location_ok(ctx.base, ctx.home):
        # cleanup could not remove it later
        raise Abort("BASE must not be /, HOME or above it, or in the repository: %s" % ctx.base)
    store = open_existing_base(ctx) if os.path.lexists(ctx.base) else None
    if store and store.data.get("prepared"):
        say("resuming with BASE=%s" % ctx.base)
        return store
    if store:
        say("the preparation of %s was not finished; finishing it now" % ctx.base)
    else:
        head("before you start")
        for line in NOTICE:
            say(line)
        if not ask_yes("continue", "Go on?"):
            raise Abort("nothing was done")
        loaded = ask_yes("claude-before", "Has Claude Code ever loaded this probe before (an earlier check)?")
        if not ctx.locks:
            # A new BASE: made here (mkdir fails if another terminal made it meanwhile),
            # then locked before anything is written in it.
            os.makedirs(os.path.dirname(ctx.base), exist_ok=True)
            try:
                os.mkdir(ctx.base, 0o700)
            except FileExistsError:
                raise Abort("%s was made meanwhile (another terminal?); run this again" % ctx.base)
            lock_base(ctx)
        data = {"marker": MARKER, "sim": ctx.sim, "created": iso(now_utc()), "base": ctx.base,
                "probe": ctx.probe, "hosts": {}, "rounds": {}, "configs": {}, "notes": [],
                "claude_loaded_before": loaded, "prepared": False}
        store = Store(ctx, data)
        store.save()
    # Each step below can be done again: no host has started before "prepared".
    os.makedirs(os.path.join(ctx.check, "sub", "dir"), exist_ok=True)
    os.makedirs(ctx.logdir, exist_ok=True)
    rc = subprocess.call(["git", "init", "-q", ctx.check], env=ctx.host_env, stdin=subprocess.DEVNULL)
    if rc != 0:
        raise Abort("git init failed")
    for which in ("claude", "codex", "cursor"):
        write_config(ctx, store, which, False)
    choose_hosts(ctx, store)
    store.data["prepared"] = True
    store.save()
    return store


def open_existing_base(ctx):
    """Lock an existing BASE of this script, then load its state (None when it holds only
    the lock file: a start that stopped before its state was written)."""
    if os.path.islink(ctx.base) or not os.path.isdir(ctx.base):
        raise Abort("%s exists and is not a folder of this script; pick another --base" % ctx.base)
    entries = set(os.listdir(ctx.base))
    if STATE_NAME not in entries and entries != {LOCK_NAME}:
        raise Abort("%s exists and was not made by this script; pick another --base" % ctx.base)
    lock_base(ctx)
    return Store.load(ctx)


def lock_and_load(ctx):
    """For stage 2 and cleanup: lock BASE, then read its state (None when there is none)."""
    if not os.path.lexists(ctx.state_path):
        return None
    lock_base(ctx)
    return Store.load(ctx)


def choose_hosts(ctx, store):
    head("hosts on this Mac (looked up by name only; nothing is run)")
    for key in HOST_ORDER:
        info = HOSTS[key]
        entry = {"use": False, "path": None}
        if ctx.sim:
            entry["path"] = ctx.sim_host if key != "cursor-ide" else None
            say("%s: the mock host %s" % (info["title"], ctx.sim_host))
            found = True
        elif key == "cursor-ide":
            cli = resolve_host_name(ctx, "cursor")
            app = os.path.isdir("/Applications/Cursor.app")
            say("Cursor (IDE): cursor command %s; /Applications/Cursor.app %s"
                % (cli or "not found", "found" if app else "not found"))
            found = True  # the user opens it; ask in any case
        else:
            hits = [(n, resolve_host_name(ctx, n)) for n in info["names"]]
            hits = [(n, p) for n, p in hits if p]
            for n, p in hits:
                say("%s: %s -> %s" % (info["title"], n, p))
            found = bool(hits)
            if not hits:
                say("%s: not found; skipped" % info["title"])
            elif len(hits) == 1:
                entry["path"] = hits[0][1]
            else:
                pick = ask_choice("which-" + key, "Which one is %s?" % info["title"],
                                  [(p, "%s (%s)" % (n, p)) for n, p in hits] + [("", "neither")])
                entry["path"] = pick or None
                found = bool(pick)
        if found:
            entry["use"] = ask_yes("use-" + key, "Check %s?" % info["title"])
        store.data["hosts"][key] = entry
    store.save()


# ---------------------------------------------------------------------- stage 1

A_LINES = [
    "On the host's screen (section 4.1, steps 3-5):",
    "1. If asked to trust the folder, allow it. If asked whether to use the servers of",
    "   .mcp.json, approve probe.",
    "2. Type /mcp and look at probe (connected or failed). Select probe; if the details have a",
    "   Protocol line, note its value.",
    "3. Type /exit. Do not send a prompt.",
]
B_LINES = [
    "Same as round A (section 4.1): allow trust, approve probe, probe-32022 and probe-32603,",
    "look at /mcp (and the Protocol line of each), then /exit. Do not send a prompt.",
]


def used(store, key):
    h = store.data["hosts"].get(key)
    return bool(h and h.get("use"))


def resolved(rec):
    return rec is not None and rec["status"] in ("done", "not-run", "skipped")


def finish_interrupted(ctx, store, rid, log_name, why):
    rec = store.round(rid)
    if "ended_at" not in rec:
        # The end was not saved (stopped while the host ran): the runs up to now are
        # listed, but they may include other launches.
        rec["end_unknown"] = True
        rec["ended_at"] = iso(now_utc())
        rec["notes"].append("its end was not saved: the runs listed reach until it was collected "
                            "(%s) and may include other launches" % rec["ended_at"][:19])
    rec["notes"].append(why)
    collect(ctx, store, rid, log_name)
    rec = store.round(rid)
    rec["status"] = "done"
    store.save()


def not_run(store, rid, key, stage, reason):
    rec = store.round(rid) or store.new_round(rid, key, stage)
    rec["status"] = "not-run"
    rec["notes"].append(reason)
    store.save()
    say("%s: not run: %s" % (rid, reason))


def interrupted_cli(ctx, store, rid, key, retry_ok):
    """A round that was launched but not finished. Claude Code rounds are never
    repeated; for the others, the user picks."""
    log_name = store.round(rid).get("log") or HOSTS[key]["log"]
    if not retry_ok:
        finish_interrupted(ctx, store, rid, log_name,
                           "interrupted after the launch; collected later, not repeated")
        return False
    c = ask_choice("interrupted-" + rid, "%s was interrupted. What now?" % rid, [
        ("collect", "keep what was recorded"), ("again", "run it again")])
    if c == "collect":
        finish_interrupted(ctx, store, rid, log_name, "interrupted after the launch; collected later")
        return False
    del store.data["rounds"][rid]
    store.save()
    return True


def stage1(ctx):
    check_round_vars_unset(ctx)
    store = prepare(ctx)
    if store.data.get("stage1_done"):
        say("stage 1 is complete (%s). Next: %s" % (store.data["stage1_done"], ctx.command_line("stage2")))
        write_report(ctx, store, 1)
        return
    for rid in STAGE1_ROUNDS:
        STAGE1_FUNCS[rid](ctx, store)
        write_report(ctx, store, 1)
    store.data["stage1_done"] = iso(now_utc())
    store.save()
    write_report(ctx, store, 1)
    head("stage 1 is complete")
    say("report: %s" % report_path(ctx, 1))
    print_d_deadline(store)
    say("next: %s" % ctx.command_line("stage2"))


def print_d_deadline(store):
    if store.round("claude-D") and store.round("claude-D").get("launched_at"):
        return
    bid, b = last_b(store)
    if not b:
        return
    t = parse_iso(b["launched_at"])
    say("Claude Code round D (stage 2) must start before %s (%s UTC): 7 days after %s."
        % (local(t + SEVEN_DAYS), iso(t + SEVEN_DAYS)[:16], b_name(bid)))
    say("Safest: do D the same day as B, right away, without using Claude Code elsewhere in between.")
    say("Until D, do not start Claude Code in the check folder (nor claude mcp list there).")


def r_claude_a(ctx, store):
    rid = "claude-A"
    if not used(store, "claude"):
        return
    rec = store.round(rid)
    if rec and rec["status"] == "launched":
        say("round A was started before; it is never repeated. Collecting its record.")
        interrupted_cli(ctx, store, rid, "claude", retry_ok=False)
        return
    if resolved(rec):
        if rec["status"] == "done":
            say("round A is done; it is never repeated.")
        return
    if store.data.get("claude_loaded_before"):
        not_run(store, rid, "claude", 1, "Claude Code had loaded this probe before; round A "
                "counts only the first time (section 1.1)")
        return
    take_version(ctx, store, "claude")
    store.save()
    cli_round(ctx, store, rid, "claude", 1, [([], {}, A_LINES)], "claude-code.jsonl")
    store.round(rid)["status"] = "done"
    store.save()


def r_claude_b(ctx, store):
    rid = "claude-B"
    if not used(store, "claude"):
        return
    rec = store.round(rid)
    if rec and rec["status"] == "launched":
        interrupted_cli(ctx, store, rid, "claude", retry_ok=False)
        return
    if resolved(rec):
        return
    if "version" not in store.data["hosts"]["claude"]:
        take_version(ctx, store, "claude")
    write_config(ctx, store, "claude", True)
    cli_round(ctx, store, rid, "claude", 1,
              [([], {"MCP_SDK_GENERATION": "v2", "MCP_PROTOCOL_NEGOTIATION": "auto"}, B_LINES)],
              "claude-code.jsonl")
    store.round(rid)["status"] = "done"
    store.save()
    print_d_deadline(store)


CODEX_LINES = [
    "On the host's screen (section 4.2, steps 3-5):",
    "1. If asked to trust this folder, allow it (without trust, .codex/config.toml is not read).",
    "   If it starts without asking and probe does not start, stop and check Codex's docs.",
    "2. Type /mcp and look whether probe is there. Do not stop it.",
    "3. Exit Codex. Do not send a prompt.",
]


def variants_needed(runs, labels):
    hit = [b for b in runs if b["label"] in labels]
    return any(starts_discover(b) for b in hit), [b for b in hit if starts_other(b)]


def r_codex(ctx, store):
    rid = "codex"
    if not used(store, "codex"):
        return
    rec = store.round(rid)
    if rec and rec["status"] == "launched" and not interrupted_cli(ctx, store, rid, "codex", True):
        return
    if resolved(store.round(rid)):
        return
    take_version(ctx, store, "codex")
    store.save()
    rec = cli_round(ctx, store, rid, "codex", 1, [([], {}, CODEX_LINES)], "codex.jsonl")
    if not rec["runs"]:
        say("Codex did not start the probe. Section 4.2 step 6: Codex may start servers only when")
        say("a thread starts, which needs a first message. That calls the model (usage or cost).")
        if ask_yes("codex-prompt", "Start Codex again and send: call the tool named probe_ping?"):
            rec2 = cli_round(ctx, store, "codex-prompt", "codex", 1, [([], {}, [
                "Send this one prompt: call the tool named probe_ping",
                "Then look at /mcp and exit Codex."])], "codex.jsonl")
            rec2["status"] = "done"
        else:
            rec["notes"].append("no run; the optional prompt (section 4.2 step 6) was not sent")
    rec = store.round(rid)
    rec["status"] = "done"
    store.save()


def codex_runs(store):
    runs = list(store.round("codex")["runs"]) if store.round("codex") else []
    if store.round("codex-prompt"):
        runs += store.round("codex-prompt")["runs"]
    return runs


def r_codex_variants(ctx, store):
    rid = "codex-variants"
    if not used(store, "codex") or resolved(store.round(rid)):
        return
    rec = store.round(rid)
    if rec and rec["status"] == "launched" and not interrupted_cli(ctx, store, rid, "codex", True):
        return
    if resolved(store.round(rid)):
        return
    need, other = variants_needed(codex_runs(store), ["codex"])
    if not need:
        reason = "the first message of codex was not server/discover"
        if other:
            reason = ("the first message was another method (%s): the variants do not apply "
                      "(section 6.3, last row)" % first_message(other[0]))
        not_run(store, rid, "codex", 1, reason)
        return
    say("codex started with server/discover: the variant round follows (section 4.2).")
    write_config(ctx, store, "codex", True)
    cli_round(ctx, store, rid, "codex", 1, [([], {}, CODEX_LINES + [
        "probe-32022 and probe-32603 are new: approve them if asked."])], "codex.jsonl")
    store.round(rid)["status"] = "done"
    store.save()


CURSOR_LINES = [
    "In Cursor (section 4.3, steps 2-5):",
    "1. File > Open Folder, and open the folder above. If asked to trust it, allow it.",
    "2. Open the list of MCP servers in the settings. probe and probe-notype should be there;",
    "   if they are disabled, enable both (only these).",
    "3. Look whether the tool list (probe_ping) shows, or an error. Logs: Output panel",
    "   (Cmd+Shift+U), \"MCP Logs\". Do not stop the probe. Do not send a prompt.",
    "4. Quit Cursor.",
]


def gui_ok_to_retry(ctx, store, rid):
    rec = store.round(rid)
    if rec and rec["status"] == "launched":
        return interrupted_cli(ctx, store, rid, "cursor-ide", True)
    return True


def r_cursor_ide(ctx, store):
    rid = "cursor-ide"
    if not used(store, "cursor-ide"):
        return
    if not gui_ok_to_retry(ctx, store, rid) or resolved(store.round(rid)):
        return
    take_version(ctx, store, "cursor-ide")
    store.save()
    gui_round(ctx, store, rid, 1, CURSOR_LINES)
    rename_no_clobber(ctx, store, rid, "cursor.jsonl", "cursor-ide.jsonl")
    store.round(rid)["status"] = "done"
    store.save()


def r_cursor_ide_variants(ctx, store):
    rid = "cursor-ide-variants"
    if not used(store, "cursor-ide"):
        return
    if not gui_ok_to_retry(ctx, store, rid) or resolved(store.round(rid)):
        return
    base = store.round("cursor-ide")
    need, other = variants_needed(base["runs"] if base else [], ["cursor", "cursor notype"])
    if not need:
        reason = "no first message of cursor or cursor notype was server/discover"
        if other:
            reason = ("the first message was another method (%s): the variants do not apply "
                      "(section 6.3, last row)" % first_message(other[0]))
        not_run(store, rid, "cursor-ide", 1, reason)
        return
    say("Cursor started with server/discover: the variant round follows (section 4.3).")
    write_config(ctx, store, "cursor", True)
    gui_round(ctx, store, rid, 1, CURSOR_LINES + [
        "probe-32022 and probe-32603 are new: enable them too."])
    rename_no_clobber(ctx, store, rid, "cursor.jsonl", "cursor-ide-variants.jsonl")
    store.round(rid)["status"] = "done"
    store.save()


AGENT_LIST_LINES = [
    "Section 4.4 step 2: an interactive menu opens. It can also enable servers.",
    "Look only at probe and probe-notype (enable only these two if needed); do not touch",
    "any other server; then close the menu.",
]
AGENT_TOOLS_LINES = [
    "Section 4.4 step 3: if asked to approve a new server, allow it. probe_ping in the",
    "output means the server connected.",
]


def r_cursor_agent(ctx, store):
    rid = "cursor-agent"
    if not used(store, "cursor-agent"):
        return
    rec = store.round(rid)
    if rec and rec["status"] == "launched" and not interrupted_cli(ctx, store, rid, "cursor-agent", True):
        return
    if resolved(store.round(rid)):
        return
    take_version(ctx, store, "cursor-agent")
    store.save()
    rec = cli_round(ctx, store, rid, "cursor-agent", 1, [
        (["mcp", "list"], {}, AGENT_LIST_LINES),
        (["mcp", "list-tools", "probe"], {}, AGENT_TOOLS_LINES),
        (["mcp", "list-tools", "probe-notype"], {}, AGENT_TOOLS_LINES),
    ], "cursor.jsonl")
    if not rec["runs"]:
        say("mcp list and mcp list-tools did not start the probe (section 4.4 step 5):")
        say("the interactive agent follows, in the same folder, without a prompt.")
        rec2 = cli_round(ctx, store, "cursor-agent-interactive", "cursor-agent", 1, [([], {}, [
            "Look at the MCP status without sending a prompt, then exit."])], "cursor.jsonl")
        rec2["status"] = "done"
    runs = store.round(rid)["runs"] + (store.round("cursor-agent-interactive") or {}).get("runs", [])
    if any(starts_discover(b) for b in runs):
        store.round(rid)["notes"].append(
            "a run started with server/discover; the procedure has no variant round for "
            "cursor-agent (section 4.4), so none was run (items 5-7 stay open)")
        say("NOTE: cursor-agent started with server/discover. The procedure (section 4.4) has no")
        say("variant round for cursor-agent; none is run. The report says so.")
    store.round(rid)["status"] = "done"
    store.save()


STAGE1_FUNCS = {"claude-A": r_claude_a, "claude-B": r_claude_b, "codex": r_codex,
                "codex-variants": r_codex_variants, "cursor-ide": r_cursor_ide,
                "cursor-ide-variants": r_cursor_ide_variants, "cursor-agent": r_cursor_agent}


# ---------------------------------------------------------------------- stage 2

def stage2(ctx):
    check_paths(ctx)
    store = lock_and_load(ctx)
    if not store or not store.data.get("stage1_done"):
        raise Abort("finish stage 1 first: %s" % ctx.command_line("stage1"))
    check_round_vars_unset(ctx)
    if not os.access(ctx.probe, os.X_OK):
        raise Abort("the probe is missing: %s" % ctx.probe)
    if store.data.get("stage2_done"):
        say("stage 2 is complete (%s). Last: %s" % (store.data["stage2_done"], ctx.command_line("cleanup")))
        write_report(ctx, store, 2)
        return
    if read_session(ctx):
        say("a stop session of an earlier run was left; it is closed now.")
        close_session(ctx, store)
    s2_claude(ctx, store)
    write_report(ctx, store, 2)
    s2_codex(ctx, store)
    write_report(ctx, store, 2)
    s2_cursor(ctx, store)
    store.data["stage2_done"] = iso(now_utc())
    store.save()
    write_report(ctx, store, 2)
    head("stage 2 is complete")
    say("report: %s" % report_path(ctx, 2))
    say("when you have copied what you need: %s" % ctx.command_line("cleanup"))


def last_b(store):
    """The B that D counts from: the repeated B once it was launched (finished or not),
    else B. Stage 2, status and the reports all use this."""
    for rid in ("claude-B-redo", "claude-B"):
        rec = store.round(rid)
        if rec and rec.get("launched_at") and rec["status"] in ("launched", "done"):
            return rid, rec
    return None, None


def b_name(bid):
    return "round B (again)" if bid == "claude-B-redo" else "round B"


class DBlocked(Exception):
    """Right before D starts, the order of section 1.1 no longer holds."""


def d_blockers(ctx, bid, b):
    """Section 1.1: more than 7 days since B, or Claude Code runs of the probe after B
    that are not B's own (matched by run id), or a B whose end was not saved and whose
    runs the user did not confirm as all B's own. The deadline is looked at last."""
    reasons = []
    t_b = parse_iso(b["launched_at"])
    if b.get("end_unknown") and b.get("end_unknown_all_b") is not True:
        reasons.append("the end of %s was not saved, and not all the runs until it was collected "
                       "are known to be its own" % b_name(bid))
    known = set(x["run"] for x in b.get("runs", []))
    extra = [x for x in summary_blocks(ctx, ctx.log("claude-code.jsonl"))
             if parse_iso(x["time"]) and parse_iso(x["time"]) >= t_b and x["run"] not in known]
    if extra:
        reasons.append("the log has %d Claude Code run(s) of the probe after %s that are not its "
                       "own (%s)" % (len(extra), b_name(bid), ", ".join(x["run"] for x in extra)))
    if now_utc() > t_b + SEVEN_DAYS:
        reasons.append("more than 7 days have passed since %s" % b_name(bid))
    return reasons


def s2_claude(ctx, store):
    if not used(store, "claude"):
        return
    d = store.round("claude-D")
    if d and d["status"] == "launched":
        say("round D was started before; it is not repeated. Collecting its record.")
        finish_interrupted(ctx, store, "claude-D", "claude-code.jsonl",
                           "interrupted after the launch; collected later, not repeated")
        close_session(ctx, store, "claude-D")
    redo = store.round("claude-B-redo")
    if redo and redo["status"] == "launched":
        say("round B (again) was started before; it is not repeated. Collecting its record.")
        finish_interrupted(ctx, store, "claude-B-redo", "claude-code.jsonl",
                           "interrupted after the launch; collected later, not repeated")
    while not resolved(store.round("claude-D")):
        bid, b = last_b(store)
        if not b:
            not_run(store, "claude-D", "claude", 2, "round B was not done")
            not_run(store, "claude-D2", "claude", 2, "round B was not done")
            return
        if not b_observed(ctx, store, bid, b):
            return
        if not b_still_valid(ctx, store, bid, b):
            return
        new_bid, b = last_b(store)
        if new_bid != bid:
            # B was done again: D compares with that B, so look at it the same way.
            bid = new_bid
            if not b_observed(ctx, store, bid, b):
                return
        try:
            round_d(ctx, store, bid, b)
        except DBlocked as e:
            # Nothing was started: drop the unlaunched D and look at the order again.
            store.data["rounds"].pop("claude-D", None)
            store.data["notes"].append("right before D: " + str(e))
            store.save()
            if os.path.exists(ctx.session_path):
                os.remove(ctx.session_path)
            say("round D was not started: %s" % e)
    d2 = store.round("claude-D2")
    if d2 and d2["status"] == "launched":
        finish_interrupted(ctx, store, "claude-D2", "claude-code.jsonl",
                           "interrupted after the launch; collected later, not repeated")
    if not resolved(store.round("claude-D2")):
        round_d2(ctx, store)


def b_observed(ctx, store, bid, b):
    """B was started, but did it give a record to compare D with? If not, say so before D
    and let the user decide (the answer is kept)."""
    if b.get("runs"):
        return True
    answers = store.data.setdefault("d_without_b_runs", {})
    if bid in answers:
        return answers[bid]
    head("Claude Code: before round D")
    say("%s was started, but no run of the probe was recorded in it: round D will have no B" % b_name(bid))
    say("to compare its first messages with.")
    ok = ask_yes("d-without-b", "Go on with round D anyway?")
    answers[bid] = ok
    store.data["notes"].append("%s recorded no run; going on with D: %s" % (b_name(bid), "yes" if ok else "no"))
    store.save()
    if not ok:
        not_run(store, "claude-D", "claude", 2, "%s recorded no run, and D was declined" % b_name(bid))
        not_run(store, "claude-D2", "claude", 2, "round D was not run")
    return ok


def b_still_valid(ctx, store, bid, b):
    """Section 1.1: D within 7 days of B, and no launch that loads the probe in between.
    Otherwise the way back: B again, then D right after (not verified)."""
    t_b = parse_iso(b["launched_at"])
    head("Claude Code: before round D")
    say("%s started at %s (%s UTC)." % (b_name(bid), local(t_b), iso(t_b)[:16]))
    told = ask_yes("since-b", "Since %s, did you start Claude Code in the check folder, run "
                   "claude mcp list there, or anything else in the list of section 1.1?" % b_name(bid))
    if b.get("end_unknown") and "end_unknown_all_b" not in b:
        say("%s was stopped while Claude Code ran, so its end is not known. These runs were" % b_name(bid))
        say("recorded from its start until it was collected (%s UTC):" % b["ended_at"][:19])
        for x in b.get("runs", []):
            say("    %s  %s" % (x["run"], x["label"]))
        if not b.get("runs"):
            say("    (none)")
        b["end_unknown_all_b"] = ask_yes("b-end-unknown", "Were all of these from %s (no other launch of "
                                         "Claude Code in the check folder in that time)?" % b_name(bid))
        store.save()
    reasons = d_blockers(ctx, bid, b)
    if told:
        reasons.append("you started Claude Code with the probe after %s" % b_name(bid))
    if not reasons:
        return True
    store.data["notes"].append("before D: " + "; ".join(reasons))
    store.save()
    for r in reasons:
        say("- " + r)
    say("Section 1.1, the way back: with the variant config, do round B again and round D right")
    say("after it (then D2). This relies on a reading of the docs that is NOT verified: if the")
    say("first message of the new B differs from the earlier B, the way back did not work (the")
    say("report shows both).")
    if bid == "claude-B-redo":
        say("round B was already done again once; the script does not do it a third time.")
        not_run(store, "claude-D", "claude", 2, "order broken after the repeated B: " + "; ".join(reasons))
        not_run(store, "claude-D2", "claude", 2, "round D was not run")
        return False
    if not ask_yes("redo-b", "Do round B again now, then round D right after?"):
        not_run(store, "claude-D", "claude", 2, "order broken and the way back was declined: "
                + "; ".join(reasons))
        not_run(store, "claude-D2", "claude", 2, "round D was not run")
        return False
    write_config(ctx, store, "claude", True)
    cli_round(ctx, store, "claude-B-redo", "claude", 2,
              [([], {"MCP_SDK_GENERATION": "v2", "MCP_PROTOCOL_NEGOTIATION": "auto"}, B_LINES)],
              "claude-code.jsonl")
    rec = store.round("claude-B-redo")
    rec["status"] = "done"
    rec["notes"].append("the way back of section 1.1 (" + "; ".join(reasons) + ")")
    store.save()
    compare_first_messages("round B (earlier)", store.round("claude-B")["runs"],
                           "round B (again)", rec["runs"])
    return True


def stop_lines(ctx, host_title, close):
    return [
        "Then, with the host still open:",
        "  open a second terminal (a new tab) and run there:",
        "  " + ctx.command_line("stop") + "   [act:stop-helper]",
        "  It walks you through section 4.7 (stop a probe, wait, look at the host).",
        "When it says it is done, come back here and close %s (%s)." % (host_title, close),
    ]


def new_session(ctx, store, rid, key, mode, step):
    """Made when the host starts (not before: `stop` is refused until then). The probes
    running before that launch are left out of the stop steps; the stops sent in
    earlier sessions of the round count towards the limit of 5."""
    rec = store.round(rid) or {}
    prior = sum(len(x.get("stops", [])) for x in rec.get("stop_sessions", []))
    exclude = [{"pid": p["pid"], "label": p["label"]} for p in step.get("probes_before", [])]
    s = {"round": rid, "host": key, "log": "cursor.jsonl" if key == "cursor-ide" else HOSTS[key]["log"],
         "since": iso(now_utc()), "status": "waiting", "mode": mode, "stops": [], "notes": [],
         "prior_stops": prior, "exclude": exclude}
    if exclude:
        s["notes"].append("left from before the launch, not stop targets: %s" % ", ".join(
            "pid %d (%s)" % (p["pid"], p["label"]) for p in exclude))
    write_session(ctx, s)
    return s


def excluded(s, p):
    return any(x["pid"] == p["pid"] and x["label"] == p["label"] for x in s.get("exclude", []))


def close_session(ctx, store, rid=None):
    s = read_session(ctx)
    if not s:
        return None
    rid = rid or s.get("round")
    rec = store.round(rid)
    if rec is not None:
        rec.setdefault("stop_sessions", []).append(s)
        store.save()
    os.remove(ctx.session_path)
    return s


def round_d(ctx, store, bid, b):
    rid = "claude-D"
    lines = ["On the host's screen (section 4.1 D, section 4.7):",
             "1. Allow trust and approve the servers if asked. Type /mcp and look at the servers.",
             "   Do not send a prompt. Do NOT exit yet."] + stop_lines(ctx, "Claude Code", "/exit")
    rec = store.new_round(rid, "claude", 2)
    store.save()

    def precheck():
        # After the last Enter, right before D is recorded as launched (section 1.1).
        reasons = d_blockers(ctx, bid, b)
        if reasons:
            raise DBlocked("; ".join(reasons))

    cli_round(ctx, store, rid, "claude", 2, [([], {"MCP_SDK_GENERATION": "v2"}, lines)],
              "claude-code.jsonl", precheck=precheck,
              on_launch=lambda step: new_session(ctx, store, rid, "claude", "normal", step))
    s = close_session(ctx, store, rid)
    rec = store.round(rid)
    rec["status"] = "done"
    if not s or s.get("status") != "done":
        rec["notes"].append("the stop steps of section 4.7 were not completed in the D session "
                            "(status %s)" % (s or {}).get("status", "missing"))
    store.save()
    rec["b_round"] = bid
    store.save()
    compare_first_messages(b_name(bid), store.round(bid)["runs"], "round D", first_runs(rec["runs"]))


def round_d2(ctx, store):
    rid = "claude-D2"
    d = store.round("claude-D")
    sessions = d.get("stop_sessions", []) if d else []
    s = sessions[-1] if sessions else None
    if not s or s.get("status") != "done":
        not_run(store, rid, "claude", 2, "the stop steps were not completed in round D; the "
                "procedure does not define D2 for this case (section 4.7), so it is not run")
        return
    plan = s.get("plan") or {}
    if not plan.get("d2_run"):
        not_run(store, rid, "claude", 2, plan.get("d2_reason", "no plan for D2"))
        return
    lines = ["On the host's screen (section 4.7, D2): type /mcp and look at the servers, then /exit.",
             "Do not send a prompt. Do not stop anything."]
    cli_round(ctx, store, rid, "claude", 2, [([], {"MCP_SDK_GENERATION": "v2"}, lines)],
              "claude-code.jsonl")
    rec = store.round(rid)
    rec["status"] = "done"
    store.save()
    compare_first_messages("round D", first_runs(d["runs"]), "round D2", first_runs(rec["runs"]),
                           stopped=plan.get("stopped_labels", []), controls=plan.get("controls", []))


def first_runs(runs):
    seen, out = set(), []
    for b in runs:
        if b["label"] not in seen:
            seen.add(b["label"])
            out.append(b)
    return out


def compare_first_messages(name_a, runs_a, name_b, runs_b, stopped=(), controls=()):
    a = {b["label"]: first_message(b) for b in first_runs(runs_a)}
    b = {x["label"]: first_message(x) for x in first_runs(runs_b)}
    head("first message per label: %s and %s (facts only)" % (name_a, name_b))
    for label in sorted(set(a) | set(b)):
        role = " (stopped in D)" if label in stopped else (" (control)" if label in controls else "")
        say("%s%s" % (label, role))
        say("    %-20s %s" % (name_a + ":", a.get(label, "(no run)")))
        say("    %-20s %s" % (name_b + ":", b.get(label, "(no run)")))


def stage1_had_runs(store, rids):
    return any(store.round(r) and store.round(r)["runs"] for r in rids)


def s2_codex(ctx, store):
    rid = "codex-stop"
    if not used(store, "codex"):
        return
    rec = store.round(rid)
    if rec and rec["status"] == "launched":
        finish_interrupted(ctx, store, rid, "codex.jsonl", "interrupted after the launch")
        close_session(ctx, store, rid)
    if resolved(store.round(rid)):
        return
    if not stage1_had_runs(store, ["codex", "codex-prompt", "codex-variants"]):
        not_run(store, rid, "codex", 2, "Codex never started the probe in stage 1")
        return
    lines = CODEX_LINES[:3] + ["2. Type /mcp and look at probe. Do not send a prompt. Do NOT exit yet."] \
        + stop_lines(ctx, "Codex", "exit")
    store.new_round(rid, "codex", 2)
    store.save()
    cli_round(ctx, store, rid, "codex", 2, [([], {}, lines)], "codex.jsonl", questions=False,
              on_launch=lambda step: new_session(ctx, store, rid, "codex", "normal", step))
    s = close_session(ctx, store, rid)
    if s and s.get("status") == "reopen":
        say("section 4.7 step 7 (a): Codex is started again, and its probe is stopped with SIGKILL.")
        rec = store.round(rid)
        head("codex-stop (again): %s" % display_command("codex", [], {}, store))
        for line in lines:
            say(line)
        wait_enter("start-codex-stop-reopen", "Press Enter to start the host again")
        rec["steps"].append(launch_record(ctx, store, "codex", [], {}))
        rec["steps"][-1]["note"] = "opened again for SIGKILL (section 4.7 step 7 (a))"
        store.save()
        new_session(ctx, store, rid, "codex", "sigkill-first", rec["steps"][-1])
        rc = launch(ctx, store, "codex", [], {})
        store.reload()
        rec = store.round(rid)
        rec["steps"][-1]["exit_code"] = rc
        rec["steps"][-1]["ended"] = iso(now_utc())
        store.save()
        say("the host exited with code %d" % rc)
        close_session(ctx, store, rid)
        rec = store.round(rid)
        rec["ended_at"] = iso(now_utc())
        store.save()
        collect(ctx, store, rid, "codex.jsonl")
    rec = store.round(rid)
    rec["answers"].update(ask_observations("codex"))
    rec["status"] = "done"
    store.save()


def s2_cursor(ctx, store):
    rid = "cursor-ide-stop"
    if not used(store, "cursor-ide"):
        return
    rec = store.round(rid)
    if rec and rec["status"] == "launched":
        finish_interrupted(ctx, store, rid, "cursor.jsonl", "interrupted after the launch")
        close_session(ctx, store, rid)
    if resolved(store.round(rid)):
        return
    if not stage1_had_runs(store, ["cursor-ide", "cursor-ide-variants"]):
        not_run(store, rid, "cursor-ide", 2, "Cursor (IDE) never started the probe in stage 1")
        return
    store.new_round(rid, "cursor-ide", 2)
    store.save()
    if not store.data.get("cursor_agent_log_split"):
        head("section 4.7: keep the cursor-agent records apart before Cursor opens again")
        owner = "cursor-agent" if store.round("cursor-agent") else rid
        rename_no_clobber(ctx, store, owner, "cursor.jsonl", "cursor-agent.jsonl")
        store.data["cursor_agent_log_split"] = True
        store.save()

    def inline():
        wait_enter("gui-ready", "When probe and probe-notype show as connected in Cursor, press Enter")
        new_session(ctx, store, rid, "cursor-ide", "normal", store.round(rid)["steps"][-1])
        stop_steps(ctx, inline=True)
        s = close_session(ctx, store, rid)
        if s and s.get("status") == "reopen":
            say("section 4.7 step 7 (a): Cursor is opened again, and its probe is stopped with SIGKILL.")
            wait_enter("gui-quit", "Quit Cursor (the whole app), then press Enter")
            rec = store.round(rid)
            rec["steps"][-1]["ended"] = iso(now_utc())
            rec["steps"].append(launch_record(ctx, store, "cursor-ide", [], {},
                                              command="Cursor: File > Open Folder > %s (again)" % ctx.check))
            rec["steps"][-1]["note"] = "opened again for SIGKILL (section 4.7 step 7 (a))"
            store.save()
            wait_enter("gui-reopen", "Open the folder again in Cursor; when probe and probe-notype "
                       "show as connected, press Enter")
            new_session(ctx, store, rid, "cursor-ide", "sigkill-first", rec["steps"][-1])
            stop_steps(ctx, inline=True)
            close_session(ctx, store, rid)

    gui_round(ctx, store, rid, 2, [
        "In Cursor (section 4.3 steps 2-4, then section 4.7):",
        "1. File > Open Folder, the folder above. Allow trust if asked. In the MCP server list,",
        "   make sure probe and probe-notype are enabled (only these). Do not send a prompt.",
        "2. Come back to this terminal: the stop steps of section 4.7 run here.",
    ], inline=inline)
    store.round(rid)["status"] = "done"
    store.save()


# ------------------------------------------------------------------- stop steps

def parse_probe_command(ctx, cmd):
    """The label and log of a probe of THIS BASE (its probe path, and --log in its log
    folder), from a command line; None for anything else (another BASE's probe too)."""
    if not cmd.startswith(ctx.probe + " serve "):
        return None
    m = re.search(r" --label (.*?)(?: --|$)", cmd)
    g = re.search(r" --log (\S+)", cmd)
    if not m or not g:
        return None
    log = g.group(1)
    if not os.path.isabs(log) or \
            os.path.realpath(os.path.dirname(log)) != os.path.realpath(ctx.logdir):
        return None
    return {"label": m.group(1), "log": os.path.basename(log)}


def probe_processes(ctx):
    """The running probes of this BASE (pid, label, log name)."""
    p = subprocess.run(["ps", "-axww", "-o", "pid=,command="], capture_output=True, text=True)
    out = []
    for line in p.stdout.splitlines():
        parts = line.strip().split(None, 1)
        if len(parts) != 2 or not parts[0].isdigit():
            continue
        info = parse_probe_command(ctx, parts[1])
        if info:
            info["pid"] = int(parts[0])
            out.append(info)
    return out


def probe_info(ctx, pid):
    p = subprocess.run(["ps", "-ww", "-o", "command=", "-p", str(pid)], capture_output=True, text=True)
    return parse_probe_command(ctx, p.stdout.strip())


def send_signal(ctx, pid, sig, label=None, log=None):
    """Send only to a probe of this BASE, and (when given) with this label and log,
    checked right before the signal."""
    info = probe_info(ctx, pid)
    if not info:
        return False
    if (label is not None and info["label"] != label) or (log is not None and info["log"] != log):
        return False
    try:
        os.kill(pid, signal.SIGKILL if sig == "KILL" else signal.SIGTERM)
    except ProcessLookupError:
        return False
    return True


def label_to_server(label):
    parts = label.split(" ", 1)
    return "probe" if len(parts) == 1 else "probe-" + parts[1]


def plan_claude_d(ctx, s):
    """Section 4.7, the preface of D2: decide from D's first messages, not from labels."""
    since = parse_iso(s["since"])
    runs = first_runs(blocks_between(ctx, ctx.log(s["log"]), since, None))
    head("round D: the first message of each server (section 4.7, before D2)")
    for b in runs:
        say("%-20s %s" % (b["label"], first_message(b)))
    disc = [b["label"] for b in runs if starts_discover(b)]
    plan = {"stopped_labels": [], "controls": []}
    if not disc:
        plan.update(first="claude-code", kill_candidates=None, sigkill_allowed=True, d2_run=False,
                    d2_reason="no server started with server/discover in round D (section 4.7): "
                              "D2 is not run")
        say("no server started with server/discover: D2 will not be run (section 4.7).")
        return plan
    if "claude-code" in disc:
        first = "claude-code"
    else:
        first = ask_choice("d-first", "Which server to stop first (SIGTERM)?", [(x, x) for x in disc])
    rest = [x for x in disc if x != first]
    plan.update(first=first, d2_run=True)
    if not rest:
        plan.update(kill_candidates=[], sigkill_allowed=False,
                    d2_note="only one server started with server/discover: D2 cannot tell the cause")
        say("only %s started with server/discover: it is stopped; D2 cannot tell the cause." % first)
    elif len(rest) == 1:
        plan.update(kill_candidates=[], sigkill_allowed=False, controls=rest)
        say("two servers started with server/discover: %s is stopped, %s stays as the control;"
            % (first, rest[0]))
        say("SIGKILL is not tried (section 4.7, step 7 (a) is left out).")
    else:
        say("%s is stopped first. If it is not restarted, a second one is stopped with SIGKILL;" % first)
        say("the other stays as the control. claude-code 32022 returns data saying only 2025-11-25")
        say("is supported, so it may be the one most likely to be skipped already (section 4.7).")
        kill = ask_choice("d-kill", "Which one may be stopped with SIGKILL (the other is the control)?",
                          [(x, x) for x in rest])
        plan.update(kill_candidates=[kill], sigkill_allowed=True, controls=[x for x in rest if x != kill])
    return plan


def stop_steps(ctx, inline=False):
    """Section 4.7, the manual stop: steps 1-7, and (b). Records into the session file."""
    s = read_session(ctx)
    if not s or s.get("status") not in ("waiting", "running"):
        say("there is no stop step to do now (no host round is waiting for it).")
        return
    s["status"] = "running"
    write_session(ctx, s)
    host = s["host"]
    head("section 4.7, the manual stop: %s (log %s)" % (HOSTS[host]["title"], s["log"]))
    say("Do not close the host. Look at it only when asked.")
    if "plan" not in s:
        if host == "claude":
            s["plan"] = plan_claude_d(ctx, s)
        else:
            s["plan"] = {"first": HOSTS[host]["label"], "kill_candidates": None,
                         "sigkill_allowed": True, "controls": [], "stopped_labels": []}
        write_session(ctx, s)
    plan = s["plan"]
    resume_stops(ctx, s)
    while not s.get("stops_finished"):
        if s["stops"] and "restarted" not in s["stops"][-1]:
            rec = s["stops"][-1]  # sent before an interruption: observe it, do not send again
        else:
            step = next_stop(ctx, s, plan)
            if step is None:
                s["stops_finished"] = True
                write_session(ctx, s)
                break
            if step == "reopen":
                s["status"] = "reopen"
                add_note(s, "step 7 (a): no other probe; the host is opened again for SIGKILL")
                write_session(ctx, s)
                if inline:
                    return
                act("No other probe of this host runs. Close the host now (in the first terminal);")
                act("it is started again there, and this helper is run again for SIGKILL.")
                return
            label, sig = step
            rec = stop_one(ctx, s, label, sig)
            if rec is None:
                s["stops_finished"] = True
                write_session(ctx, s)
                break
        if rec["label"] not in plan["stopped_labels"]:
            plan["stopped_labels"].append(rec["label"])
            write_session(ctx, s)
        watch(ctx, s, rec)
    if "restore" not in s:
        user_restore(ctx, s)
        write_session(ctx, s)
    s["status"] = "done"
    s["ended"] = iso(now_utc())
    write_session(ctx, s)
    if inline:
        say("the stop steps are done.")
    else:
        act("Done. Go back to the first terminal and close the host (%s)."
            % ("/exit" if host == "claude" else "exit"))


def add_note(s, text):
    if text not in s["notes"]:
        s["notes"].append(text)


def next_stop(ctx, s, plan):
    """The next stop, worked out from the stops already sent (so that a resumed helper
    goes on from there): (label, signal), "reopen", or None when the stops are over."""
    stops = s["stops"]
    first_sig = "KILL" if s["mode"] == "sigkill-first" else "TERM"
    total = s.get("prior_stops", 0) + len(stops)  # the whole round, across reopened hosts
    if stops and stops[-1]["restarted"] and total >= MAX_STOPS:
        add_note(s, "restarted after each of %d stops of this round: 5 or more" % total)
        say("stopped %d times in this round and it still restarts: 5 or more (section 4.7 step 7)." % total)
        return None
    if total >= MAX_STOPS:
        add_note(s, "the limit of %d stops for this round was reached" % MAX_STOPS)
        say("%d stops were sent in this round: the limit; no more are sent." % total)
        return None
    if not stops:
        return plan["first"], first_sig
    last = stops[-1]
    if last["restarted"]:
        say("the host started it again. Step 7: stop the new probe with SIGKILL.")
        return last["label"], "KILL"
    if first_sig == "KILL" or any(r["signal"] == "KILL" for r in stops):
        return None
    if not plan["sigkill_allowed"]:
        add_note(s, "step 7 (a) left out (section 4.7: exactly two servers started with "
                    "server/discover)" if s["host"] == "claude" else "step 7 (a) left out")
        return None
    other = pick_other(ctx, s, plan)
    if other:
        say("step 7 (a): stop %s with SIGKILL." % other)
        return other, "KILL"
    if s["host"] == "claude":
        add_note(s, "step 7 (a): no other probe to stop with SIGKILL; Claude Code is not opened "
                    "again (the order of section 1.1)")
        say("no other probe to stop with SIGKILL; Claude Code is not opened again.")
        return None
    return "reopen"


def resume_stops(ctx, s):
    """A helper that was interrupted: show the stops sent before, and settle a send whose
    result was not saved (the probe still running means the signal was not sent)."""
    if not s["stops"]:
        return
    head("resuming: the stops of this round so far (%d of at most %d)"
         % (s.get("prior_stops", 0) + len(s["stops"]), MAX_STOPS))
    for r in s["stops"]:
        say("  SIG%s to %d (%s) at %s%s" % (r["signal"], r["pid"], r["label"], r["at"],
                                           "" if "restarted" in r else "  (not fully observed)"))
    last = s["stops"][-1]
    if last.get("state") != "sending":
        return
    # Whether the signal went out is not known: it counts as one stop, it is not sent
    # again, and the stop steps of this session end here.
    last["state"] = "unknown"
    last["note"] = "the helper stopped while sending: whether the signal was sent is not known"
    add_note(s, "SIG%s to %d (%s): not known whether it was sent; not sent again, and the stop "
                "steps ended there" % (last["signal"], last["pid"], last["label"]))
    s["stops_finished"] = True
    say("whether SIG%s reached %d is not known: it is not sent again, and the stop steps end here."
        % (last["signal"], last["pid"]))
    write_session(ctx, s)


def round_processes(ctx, s):
    """The probes of this BASE that started after this host's launch (the candidates)."""
    return [p for p in probe_processes(ctx) if not excluded(s, p)]


def show_processes(ctx, s):
    allp = probe_processes(ctx)
    procs = [p for p in allp if not excluded(s, p)]
    if not procs:
        say("no probe of this round is running (pgrep would print nothing).")
    for p in procs:
        mine = " (this host)" if p["log"] == s["log"] else ""
        say("  pid %-7d label %-22s log %s%s" % (p["pid"], p["label"], p["log"], mine))
    for p in allp:
        if excluded(s, p):
            say("  left from before the launch, not a target: pid %d (%s)" % (p["pid"], p["label"]))
    return procs


def stop_one(ctx, s, label, sig):
    """Steps 1-3: list the probes, the user types the pid, send only to a probe."""
    while True:
        head("stop %s with SIG%s (steps 1-3)" % (label, sig))
        procs = show_processes(ctx, s)
        if not procs:
            c = ask_choice("no-probe", "Nothing to stop. What now?", [
                ("again", "list again"), ("skip", "skip this stop (record that none was running)")])
            if c == "skip":
                s["notes"].append("no probe was running when %s was to be stopped" % label)
                return None
            continue
        text = ask_text("pid", "Type the pid of the probe with label %r (empty: list again)" % label)
        if not text:
            continue
        if not text.isdigit() or int(text) not in [p["pid"] for p in procs]:
            say("not sent: %s is not in the list" % text)
            continue
        pid = int(text)
        p = [x for x in procs if x["pid"] == pid][0]
        if p["label"] != label or p["log"] != s["log"]:
            say("not sent: pid %d has label %r and log %s; this step stops only label %r of %s"
                % (pid, p["label"], p["log"], label, s["log"]))
            continue
        # Saved before the signal, so that an interrupted helper does not send it twice.
        t = now_utc()
        rec = {"label": label, "pid": pid, "signal": sig, "at": iso(t), "state": "sending"}
        s["stops"].append(rec)
        write_session(ctx, s)
        if not send_signal(ctx, pid, sig, label=label, log=s["log"]):
            s["stops"].pop()
            write_session(ctx, s)
            say("not sent: %d is no longer a running probe with label %r of this BASE" % (pid, label))
            continue
        rec["state"] = "sent"
        write_session(ctx, s)
        say("sent SIG%s to %d at %s" % (sig, pid, iso(t)))
        return rec


def new_runs(ctx, s, label, t):
    return [b for b in summary_blocks(ctx, ctx.log(s["log"]))
            if b["label"] == label and parse_iso(b["time"]) and parse_iso(b["time"]) > t]


def check_now(ctx, s, rec):
    t = parse_iso(rec["at"])
    blocks = summary_blocks(ctx, ctx.log(s["log"]))
    for b in blocks:
        if b["pid"] == rec["pid"] and b["label"] == rec["label"]:
            rec["exit_line"] = b["fields"].get("exit", "")
    new = [b for b in blocks if b["label"] == rec["label"] and parse_iso(b["time"])
           and parse_iso(b["time"]) > t]
    say("the stopped run: exit: %s" % rec.get("exit_line", "(not found)"))
    if new:
        b = new[0]
        gap = (parse_iso(b["time"]) - t).total_seconds()
        rec["restart"] = {"run": b["run"], "seconds_after_stop": round(gap, 3),
                          "previous run": b["fields"].get("previous run", ""),
                          "messages": b["fields"].get("messages", "")}
        say("a new run with the same label: %s, %.1f s after the stop" % (b["run"], gap))
        say("    previous run: %s" % rec["restart"]["previous run"])
        say("    messages:     %s" % rec["restart"]["messages"])
    show_processes(ctx, s)
    return new


def pause(ctx):
    say("waiting %d s. Do not touch the host." % ctx.wait_s)
    time.sleep(ctx.wait_s)


WATCH_STAGES = [("wait-1", "the first wait"), ("wait-2", "the second wait"),
                 ("screen", "the look at the screen"), ("after-screen", "the wait after the screen"),
                 ("model", "the optional model call")]


def watch(ctx, s, rec):
    """Steps 4-6. Each stage is saved when done (rec["watch"]), with the stage where a new
    run was first seen (rec["found_in"]); a resumed helper goes on with the stages left."""
    w = rec.setdefault("watch", {})
    head("steps 4-6: did the host start it again?")

    def observe(stage):
        new = check_now(ctx, s, rec)
        w[stage] = "new run" if new else "no new run"
        if new and "found_in" not in rec:
            rec["found_in"] = stage
        write_session(ctx, s)

    for stage in ("wait-1", "wait-2"):
        if "found_in" in rec:
            break
        if stage not in w:
            pause(ctx)
            observe(stage)
    if "screen" not in w:
        rec["screen"] = ask_choice("screen", "Step 5: look at the host's screen, ONLY at the row of the "
                                   "stopped server (do not operate; do not open other servers). It shows:", [
                                       ("failed", "failed / error"), ("disconnected", "disconnected"),
                                       ("reconnecting", "reconnecting / restarting"),
                                       ("connected", "still connected"), ("gone", "the server is not shown"),
                                       ("other", "something else")])
        rec["screen_note"] = ask_text("screen-note", "Any message on the screen (empty if none)")
        w["screen"] = "answered"
        write_session(ctx, s)
    if "found_in" not in rec and "after-screen" not in w:
        pause(ctx)
        observe("after-screen")
    if "found_in" not in rec and "model" not in w:
        rec["model_call"] = ask_yes("model-call", "Step 6, optional, CALLS THE MODEL: send the host "
                                    "'call the tool named probe_ping', then check again?")
        if rec["model_call"]:
            wait_enter("model-call-sent", "Send it in the host, wait for the answer, then press Enter")
            pause(ctx)
            observe("model")
        else:
            w["model"] = "not done"
            write_session(ctx, s)
    rec["restarted"] = "found_in" in rec
    write_session(ctx, s)
    if not rec["restarted"]:
        say("not started again (within the waits of section 4.7).")
    return rec["restarted"]


def pick_other(ctx, s, plan):
    stopped = set(plan["stopped_labels"]) | set(plan.get("controls", []))
    running = [p["label"] for p in round_processes(ctx, s) if p["log"] == s["log"] and p["label"] not in stopped]
    if plan.get("kill_candidates") is not None:
        running = [x for x in running if x in plan["kill_candidates"]]
    running = sorted(set(running))
    if not running:
        return None
    if s["host"] == "cursor-ide" and "cursor notype" in running:
        return "cursor notype"
    if len(running) == 1:
        return running[0]
    return ask_choice("kill-which", "Which running probe to stop with SIGKILL?", [(x, x) for x in running])


def user_restore(ctx, s):
    """Step 7 (b): can the user bring the stopped server back from the host?"""
    gone = [r for r in s["stops"] if not r.get("restarted") and r.get("state") != "unknown"]
    if not gone:
        return
    labels = sorted(set(r["label"] for r in gone))
    servers = ", ".join(label_to_server(x) for x in labels)
    head("step 7 (b): can you bring it back from the host?")
    say("Only for %s: if the host offers an operation (reconnect, disable and enable), do only" % servers)
    say("that. Do NOT select or toggle any other server (your own servers may call op or start")
    say("containers).")
    c = ask_choice("restore", "What happened?", [
        ("done", "I found such an operation and did it"), ("none", "I found no such operation"),
        ("skip", "I did not try")])
    r = {"servers": servers, "result": c}
    if c == "done":
        r["how"] = ask_text("restore-how", "The name and place of the operation")
        pause(ctx)
        found = []
        for label in labels:
            # Counted from the last stop of that label: the operation came after it,
            # and before the user typed its name.
            last = max(parse_iso(x["at"]) for x in gone if x["label"] == label)
            found += ["%s (%s)" % (b["run"], label) for b in new_runs(ctx, s, label, last)]
        r["new_runs"] = found
        say("new runs after the last stop of %s: %s" % (", ".join(labels), ", ".join(found) or "none"))
    s["restore"] = r


def stop_command(ctx):
    check_paths(ctx)
    store = Store.load(ctx)
    if not store:
        raise Abort("no walkthrough in %s" % ctx.base)
    # The helper joins a running round only: stage 2 holds the BASE lock meanwhile.
    if not lock_is_held(ctx, LOCK_NAME):
        raise Abort("no stage is running for %s; start the helper only when stage 2 asks for it"
                    % ctx.base)
    take_lock(ctx, STOP_LOCK_NAME, "the stop helper already runs in another terminal")
    s = read_session(ctx)
    # The session is made when the host starts: before that (stage 2 waiting for Enter),
    # there is nothing to join.
    if not s or s.get("status") not in ("waiting", "running"):
        raise Abort("no host of stage 2 is waiting for the stop steps now (start the helper "
                    "after the host is open)")
    if s.get("host") == "cursor-ide":
        say("Cursor (IDE) runs the stop steps in the first terminal; nothing to do here.")
        return
    stop_steps(ctx, inline=False)


# ----------------------------------------------------------------------- report

def report_path(ctx, stage):
    return os.path.join(ctx.report_dir, "report-%d.txt" % stage)


def observed_homes(store):
    """The HOME values the hosts passed to the probe (maybe another account's)."""
    out = set()
    for rec in store.data["rounds"].values():
        for b in rec.get("runs", []):
            v = b["fields"].get("env HOME", "")
            if v.startswith("/") and v != "/":
                out.add(v.rstrip("/"))
    return out


def make_redactor(ctx, store=None):
    user = pwd.getpwuid(os.getuid()).pw_name
    names = {user, os.environ.get("USER", ""), os.environ.get("LOGNAME", ""),
             ctx.host_env.get("USER", ""), ctx.host_env.get("LOGNAME", "")}
    homes = {ctx.home, os.path.realpath(ctx.home)}
    if store is not None:
        for h in observed_homes(store):
            homes.add(h)
            names.add(os.path.basename(h))
    names = sorted([n for n in names if len(n) >= 2], key=len, reverse=True)
    homes = sorted([h for h in homes if h and h != "/"], key=len, reverse=True)

    def redact(text):
        text = re.sub(r"/var/folders/[^/\s]+/[^/\s]+/", "/var/folders/<...>/", text)
        for h in homes:
            text = text.replace(h, "<home>")
        text = re.sub(r"/Users/[^/\s:;,'\"]+", "/Users/<user>", text)
        text = re.sub(r"/home/[^/\s:;,'\"]+", "/home/<user>", text)
        for n in names:
            text = re.sub(r"(?<![A-Za-z0-9])%s(?![A-Za-z0-9])" % re.escape(n), "<user>", text)
        return text
    return redact


ENV_COMPARED = ("HOME", "TMPDIR", "XDG_STATE_HOME", "XDG_CONFIG_HOME", "XDG_RUNTIME_DIR", "CLAUDE_PROJECT_DIR")


def compare_env(ctx, b, name, terminal=None):
    v = b["fields"].get("env " + name)
    if v is None:
        return "(no line)"
    if v == "(not passed)":
        return "(not passed)"
    t = (ctx.host_env if terminal is None else terminal).get(name)
    rel = "same as the terminal" if t == v else ("the terminal has none" if t is None else "differs from the terminal")
    return "%s (%s)" % (v, rel)


def run_facts(ctx, b, indent="      "):
    f = b["fields"]
    out = []
    cwd = f.get("cwd", "")
    out.append("%s8  cwd: %s (%s)" % (indent, cwd, "the check folder" if os.path.realpath(cwd or "/x") ==
                                      os.path.realpath(ctx.check) else "not the check folder"))
    out.append("%s   repo root from cwd: %s" % (indent, f.get("repo root from cwd", "")))
    out.append("%s11 PATH: %s" % (indent, f.get("PATH", "")))
    for k in sorted(x for x in f if x.startswith("lookup ")):
        out.append("%s   %s: %s" % (indent, k, f[k]))
    out.append("%s13 env values: %s" % (indent, f.get("env values", "")))
    out.append("%s   env names: %s" % (indent, f.get("env names", "")))
    out.append("%s14 exit: %s; stdio: %s" % (indent, f.get("exit", ""), f.get("stdio", "")))
    saved = b.get("env_compare") or {}
    for name in ENV_COMPARED:
        out.append("%s21 env %s: %s" % (indent, name, saved.get(name, "(not compared)")))
    if b.get("record_env") is not None:
        out.append("%s   values from the start record: %s" % (indent, ", ".join(
            "%s=%s" % kv for kv in sorted(b.get("record_env", {}).items())) or "(none recorded)"))
    return out


def variant_row(runs, suffix):
    out = []
    for b in runs:
        parts = b["label"].split(" ", 1)
        s = parts[1] if len(parts) == 2 else ""
        if s == suffix:
            out.append("%s: %s" % (b["label"], b["fields"].get("server/discover", "(no server/discover)")))
    return "; ".join(out) or "(no run)"


def host_section(ctx, store, key, rids):
    info = HOSTS[key]
    h = store.data["hosts"].get(key, {})
    lines = ["", "[%s] (section %s)" % (info["title"], info["section"])]
    if not h.get("use"):
        lines.append("  not checked (not found, or skipped by the user)")
        return lines
    lines.append("  1  version: %s" % h.get("version", "(not taken)"))
    for rid in rids:
        rec = store.round(rid)
        if not rec:
            continue
        lines.append("  -- round %s: %s" % (rid, rec["status"]))
        for note in rec["notes"]:
            lines.append("     note: %s" % note)
        if rec["status"] == "not-run":
            continue
        runs = rec["runs"]
        clients = sorted(set(b["fields"].get("client", "") for b in runs))
        lines.append("  1  client: %s" % (", ".join(clients) or "(no run)"))
        if not runs:
            lines.append("  2  (no run of the probe was recorded)")
        for b in runs:
            lines.append("  2  %s: first message: %s" % (b["label"], first_message(b)))
            if "initialize" in b["fields"]:
                lines.append("  3  %s: initialize: %s" % (b["label"], b["fields"]["initialize"]))
        if any(starts_discover(b) for b in runs):
            lines.append("  4  -32601: %s" % variant_row(runs, ""))
            lines.append("  5  -32022: %s" % variant_row(runs, "32022"))
            lines.append("  6  -32603: %s" % variant_row(runs, "32603"))
        counts = {}
        for b in runs:
            counts[b["label"]] = counts.get(b["label"], 0) + 1
        lines.append("  7  runs per label: %s" % (", ".join("%s x%d" % kv for kv in sorted(counts.items())) or "0"))
        if key in ("cursor-ide", "cursor-agent"):
            lines.append("  16 probe-notype started: %s" % ("yes" if counts.get("cursor notype") else "no"))
        if runs:
            lines.append("     the first run (%s, %s):" % (runs[0]["run"], runs[0]["label"]))
            lines += run_facts(ctx, runs[0])
        lines.append("  15 seen: %s" % ", ".join("%s=%s" % kv for kv in sorted(rec["answers"].items())))
        for s in rec.get("stop_sessions", []):
            lines += stop_section(s)
    return lines


def stop_section(s):
    lines = ["  17/18 the manual stop (section 4.7), mode %s, status %s" % (s.get("mode"), s.get("status"))]
    plan = s.get("plan") or {}
    if plan:
        d2 = ""
        if "d2_run" in plan:
            d2 = "; D2 %s %s" % ("run" if plan["d2_run"] else "not run",
                                 plan.get("d2_reason", plan.get("d2_note", "")))
        lines.append("     plan: first %s; controls %s; SIGKILL allowed %s%s" % (
            plan.get("first"), plan.get("controls"), plan.get("sigkill_allowed"), d2))
    for r in s.get("stops", []):
        lines.append("     SIG%s to pid %s (%s) at %s; exit: %s" % (
            r["signal"], r["pid"], r["label"], r["at"], r.get("exit_line", "(not read)")))
        if r.get("note"):
            lines.append("       note: %s" % r["note"])
        w = r.get("watch", {})
        stages = ", ".join("%s: %s" % (name, w[name]) for name, _ in WATCH_STAGES if name in w) or "none"
        if r.get("restart"):
            x = r["restart"]
            lines.append("       started again: %s, %s s after the stop (first seen in: %s); previous run: %s;"
                         " messages: %s" % (x["run"], x["seconds_after_stop"], r.get("found_in", "?"),
                                            x["previous run"], x["messages"]))
        elif r.get("state") == "unknown":
            lines.append("       sent or not: unknown (the helper stopped while sending; not sent again)")
        elif "restarted" not in r:
            lines.append("       observation not finished (stages done: %s): whether it started again "
                         "is not known" % stages)
        else:
            lines.append("       not started again within the waits")
        lines.append("       stages: %s" % stages)
        lines.append("       screen: %s %s; model call: %s" % (r.get("screen", "(not looked)"),
                                                             r.get("screen_note", ""),
                                                             r.get("model_call", "(not asked)")))
    if s.get("restore"):
        lines.append("     7 (b): %s" % json.dumps(s["restore"], sort_keys=True))
    for n in s.get("notes", []):
        lines.append("     note: %s" % n)
    return lines


def write_report(ctx, store, stage):
    rids_by_host = {
        1: {"claude": ["claude-A", "claude-B"], "codex": ["codex", "codex-prompt", "codex-variants"],
            "cursor-ide": ["cursor-ide", "cursor-ide-variants"],
            "cursor-agent": ["cursor-agent", "cursor-agent-interactive"]},
        2: {"claude": ["claude-B-redo", "claude-D", "claude-D2"], "codex": ["codex-stop"],
            "cursor-ide": ["cursor-ide-stop"], "cursor-agent": []},
    }[stage]
    title = "the minimal round" if stage == 1 else "the follow-up round"
    out = ["mcp-host-probe walkthrough, stage %d (%s of docs/host-protocol-probe.md section 1.1)" % (stage, title),
           "facts only: the summary lines and what the user saw; no conclusion is drawn here",
           "mode: %s" % ("SIMULATION (mock hosts; not a real result)" if ctx.sim else "real hosts"),
           "written: %s" % iso(now_utc()),
           "BASE: %s" % ctx.base,
           "configs: %s" % json.dumps(store.data["configs"], sort_keys=True)]
    for rid in ("claude-B", "claude-B-redo"):
        b = store.round(rid)
        if b and b.get("launched_at"):
            out.append("Claude Code %s: launched %s, status %s, %d run(s) recorded"
                       % (b_name(rid), b["launched_at"][:19], b["status"], len(b.get("runs", []))))
    bid, b = last_b(store)
    if b:
        t = parse_iso(b["launched_at"])
        out.append("round D counts from %s: due before %s UTC (7 days); safest the same day, right away"
                   % (b_name(bid), iso(t + SEVEN_DAYS)[:16]))
    for n in store.data.get("notes", []):
        out.append("note: %s" % n)
    out += ["", "== section 6.1: the launches (date UTC, host version, servers in the config, runs) =="]
    for key in HOST_ORDER:
        for rid in rids_by_host[key]:
            rec = store.round(rid)
            if not rec:
                continue
            if not rec.get("steps"):
                out.append("  %-24s %s (no launch)" % (rid, rec["status"]))
            for st in rec.get("steps", []):
                out.append("  %-24s %s  %s" % (rid, st.get("started", "")[:19], st["command"]))
                out.append("  %-24s   version: %s; servers: %s; exit code: %s" % (
                    "", st.get("host_version", "(not recorded)"), ", ".join(st.get("servers", [])) or "-",
                    st.get("exit_code", "-")))
                out.append("  %-24s   runs: %s%s" % ("", ", ".join(st.get("runs", [])) or "(none)",
                                                    "; " + st["note"] if st.get("note") else ""))
                if st.get("probes_before"):
                    out.append("  %-24s   probes already running before this launch (not targets): %s" % (
                        "", ", ".join("pid %d (%s)" % (p["pid"], p["label"]) for p in st["probes_before"])))
    out += ["", "== section 6.2 items, per host (rows: 1 version/client, 2 first message, 3 version,",
            "   4-6 the server/discover lines, 7 runs, 8 cwd, 11 PATH, 13 env, 14 exit/stdio,",
            "   15 what the user saw, 16 notype, 17/18 the manual stop, 21 HOME/TMPDIR/XDG) =="]
    for key in HOST_ORDER:
        if rids_by_host[key] or stage == 1:
            out += host_section(ctx, store, key, rids_by_host[key])
    if stage == 2:
        d, d2 = store.round("claude-D"), store.round("claude-D2")
        if d and d2 and d2["status"] == "done":
            out += ["", "== round D and round D2, the first message per label (C4) =="]
            a = {x["label"]: first_message(x) for x in first_runs(d["runs"])}
            c = {x["label"]: first_message(x) for x in first_runs(d2["runs"])}
            plan = ((d.get("stop_sessions") or [{}])[-1].get("plan")) or {}
            for label in sorted(set(a) | set(c)):
                role = "stopped" if label in plan.get("stopped_labels", []) else (
                    "control" if label in plan.get("controls", []) else "-")
                out.append("  %-20s %-8s D: %s | D2: %s" % (label, role, a.get(label, "(no run)"),
                                                           c.get(label, "(no run)")))
    out += ["", "== the summary blocks of each round (mcp-host-probe summary, masked) =="]
    for key in HOST_ORDER:
        for rid in rids_by_host[key]:
            rec = store.round(rid)
            if not rec or not rec["runs"]:
                continue
            out.append("")
            out.append("--- %s (%s) ---" % (rid, rec.get("log", "")))
            for blk in rec["runs"]:
                out += blk["lines"] + [""]
    text = make_redactor(ctx, store)("\n".join(out) + "\n")
    os.makedirs(ctx.report_dir, exist_ok=True)
    path = report_path(ctx, stage)
    with open(path + ".tmp", "w") as f:
        f.write(text)
    os.replace(path + ".tmp", path)


# ------------------------------------------------------------ status, cleanup

def status(ctx):
    store = Store.load(ctx)
    if not store:
        say("no walkthrough in %s. Start with: %s" % (ctx.base, ctx.command_line("stage1")))
        return
    head("rounds in %s" % ctx.base)
    for rid in STAGE1_ROUNDS + ["codex-prompt", "cursor-agent-interactive", "claude-B-redo"] + STAGE2_ROUNDS:
        rec = store.round(rid)
        if rec:
            say("%-26s %-9s %s" % (rid, rec["status"], rec.get("launched_at", "")))
    say("stage 1: %s" % (store.data.get("stage1_done") or "not finished"))
    say("stage 2: %s" % (store.data.get("stage2_done") or "not finished"))
    print_d_deadline(store)


CLEANUP_LINES = {
    "claude": ["Claude Code: in your terminal, run yourself:  cd \"%(check)s\" && claude mcp reset-project-choices",
               "  (resets the approvals). The trust record in ~/.claude.json and the 7-day state stay;",
               "  edit ~/.claude.json yourself if you want to remove the trust record."],
    "codex": ["Codex: if ~/.codex/config.toml has a projects.\"%(check)s\" entry, remove it yourself."],
    "cursor-ide": ["Cursor (IDE): before BASE goes, disable every server starting with probe in the MCP list,",
                   "  and remove the check folder from the recent folders."],
    "cursor-agent": ["cursor-agent: no documented way to remove approvals; agent mcp disable <name> (probe,",
                     "  probe-notype, variants) only stops loading them. Not needed if BASE is removed."],
}


def cleanup(ctx):
    check_paths(ctx)
    if not os.path.lexists(ctx.base):
        say("%s does not exist; nothing to remove." % ctx.base)
        return
    store = lock_and_load(ctx)
    if not store:
        raise Abort("%s has no state of this script; it is not removed" % ctx.base)
    take_lock(ctx, STOP_LOCK_NAME, "the stop helper runs in another terminal; close it first")
    check_removable(ctx.base, ctx.home, ctx.state_path)
    head("section 7.1: what the hosts left (do it yourself; this script does not touch them)")
    for key in HOST_ORDER:
        if used(store, key):
            for line in CLEANUP_LINES[key]:
                say(line % {"check": ctx.check})
    wait_enter("cleanup-hosts", "Do these first (or skip them), then press Enter")
    head("section 7.2: close every host; no probe may be running")
    while True:
        procs = probe_processes(ctx)
        if not procs:
            say("no probe is running.")
            break
        for p in procs:
            say("  pid %-7d label %-22s log %s" % (p["pid"], p["label"], p["log"]))
        c = ask_choice("leftover", "Probes are running. What now?", [
            ("again", "I closed the hosts; list again"),
            ("term", "send SIGTERM to these probes (only probe serve processes)"),
            ("quit", "stop here")])
        if c == "quit":
            raise Abort("BASE was not removed")
        if c == "term":
            for p in procs:
                if re.search(r"linger(60|2)$", p["label"]):
                    say("pid %d is a --linger probe: not sent (section 7)" % p["pid"])
                    continue
                ok = send_signal(ctx, p["pid"], "TERM", label=p["label"], log=p["log"])
                say("SIGTERM to %d: %s" % (p["pid"], "sent" if ok else "not sent"))
            time.sleep(1)
    say("the reports stay in %s" % ctx.report_dir)
    if ask_text("delete-base", "Type DELETE to remove %s and everything in it" % ctx.base) != "DELETE":
        say("BASE was not removed.")
        return
    real = check_removable(ctx.base, ctx.home, ctx.state_path)
    os.chdir(ctx.home)
    shutil.rmtree(real)
    say("removed %s" % ctx.base)


# -------------------------------------------------------------------------- main

def main():
    ap = argparse.ArgumentParser(prog="run.sh", add_help=False)
    ap.add_argument("--base")
    ap.add_argument("--sim-host")
    ap.add_argument("--sim-wait", type=float)
    ap.add_argument("--report-dir")
    ap.add_argument("command", nargs="?", default="help")
    a = ap.parse_args()
    try:
        pairs = read_env_pairs()
    except EnvUnread:
        sys.stderr.write("%s could not read the environment of this terminal (no end mark from "
                         "run.sh); nothing was started\n" % TAG)
        return 1
    if pairs is None:
        sys.stderr.write("%s start this through run.sh\n" % TAG)
        return 2
    if not (sys.stdin.isatty() and sys.stdout.isatty()):
        sys.stderr.write("%s stdin and stdout must be a terminal; nothing was started\n" % TAG)
        return 1
    commands = {"stage1": stage1, "stage2": stage2, "stop": stop_command, "status": status,
                "cleanup": cleanup}
    if a.command not in commands:
        sys.stderr.write("%s unknown command %r (stage1, stage2, stop, status, cleanup)\n" % (TAG, a.command))
        return 64
    try:
        ctx = Ctx(a, pairs)
        if ctx.sim:
            say("SIMULATION: mock host %s, BASE %s" % (ctx.sim_host, ctx.base))
        commands[a.command](ctx)
    except Abort as e:
        say("stopped: %s" % e)
        return 1
    except KeyboardInterrupt:
        print()
        say("interrupted. Run the same command again to go on from here.")
        return 130
    return 0


if __name__ == "__main__":
    sys.exit(main())
