#!/usr/bin/env python3
"""The steps of the MCP host probe (docs/dev/host-protocol-probe/), stage 1 and 2.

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
import unicodedata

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
        raise Abort("入力がもうありません")


def normalize_answer(a):
    """An answer that is judged (y/n, a number, DELETE, a pid): NFKC, so that full-width
    input (an IME left on: "ｙ", "１", "ＤＥＬＥＴＥ") counts, then without the spaces around
    it (full-width ones too). Free text is never passed here: it is kept as typed."""
    return unicodedata.normalize("NFKC", a).strip()


def ask_choice(qid, question, choices):
    print(TAG + " ? " + question, flush=True)
    for i, (_, text) in enumerate(choices, 1):
        print("      %d) %s" % (i, text), flush=True)
    while True:
        a = normalize_answer(_read("%s [q:%s] choose 1-%d: " % (TAG, qid, len(choices))))
        if a.isdigit() and 1 <= int(a) <= len(choices):
            return choices[int(a) - 1][0]
        say("1 から %d の数字を入力してください" % len(choices))


def ask_yes(qid, question):
    while True:
        a = normalize_answer(_read("%s ? %s [q:%s] y/n: " % (TAG, question, qid))).lower()
        if a in ("y", "yes"):
            return True
        if a in ("n", "no"):
            return False
        say("y か n を入力してください")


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
                raise Abort("模擬は、%s と重ならない場所で行います（指定: %s）" % (q, p))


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
                raise Abort("--sim-host は %s にします" % SIM_HOST)
            if not a.base or not a.report_dir:
                raise Abort("模擬には --base と --report-dir が要ります")
            self.sim_host = SIM_HOST
            self.base = os.path.abspath(a.base)
            self.report_dir = os.path.abspath(a.report_dir)
            check_sim_paths([self.base, self.report_dir], home)
            self.wait_s = a.sim_wait if a.sim_wait is not None else 1.0
        else:
            if a.report_dir or a.sim_wait is not None:
                raise Abort("--report-dir と --sim-wait は、模擬でだけ使えます")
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
        raise Abort("%s の絶対パスがありません" % HOSTS[key]["title"])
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
            raise Abort("この BASE は%sのものです" % ("模擬" if data.get("sim") else "本番"))
        return Store(ctx, data)

    def reload(self):
        with open(self.ctx.state_path, encoding="utf-8") as f:
            self.data = json.load(f)

    def save(self):
        tmp = "%s.tmp.%d" % (self.ctx.state_path, os.getpid())
        with open(tmp, "w", encoding="utf-8") as f:
            json.dump(self.data, f, indent=1, sort_keys=True)
        os.replace(tmp, self.ctx.state_path)

    def round(self, rid):
        return self.data["rounds"].get(rid)

    def new_round(self, rid, key, stage):
        rec = {"id": rid, "host": key, "stage": stage, "status": "pending", "steps": [],
               "answers": {}, "runs": [], "notes": []}
        old = self.data["rounds"].get(rid)
        if old and old.get("attempts"):
            rec["attempts"] = old["attempts"]  # the earlier attempts of a round done again stay
        self.data["rounds"][rid] = rec
        return rec

    def archive_attempt(self, rid, why, save=True):
        """Keep the round as it is now as an earlier attempt, and start it afresh (pending).
        save=False: the caller saves (two rounds moved together, in one save)."""
        old = self.data["rounds"][rid]
        prev = {k: v for k, v in old.items() if k != "attempts"}
        prev["redone_at"] = iso(now_utc())
        prev["redone_why"] = why
        old.setdefault("attempts", []).append(prev)
        rec = self.new_round(rid, old["host"], old["stage"])
        if save:
            self.save()
        return rec


def read_state(base, state_path):
    """The state of BASE: a regular file (not a link) directly in BASE, written by this
    script for this very folder."""
    st = os.lstat(state_path)
    if not stat.S_ISREG(st.st_mode):
        raise Abort("%s は通常のファイルではありません（リンク？）。使いません" % state_path)
    with open(state_path, encoding="utf-8") as f:
        data = json.load(f)
    if data.get("marker") != MARKER:
        raise Abort("%s は、このスクリプトが書いたものではありません" % state_path)
    if not data.get("base") or os.path.realpath(data["base"]) != os.path.realpath(base):
        raise Abort("%s は別のフォルダ（%s）のものです。使いません" % (state_path, data.get("base")))
    return data


def check_removable(base, home, state_path):
    """Section 7, before removing BASE: refuse /, HOME and what holds it, the repository
    and what holds or is inside it, a link, and a folder whose state is not its own."""
    if os.path.islink(base) or not os.path.isdir(base):
        raise Abort("%s はリンクか、フォルダではありません。消しません" % base)
    if not base_location_ok(base, home):
        raise Abort("%s は消しません（ルート、HOME、またはリポジトリ）" % base)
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
    take_lock(ctx, LOCK_NAME, "別のターミナルで、%s の段 1、段 2、または片付けが実行中です。"
                              "ここでは何も起動していません" % ctx.base)


def read_session(ctx):
    if not os.path.exists(ctx.session_path):
        return None
    with open(ctx.session_path, encoding="utf-8") as f:
        return json.load(f)


def write_session(ctx, s):
    tmp = "%s.tmp.%d" % (ctx.session_path, os.getpid())
    with open(tmp, "w", encoding="utf-8") as f:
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
    with open(path, "w", encoding="utf-8") as f:
        f.write(CONFIG_MAKERS[which](ctx, variants))
    store.data["configs"][which] = "variants" if variants else "probe only"
    store.save()
    say("%s を書きました（%s）" % (path, "変種入り" if variants else "probe だけ"))


# ---------------------------------------------------------------------- records

def summary_blocks(ctx, log):
    if not os.path.exists(log):
        return []
    p = subprocess.run([ctx.probe, "summary", log], capture_output=True, text=True,
                       stdin=subprocess.DEVNULL)
    if p.returncode != 0:
        if "has no records" in p.stderr:
            return []
        raise Abort("mcp-host-probe summary が失敗しました: %s" % p.stderr.strip())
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
    with open(log, encoding="utf-8", errors="replace") as f:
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
    mv = rec.pop("renaming", None)
    if mv and mv["from"] == log_name and not os.path.lexists(ctx.log(log_name)) \
            and os.path.lexists(ctx.log(mv["to"])):
        # Interrupted right after its log was renamed (rename_no_clobber): read the new name.
        rec["notes"].append("renamed %s to %s (the save after it was interrupted)" % (mv["from"], mv["to"]))
        log_name = mv["to"]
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
    head("この回の記録（%s、run %d 件）" % (log_name, len(blocks)))
    if not blocks:
        say("この回では、probe の run が記録されませんでした。host が probe を起動しなかったか、")
        say("probe の起動に失敗しています（§4 の「ログが増えないとき」）。")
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
        shown = "%s がありません。名前は変えていません" % src
    elif os.path.exists(d):
        note = "%s already exists; %s was kept (the records are mixed)" % (dst, src)
        shown = "%s がすでにあります。%s はそのままです（記録は混ざっています）" % (dst, src)
    else:
        # Saved first: interrupted between the rename and the save below, a later collect
        # reads dst (collect), not the src that is gone.
        store.round(rid)["renaming"] = {"from": src, "to": dst}
        store.save()
        os.rename(s, d)
        note = "renamed %s to %s" % (src, dst)
        shown = "%s の名前を %s に変えました" % (src, dst)
    rec = store.round(rid)
    rec["notes"].append(note)
    if rec.get("log") == src and note.startswith("renamed"):
        rec["log"] = dst
    rec.pop("renaming", None)
    store.save()
    say(shown)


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
        with open(os.path.join(ctx.check, CONFIG_FILES[which]), encoding="utf-8") as f:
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
        say("この起動の前から、この BASE の probe が %d 個動いています（前の回の残り）: %s"
            % (len(procs), ", ".join("pid %d (%s)" % (p["pid"], p["label"]) for p in procs)))
        say("これらは、この回で止める相手にしません。")
    return procs


def take_version(ctx, store, key):
    """Once per host, in stage 1 (before its first round). A later round reuses it: the
    host may have updated itself since, so the launch records name the time it was taken."""
    h = store.data["hosts"][key]
    v = host_version(ctx, store, key, h.get("version"))
    if v is None:
        return  # Cursor (IDE) asked again and left empty: the earlier answer stays
    h["version"] = v
    h["version_at"] = iso(now_utc())


def host_version(ctx, store, key, earlier=None):
    if key == "cursor-ide":
        if earlier and earlier != "(not given)":
            # Asked again when a round is done again: Cursor may have updated itself since.
            v = ask_text("version", "Cursor の版（メニューの Cursor > About Cursor。空なら、前の答え（%s）のままにします）"
                         % earlier)
            return v or None
        v = ask_text("version", "Cursor の版（メニューの Cursor > About Cursor。空なら飛ばします）")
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
        raise Abort("このターミナルで %s が設定されています。これらの変数は、各回が自分で設定します"
                    "（A の回は、どちらも要りません）。このターミナルで外して（unset %s）、もう一度実行してください。"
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
        wait_enter("start-%s" % rid, "Enter を押すと、host を起動します（%s で）" % ctx.check)
        if on_launch:
            # A stop round: an earlier stop helper ends first, before the last check (D's
            # deadline), the launched record and the list of probes already running.
            wait_no_stop_helper(ctx)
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
        say("host が終了しました（終了コード %d）" % rc)
    rec["ended_at"] = iso(now_utc())
    store.save()
    collect(ctx, store, rid, log_name)
    if questions:
        rec = store.round(rid)
        rec["answers"].update(ask_observations(key))
    return store.round(rid)


def gui_round(ctx, store, rid, stage, lines, inline=None, observe=True):
    """Cursor (IDE): the user opens the folder; inline runs while it is open."""
    rec = store.round(rid) or store.new_round(rid, "cursor-ide", stage)
    head("%s: Cursor（IDE）で %s を開きます" % (rid, ctx.check))
    for line in lines:
        say(line)
    wait_enter("gui-start-%s" % rid, "Enter を押してから、Cursor でフォルダを開いてください")
    if inline:
        wait_no_stop_helper(ctx)  # the stop round: before the launched record and its list of probes
    rec["status"] = "launched"
    rec["launched_at"] = iso(now_utc())
    rec["steps"].append(launch_record(ctx, store, "cursor-ide", [], {},
                                      command="Cursor: File > Open Folder > %s" % ctx.check))
    store.save()
    if inline:
        inline()
        store.reload()
        rec = store.round(rid)
    wait_enter("gui-done-%s" % rid, "Cursor を（アプリごと）終了してから、Enter を押してください")
    rec["ended_at"] = iso(now_utc())
    store.save()
    collect(ctx, store, rid, HOSTS["cursor-ide"]["log"])
    rec = store.round(rid)
    if observe:
        rec["answers"].update(ask_observations("cursor-ide"))
        store.save()  # before the question whether to do it again (an interruption there keeps them)
    return rec


NO_LAUNCH_NOTE = "no launch of the probe in this round (0 runs); not done again then"


def gui_round_until(ctx, store, rid, stage, lines, inline=None, before_again=None, stop_round=False):
    """gui_round; when Cursor started no probe in it (or, in a stop round, no stop was sent),
    say so and ask whether to do it again (the attempt is kept in the round's "attempts").
    before_again runs before each new try. A stop round asks this before its questions."""
    while True:
        rec = gui_round(ctx, store, rid, stage, lines, inline, observe=not stop_round)
        if rec["runs"] and (not stop_round or stops_sent(rec)):
            break
        if rec["runs"]:
            tell_unstopped(rid, "Cursor", False)
            why, note = "no stop was sent; done again right away", NO_STOP_NOTE
        else:
            head("%s: Cursor（IDE）は、この回で probe を一度も起動しませんでした（起動 0 回）" % rid)
            say("Agents のウィンドウで開いた、または MCP server が無効のまま、のことがあります。")
            say("やり直すと、この回の記録（起動 0 回、答え、時刻）は「前の試み」として残ります。")
            why, note = "no run of the probe; done again right away", NO_LAUNCH_NOTE
        say("やり直さなければ、そのまま記録して進みます（後から %s でやり直せます）。"
            % ctx.command_line("stage1" if stage == 1 else "stage2"))
        if not ask_yes("gui-redo-" + rid, "%s の回を、いまやり直しますか？" % rid):
            rec["notes"].append(note)
            store.save()
            break
        rec["status"] = "done"
        store.archive_attempt(rid, why)
        if before_again:
            before_again()
    if stop_round:
        rec["answers"].update(ask_observations("cursor-ide"))
        store.save()
    return rec


def ask_observations(key):
    a = {}
    a["trust"] = ask_choice("trust", "host は、フォルダを trust するかを聞きましたか？", [
        ("allowed", "はい。許可しました"), ("refused", "はい。許可しませんでした"),
        ("no", "いいえ"), ("unsure", "分かりません")])
    a["approval"] = ask_choice("approval", "probe の server の承認（または有効にすること）を求められましたか？", [
        ("approved", "はい。承認しました"), ("refused", "はい。承認しませんでした"),
        ("enabled-by-me", "いいえ。ただし、設定で自分で有効にしました"),
        ("no", "いいえ"), ("unsure", "分かりません")])
    if key in ("cursor-ide", "cursor-agent"):
        a["mcp_status"] = ask_choice("mcp-status", "probe と probe-notype に probe_ping が出ましたか？", [
            ("both", "はい。両方に出ました"), ("probe", "probe にだけ出ました"),
            ("notype", "probe-notype にだけ出ました"),
            ("error", "エラーが出ました"), ("not-listed", "server が一覧にありませんでした"),
            ("not-looked", "見ていません / 見つけられませんでした")])
    else:
        a["mcp_status"] = ask_choice("mcp-status", "host の MCP の状態（/mcp）で、probe はどう出ましたか？", [
            ("connected", "接続済み"), ("failed", "失敗、またはエラー"),
            ("pending", "保留 / 承認待ち"), ("not-listed", "probe が一覧にありませんでした"),
            ("not-looked", "見ていません / 見つけられませんでした")])
    if key == "claude":
        a["protocol"] = ask_text("protocol", "/mcp の probe の詳細にある Protocol の行（なければ空）")
    a["notes"] = ask_text("notes", "ほかに見たこと（メッセージ、確認の画面など）。なければ空")
    return a


# ------------------------------------------------------------------ preparation

NOTICE = [
    "始める前に（docs/dev/host-protocol-probe/ の §1.1）:",
    "- main の checkout から実行してください。消すことのある worktree からは実行しません。",
    "  設定ファイルがこの checkout の probe のパスを持ち、段 2 と片付けもそれを使います。",
    "- host は、確認用のフォルダで、あなたの user 側の MCP server、hook、plugin、connector も",
    "  読み込みます。op を呼ぶ server や hook があると、1Password の承認ダイアログが開きえます。",
    "  先に、自分の user 側の MCP server と hook を見ておいてください。",
    "- host は、確認用のフォルダのパスと一緒に、user 側の状態（trust、承認、最近開いたフォルダ、",
    "  履歴）を書きます。片付け（run.sh cleanup）をしても、全部は元に戻せません。",
    "- プロンプトを送らないでください。host を開き、MCP の状態を見て、閉じるだけです。",
    "  プロンプトを送ると、モデルを呼びます（利用枠か課金）。host は早めに閉じてください。",
    "  待機中の host も token を使うことがあります。",
    "- Claude Code の A の回は、Claude Code がこの probe を初めて読み込む1回だけが意味を持ちます。",
    "  このスクリプトは、A をやり直しません。",
    "- B の回の後は、確認用のフォルダでの Claude Code の起動は、このスクリプトからだけにします。",
    "  段 2 は D の回から始め、B から 7 日以内に行います（安全なのは、同じ日に、間を空けずに）。",
    "- host は、このターミナルの環境をそのまま受け取ります。足すのは、手順がその回に設定する",
    "  変数だけです。",
]


def check_paths(ctx):
    for name, path in (("probe", ctx.probe), ("BASE", ctx.base)):
        if not SAFE_PATH.match(path):
            raise Abort("%s のパスに使えるのは、英字、数字、'/'、'-'、'_'、'.' だけです"
                        "（§3.1）: %s" % (name, path))


def ensure_probe(ctx):
    if os.access(ctx.probe, os.X_OK):
        return
    say("probe が作られていません: %s" % ctx.probe)
    build = os.path.join(ROOT, "tools", "mcp-host-probe", "build-darwin.sh")
    if ctx.sim:
        raise Abort("先に作ってください: %s" % build)
    say("probe は、dev コンテナ（Docker）の中で、次のコマンドで作ります: %s" % build)
    if not ask_yes("build", "いま作りますか？"):
        raise Abort("%s で作ってから、もう一度実行してください" % build)
    rc = subprocess.call([build], stdin=subprocess.DEVNULL, env=ctx.host_env, cwd=ROOT)
    if rc != 0 or not os.access(ctx.probe, os.X_OK):
        raise Abort("作るのに失敗しました（終了コード %d）" % rc)


def prepare(ctx):
    """Section 3: the folders, the git repository and the config files. Returns the store."""
    check_paths(ctx)
    ensure_probe(ctx)
    p = subprocess.run([ctx.probe, "help"], capture_output=True, text=True, stdin=subprocess.DEVNULL)
    if "Usage:" not in (p.stdout + p.stderr):
        raise Abort("%s help が使い方を出しませんでした" % ctx.probe)
    if not base_location_ok(ctx.base, ctx.home):
        # cleanup could not remove it later
        raise Abort("BASE には、/、HOME とその上、リポジトリの中は使えません: %s" % ctx.base)
    store = open_existing_base(ctx) if os.path.lexists(ctx.base) else None
    if store and store.data.get("prepared"):
        say("BASE=%s で続きから進めます" % ctx.base)
        return store
    if store:
        say("%s の準備が終わっていませんでした。いま終わらせます" % ctx.base)
    else:
        head("始める前に")
        for line in NOTICE:
            say(line)
        if not ask_yes("continue", "続けますか？"):
            raise Abort("何もしていません")
        loaded = ask_yes("claude-before", "Claude Code が、この probe を前に読み込んだことはありますか（前の確認で）？")
        if not ctx.locks:
            # A new BASE: made here (mkdir fails if another terminal made it meanwhile),
            # then locked before anything is written in it.
            os.makedirs(os.path.dirname(ctx.base), exist_ok=True)
            try:
                os.mkdir(ctx.base, 0o700)
            except FileExistsError:
                raise Abort("%s が、その間に作られました（別のターミナル？）。もう一度実行してください" % ctx.base)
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
        raise Abort("git init が失敗しました")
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
        raise Abort("%s はすでにあり、このスクリプトのフォルダではありません。別の --base を選んでください" % ctx.base)
    entries = set(os.listdir(ctx.base))
    if STATE_NAME not in entries and entries != {LOCK_NAME}:
        raise Abort("%s はすでにあり、このスクリプトが作ったものではありません。別の --base を選んでください" % ctx.base)
    lock_base(ctx)
    return Store.load(ctx)


def lock_and_load(ctx):
    """For stage 2 and cleanup: lock BASE, then read its state (None when there is none)."""
    if not os.path.lexists(ctx.state_path):
        return None
    lock_base(ctx)
    return Store.load(ctx)


def choose_hosts(ctx, store):
    head("この Mac の host（名前で探すだけで、何も実行しません）")
    for key in HOST_ORDER:
        info = HOSTS[key]
        entry = {"use": False, "path": None}
        if ctx.sim:
            entry["path"] = ctx.sim_host if key != "cursor-ide" else None
            say("%s: 模擬の host %s" % (info["title"], ctx.sim_host))
            found = True
        elif key == "cursor-ide":
            cli = resolve_host_name(ctx, "cursor")
            app = os.path.isdir("/Applications/Cursor.app")
            say("Cursor (IDE): cursor コマンド %s、/Applications/Cursor.app %s"
                % (cli or "なし", "あり" if app else "なし"))
            found = True  # the user opens it; ask in any case
        else:
            hits = [(n, resolve_host_name(ctx, n)) for n in info["names"]]
            hits = [(n, p) for n, p in hits if p]
            for n, p in hits:
                say("%s: %s -> %s" % (info["title"], n, p))
            found = bool(hits)
            if not hits:
                say("%s: 見つかりません。飛ばします" % info["title"])
            elif len(hits) == 1:
                entry["path"] = hits[0][1]
            else:
                pick = ask_choice("which-" + key, "%s はどちらですか？" % info["title"],
                                  [(p, "%s (%s)" % (n, p)) for n, p in hits] + [("", "どちらでもない")])
                entry["path"] = pick or None
                found = bool(pick)
        if found:
            entry["use"] = ask_yes("use-" + key, "%s を確かめますか？" % info["title"])
        store.data["hosts"][key] = entry
    store.save()


# ---------------------------------------------------------------------- stage 1

A_LINES = [
    "host の画面ですること（§4.1 の 3〜5）:",
    "1. フォルダを trust するかを聞かれたら、許可します。.mcp.json の server を使うかを",
    "   聞かれたら、probe を承認します。",
    "2. /mcp と入力し、probe の状態を見ます（接続済みか、失敗か）。probe を選び、詳細に",
    "   Protocol の行があれば、その値を控えます。",
    "3. /exit と入力します。プロンプトは送りません。",
]
B_LINES = [
    "A の回と同じです（§4.1）。trust を許可し、probe、probe-32022、probe-32603 を承認し、",
    "/mcp を見て（それぞれの Protocol の行も）、/exit で閉じます。プロンプトは送りません。",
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


def not_run(store, rid, key, stage, reason, shown):
    """reason is kept for the report (English); shown is what the user reads."""
    rec = store.round(rid) or store.new_round(rid, key, stage)
    rec["status"] = "not-run"
    rec["notes"].append(reason)
    store.save()
    say("%s: 実行しません: %s" % (rid, shown))


def interrupted_cli(ctx, store, rid, key, retry_ok):
    """A round that was launched but not finished. Claude Code rounds are never
    repeated; for the others, the user picks."""
    log_name = store.round(rid).get("log") or HOSTS[key]["log"]
    if not retry_ok:
        finish_interrupted(ctx, store, rid, log_name,
                           "interrupted after the launch; collected later, not repeated")
        return False
    c = ask_choice("interrupted-" + rid, "%s は途中で止まりました。どうしますか？" % rid, [
        ("collect", "記録されたものを残す"), ("again", "もう一度実行する")])
    if c == "collect":
        finish_interrupted(ctx, store, rid, log_name, "interrupted after the launch; collected later")
        return False
    rec = store.round(rid)
    del store.data["rounds"][rid]
    if rec.get("attempts"):
        # A round done again before: its earlier attempts stay (the interrupted one does not).
        store.new_round(rid, rec["host"], rec["stage"])["attempts"] = rec["attempts"]
    store.save()
    return True


def stage1(ctx):
    check_round_vars_unset(ctx)
    store = prepare(ctx)
    if store.data.get("stage1_done"):
        if not stage1_cursor_again(ctx, store):
            say("段 1 は済んでいます（%s）。次: %s" % (store.data["stage1_done"], ctx.command_line("stage2")))
            write_report(ctx, store, 1)
        return
    for rid in STAGE1_ROUNDS:
        STAGE1_FUNCS[rid](ctx, store)
        write_report(ctx, store, 1)
    store.data["stage1_done"] = iso(now_utc())
    store.save()
    write_report(ctx, store, 1)
    head("段 1 が済みました")
    say("報告: %s" % report_path(ctx, 1))
    print_d_deadline(store)
    say("次: %s" % ctx.command_line("stage2"))


def print_d_deadline(store):
    if store.round("claude-D") and store.round("claude-D").get("launched_at"):
        return
    bid, b = last_b(store)
    if not b:
        return
    t = parse_iso(b["launched_at"])
    say("Claude Code の D の回（段 2）は、%s（%s UTC）より前に始めます。%sから 7 日です。"
        % (local(t + SEVEN_DAYS), iso(t + SEVEN_DAYS)[:16], b_name_ja(bid)))
    say("安全なのは、B と同じ日に、間を空けずに D を行うことです（その間、Claude Code をほかで使わない）。")
    say("D までは、確認用のフォルダで Claude Code を起動しないでください（そこで claude mcp list も実行しない）。")


CURSOR_STAGE1 = ["cursor-ide", "cursor-ide-variants"]


def cursor_redo_candidate(store):
    """The stage 1 Cursor (IDE) round that can be done again, judged from the record alone:
    done with no run of the probe (the variants round only when its base round had runs)."""
    if not used(store, "cursor-ide"):
        return None
    base, var = store.round("cursor-ide"), store.round("cursor-ide-variants")
    if base and base["status"] == "done" and not base["runs"]:
        return "cursor-ide"
    if base and base["runs"] and var and var["status"] == "done" and not var["runs"]:
        return "cursor-ide-variants"
    return None


def cursor_stop_again(store):
    """Whether the stop round of Cursor (IDE) can be done (again): "not-run" (stage 1 had no
    run then, and has one now), "no-run" (done with no run of the probe) or "no-stop" (done
    with no stop sent)."""
    rec = store.round("cursor-ide-stop")
    if not used(store, "cursor-ide") or not rec:
        return None
    if rec["status"] == "not-run" and stage1_had_runs(store, CURSOR_STAGE1):
        return "not-run"
    if rec["status"] == "done" and not rec["runs"]:
        return "no-run"
    if unstopped(rec):
        return "no-stop"
    return None


def stage1_cursor_again(ctx, store):
    """After stage 1: do a Cursor (IDE) round again that started no probe (asked first), or go
    on with such a redo that stopped. Only the Cursor (IDE) rounds; stage1_done stays."""
    started = [r for r in CURSOR_STAGE1 if store.round(r) and store.round(r)["status"] in ("pending", "launched")]
    if started:
        head("Cursor（IDE）の回のやり直しが、途中で止まっていました。続けます")
    else:
        rid = cursor_redo_candidate(store)
        if not rid:
            return False
        head("段 1 は済んでいます（%s）" % store.data["stage1_done"])
        say("ただし、%s の回では、Cursor（IDE）が probe を一度も起動しませんでした（起動 0 回）。" % rid)
        say("この回だけをやり直せます。ほかの回（Claude Code、Codex、cursor-agent）には触りません。")
        say("1回目の記録（起動 0 回、答え、時刻）は、「前の試み」として残ります。")
        q = "Cursor（IDE）の回をやり直しますか？" if rid == "cursor-ide" else "Cursor（IDE）の変種の回をやり直しますか？"
        if not ask_yes("redo-" + rid, q):
            return False
        if store.round("cursor-agent") or store.round("cursor-agent-interactive"):
            check_split_possible(ctx, store)  # before the record changes
        # One save for both: an interruption between two saves would leave the base round
        # pending and the old variants record "resolved", and the variants never measured.
        store.archive_attempt(rid, "no run of the probe; done again after stage 1", save=False)
        if rid == "cursor-ide" and store.round("cursor-ide-variants"):
            store.archive_attempt("cursor-ide-variants", "its base round cursor-ide was done again (the "
                                  "base round had no run, so this round was not measured)", save=False)
        store.save()
    r_cursor_ide(ctx, store)
    write_report(ctx, store, 1)
    r_cursor_ide_variants(ctx, store)
    write_report(ctx, store, 1)
    head("Cursor（IDE）の回が済みました")
    say("報告: %s" % report_path(ctx, 1))
    print_d_deadline(store)
    if cursor_stop_again(store):
        say("段 2 の Cursor（IDE）の止める回は、次で行えます（段 2 のほかの回は、やり直しません）: %s"
            % ctx.command_line("stage2"))
    elif store.data.get("stage2_done"):
        say("段 2 は済んでいます。最後に: %s" % ctx.command_line("cleanup"))
    else:
        say("次: %s" % ctx.command_line("stage2"))
    return True


def r_claude_a(ctx, store):
    rid = "claude-A"
    if not used(store, "claude"):
        return
    rec = store.round(rid)
    if rec and rec["status"] == "launched":
        say("A の回は前に始めています。やり直しません。その記録を集めます。")
        interrupted_cli(ctx, store, rid, "claude", retry_ok=False)
        return
    if resolved(rec):
        if rec["status"] == "done":
            say("A の回は済んでいます。やり直しません。")
        return
    if store.data.get("claude_loaded_before"):
        not_run(store, rid, "claude", 1, "Claude Code had loaded this probe before; round A "
                "counts only the first time (section 1.1)",
                "Claude Code は、この probe を前に読み込んでいます。A の回は、初めての1回だけが"
                "意味を持ちます（§1.1）")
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
    "host の画面ですること（§4.2 の 3〜5）:",
    "1. このフォルダを trust するかを聞かれたら、許可します（trust しないと .codex/config.toml は読まれません）。",
    "   聞かれずに始まり、probe も起動されない場合は、そこで止めて、Codex のドキュメントで確かめます。",
    "2. /mcp と入力し、probe が出ているかを見ます。probe は止めません。",
    "3. Codex を終了します。プロンプトは送りません。",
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
        say("Codex は probe を起動しませんでした。§4.2 の 6: Codex は、thread の開始時にだけ server を")
        say("起動するのかもしれません。それには最初の発言が要り、モデルを呼びます（利用枠か課金）。")
        if ask_yes("codex-prompt", "Codex をもう一度起動して「call the tool named probe_ping」と送りますか？"):
            rec2 = cli_round(ctx, store, "codex-prompt", "codex", 1, [([], {}, [
                "次のプロンプトを1つだけ送ります: call the tool named probe_ping",
                "その後、/mcp を見て、Codex を終了します。"])], "codex.jsonl")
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
        shown = "codex の first message は server/discover ではありませんでした"
        if other:
            reason = ("the first message was another method (%s): the variants do not apply "
                      "(section 6.3, last row)" % first_message(other[0]))
            shown = ("first message は別のメソッド（%s）でした。変種は当てはまりません"
                     "（§6.3 の最後の行）" % first_message(other[0]))
        not_run(store, rid, "codex", 1, reason, shown)
        return
    say("codex は server/discover から始まりました。続けて変種の回を行います（§4.2）。")
    write_config(ctx, store, "codex", True)
    cli_round(ctx, store, rid, "codex", 1, [([], {}, CODEX_LINES + [
        "probe-32022 と probe-32603 は新しい server です。聞かれたら承認します。"])], "codex.jsonl")
    store.round(rid)["status"] = "done"
    store.save()


# The window names are from Cursor's forum and help pages, not checked on a real Cursor:
# the guidance says "のはずです" and what to do when a name is not found.
CURSOR_WINDOW_LINES = [
    "Cursor には、エディタ（IDE）のウィンドウと、Agents のウィンドウがあります。この回は、エディタのウィンドウで",
    "行います（前の確認では、Agents のウィンドウでフォルダを選んでも probe は起動せず、MCP server の一覧も出ませんでした）。",
    "- 見分け方: エディタのウィンドウは VS Code と同じ形で、左にファイルの一覧（Explorer）があり、ファイルを開いて",
    "  編集できるはずです。Agents のウィンドウは、エージェント（チャット）の一覧が中心の画面です。",
    "- エディタのウィンドウの開き方: メニューの File > Open Editor Window（版によっては Open Cursor Editor Window）、",
    "  またはコマンドパレット（Cmd+Shift+P）の Open Editor Window のはずです。見つからなければ、メニューと",
    "  コマンドパレットで Editor を含む項目を探します。エディタのウィンドウが空で開いたら、そこでフォルダを開きます。",
]
CURSOR_LINES = CURSOR_WINDOW_LINES + [
    "Cursor ですること（§4.3 の 2〜5）:",
    "1. エディタのウィンドウの File > Open Folder で、上のフォルダ（見出しの行のパス。確認用のフォルダ CHECK）を",
    "   開きます。trust を聞かれたら、許可します。開いたら、ウィンドウの題と、左の Explorer の一番上に、",
    "   そのパスの最後の部分（フォルダの名前）が出ているはずです。ほかの名前なら、File > Open Folder で開き直します。",
    "2. MCP server の一覧を開きます。左のサイドバーの Customize の MCPs、または Cursor Settings の Tools & MCP の",
    "   はずです（版によって名前が違います）。probe と probe-notype が並んでいるはずです。",
    "   無効なら、2つとも有効にします（この2つだけ）。",
    "   一覧に probe も probe-notype も出ないときは、Cursor を終了せずに（この回を終えずに）1 に戻り、",
    "   エディタのウィンドウでこのフォルダを開いているかを確かめます。",
    "3. tool の一覧（probe_ping）が出るか、エラーが出るかを見ます。ログは、Output パネル",
    "   （Cmd+Shift+U）の「MCP Logs」です。probe は止めません。プロンプトは送りません。",
    "4. Cursor を終了します。",
]


def gui_ok_to_retry(ctx, store, rid):
    rec = store.round(rid)
    if rec and rec["status"] == "launched":
        return interrupted_cli(ctx, store, rid, "cursor-ide", True)
    return True


def free_log_name(ctx, stem):
    """stem.jsonl, or stem-2.jsonl, stem-3.jsonl ... when it exists (a round done again)."""
    n = 1
    while True:
        name = "%s.jsonl" % stem if n == 1 else "%s-%d.jsonl" % (stem, n)
        if not os.path.lexists(ctx.log(name)):
            return name
        n += 1


def check_split_possible(ctx, store):
    """Stop (before anything is changed) when cursor-agent's records cannot be split off
    cursor.jsonl because cursor-agent.jsonl exists too."""
    if store.data.get("cursor_agent_log_split"):
        return
    if os.path.lexists(ctx.log("cursor.jsonl")) and os.path.lexists(ctx.log("cursor-agent.jsonl")):
        raise Abort("%s に cursor.jsonl と cursor-agent.jsonl の両方があります。cursor-agent の記録を分けられないので、"
                    "Cursor を開きません（何も変えていません。このスクリプトは、どちらのファイルも消さず、上書きしません）。"
                    "cursor-agent.jsonl の中身を確かめて、別の名前に変えてから、もう一度実行してください。"
                    % ctx.logdir)


def split_cursor_agent_log(ctx, store, rid, title, strict=False):
    """cursor-agent writes cursor.jsonl too: before Cursor (IDE) opens after it, its records
    move to cursor-agent.jsonl (never overwritten). strict: stop instead of mixing them."""
    if store.data.get("cursor_agent_log_split"):
        return
    head(title)
    src, dst = ctx.log("cursor.jsonl"), ctx.log("cursor-agent.jsonl")
    if strict:
        check_split_possible(ctx, store)
    owner = "cursor-agent" if store.round("cursor-agent") else rid
    rename_no_clobber(ctx, store, owner, "cursor.jsonl", "cursor-agent.jsonl")
    if os.path.lexists(dst) and not os.path.lexists(src):
        for r in ("cursor-agent", "cursor-agent-interactive"):
            rec = store.round(r)
            if rec and rec.get("log") == "cursor.jsonl":
                rec["log"] = "cursor-agent.jsonl"
    if not os.path.lexists(src):
        # Split (or nothing to split): only then. With both files there, cursor.jsonl still
        # holds cursor-agent's records (mixed, as the note says), and a later redo stops.
        store.data["cursor_agent_log_split"] = True
    store.save()


def before_cursor_opens(ctx, store, rid):
    """A stage 1 Cursor (IDE) round done again after cursor-agent ran (cursor-agent comes
    after Cursor (IDE) in stage 1): keep the two hosts' records apart."""
    if store.round("cursor-agent") or store.round("cursor-agent-interactive"):
        split_cursor_agent_log(ctx, store, rid, "Cursor を開く前に、cursor-agent の記録を分けます",
                               strict=True)
    move_stop_log(ctx, store)


def move_stop_log(ctx, store):
    """The stop round of Cursor (IDE) keeps its records in cursor.jsonl, and a stage 1 round
    renames cursor.jsonl after it: a stage 1 round done again after stage 2 first moves the
    stop round's records to a name of their own, so they do not go with it."""
    rec = store.round("cursor-ide-stop")
    if not rec or not os.path.lexists(ctx.log("cursor.jsonl")):
        return
    def in_cursor_log(h):
        # A launched one (interrupted) has no log name yet; one moved before names its own
        # file, and cursor.jsonl is then a stage 1 round's (not moved as the stop round's).
        return h.get("log") == "cursor.jsonl" or (h is rec and rec["status"] == "launched" and not h.get("log"))
    holders = [h for h in [rec] + rec.get("attempts", []) if in_cursor_log(h)]
    if not holders:
        return
    dst = free_log_name(ctx, "cursor-ide-stop")
    rename_no_clobber(ctx, store, "cursor-ide-stop", "cursor.jsonl", dst)
    if not os.path.lexists(ctx.log("cursor.jsonl")):
        for h in holders:
            h["log"] = dst  # a launched one is collected from there later
        store.save()


def r_cursor_ide(ctx, store):
    rid = "cursor-ide"
    if not used(store, "cursor-ide"):
        return
    if not gui_ok_to_retry(ctx, store, rid) or resolved(store.round(rid)):
        return
    before_cursor_opens(ctx, store, rid)
    if store.data["configs"].get("cursor") != "probe only":
        write_config(ctx, store, "cursor", False)  # done again after the variants: probe only

    def version():
        take_version(ctx, store, "cursor-ide")
        store.save()
    version()
    gui_round_until(ctx, store, rid, 1, CURSOR_LINES, before_again=version)
    rename_no_clobber(ctx, store, rid, "cursor.jsonl", free_log_name(ctx, "cursor-ide"))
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
        shown = "cursor と cursor notype の first message は、どれも server/discover ではありませんでした"
        if base and not base["runs"]:
            reason = "the probe never started in the base round (cursor-ide): not measured"
            shown = "もとの回（cursor-ide）で、probe が起動しませんでした（測っていません）"
        elif other:
            reason = ("the first message was another method (%s): the variants do not apply "
                      "(section 6.3, last row)" % first_message(other[0]))
            shown = ("first message は別のメソッド（%s）でした。変種は当てはまりません"
                     "（§6.3 の最後の行）" % first_message(other[0]))
        not_run(store, rid, "cursor-ide", 1, reason, shown)
        return
    say("Cursor は server/discover から始まりました。続けて変種の回を行います（§4.3）。")
    before_cursor_opens(ctx, store, rid)
    write_config(ctx, store, "cursor", True)
    gui_round_until(ctx, store, rid, 1, CURSOR_LINES + [
        "probe-32022 と probe-32603 は新しい server です。これらも有効にします。"])
    rename_no_clobber(ctx, store, rid, "cursor.jsonl", free_log_name(ctx, "cursor-ide-variants"))
    store.round(rid)["status"] = "done"
    store.save()


AGENT_LIST_LINES = [
    "§4.4 の 2: 対話メニューが開きます。server を有効にもできる画面です。",
    "probe と probe-notype だけを見て（必要なら、この2つだけを有効にして）、ほかの server には",
    "触らずに、メニューを閉じます。",
]
AGENT_TOOLS_LINES = [
    "§4.4 の 3: 新しい server の確認が出たら、許可します。出力に probe_ping が出れば、",
    "接続できています。",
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
        say("mcp list と mcp list-tools は probe を起動しませんでした（§4.4 の 5）。")
        say("続けて、同じフォルダで対話の agent を起動します。プロンプトは送りません。")
        rec2 = cli_round(ctx, store, "cursor-agent-interactive", "cursor-agent", 1, [([], {}, [
            "プロンプトを送らずに MCP の状態を見て、終了します。"])], "cursor.jsonl")
        rec2["status"] = "done"
    runs = store.round(rid)["runs"] + (store.round("cursor-agent-interactive") or {}).get("runs", [])
    if any(starts_discover(b) for b in runs):
        store.round(rid)["notes"].append(
            "a run started with server/discover; the procedure has no variant round for "
            "cursor-agent (section 4.4), so none was run (items 5-7 stay open)")
        say("注: cursor-agent は server/discover から始まりました。手順（§4.4）には、cursor-agent の")
        say("変種の回がありません。変種の回は行いません。報告にそう書きます。")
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
        raise Abort("先に段 1 を済ませてください: %s" % ctx.command_line("stage1"))
    check_round_vars_unset(ctx)
    if not os.access(ctx.probe, os.X_OK):
        raise Abort("probe がありません: %s" % ctx.probe)
    if store.data.get("stage2_done"):
        if not stage2_again(ctx, store):
            say("段 2 は済んでいます（%s）。最後に: %s" % (store.data["stage2_done"], ctx.command_line("cleanup")))
            write_report(ctx, store, 2)
        return
    if read_session(ctx):
        say("前の実行の、止める手順のセッションが残っていました。いま閉じます。")
        close_session(ctx, store)
    s2_claude(ctx, store)
    write_report(ctx, store, 2)
    s2_codex(ctx, store)
    write_report(ctx, store, 2)
    s2_cursor(ctx, store)
    store.data["stage2_done"] = iso(now_utc())
    store.save()
    write_report(ctx, store, 2)
    head("段 2 が済みました")
    say("報告: %s" % report_path(ctx, 2))
    say("必要なものを写し終えたら: %s" % ctx.command_line("cleanup"))


def stop_rounds_open(store):
    """The stop rounds (Codex, Cursor (IDE)) that a stage2 after stage 2 goes back to: one that
    can be done again (no stop sent, or the Cursor (IDE) cases), or one left unfinished."""
    out = []
    for rid in ("codex-stop", "cursor-ide-stop"):
        rec = store.round(rid)
        again = unstopped(rec) if rid == "codex-stop" else cursor_stop_again(store)
        if again or (rec is not None and rec["status"] in ("pending", "launched")):
            out.append(rid)
    return out


def stage2_again(ctx, store):
    """After stage 2: the stop rounds of Codex and Cursor (IDE) only (each asked first); the
    Claude Code rounds are never done again here (the order of section 1.1). stage2_done stays."""
    rids = stop_rounds_open(store)
    if not rids:
        return False
    head("段 2 は済んでいます（%s）。止める回（%s）を、もう一度行えます" % (store.data["stage2_done"], "、".join(rids)))
    say("Claude Code の回（D、D2、B のやり直し）は、やり直しません。")
    if read_session(ctx):
        say("前の実行の、止める手順のセッションが残っていました。いま閉じます。")
        close_session(ctx, store)
    s2_codex(ctx, store)
    write_report(ctx, store, 2)
    s2_cursor(ctx, store)
    write_report(ctx, store, 2)
    head("段 2 の止める回が済みました")
    say("報告: %s" % report_path(ctx, 2))
    say("必要なものを写し終えたら: %s" % ctx.command_line("cleanup"))
    return True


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


def b_name_ja(bid):
    """b_name for the user's terminal (the report keeps b_name)."""
    return "B の回（もう一度）" if bid == "claude-B-redo" else "B の回"


class DBlocked(Exception):
    """Right before D starts, the order of section 1.1 no longer holds."""


def d_blockers(ctx, bid, b):
    """Section 1.1: more than 7 days since B, or Claude Code runs of the probe after B
    that are not B's own (matched by run id), or a B whose end was not saved and whose
    runs the user did not confirm as all B's own. The deadline is looked at last."""
    reasons = []  # (for the report, for the user)
    t_b = parse_iso(b["launched_at"])
    if b.get("end_unknown") and b.get("end_unknown_all_b") is not True:
        reasons.append(("the end of %s was not saved, and not all the runs until it was collected "
                        "are known to be its own" % b_name(bid),
                        "%sの終わりが保存されていません。集めるまでの run が、全部その回のものとは"
                        "分かっていません" % b_name_ja(bid)))
    known = set(x["run"] for x in b.get("runs", []))
    extra = [x for x in summary_blocks(ctx, ctx.log("claude-code.jsonl"))
             if parse_iso(x["time"]) and parse_iso(x["time"]) >= t_b and x["run"] not in known]
    if extra:
        runs = ", ".join(x["run"] for x in extra)
        reasons.append(("the log has %d Claude Code run(s) of the probe after %s that are not its "
                        "own (%s)" % (len(extra), b_name(bid), runs),
                        "ログに、%sの後の、その回のものでない Claude Code の probe の run が %d 件あります"
                        "（%s）" % (b_name_ja(bid), len(extra), runs)))
    if now_utc() > t_b + SEVEN_DAYS:
        reasons.append(("more than 7 days have passed since %s" % b_name(bid),
                        "%sから 7 日を過ぎています" % b_name_ja(bid)))
    return reasons


def join_reasons(reasons):
    """The (report, user) pairs of d_blockers, joined into one line each."""
    return "; ".join(en for en, _ in reasons), "。".join(ja for _, ja in reasons)


def s2_claude(ctx, store):
    if not used(store, "claude"):
        return
    d = store.round("claude-D")
    if d and d["status"] == "launched":
        say("D の回は前に始めています。やり直しません。その記録を集めます。")
        finish_interrupted(ctx, store, "claude-D", "claude-code.jsonl",
                           "interrupted after the launch; collected later, not repeated")
        close_session(ctx, store, "claude-D")
    redo = store.round("claude-B-redo")
    if redo and redo["status"] == "launched":
        say("B の回（もう一度）は前に始めています。やり直しません。その記録を集めます。")
        finish_interrupted(ctx, store, "claude-B-redo", "claude-code.jsonl",
                           "interrupted after the launch; collected later, not repeated")
    while not resolved(store.round("claude-D")):
        bid, b = last_b(store)
        if not b:
            not_run(store, "claude-D", "claude", 2, "round B was not done", "B の回を行っていません")
            not_run(store, "claude-D2", "claude", 2, "round B was not done", "B の回を行っていません")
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
            en, ja = e.args
            store.data["rounds"].pop("claude-D", None)
            store.data["notes"].append("right before D: " + en)
            store.save()
            if os.path.exists(ctx.session_path):
                os.remove(ctx.session_path)
            say("D の回は起動していません: %s" % ja)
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
    head("Claude Code: D の回の前に")
    say("%sは起動しましたが、probe の run が記録されませんでした。D の回の first message を" % b_name_ja(bid))
    say("比べる B がありません。")
    ok = ask_yes("d-without-b", "それでも D の回に進みますか？")
    answers[bid] = ok
    store.data["notes"].append("%s recorded no run; going on with D: %s" % (b_name(bid), "yes" if ok else "no"))
    store.save()
    if not ok:
        not_run(store, "claude-D", "claude", 2, "%s recorded no run, and D was declined" % b_name(bid),
                "%sに run の記録がなく、D に進まないことを選びました" % b_name_ja(bid))
        not_run(store, "claude-D2", "claude", 2, "round D was not run", "D の回を行っていません")
    return ok


def b_still_valid(ctx, store, bid, b):
    """Section 1.1: D within 7 days of B, and no launch that loads the probe in between.
    Otherwise the way back: B again, then D right after (not verified)."""
    t_b = parse_iso(b["launched_at"])
    head("Claude Code: D の回の前に")
    say("%sは %s（%s UTC）に始めました。" % (b_name_ja(bid), local(t_b), iso(t_b)[:16]))
    told = ask_yes("since-b", "%sの後に、確認用のフォルダで Claude Code を起動したり、そこで claude mcp list を"
                   "実行したり、§1.1 の一覧にあるほかのことをしたりしましたか？" % b_name_ja(bid))
    if b.get("end_unknown") and "end_unknown_all_b" not in b:
        say("%sは Claude Code の実行中に止まったので、終わりが分かりません。次の run は、" % b_name_ja(bid))
        say("その回の始まりから、集めたとき（%s UTC）までに記録されたものです:" % b["ended_at"][:19])
        for x in b.get("runs", []):
            say("    %s  %s" % (x["run"], x["label"]))
        if not b.get("runs"):
            say("    （なし）")
        b["end_unknown_all_b"] = ask_yes("b-end-unknown", "これらは全部、%sのものですか（その間に、確認用のフォルダで"
                                         " Claude Code をほかに起動していない）？" % b_name_ja(bid))
        store.save()
    reasons = d_blockers(ctx, bid, b)
    if told:
        reasons.append(("you started Claude Code with the probe after %s" % b_name(bid),
                        "%sの後に、probe を読み込む形で Claude Code を起動しました" % b_name_ja(bid)))
    if not reasons:
        return True
    en, ja = join_reasons(reasons)
    store.data["notes"].append("before D: " + en)
    store.save()
    for _, r in reasons:
        say("- " + r)
    say("§1.1 の戻り方: 変種入りの設定のまま、B の回をもう一度行い、その直後に D の回を行います")
    say("（その後に D2）。この戻り方は、確かめていないドキュメントの読みに頼っています。新しい B の")
    say("first message が前の B と違えば、この戻り方は効かなかったということです（報告に両方が出ます）。")
    if bid == "claude-B-redo":
        say("B の回は、すでに一度やり直しています。スクリプトは3回目を行いません。")
        not_run(store, "claude-D", "claude", 2, "order broken after the repeated B: " + en,
                "B のやり直しの後に、順番が崩れました: " + ja)
        not_run(store, "claude-D2", "claude", 2, "round D was not run", "D の回を行っていません")
        return False
    if not ask_yes("redo-b", "いま B の回をもう一度行い、その直後に D の回を行いますか？"):
        not_run(store, "claude-D", "claude", 2, "order broken and the way back was declined: " + en,
                "順番が崩れ、戻り方を行わないことを選びました: " + ja)
        not_run(store, "claude-D2", "claude", 2, "round D was not run", "D の回を行っていません")
        return False
    write_config(ctx, store, "claude", True)
    cli_round(ctx, store, "claude-B-redo", "claude", 2,
              [([], {"MCP_SDK_GENERATION": "v2", "MCP_PROTOCOL_NEGOTIATION": "auto"}, B_LINES)],
              "claude-code.jsonl")
    rec = store.round("claude-B-redo")
    rec["status"] = "done"
    rec["notes"].append("the way back of section 1.1 (" + en + ")")
    store.save()
    compare_first_messages("B の回（前）", store.round("claude-B")["runs"],
                           "B の回（もう一度）", rec["runs"])
    return True


def stop_lines(ctx, host_title, close):
    return [
        "続けて、host を開いたまま:",
        "  2つ目のターミナル（新しいタブ）を開き、そこで次を実行します:",
        "  " + ctx.command_line("stop") + "   [act:stop-helper]",
        "  §4.7 の手順（probe を止める、待つ、host を見る）を1歩ずつ案内します。",
        "  ※ 2つ目のターミナルに「済みました」と出るまで、%s を閉じないでください。" % host_title,
        "    先に閉じると、probe を止められず、この回をやり直すことになります。",
        "2つ目のターミナルに「済みました」と出たら、ここに戻って、%s を閉じます（%s）。" % (host_title, close),
    ]


def wait_no_stop_helper(ctx):
    """A stop helper (run.sh stop) left running from an earlier attempt keeps the old session
    in memory: it could send to the new attempt's probe, or write over the new session. So
    no new session (and, for Codex, no launch) until it has ended; it is never stopped from here."""
    while lock_is_held(ctx, STOP_LOCK_NAME):
        head("2つ目のターミナルで、前の止める手順（run.sh stop）が、まだ動いています")
        say("残ったままだと、これから起動する probe に signal を送ったり、記録を上書きしたりしえます。")
        say("このスクリプトからは止めません。")
        wait_enter("stop-helper-left", "2つ目のターミナルの run.sh stop を終えて（Ctrl-C）から、Enter を押してください")


def new_session(ctx, store, rid, key, mode, step):
    """Made when the host starts (not before: `stop` is refused until then). The probes
    running before that launch are left out of the stop steps; the stops sent in
    earlier sessions of the round count towards the limit of 5."""
    wait_no_stop_helper(ctx)  # again (the stop rounds wait before their launch too)
    rec = store.round(rid) or {}
    # The earlier attempts of a round done again count too (the limit is for the whole round).
    prior = stops_sent(rec) + sum(stops_sent(a) for a in rec.get("attempts", []))
    exclude = [{"pid": p["pid"], "label": p["label"]} for p in step.get("probes_before", [])]
    s = {"round": rid, "host": key, "log": "cursor.jsonl" if key == "cursor-ide" else HOSTS[key]["log"],
         "since": iso(now_utc()), "status": "waiting", "mode": mode, "stops": [], "notes": [],
         "prior_stops": prior, "exclude": exclude}
    if exclude:
        s["notes"].append("left from before the launch, not stop targets: %s" % ", ".join(
            "pid %d (%s)" % (p["pid"], p["label"]) for p in exclude))
    write_session(ctx, s)
    return s


def stops_sent(rec):
    """The stops of a round (or an attempt), over all its stop sessions; one whose sending
    was not confirmed counts too."""
    return sum(len(x.get("stops", [])) for x in (rec or {}).get("stop_sessions", []))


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
    lines = ["host の画面ですること（§4.1 の D、§4.7）:",
             "1. 聞かれたら、trust を許可し、server を承認します。/mcp と入力し、server を見ます。",
             "   プロンプトは送りません。まだ終了しません。"] + stop_lines(ctx, "Claude Code", "/exit")
    rec = store.new_round(rid, "claude", 2)
    store.save()

    def precheck():
        # After the last Enter, right before D is recorded as launched (section 1.1).
        reasons = d_blockers(ctx, bid, b)
        if reasons:
            raise DBlocked(*join_reasons(reasons))  # (for the report, for the user)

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
    compare_first_messages(b_name_ja(bid), store.round(bid)["runs"], "D の回", first_runs(rec["runs"]))


def round_d2(ctx, store):
    rid = "claude-D2"
    d = store.round("claude-D")
    sessions = d.get("stop_sessions", []) if d else []
    s = sessions[-1] if sessions else None
    if not s or s.get("status") != "done":
        not_run(store, rid, "claude", 2, "the stop steps were not completed in round D; the "
                "procedure does not define D2 for this case (section 4.7), so it is not run",
                "D の回で、止める手順が済みませんでした。手順は、この場合の D2 を決めていないので"
                "（§4.7）、行いません")
        return
    plan = s.get("plan") or {}
    if not plan.get("d2_run"):
        not_run(store, rid, "claude", 2, plan.get("d2_reason", "no plan for D2"),
                D2_REASONS_JA.get(plan.get("d2_reason"), "D2 の計画がありません"))
        return
    lines = ["host の画面ですること（§4.7 の D2）: /mcp と入力して server を見てから、/exit で閉じます。",
             "プロンプトは送りません。何も止めません。"]
    cli_round(ctx, store, rid, "claude", 2, [([], {"MCP_SDK_GENERATION": "v2"}, lines)],
              "claude-code.jsonl")
    rec = store.round(rid)
    rec["status"] = "done"
    store.save()
    compare_first_messages("D の回", first_runs(d["runs"]), "D2 の回", first_runs(rec["runs"]),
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
    head("label ごとの first message: %s と %s（事実だけ）" % (name_a, name_b))
    for label in sorted(set(a) | set(b)):
        role = "（D で止めた）" if label in stopped else ("（対照）" if label in controls else "")
        say("%s%s" % (label, role))
        say("    %-20s %s" % (name_a + ":", a.get(label, "（run なし）")))
        say("    %-20s %s" % (name_b + ":", b.get(label, "（run なし）")))


def stage1_had_runs(store, rids):
    return any(store.round(r) and store.round(r)["runs"] for r in rids)


NO_STOP_NOTE = ("no stop was sent in this round (the host was closed before the stop steps, or no "
                "probe was running); not done again then")


def unstopped(rec):
    """A stop round done (or interrupted, then collected) with no stop sent."""
    return rec is not None and rec["status"] == "done" and not stops_sent(rec)


def tell_unstopped(rid, title, later):
    head("%s: この回では、probe を一度も止めていません（止めた回数 0）" % rid)
    say("止める手順（§4.7）の前に %s が閉じられたか、止めるときに probe が動いていませんでした。" % title)
    say("やり直すと、この回の記録は「前の試み」として残ります。止めた回数の上限（5 回）は、回の全体で数えます。")
    if later:
        say("Claude Code の回（D、D2、B のやり直し）は、やり直しません。")


def s2_codex(ctx, store):
    """Also offers the round again when it ended with no stop sent: right away (before the
    questions), and in a later stage2 (after stage 2 too)."""
    rid = "codex-stop"
    if not used(store, "codex"):
        return
    rec = store.round(rid)
    if rec and rec["status"] == "launched":
        finish_interrupted(ctx, store, rid, "codex.jsonl", "interrupted after the launch")
        close_session(ctx, store, rid)
    rec = store.round(rid)
    if unstopped(rec):
        tell_unstopped(rid, "Codex", True)
        if ask_yes("redo-codex-stop", "Codex の止める回をやり直しますか？"):
            store.archive_attempt(rid, "no stop was sent; done again in a later stage2")
        elif NO_STOP_NOTE not in rec["notes"]:
            rec["notes"].append(NO_STOP_NOTE)
            store.save()
    if resolved(store.round(rid)):
        return
    if not stage1_had_runs(store, ["codex", "codex-prompt", "codex-variants"]):
        not_run(store, rid, "codex", 2, "Codex never started the probe in stage 1",
                "段 1 で、Codex は probe を一度も起動しませんでした")
        return
    lines = CODEX_LINES[:3] + [
        "2. /mcp と入力し、probe を見ます。プロンプトは送りません。まだ終了しません。",
        "   （任意。モデルを呼びます）probe が not started と出たら、止める probe がまだ動いていないかもしれません",
        "   （Codex は、tool を呼ぶまで probe を動かし続けないことがあります。2026-12-06。§9）。そのときは、",
        "   「call the tool named probe_ping」を1つだけ送り、答えの後に、もう一度 /mcp で connected を見てもかまいません。",
        "   送ったかどうかは、回の終わりの「ほかに見たこと」の問いに書きます。"] \
        + stop_lines(ctx, "Codex", "exit")
    while True:
        s2_codex_once(ctx, store, rid, lines)
        rec = store.round(rid)
        if stops_sent(rec):
            break
        tell_unstopped(rid, "Codex", False)
        if not ask_yes("stop-redo-" + rid, "Codex の止める回を、いまやり直しますか？"):
            rec["notes"].append(NO_STOP_NOTE)
            store.save()
            break
        rec["status"] = "done"
        store.archive_attempt(rid, "no stop was sent; done again right away")
    rec = store.round(rid)
    rec["answers"].update(ask_observations("codex"))
    rec["status"] = "done"
    store.save()


def s2_codex_once(ctx, store, rid, lines):
    store.new_round(rid, "codex", 2)
    store.save()
    cli_round(ctx, store, rid, "codex", 2, [([], {}, lines)], "codex.jsonl", questions=False,
              on_launch=lambda step: new_session(ctx, store, rid, "codex", "normal", step))
    s = close_session(ctx, store, rid)
    if s and s.get("status") == "reopen":
        say("§4.7 の 7 の (a): Codex をもう一度起動し、その probe を SIGKILL で止めます。")
        rec = store.round(rid)
        head("codex-stop（もう一度）: %s" % display_command("codex", [], {}, store))
        for line in lines:
            say(line)
        wait_enter("start-codex-stop-reopen", "Enter を押すと、host をもう一度起動します")
        wait_no_stop_helper(ctx)  # before the list of probes already running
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
        say("host が終了しました（終了コード %d）" % rc)
        close_session(ctx, store, rid)
        rec = store.round(rid)
        rec["ended_at"] = iso(now_utc())
        store.save()
        collect(ctx, store, rid, "codex.jsonl")


def s2_cursor(ctx, store):
    """Also offers the round (asked first) when it was not run because stage 1 had no run (and
    now it has), started no probe, or sent no stop: in a later stage2, after stage 2 too."""
    rid = "cursor-ide-stop"
    if not used(store, "cursor-ide"):
        return
    rec = store.round(rid)
    if rec and rec["status"] == "launched":
        finish_interrupted(ctx, store, rid, rec.get("log") or "cursor.jsonl", "interrupted after the launch")
        close_session(ctx, store, rid)
    why = cursor_stop_again(store)
    if why:
        if why == "not-run":
            head("%s: 段 1 で probe が起動しなかったので、行っていません" % rid)
            say("段 1 の Cursor（IDE）の回をやり直したので、いま行えます。")
            q, note = "Cursor（IDE）の止める回を行いますか？", ("not run then (stage 1 had no run of the probe); "
                                                         "the stage 1 round of Cursor (IDE) was done again since")
        elif why == "no-run":
            head("%s: Cursor（IDE）は、この回で probe を一度も起動しませんでした（起動 0 回）" % rid)
            say("やり直すと、この回の記録は「前の試み」として残ります。")
            q, note = "Cursor（IDE）の止める回をやり直しますか？", "no run of the probe; done again in a later stage2"
        else:
            tell_unstopped(rid, "Cursor", True)
            q, note = "Cursor（IDE）の止める回をやり直しますか？", "no stop was sent; done again in a later stage2"
        if ask_yes("redo-" + rid, q):
            check_split_possible(ctx, store)  # before the record changes
            store.archive_attempt(rid, note)
        elif why == "no-stop" and NO_STOP_NOTE not in store.round(rid)["notes"]:
            store.round(rid)["notes"].append(NO_STOP_NOTE)
            store.save()
    if resolved(store.round(rid)):
        return
    if not stage1_had_runs(store, CURSOR_STAGE1):
        not_run(store, rid, "cursor-ide", 2, "Cursor (IDE) never started the probe in stage 1",
                "段 1 で、Cursor（IDE）は probe を一度も起動しませんでした")
        return
    # Both cursor.jsonl and cursor-agent.jsonl there (not split): stop before Cursor opens,
    # as a stage 1 redo does, rather than add the stop round's records to the mixed file.
    check_split_possible(ctx, store)
    store.new_round(rid, "cursor-ide", 2)
    store.save()
    split_cursor_agent_log(ctx, store, rid, "§4.7: Cursor を開き直す前に、cursor-agent の記録を分けます",
                           strict=True)

    def inline():
        wait_enter("gui-ready", "Cursor で probe と probe-notype が接続済みと出たら、Enter を押してください")
        new_session(ctx, store, rid, "cursor-ide", "normal", store.round(rid)["steps"][-1])
        stop_steps(ctx, inline=True)
        s = close_session(ctx, store, rid)
        if s and s.get("status") == "reopen":
            say("§4.7 の 7 の (a): Cursor を開き直し、その probe を SIGKILL で止めます。")
            wait_enter("gui-quit", "Cursor を（アプリごと）終了してから、Enter を押してください")
            wait_no_stop_helper(ctx)  # before the list of probes already running
            rec = store.round(rid)
            rec["steps"][-1]["ended"] = iso(now_utc())
            rec["steps"].append(launch_record(ctx, store, "cursor-ide", [], {},
                                              command="Cursor: File > Open Folder > %s (again)" % ctx.check))
            rec["steps"][-1]["note"] = "opened again for SIGKILL (section 4.7 step 7 (a))"
            store.save()
            wait_enter("gui-reopen", "Cursor のエディタのウィンドウでフォルダをもう一度開き、probe と probe-notype が"
                       "接続済みと出たら、Enter を押してください")
            new_session(ctx, store, rid, "cursor-ide", "sigkill-first", rec["steps"][-1])
            stop_steps(ctx, inline=True)
            close_session(ctx, store, rid)

    gui_round_until(ctx, store, rid, 2, CURSOR_WINDOW_LINES + [
        "Cursor ですること（§4.3 の 2〜4、その後に §4.7）:",
        "1. エディタのウィンドウの File > Open Folder で、上のフォルダを開きます。聞かれたら trust を許可します。",
        "   MCP server の一覧（左のサイドバーの Customize の MCPs、または Cursor Settings の Tools & MCP の",
        "   はずです）で、probe と probe-notype が有効なことを確かめます（この2つだけ）。プロンプトは送りません。",
        "   一覧に probe も probe-notype も出ないときは、Cursor を終了せずに、エディタのウィンドウで",
        "   このフォルダを開いているかを確かめます。",
        "2. このターミナルに戻ります。§4.7 の止める手順は、ここで進めます。手順が「止める手順が済みました」",
        "   と出るまで、Cursor を終了しないでください。",
    ], inline=inline, stop_round=True)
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


D2_NO_DISCOVER = "no server started with server/discover in round D (section 4.7): D2 is not run"
# The plan keeps the English reason (it goes to the report); the user reads this.
D2_REASONS_JA = {D2_NO_DISCOVER: "D の回で、server/discover から始まった server はありません（§4.7）。"
                                 "D2 は行いません"}


def plan_claude_d(ctx, s):
    """Section 4.7, the preface of D2: decide from D's first messages, not from labels."""
    since = parse_iso(s["since"])
    runs = first_runs(blocks_between(ctx, ctx.log(s["log"]), since, None))
    head("D の回: server ごとの first message（§4.7、D2 の前置き）")
    for b in runs:
        say("%-20s %s" % (b["label"], first_message(b)))
    disc = [b["label"] for b in runs if starts_discover(b)]
    plan = {"stopped_labels": [], "controls": []}
    if not disc:
        plan.update(first="claude-code", kill_candidates=None, sigkill_allowed=True, d2_run=False,
                    d2_reason=D2_NO_DISCOVER)
        say("server/discover から始まった server はありません。D2 は行いません（§4.7）。")
        return plan
    if "claude-code" in disc:
        first = "claude-code"
    else:
        first = ask_choice("d-first", "最初に止める server（SIGTERM）はどれですか？", [(x, x) for x in disc])
    rest = [x for x in disc if x != first]
    plan.update(first=first, d2_run=True)
    if not rest:
        plan.update(kill_candidates=[], sigkill_allowed=False,
                    d2_note="only one server started with server/discover: D2 cannot tell the cause")
        say("server/discover から始まったのは %s だけです。これを止めます。D2 からは原因を言えません。" % first)
    elif len(rest) == 1:
        plan.update(kill_candidates=[], sigkill_allowed=False, controls=rest)
        say("server/discover から始まった server は2つです。%s を止め、%s は対照として残します。"
            % (first, rest[0]))
        say("SIGKILL は試しません（§4.7 の 7 の (a) を省きます）。")
    else:
        say("最初に %s を止めます。起動し直さなければ、2つ目を SIGKILL で止めます。" % first)
        say("残りの1つは対照として残します。claude-code 32022 は「2025-11-25 だけに対応」の data を")
        say("返すので、すでに省かれている見込みがいちばん高い server かもしれません（§4.7）。")
        say("label と /mcp の server の対応: %s。止めるのは、その server の probe のプロセスだけで、"
            % "、".join("%s = %s" % (x, label_to_server(x)) for x in [first] + rest))
        say("Claude Code 本体は止めません。「対照」は、止めずに残して、止めた server と D2 で比べる server です。")
        kill = ask_choice("d-kill", "SIGKILL で止めてよいのはどれですか（もう一方は対照）？",
                          [(x, "%s（/mcp では %s）" % (x, label_to_server(x))) for x in rest])
        plan.update(kill_candidates=[kill], sigkill_allowed=True, controls=[x for x in rest if x != kill])
    return plan


def stop_steps(ctx, inline=False):
    """Section 4.7, the manual stop: steps 1-7, and (b). Records into the session file."""
    s = read_session(ctx)
    if not s or s.get("status") not in ("waiting", "running"):
        say("いま行う止める手順はありません（それを待っている host の回がありません）。")
        return
    s["status"] = "running"
    write_session(ctx, s)
    host = s["host"]
    head("§4.7 の手で止める回: %s（ログ %s）" % (HOSTS[host]["title"], s["log"]))
    say("host は閉じないでください。host は、案内があるときだけ見ます。")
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
                act("この host の probe は、ほかに動いていません。いま host を閉じてください（1つ目のターミナルで）。")
                act("host はそこでもう一度起動します。SIGKILL のために、この手順をもう一度実行します。")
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
        say("止める手順が済みました。")
    else:
        act("済みました。1つ目のターミナルに戻って、host を閉じてください（%s）。"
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
        say("この回で %d 回止めても、まだ起動し直します。5 回以上です（§4.7 の 7）。" % total)
        return None
    if total >= MAX_STOPS:
        add_note(s, "the limit of %d stops for this round was reached" % MAX_STOPS)
        say("この回で %d 回止めました。上限なので、これ以上は送りません。" % total)
        return None
    if not stops:
        return plan["first"], first_sig
    last = stops[-1]
    if last["restarted"]:
        say("host が起動し直しました。7: 新しい probe を SIGKILL で止めます。")
        return last["label"], "KILL"
    if first_sig == "KILL" or any(r["signal"] == "KILL" for r in stops):
        return None
    if not plan["sigkill_allowed"]:
        add_note(s, "step 7 (a) left out (section 4.7: exactly two servers started with "
                    "server/discover)" if s["host"] == "claude" else "step 7 (a) left out")
        return None
    other = pick_other(ctx, s, plan)
    if other:
        say("7 の (a): %s を SIGKILL で止めます。" % other)
        return other, "KILL"
    if s["host"] == "claude":
        add_note(s, "step 7 (a): no other probe to stop with SIGKILL; Claude Code is not opened "
                    "again (the order of section 1.1)")
        say("SIGKILL で止める probe は、ほかにありません。Claude Code は開き直しません。")
        return None
    return "reopen"


def resume_stops(ctx, s):
    """A helper that was interrupted: show the stops sent before, and settle a send whose
    result was not saved (the probe still running means the signal was not sent)."""
    if not s["stops"]:
        return
    head("続きから: この回でこれまでに止めたもの（%d 回。上限 %d 回）"
         % (s.get("prior_stops", 0) + len(s["stops"]), MAX_STOPS))
    for r in s["stops"]:
        say("  %s、pid %d（%s）へ SIG%s%s" % (r["at"], r["pid"], r["label"], r["signal"],
                                           "" if "restarted" in r else "  （見届けていません）"))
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
    say("SIG%s が %d に届いたかは分かりません。もう一度は送らず、止める手順はここで終わります。"
        % (last["signal"], last["pid"]))
    write_session(ctx, s)


def round_processes(ctx, s):
    """The probes of this BASE that started after this host's launch (the candidates)."""
    return [p for p in probe_processes(ctx) if not excluded(s, p)]


def show_processes(ctx, s, want=None):
    """want: the label to stop now; its row is marked, so that the pid typed is from that row."""
    allp = probe_processes(ctx)
    procs = [p for p in allp if not excluded(s, p)]
    if not procs:
        say("この回の probe は動いていません（pgrep なら何も出ません）。")
    for p in procs:
        mine = " （この host）" if p["log"] == s["log"] else ""
        if want is not None and p["label"] == want and p["log"] == s["log"]:
            mine += "  <- いま止めるのは、この行"
        say("  pid %-7d label %-22s log %s%s" % (p["pid"], p["label"], p["log"], mine))
    for p in allp:
        if excluded(s, p):
            say("  起動の前からの残りで、止める相手にしません: pid %d (%s)" % (p["pid"], p["label"]))
    return procs


def stop_one(ctx, s, label, sig):
    """Steps 1-3: list the probes, the user types the pid, send only to a probe."""
    while True:
        head("止める: %s を SIG%s で（1〜3）" % (label, sig))
        procs = show_processes(ctx, s, want=label)
        # Only the rows of this label can be sent to: with none (another label running only),
        # the pid question could never be answered, so the skip is offered then too.
        if not [p for p in procs if p["label"] == label and p["log"] == s["log"]]:
            c = ask_choice("no-probe", "label %r の probe が動いていません（止めるものがありません）。どうしますか？"
                           % label, [("again", "もう一度一覧にする"),
                                     ("skip", "この止める手順を飛ばす（何も動いていなかったと記録する）")])
            if c == "skip":
                s["notes"].append("no probe was running when %s was to be stopped" % label
                                  if not procs else "no probe of the label %s was running when it was to be "
                                  "stopped (only other labels)" % label)
                return None
            continue
        # The pid of the row of this label (marked above), not of a candidate chosen before.
        text = normalize_answer(ask_text(
            "pid", "上の一覧で、label が %r の行（<- の行）の pid を入力してください（空なら、もう一度一覧にします）"
            % label))
        if not text:
            continue
        if not text.isdigit() or int(text) not in [p["pid"] for p in procs]:
            say("送っていません: %s は一覧にありません" % text)
            continue
        pid = int(text)
        p = [x for x in procs if x["pid"] == pid][0]
        if p["label"] != label or p["log"] != s["log"]:
            say("送っていません: pid %d は label %r、ログ %s です。この手順で止めるのは、%s の label %r だけです"
                % (pid, p["label"], p["log"], s["log"], label))
            continue
        # Saved before the signal, so that an interrupted helper does not send it twice.
        t = now_utc()
        rec = {"label": label, "pid": pid, "signal": sig, "at": iso(t), "state": "sending"}
        s["stops"].append(rec)
        write_session(ctx, s)
        if not send_signal(ctx, pid, sig, label=label, log=s["log"]):
            s["stops"].pop()
            write_session(ctx, s)
            say("送っていません: %d は、もう、この BASE の label %r の動いている probe ではありません" % (pid, label))
            continue
        rec["state"] = "sent"
        write_session(ctx, s)
        say("%s に、%d へ SIG%s を送りました" % (iso(t), pid, sig))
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
    say("止めた run: exit: %s" % rec.get("exit_line", "（見つかりません）"))
    if new:
        b = new[0]
        gap = (parse_iso(b["time"]) - t).total_seconds()
        rec["restart"] = {"run": b["run"], "seconds_after_stop": round(gap, 3),
                          "previous run": b["fields"].get("previous run", ""),
                          "messages": b["fields"].get("messages", "")}
        say("同じ label の新しい run: %s（止めてから %.1f 秒後）" % (b["run"], gap))
        say("    previous run: %s" % rec["restart"]["previous run"])
        say("    messages:     %s" % rec["restart"]["messages"])
    show_processes(ctx, s)
    return new


def pause(ctx):
    say("%d 秒待ちます。host には触らないでください。" % ctx.wait_s)
    time.sleep(ctx.wait_s)


WATCH_STAGES = [("wait-1", "the first wait"), ("wait-2", "the second wait"),
                 ("screen", "the look at the screen"), ("after-screen", "the wait after the screen"),
                 ("model", "the optional model call")]


def watch(ctx, s, rec):
    """Steps 4-6. Each stage is saved when done (rec["watch"]), with the stage where a new
    run was first seen (rec["found_in"]); a resumed helper goes on with the stages left."""
    w = rec.setdefault("watch", {})
    head("4〜6: host は起動し直したか")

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
        rec["screen"] = ask_choice("screen", "5: host の画面を見ます。止めた server の行だけを見ます"
                                   "（操作しない。ほかの server は開かない。Codex は /mcp を開くと設定の全部の"
                                   " server を短く起動し、この後の確かめで新しい run と数えられることがあります。"
                                   "/mcp を開いたら、回の終わりの「ほかに見たこと」の問いにそう書きます）。どう出ていますか:", [
                                       ("failed", "失敗 / エラー"), ("disconnected", "切断"),
                                       ("reconnecting", "再接続中 / 起動し直し中"),
                                       ("connected", "まだ接続済み"), ("gone", "server が出ていない"),
                                       ("other", "そのほか")])
        rec["screen_note"] = ask_text("screen-note", "画面に出たメッセージ（なければ空）")
        w["screen"] = "answered"
        write_session(ctx, s)
    if "found_in" not in rec and "after-screen" not in w:
        pause(ctx)
        observe("after-screen")
    if "found_in" not in rec and "model" not in w:
        rec["model_call"] = ask_yes("model-call", "6（任意。モデルを呼びます）: host に「call the tool named "
                                    "probe_ping」と送ってから、もう一度確かめますか？")
        if rec["model_call"]:
            wait_enter("model-call-sent", "host で送り、答えを待ってから、Enter を押してください")
            pause(ctx)
            observe("model")
        else:
            w["model"] = "not done"
            write_session(ctx, s)
    rec["restarted"] = "found_in" in rec
    write_session(ctx, s)
    if not rec["restarted"]:
        say("起動し直しませんでした（§4.7 の待ちの範囲で）。Cursor（IDE）は、止めてから約 300 秒後に"
            "起動し直したことがあります（2026-12-06。§9）。この待ちでは捉えません。")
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
    return ask_choice("kill-which", "動いている probe のうち、SIGKILL で止めるのはどれですか？", [(x, x) for x in running])


def user_restore(ctx, s):
    """Step 7 (b): can the user bring the stopped server back from the host?"""
    gone = [r for r in s["stops"] if not r.get("restarted") and r.get("state") != "unknown"]
    if not gone:
        return
    labels = sorted(set(r["label"] for r in gone))
    servers = ", ".join(label_to_server(x) for x in labels)
    head("7 の (b): host から戻せるか")
    say("%s についてだけ: host に起動し直す操作（再接続、無効と有効の切り替えなど）があれば、" % servers)
    say("それだけを行います。ほかの server は、選ばない、切り替えないでください（自分の server が")
    say("op を呼んだり、コンテナを起動したりしえます）。")
    c = ask_choice("restore", "どうなりましたか？", [
        ("done", "その操作を見つけて、行った"), ("none", "その操作は見つからなかった"),
        ("skip", "試していない")])
    r = {"servers": servers, "result": c}
    if c == "done":
        r["how"] = ask_text("restore-how", "操作の名前と場所")
        pause(ctx)
        found = []
        for label in labels:
            # Counted from the last stop of that label: the operation came after it,
            # and before the user typed its name.
            last = max(parse_iso(x["at"]) for x in gone if x["label"] == label)
            found += ["%s (%s)" % (b["run"], label) for b in new_runs(ctx, s, label, last)]
        r["new_runs"] = found
        say("%s を最後に止めた後の新しい run: %s" % (", ".join(labels), ", ".join(found) or "なし"))
    s["restore"] = r


def stop_command(ctx):
    check_paths(ctx)
    store = Store.load(ctx)
    if not store:
        raise Abort("%s には、この手順の記録がありません" % ctx.base)
    # The helper joins a running round only: stage 2 holds the BASE lock meanwhile.
    if not lock_is_held(ctx, LOCK_NAME):
        raise Abort("%s で実行中の段はありません。止める手順は、段 2 が案内したときだけ起動してください"
                    % ctx.base)
    take_lock(ctx, STOP_LOCK_NAME, "止める手順は、別のターミナルですでに動いています")
    s = read_session(ctx)
    # The session is made when the host starts: before that (stage 2 waiting for Enter),
    # there is nothing to join.
    if not s or s.get("status") not in ("waiting", "running"):
        raise Abort("いま止める手順を待っている段 2 の host はありません（host を開いてから"
                    "起動してください）")
    if s.get("host") == "cursor-ide":
        say("Cursor（IDE）の止める手順は、1つ目のターミナルで進めます。ここですることはありません。")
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
    taken = "%s (taken at %s UTC, before a round, not at its launch)" % (
        h.get("version"), (h.get("version_at") or "?")[:19]) if h.get("version") else "(not taken)"
    if not any(run_clients(store.round(r)) for r in rids if store.round(r)):
        lines.append("  1  version: %s" % taken)
    for rid in rids:
        rec = store.round(rid)
        if not rec:
            continue
        for i, a in enumerate(rec.get("attempts", [])):
            lines.append("  -- round %s, attempt %d of %d: %s; done again at %s UTC (%s)" % (
                rid, i + 1, len(rec["attempts"]) + 1, a["status"], a.get("redone_at", "?")[:19],
                a.get("redone_why", "")))
            for note in a.get("notes", []):
                lines.append("     note: %s" % note)
            if a["status"] != "not-run":
                lines.append("     launched %s, ended %s; runs: %d; seen: %s" % (
                    (a.get("launched_at") or "-")[:19], (a.get("ended_at") or "-")[:19], len(a.get("runs", [])),
                    ", ".join("%s=%s" % kv for kv in sorted(a.get("answers", {}).items())) or "-"))
                for s in a.get("stop_sessions", []):
                    lines += stop_section(s)
        lines.append("  -- round %s: %s%s" % (rid, rec["status"], (", attempt %d of %d" % (
            len(rec["attempts"]) + 1, len(rec["attempts"]) + 1)) if rec.get("attempts") else ""))
        for note in rec["notes"]:
            lines.append("     note: %s" % note)
        if rec["status"] == "not-run":
            continue
        runs = rec["runs"]
        clients = run_clients(rec)
        if clients:
            lines.append("  1  version: client %s (the client line of this round's runs); taken earlier: %s"
                         % (", ".join(clients), taken))
        elif any(run_clients(store.round(r)) for r in rids if store.round(r)):
            lines.append("  1  version: %s" % taken)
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
        # ensure_ascii=False: a typed answer (maybe Japanese) stays readable in the report.
        lines.append("     7 (b): %s" % json.dumps(s["restore"], sort_keys=True, ensure_ascii=False))
    for n in s.get("notes", []):
        lines.append("     note: %s" % n)
    return lines


def round_attempts(rid, rec):
    """(name, record) of a round's earlier attempts (kept when it was done again), then of
    the round as it is now; the names are "rid #1", "rid #2" ... when there are attempts."""
    att = rec.get("attempts", [])
    if not att:
        return [(rid, rec)]
    return [("%s #%d" % (rid, i + 1), a) for i, a in enumerate(att)] + [("%s #%d" % (rid, len(att) + 1), rec)]


def run_clients(rec, run_ids=None):
    """The client lines (clientInfo, as the probe recorded it) of a round's runs: what the
    host reported at the launch itself, unlike the version taken at the start of the stage."""
    return sorted(set(b["fields"].get("client", "") for b in rec.get("runs", [])
                      if run_ids is None or b["run"] in run_ids) - {""})


def launch_lines(name, rec):
    """Section 6.1, the launches of one round (or one attempt of it)."""
    out = []
    if rec.get("redone_at"):
        out.append("  %-24s %s; done again at %s UTC (%s)" % (
            name, rec["status"], rec["redone_at"][:19], rec.get("redone_why", "")))
    if not rec.get("steps"):
        out.append("  %-24s %s (no launch)" % (name, rec["status"]))
    for st in rec.get("steps", []):
        out.append("  %-24s %s  %s" % (name, st.get("started", "")[:19], st["command"]))
        taken = st.get("host_version", "(not recorded)")
        clients = run_clients(rec, st.get("runs", []))
        version = ("client %s (the client line of its runs); taken earlier: %s" % (", ".join(clients), taken)
                   if clients else taken)
        out.append("  %-24s   version: %s; servers: %s; exit code: %s" % (
            "", version, ", ".join(st.get("servers", [])) or "-", st.get("exit_code", "-")))
        out.append("  %-24s   runs: %s%s" % ("", ", ".join(st.get("runs", [])) or "(none)",
                                            "; " + st["note"] if st.get("note") else ""))
        if st.get("probes_before"):
            out.append("  %-24s   probes already running before this launch (not targets): %s" % (
                "", ", ".join("pid %d (%s)" % (p["pid"], p["label"]) for p in st["probes_before"])))
    return out


def write_report(ctx, store, stage):
    rids_by_host = {
        1: {"claude": ["claude-A", "claude-B"], "codex": ["codex", "codex-prompt", "codex-variants"],
            "cursor-ide": ["cursor-ide", "cursor-ide-variants"],
            "cursor-agent": ["cursor-agent", "cursor-agent-interactive"]},
        2: {"claude": ["claude-B-redo", "claude-D", "claude-D2"], "codex": ["codex-stop"],
            "cursor-ide": ["cursor-ide-stop"], "cursor-agent": []},
    }[stage]
    title = "the minimal round" if stage == 1 else "the follow-up round"
    out = ["mcp-host-probe walkthrough, stage %d (%s of docs/dev/host-protocol-probe/ section 1.1)" % (stage, title),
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
            for name, r in round_attempts(rid, rec):
                out += launch_lines(name, r)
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
            if not rec:
                continue
            # The earlier attempts of a round done again too, each under its own name.
            for name, r in round_attempts(rid, rec):
                if not r.get("runs"):
                    continue
                out.append("")
                out.append("--- %s (%s) ---" % (name, r.get("log", "")))
                for blk in r["runs"]:
                    out += blk["lines"] + [""]
    text = make_redactor(ctx, store)("\n".join(out) + "\n")
    os.makedirs(ctx.report_dir, exist_ok=True)
    path = report_path(ctx, stage)
    with open(path + ".tmp", "w", encoding="utf-8") as f:
        f.write(text)
    os.replace(path + ".tmp", path)


# ------------------------------------------------------------ status, cleanup

def status(ctx):
    store = Store.load(ctx)
    if not store:
        say("%s には、この手順の記録がありません。始めるには: %s" % (ctx.base, ctx.command_line("stage1")))
        return
    head("%s の回" % ctx.base)
    for rid in STAGE1_ROUNDS + ["codex-prompt", "cursor-agent-interactive", "claude-B-redo"] + STAGE2_ROUNDS:
        rec = store.round(rid)
        if rec:
            att = rec.get("attempts", [])
            say("%-26s %-9s %s%s" % (rid, rec["status"], rec.get("launched_at", ""),
                                     "（前の試み %d 回。報告に残っています）" % len(att) if att else ""))
            if rec["status"] == "done" and not rec["runs"] and rec["host"] == "cursor-ide":
                say("%-26s (起動 0 回: Cursor は probe を一度も起動しませんでした)" % "")
    say("段 1: %s" % (store.data.get("stage1_done") or "済んでいません"))
    say("段 2: %s" % (store.data.get("stage2_done") or "済んでいません"))
    if store.data.get("stage1_done") and cursor_redo_candidate(store):
        say("Cursor（IDE）の回（%s）は、やり直せます: %s"
            % (cursor_redo_candidate(store), ctx.command_line("stage1")))
    cs = store.round("codex-stop")
    if unstopped(cs) or (cs and cs["status"] == "launched" and not stops_sent(cs)):
        say("Codex の止める回（止めた回数 0、または途中で止まった回）は、やり直せます: %s" % ctx.command_line("stage2"))
    why = cursor_stop_again(store) if store.data.get("stage1_done") else None
    if why:
        say("Cursor（IDE）の止める回は、%s: %s" % ("行えます" if why == "not-run" else "やり直せます",
                                              ctx.command_line("stage2")))
    print_d_deadline(store)


CLEANUP_LINES = {
    "claude": ["Claude Code: 自分のターミナルで、自分で実行します:  cd \"%(check)s\" && claude mcp reset-project-choices",
               "  （承認の選択を戻します）。~/.claude.json の trust の記録と、「7 日間省く」状態は残ります。",
               "  trust の記録を消すなら、~/.claude.json を自分で編集します。"],
    "codex": ["Codex: ~/.codex/config.toml に projects.\"%(check)s\" の項目があれば、自分で消します。"],
    "cursor-ide": ["Cursor (IDE): BASE を消す前に、MCP の一覧で、probe で始まる server をすべて無効にし、",
                   "  最近開いたフォルダの一覧から、確認用のフォルダを外します。"],
    "cursor-agent": ["cursor-agent: 承認を取り消す方法は、ドキュメントにありません。agent mcp disable <name>（probe、",
                     "  probe-notype、変種）は、読み込まないようにするだけです。BASE を消すなら、要りません。"],
}


def cleanup(ctx):
    check_paths(ctx)
    if not os.path.lexists(ctx.base):
        say("%s はありません。消すものはありません。" % ctx.base)
        return
    store = lock_and_load(ctx)
    if not store:
        raise Abort("%s には、このスクリプトの状態がありません。消しません" % ctx.base)
    take_lock(ctx, STOP_LOCK_NAME, "止める手順が、別のターミナルで動いています。先に閉じてください")
    check_removable(ctx.base, ctx.home, ctx.state_path)
    head("§7 の 1: host が残したもの（自分で行います。このスクリプトは触りません）")
    for key in HOST_ORDER:
        if used(store, key):
            for line in CLEANUP_LINES[key]:
                say(line % {"check": ctx.check})
    wait_enter("cleanup-hosts", "先にこれらを行って（または飛ばして）、Enter を押してください")
    head("§7 の 2: host をすべて閉じます。probe が1つも動いていないことを確かめます")
    while True:
        procs = probe_processes(ctx)
        if not procs:
            say("probe は動いていません。")
            break
        for p in procs:
            say("  pid %-7d label %-22s log %s" % (p["pid"], p["label"], p["log"]))
        c = ask_choice("leftover", "probe が動いています。どうしますか？", [
            ("again", "host を閉じた。もう一度一覧にする"),
            ("term", "これらの probe に SIGTERM を送る（probe serve のプロセスだけ）"),
            ("quit", "ここでやめる")])
        if c == "quit":
            raise Abort("BASE は消していません")
        if c == "term":
            for p in procs:
                if re.search(r"linger(60|2)$", p["label"]):
                    say("pid %d は --linger の probe です。送りません（§7）" % p["pid"])
                    continue
                ok = send_signal(ctx, p["pid"], "TERM", label=p["label"], log=p["log"])
                say("%d への SIGTERM: %s" % (p["pid"], "送りました" if ok else "送っていません"))
            time.sleep(1)
    say("報告は %s に残ります" % ctx.report_dir)
    if normalize_answer(ask_text("delete-base", "%s とその中身をすべて消すなら、DELETE と入力してください"
                                 % ctx.base)) != "DELETE":
        say("BASE は消していません。")
        return
    real = check_removable(ctx.base, ctx.home, ctx.state_path)
    os.chdir(ctx.home)
    shutil.rmtree(real)
    say("%s を消しました" % ctx.base)


# -------------------------------------------------------------------------- main

def utf8_streams():
    """The guidance is Japanese: print and read UTF-8 whatever the locale (a typed answer
    that is not UTF-8 is read with U+FFFD in place, and the state and the reports stay
    valid UTF-8). Only this process's streams change; the hosts still get the
    terminal's environment unchanged."""
    for f, errors in ((sys.stdout, "backslashreplace"), (sys.stderr, "backslashreplace"),
                      (sys.stdin, "replace")):
        if hasattr(f, "reconfigure"):
            f.reconfigure(encoding="utf-8", errors=errors)


def main():
    utf8_streams()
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
        sys.stderr.write("%s このターミナルの環境を読めませんでした（run.sh からの終わりの印がありません）。"
                         "何も起動していません\n" % TAG)
        return 1
    if pairs is None:
        sys.stderr.write("%s run.sh から起動してください\n" % TAG)
        return 2
    if not (sys.stdin.isatty() and sys.stdout.isatty()):
        sys.stderr.write("%s stdin と stdout が端末ではありません。何も起動していません\n" % TAG)
        return 1
    commands = {"stage1": stage1, "stage2": stage2, "stop": stop_command, "status": status,
                "cleanup": cleanup}
    if a.command not in commands:
        sys.stderr.write("%s 知らないコマンドです: %r（stage1、stage2、stop、status、cleanup）\n" % (TAG, a.command))
        return 64
    try:
        ctx = Ctx(a, pairs)
        if ctx.sim:
            say("模擬: 模擬の host %s、BASE %s" % (ctx.sim_host, ctx.base))
        commands[a.command](ctx)
    except Abort as e:
        say("止まりました: %s" % e)
        return 1
    except KeyboardInterrupt:
        print()
        say("中断しました。同じコマンドをもう一度実行すると、ここから続けられます。")
        return 130
    return 0


if __name__ == "__main__":
    sys.exit(main())
