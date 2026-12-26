"""Start/stop a separate synthetic preview with a host-only, logged-in Codex CLI."""

import argparse
import fcntl
import http.client
import json
import os
from pathlib import Path
import secrets
import shutil
import signal
import socket
import subprocess
import sys
import time

from runtime import ALIAS, ROOT, Preview

sys.path.insert(0, str(ROOT / "scripts"))
from dist_config import IMAGES, distribution_compose

HERE = Path(__file__).resolve().parent

ENV = {k: v for k, v in os.environ.items() if not k.startswith(("ZH_", "COMPOSE_"))}


def compose(p):
    base = (
        distribution_compose()
        .replace("restart: unless-stopped", 'restart: "no"')
        .replace(
            "      ZH_PRIVATE_ADDR:",
            f"      ZH_SESSION_SUFFIX: _codex{p.port}\n      ZH_PRIVATE_ADDR:",
        )
        .replace(
            "      - projects:/projects\n",
            "      - projects:/projects\n      - ./platform:/platform:ro\n",
        )
    )
    bridge = f"""  gpt-demo:
    image: {IMAGES["APP"]}
    platform: linux/amd64
    pull_policy: never
    restart: "no"
    user: "{os.geteuid()}:{os.getegid()}"
    read_only: true
    cap_drop: [ALL]
    security_opt: ["no-new-privileges:true"]
    entrypoint: ["/demo/bridge"]
    command: []
    volumes:
      - ./bridge:/demo/bridge:ro
      - ./secrets/app.key:/demo/app.key:ro
      - ./secrets/worker.key:/demo/worker.key:ro
    ports: ["127.0.0.1:{p.worker_port}:8788"]
    networks: [front]
    mem_limit: 64m
    pids_limit: 48
"""
    return base.replace("services:\n", "services:\n" + bridge, 1)


def initialize(p):
    if p.path.resolve() != p.path or os.geteuid() == 0:
        raise SystemExit("Use an ordinary local user and private checkout")
    if not p.path.exists():
        for port in (p.port, p.worker_port):
            with socket.socket() as s:
                s.bind(("127.0.0.1", port))
        for args in (["ps", "-a"], ["volume", "ls"], ["network", "ls"]):
            records = subprocess.check_output(
                [
                    "docker",
                    *args,
                    "--filter",
                    f"label=com.docker.compose.project={p.name}",
                    "-q",
                ],
                env=ENV,
            )
            if records.strip():
                raise SystemExit(
                    "Demo project already exists under a different directory"
                )
        p.path.mkdir(mode=0o700, parents=True)
        for name in (
            "scripts/init.sh",
            "scripts/common.sh",
            "scripts/start.sh",
            "deploy/init.sql",
        ):
            target = p.path / name
            target.parent.mkdir(exist_ok=True)
            shutil.copy2(ROOT / name, target)
        subprocess.run(
            ["sh", "scripts/init.sh", "demo"], cwd=p.path, env=ENV, check=True
        )
        env = p.path / ".env"
        entries = (s.split("=", 1) for s in env.read_text().splitlines())
        env.write_text("".join(f"{k}={p.settings.get(k, v)}\n" for k, v in entries))
        for name in ("app.key", "worker.key"):
            (p.secrets / name).write_text(secrets.token_hex(32))
        (p.secrets / "services.json").write_text(
            json.dumps({"models": {ALIAS: p.service()}})
        )
        (p.path / "compose.yaml").write_text(compose(p))
    p.check()
    expected = compose(p)
    # The original loopback-only preview predates the network-mode setting.
    # Compare both generated templates exactly, leaving the saved file intact.
    previous = expected.replace(
        "      ZH_NETWORK_MODE: ${ZH_NETWORK_MODE:-intranet}\n", "", 1
    )
    saved = (p.path / "compose.yaml").read_text()
    if any(p.path.glob("*override.y*ml")) or saved not in (expected, previous):
        raise SystemExit("The isolated demo configuration was changed")


def build(p):
    if not (ROOT / "internal/ui/assets/index.html").exists():
        raise SystemExit("Build the UI first with make ui")
    for name, pkg in (("bridge", "codexdemo"), ("platform", "platform")):
        dest = p.path / (name + ".next")
        subprocess.run(
            [
                "go",
                "build",
                "-tags",
                "nomsgpack",
                "-trimpath",
                "-buildvcs=auto",
                "-ldflags=-s -w",
                "-o",
                str(dest),
                "./cmd/" + pkg,
            ],
            check=True,
            cwd=ROOT,
            env=dict(ENV, GOARCH="amd64", GOOS="linux", CGO_ENABLED="0"),
        )
        dest.chmod(0o755)
        dest.replace(p.path / name)


def worker_args(p):
    return [sys.executable, "-u", str(HERE / "worker.py"), "--port", str(p.port)]


def worker(p, start):
    with (p.path / "worker.pid").open("a+") as lock:
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            if start:
                return
            lock.seek(0)
            pid = int(lock.read())
            cmd = subprocess.check_output(
                ["ps", "-p", str(pid), "-o", "command="], text=True
            )
            if not cmd.strip().endswith(" " + " ".join(worker_args(p)[1:])):
                raise SystemExit("Unexpected worker identity")
            os.kill(pid, signal.SIGTERM)
            for _ in range(70):
                try:
                    fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
                    return
                except BlockingIOError:
                    time.sleep(0.1)
            raise SystemExit("The worker is still active")
    if not start:
        return
    with (p.path / "worker.log").open("ab") as logs:
        proc = subprocess.Popen(
            worker_args(p),
            cwd=p.path,
            env=ENV,
            stdin=subprocess.DEVNULL,
            stdout=logs,
            stderr=logs,
            start_new_session=True,
        )
    for _ in range(110):
        if proc.poll() is not None:
            raise SystemExit("Worker failed, check login and the private worker.log")
        with (p.path / "worker.pid").open() as check:
            try:
                fcntl.flock(check, fcntl.LOCK_EX | fcntl.LOCK_NB)
            except BlockingIOError:
                if check.read().strip() == str(proc.pid):
                    return
        time.sleep(0.1)
    proc.terminate()
    raise SystemExit("Worker did not become ready")


def wait_for_bridge(call):
    # The app probes services before the host worker has started. On restart
    # the existing model is not edited, so no configuration probe is queued.
    # Refresh the cached state via HEAD, without spending an inference.
    for attempt in range(4):
        if attempt:
            time.sleep(1)
        result = call("/ai/diagnostics", {})
        if any(
            item["kind"] == "model"
            and item["service"] == ALIAS
            and item["state"] in ("reachable", "ok")
            for item in result.get("items", [])
        ):
            return
    raise SystemExit("Codex bridge is not ready, check the private worker.log")


def register(p):
    cookie, csrf = "", ""

    def call(path, payload=None):
        nonlocal cookie, csrf
        h = http.client.HTTPConnection("127.0.0.1", p.port, timeout=20)
        try:
            h.request(
                "GET" if payload is None else "POST",
                "/api" + path,
                None if payload is None else json.dumps(payload).encode(),
                {
                    "Host": f"localhost:{p.port}",
                    "Cookie": cookie,
                    "Origin": p.origin,
                    "X-CSRF-Token": csrf,
                    "Content-Type": "application/json",
                },
            )
            response = h.getresponse()
            data = json.loads(response.read())
            if response.status == 409 and path == "/ai/diagnostics":
                # A startup/configuration probe is already in progress.
                return {}
            if response.status != 200:
                raise SystemExit(
                    f"Demo registration failed {path} HTTP {response.status}"
                )
            if raw := response.getheader("Set-Cookie"):
                cookie = raw.split(";")[0]
            csrf = data.get("csrf", csrf)
            return data
        finally:
            h.close()

    if not call("/info").get("demo"):
        raise SystemExit("Refusing a non-demo server")
    call("/login", {"login": "admin", "password": "", "demo": True})
    listing = call("/ai/models")
    if not any(x["alias"] == ALIAS for x in listing["providers"]):
        raise SystemExit("Demo provider unavailable")
    profile = next((m for m in listing["items"] if m["code"] == "gpt_codex_demo"), None)
    if not profile:
        profile = call(
            "/ai/models",
            {
                "code": "gpt_codex_demo",
                "name": "GPT · Codex 云端演示",
                "active": True,
                "note": "仅限合成数据，使用本机 Codex 登录的 ChatGPT 额度。",
                "provider": ALIAS,
            },
        )
    if not profile["active"] or profile["provider"] != ALIAS:
        raise SystemExit("The existing model configuration was changed")
    wait_for_bridge(call)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=("start", "status", "stop"))
    parser.add_argument("--port", type=int, default=8722)
    args = parser.parse_args()
    p = Preview(args.port)
    os.umask(0o077)
    if args.action == "start":
        initialize(p)
        if not (p.path / "platform").exists() or not (p.path / "bridge").exists():
            build(p)
        subprocess.run(["sh", "scripts/start.sh"], cwd=p.path, env=ENV, check=True)
        worker(p, True)
        register(p)
        print("仅供合成演示，选择 GPT 会使用 ChatGPT 账号额度", p.origin + "/teams")
    else:
        p.check()
        if args.action == "stop":
            worker(p, False)
        subprocess.run(
            ["docker", "compose", "stop" if args.action == "stop" else "ps"],
            cwd=p.path,
            env=ENV,
            check=True,
        )


if __name__ == "__main__":
    main()
