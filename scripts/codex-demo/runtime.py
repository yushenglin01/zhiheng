"""Only a private synthetic Compose preview may use this Codex adapter."""

import json
import os
import re
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
MODEL = "gpt-6.2-sol"
ALIAS = "codex_demo"


class Preview:
    def __init__(self, port):
        if not 8722 <= port <= 8729:
            raise ValueError("Use a dedicated demo port in 8722..8729")
        self.port = port
        self.worker_port = port + 10005
        self.origin = f"http://localhost:{port}"
        self.name = f"zhiheng-codex-demo-{port}"
        self.path = ROOT / ".local" / self.name
        self.secrets = self.path / "secrets"
        self.settings = {
            "ZH_MODE": "demo",
            "ZH_BIND": "127.0.0.1",
            "ZH_PUBLIC_URL": self.origin,
            "COMPOSE_PROJECT_NAME": self.name,
            "ZH_PORT": str(port),
            "ZH_BACK_PREFIX": f"172.29.{port - 8482}",
        }

    def service(self):
        return {
            "endpoint": "http://gpt-demo:8787/v1",
            "name": MODEL,
            "key": (self.secrets / "app.key").read_text(),
            "protocol": "openai",
            "concurrency": 1,
            "outputLimit": 1600,
            "contextLimit": 32768,
            "stream": False,
            "knowledgeAnswers": False,
        }

    def check(self):
        for folder in (self.path, self.secrets):
            if (
                not folder.is_dir()
                or folder.resolve() != folder
                or folder.stat().st_uid != os.geteuid()
                or folder.stat().st_mode & 0o077
            ):
                raise SystemExit("Use a private demo instance directory")
        for file in ("app.key", "worker.key"):
            p = self.secrets / file
            if (
                p.resolve() != p
                or not p.is_file()
                or p.stat().st_mode & 0o077
                or not re.fullmatch("[a-f0-9]{64}", p.read_text())
            ):
                raise SystemExit("Invalid demo pairing file")
        config = dict(
            s.split("=", 1)
            for s in (self.path / ".env").read_text().splitlines()
            if "=" in s
        )
        registered = json.loads((self.secrets / "services.json").read_text())
        if (
            not self.settings.items() <= config.items()
            or config.get("ZH_NETWORK_MODE", "intranet") != "intranet"
            or registered.get("models", {}).get(ALIAS) != self.service()
        ):
            raise SystemExit("Refusing a different or non-demo deployment")
