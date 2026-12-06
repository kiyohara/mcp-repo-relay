#!/usr/bin/env python3
"""A mock MCP host for the simulation of the host probe steps (sim.py).

usage: simhost.sh --as claude|codex|cursor-ide|cursor-agent [host arguments]

walk.py (in the simulation) starts simhost.sh, which runs this, by absolute
path, in place of a real
host, in the check folder. It reads the config file of that host there,
starts each server (the probe) as a child, sends a fixed handshake, and stays
open until "/exit" is typed (or, for Cursor (IDE), which sim.py starts itself,
until a file appears). It never runs a real host.

The behaviour comes from the scenario file named by MCP_HOST_PROBE_SIM_SCENARIO
(written by sim.py). Per host, a list of behaviours is used one per start that
starts servers (the last one repeats):
  start     start the servers at all (default true)
  first     "initialize" or "discover" (default "initialize")
  first_by  {server name: "initialize" | "discover"} overrides "first"
  noreturn  error codes after which the host does not send initialize
            (true: after any code; default: none)
  restart   how many times to start a server again when it ends while the
            host is open (default 0)
The variable itself is not passed on to the servers.
"""
import json
import os
import re
import subprocess
import sys
import threading
import time

SCENARIO_VAR = "MCP_HOST_PROBE_SIM_SCENARIO"


def load_scenario():
    path = os.environ.get(SCENARIO_VAR)
    if not path:
        return {}
    with open(path) as f:
        return json.load(f)


def next_behaviour(scn, key):
    seq = scn.get("hosts", {}).get(key) or [{}]
    d = scn.get("dir")
    n = 0
    if d:
        p = os.path.join(d, "count-%s" % key)
        if os.path.exists(p):
            with open(p) as f:
                n = int(f.read().strip() or "0")
        with open(p, "w") as f:
            f.write(str(n + 1))
    return seq[min(n, len(seq) - 1)], n


def parse_toml_servers(text):
    """Enough of TOML for the config of section 3.3 and 4.2."""
    servers, cur = {}, None
    lines = text.splitlines()
    i = 0
    while i < len(lines):
        line = lines[i].strip()
        i += 1
        m = re.match(r"^\[mcp_servers\.([A-Za-z0-9_-]+)\]$", line)
        if m:
            cur = servers.setdefault(m.group(1), {"args": []})
            continue
        if cur is None or not line:
            continue
        m = re.match(r"^command\s*=\s*\"((?:[^\"\\]|\\.)*)\"$", line)
        if m:
            cur["command"] = re.sub(r"\\(.)", r"\1", m.group(1))
            continue
        if line.startswith("args"):
            buf = line
            while buf.count("[") > buf.count("]") and i < len(lines):
                buf += " " + lines[i].strip()
                i += 1
            body = buf.split("=", 1)[1]
            for dq, sq in re.findall(r"\"((?:[^\"\\]|\\.)*)\"|'([^']*)'", body):
                cur["args"].append(sq if sq else re.sub(r"\\(.)", r"\1", dq))
    return servers


def read_servers(key):
    if key == "claude":
        with open(".mcp.json") as f:
            return json.load(f)["mcpServers"]
    if key == "codex":
        with open(os.path.join(".codex", "config.toml")) as f:
            return parse_toml_servers(f.read())
    with open(os.path.join(".cursor", "mcp.json")) as f:
        return json.load(f)["mcpServers"]


class Server:
    def __init__(self, host, name, spec, behaviour):
        self.host, self.name, self.spec, self.b = host, name, spec, behaviour
        self.restarts = int(behaviour.get("restart", 0))
        self.proc = None
        self.closing = False

    def start(self):
        env = dict(os.environ)
        env.pop(SCENARIO_VAR, None)
        env.update(self.b.get("server_env", {}))  # e.g. another account's HOME (redaction test)
        self.proc = subprocess.Popen([self.spec["command"]] + list(self.spec.get("args", [])),
                                     stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                                     stderr=subprocess.PIPE, env=env)
        threading.Thread(target=self.proc.stderr.read, daemon=True).start()
        self.handshake()
        threading.Thread(target=self.watch, daemon=True).start()

    def send(self, msg):
        try:
            self.proc.stdin.write((json.dumps(msg) + "\n").encode())
            self.proc.stdin.flush()
            return True
        except (BrokenPipeError, ValueError):
            return False

    def reply(self, want_id):
        while True:
            line = self.proc.stdout.readline()
            if not line:
                return None
            try:
                m = json.loads(line)
            except ValueError:
                continue
            if m.get("id") == want_id:
                return m

    def handshake(self):
        first = self.b.get("first_by", {}).get(self.name, self.b.get("first", "initialize"))
        if first == "discover":
            self.send({"jsonrpc": "2.0", "id": 1, "method": "server/discover",
                       "params": {"_meta": {"io.modelcontextprotocol/protocolVersion": "2026-07-28"}}})
            r = self.reply(1)
            code = ((r or {}).get("error") or {}).get("code")
            noreturn = self.b.get("noreturn", [])
            if r is None or noreturn is True or code in (noreturn or []):
                return
        self.send({"jsonrpc": "2.0", "id": 2, "method": "initialize",
                   "params": {"protocolVersion": "2025-11-25", "capabilities": {},
                              "clientInfo": {"name": "simhost-" + self.host, "version": "0.0.0"}}})
        if self.reply(2) is None:
            return
        self.send({"jsonrpc": "2.0", "method": "notifications/initialized"})
        self.send({"jsonrpc": "2.0", "id": 3, "method": "tools/list"})
        self.reply(3)

    def watch(self):
        p = self.proc
        p.wait()
        if self.closing or p is not self.proc:
            return
        if self.restarts > 0:
            self.restarts -= 1
            time.sleep(float(self.b.get("restart_delay", 0.5)))
            if not self.closing:
                self.start()

    def stop(self):
        self.closing = True
        if self.proc and self.proc.poll() is None:
            try:
                self.proc.stdin.close()
            except OSError:
                pass
            try:
                self.proc.wait(5)
            except subprocess.TimeoutExpired:
                self.proc.kill()
                self.proc.wait()


def main():
    argv = sys.argv[1:]
    if len(argv) < 2 or argv[0] != "--as":
        sys.stderr.write("usage: simhost.py --as KEY [args]\n")
        return 64
    key, args = argv[1], argv[2:]
    if args == ["--version"]:
        print("simhost-%s 0.0.0 (mock host)" % key)
        return 0
    hold_file = ready_file = None
    if key == "cursor-ide":
        hold_file, ready_file = args[0], args[1]
    scn = load_scenario()
    starts = True
    names = None
    hold = "tty" if key != "cursor-ide" else "file"
    if key == "cursor-agent":
        if args[:2] == ["mcp", "list"]:
            starts = False
        elif args[:2] == ["mcp", "list-tools"]:
            names, hold = [args[2]], "none"
    behaviour = next_behaviour(scn, key)[0] if starts else {}
    servers = []
    if starts and behaviour.get("start", True):
        for name, spec in read_servers(key).items():
            if names is None or name in names:
                servers.append(Server(key, name, spec, behaviour))
    for s in servers:
        s.start()
    if ready_file:
        open(ready_file, "w").close()
    if hold == "tty":
        print("simhost(%s): %d server(s) started; type /exit to quit" % (key, len(servers)), flush=True)
        while True:
            line = sys.stdin.readline()
            if not line or line.strip() == "/exit":
                break
    elif hold == "file":
        while not os.path.exists(hold_file):
            time.sleep(0.1)
    for s in servers:
        s.stop()
    print("simhost(%s): closed" % key, flush=True)
    return 0


if __name__ == "__main__":
    sys.exit(main())
