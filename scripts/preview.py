"""Run the developer preview in its own loopback-only Compose project.

Uses existing local images. No pulls, exports, release builds or live mounts.
"""

import os
import shutil
import socket
import subprocess
import sys

from dist_config import ROOT, distribution_compose

NAME = "zhiheng-preview-140"
PORT = 8725
ORIGIN = f"http://localhost:{PORT}"
DEST = ROOT / ".local" / "preview-1.4.0"
ENV = {k: v for k, v in os.environ.items() if not k.startswith(("ZH_", "COMPOSE_"))}
SETTINGS = {
    "COMPOSE_PROJECT_NAME": NAME,
    "ZH_PORT": str(PORT),
    "ZH_MODE": "demo",
    "ZH_BIND": "127.0.0.1",
    "ZH_PUBLIC_URL": ORIGIN,
    "ZH_BACK_PREFIX": "172.29.221",
}


def ensure(condition, explanation="Unexpected preview directory or configuration"):
    if not condition:
        raise SystemExit(explanation)


def run(*args):
    return subprocess.run(args, cwd=DEST, env=ENV, check=True)


def local_compose():
    # Previews never opt into public networking. Keep existing preview templates valid.
    return distribution_compose().replace(
        "      ZH_NETWORK_MODE: ${ZH_NETWORK_MODE:-intranet}\n", ""
    ).replace("restart: unless-stopped", 'restart: "no"').replace(
        "      ZH_PRIVATE_ADDR:", "      ZH_SESSION_SUFFIX: _preview140\n      ZH_PRIVATE_ADDR:"
    )


def main(action):
    ensure(action in ("start", "stop", "status"), "usage: preview.py start|stop|status")
    ensure(DEST.resolve() == DEST)
    fresh = not DEST.exists()
    if fresh:
        ensure(action == "start", "Preview is not installed")
        for cmd in (["ps", "-a"], ["volume", "ls"], ["network", "ls"]):
            records = subprocess.check_output(
                ["docker", *cmd, "--filter", f"label=com.docker.compose.project={NAME}", "-q"],
                env=ENV,
            )
            ensure(not records.strip(), "The preview project already exists elsewhere")
        with socket.socket() as test:
            test.bind(("127.0.0.1", PORT))
        DEST.mkdir(parents=True, mode=0o700)
        for name in ("scripts/init.sh", "scripts/common.sh", "scripts/start.sh", "deploy/init.sql"):
            target = DEST / name
            target.parent.mkdir(exist_ok=True)
            shutil.copy2(ROOT / name, target)
        run("sh", "scripts/init.sh", "demo")
        config = DEST / ".env"
        lines = (s.split("=", 1) for s in config.read_text().splitlines())
        config.write_text("".join(f"{k}={SETTINGS.get(k, v)}\n" for k, v in lines))
        (DEST / "compose.yaml").write_text(local_compose())
    for name in (".env", "secrets/services.json", "compose.yaml", "deploy/init.sql", "scripts/common.sh", "scripts/start.sh"):
        path = DEST / name
        ensure(path.resolve() == path and path.is_file())
    ensure(not any(DEST.glob("*override.y*ml")))
    current = dict(s.split("=", 1) for s in (DEST / ".env").read_text().splitlines())
    ensure(SETTINGS.items() <= current.items())
    ensure((DEST / "secrets/services.json").read_text().strip() == "{}")
    ensure((DEST / "compose.yaml").read_text() == local_compose())
    if action == "start":
        run("sh", "scripts/start.sh")
    else:
        run("docker", "compose", "stop" if action == "stop" else "ps")


if __name__ == "__main__":
    main(sys.argv[1] if len(sys.argv) == 2 else "usage")
