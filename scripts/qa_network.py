"""Test public HTTPS and switching back, using only loopback and local images."""

import http.client
import json
import secrets
import shutil
import socket
import ssl
import subprocess
import tempfile
from pathlib import Path

from dist_config import ROOT, distribution_compose
from qa import ENV


def exercise(domain, san_type):
    if not __debug__:
        raise SystemExit("Run with assertions enabled")
    name = "zhiheng-network-" + secrets.token_hex(6)
    origin = "https://" + domain
    (ROOT / ".local").mkdir(exist_ok=True)
    with tempfile.TemporaryDirectory(dir=ROOT / ".local") as tmp:
        root = Path(tmp)

        def run(*args):
            return subprocess.check_output(args, cwd=root, env=ENV, text=True).strip()

        def dc(*args):
            return run("docker", "compose", "-p", name, *args)

        for file in ("scripts/init.sh", "scripts/start.sh", "scripts/common.sh", "deploy/init.sql"):
            (root / file).parent.mkdir(exist_ok=True)
            shutil.copy2(ROOT / file, root / file)
        run("sh", "scripts/init.sh", "production")
        env = root / ".env"
        settings = dict(line.split("=", 1) for line in env.read_text().splitlines())
        assert settings["ZH_NETWORK_MODE"] == "intranet"
        with socket.socket() as s:
            s.bind(("127.0.0.1", 0))
            settings.update(COMPOSE_PROJECT_NAME=name, ZH_PUBLIC_URL=origin,
                            ZH_PORT=str(s.getsockname()[1]), ZH_BACK_PREFIX="172.16.219")
        cert = root / "ssl"
        cert.mkdir()
        run("openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "1",
            "-subj", "/CN=" + domain, "-addext", f"subjectAltName={san_type}:" + domain,
            "-keyout", "ssl/site-key.pem", "-out", "ssl/site-chain.pem")
        tls = ssl.create_default_context(cafile=str(cert / "site-chain.pem"))
        # Simulate the address seen at the edge without contacting any external host.
        proxy = (ROOT / "deploy/nginx.conf.example").read_text().replace("bi.corp.example", domain)
        proxy = proxy.replace("127.0.0.1:8710", "app:8080").replace(" $remote_addr;", " 203.0.113.7;")
        (root / "site.conf").write_text(proxy)
        service = """
  edge:
    image: nginx:stable-alpine
    profiles: [test]
    pull_policy: never
    networks: [front]
    ports: ["127.0.0.1::443"]
    volumes:
      - ./site.conf:/etc/nginx/conf.d/default.conf:ro
      - ./ssl:/etc/nginx/ssl:ro
"""
        (root / "compose.yaml").write_text(distribution_compose().replace("\nvolumes:", service + "\nvolumes:"))

        def request(path, status, body=None, source=origin):
            conn = http.client.HTTPSConnection(domain, context=tls, timeout=12)
            # The origin is used for TLS and Host only. Never dial the public IP.
            conn._create_connection = lambda *a, **kw: socket.create_connection(("127.0.0.1", port), 10)
            try:
                conn.request("POST" if body else "GET", path, json.dumps(body) if body else None,
                             {"Origin": source, "Content-Type": "application/json"})
                response = conn.getresponse()
                data = response.read()
                assert response.status == status, (path, response.status, status)
                if path == "/api/login" and status == 200:
                    cookie = response.getheader("Set-Cookie", "")
                    assert "Secure" in cookie and "HttpOnly" in cookie and "SameSite=Strict" in cookie
                return data
            finally:
                conn.close()

        try:
            for mode in ("public", "intranet"):
                settings["ZH_NETWORK_MODE"] = mode
                env.write_text("".join(f"{k}={v}\n" for k, v in settings.items()), newline="\n")
                run("sh", "scripts/start.sh")
                dc("up", "-d", "--no-deps", "--force-recreate", "--pull", "never", "edge")
                dc("exec", "-T", "edge", "nginx", "-t")
                port = int(dc("port", "edge", "443").split(":")[-1])
                if mode == "public":
                    assert b'id="app"' in request("/", 200)
                    assert json.loads(request("/readyz", 200))["status"] == "ready"
                    info = json.loads(request("/api/info", 200))
                    assert info["publicNetwork"] and not info["demo"]
                    request("/api/me", 401)
                    request("/api/login", 403, {"login": "admin", "demo": True})
                    request("/api/login", 403, {"login": "admin"}, "https://other.example.test")
                    request("/api/login", 200, {"login": "admin", "password": settings["ZH_ADMIN_PASSWORD"]})
                    request("/api/tool-worker/claim", 404, {"test": True})
                    print("PASS public HTTPS, login, cookies, origin and worker isolation", origin, flush=True)
                else:
                    request("/", 403)
                    request("/api/info", 403)
                    print("PASS same external client denied after switch to intranet", origin, flush=True)
        finally:
            dc("--profile", "test", "down", "-v")


def main():
    exercise("reports.example.test", "DNS")
    exercise("8.8.8.8", "IP")


if __name__ == "__main__":
    main()
