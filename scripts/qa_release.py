#!/usr/bin/env python3
"""Cold install from a trusted local release. Only disposable QA data / volumes."""

import http.client
import json
import os
import secrets
import shutil
import socket
import subprocess
import tarfile
import tempfile
from zipfile import ZipFile

from acceptance import Client, approx, metric, passed, plan, production, release
from qa import ENV, INSTANCES, ROOT, dc, directory, project, settings, wait_ready

from release import VERSION, SKU, digest

if not __debug__:
    raise SystemExit("Run with assertions enabled")
mode = "bundle-" + secrets.token_hex(5)
INSTANCES[mode] = (8715, 232)
root = directory(mode)
env = dict(ENV, ZH_QA_EMULATE_AMD64=os.getenv("ZH_QA_EMULATE_AMD64", "0"))
archive = ROOT / "release" / VERSION / (SKU + ".tar.gz")
expected = (archive.parent / "SHA256SUMS").read_text().strip().split()
assert expected == [digest(archive), archive.name]
with tempfile.TemporaryDirectory(dir=ROOT / ".local") as d:
    with tarfile.open(archive) as src:
        for p in src:
            assert p.name.split("/")[0] == SKU and (p.isfile() or p.isdir()) and ".." not in p.name.split("/")
        src.extractall(path=d, filter="data")
    assert not root.exists()
    shutil.move(os.path.join(d, SKU), root)
root.chmod(0o700)


def run(*args, fail=False):
    p = subprocess.run(list(args), cwd=root, env=env, capture_output=True, text=True)
    if (p.returncode == 0) == fail:
        raise RuntimeError([args, p.stderr[-500:], p.stdout[-260:]])
    return p


class IsolatedAPI(http.client.HTTPConnection):
    """Run the test client within an internal-only Compose network, with no exposed port."""

    def connect(self):
        self.sock, child = socket.socketpair()
        self.sock.settimeout(80)
        with child:
            self.proc = subprocess.Popen(
                ["docker", "compose", "exec", "-T", "db", "nc", "-w", "75", "app", "8080"],
                cwd=root,
                env=env,
                stdin=child,
                stdout=child,
            )

    def putrequest(self, *args, **kwargs):
        super().putrequest(*args, **kwargs)
        self.putheader("Connection", "close")

    def finish(self):
        if self.proc.wait(timeout=8):
            raise RuntimeError("Container-local request failed")


def query_sample():
    admin = Client(mode).login("admin", (root / "secrets/.qa-password").read_text().strip())
    csv = (root / "deploy/sample.csv").read_text()
    s = admin.call("/sources", {"kind": "csv", "name": "交付核对", "csv": csv})
    spec = {
        "dateField": "c0",
        "deptField": "c1",
        "dimensions": [{"name": "城市", "key": "c2", "level": "member"}],
        "metrics": [metric("income", "收入", "c3"), metric("cost", "成本", "c4", "admin")],
    }
    published = release(
        admin, admin.call(f"/sources/{s['id']}/publish", {"revision": s["revision"], "spec": spec})
    )
    query = plan(s["id"], ["income"], "c2", "2026-06-01", "2026-06-03")
    totals = []
    for i, (who, value) in enumerate([("全部部门", 9250.75), ("华东运营", 5400.50), ("华南运营", 3850.25)]):
        c = admin
        if i:
            old, new = secrets.token_hex(15), secrets.token_hex(15)
            name = "test" + str(i)
            admin.call(
                "/users",
                {
                    "login": name,
                    "name": "核对成员",
                    "role": "member",
                    "department": who,
                    "password": old,
                    "active": True,
                },
            )
            c = Client(mode).login(name, old)
            c.call("/password", {"old": old, "new": new})
            c.login(name, new)
            c.call("/query", {**query, "metrics": ["cost"]}, want=403)
        result = c.call("/query", query)
        assert result["scope"] == who and result["version"] == published["id"]
        totals.append(result["total"]["income"])
        approx(totals[-1], value)
    passed("离线包自带 CSV 经真实 Rill 逐部门和隐藏指标核对", totals=totals)


def verify():
    with ZipFile(root / "source.zip") as source:
        for name in source.namelist():
            assert not {".env", "secrets", "node_modules", "artifacts", ".local", "bin", ".git"} & set(
                name.split("/")
            )
        assert not source.testzip() and "zhiheng/go.mod" in source.namelist()
    assert not (root / ".env").exists() and not (root / "secrets").exists()
    manifest = json.loads((root / "manifest.json").read_text())
    assert len(manifest["images"]) == 3 and all(
        v["arch"] == "amd64" and v["os"] == "linux" for v in manifest["images"]
    )
    sample = root / "deploy/sample.csv"
    original = sample.read_bytes()
    sample.write_bytes(original + b"tamper")
    run("sh", "scripts/verify.sh", "--files", fail=True)
    sample.write_bytes(original)
    run("sh", "scripts/load.sh")
    passed("离线归档及源码白名单、篡改拒绝、3 个 amd64 镜像 docker load 和 ID 比对")
    run("sh", "scripts/init.sh", "production")
    run("sh", "scripts/init.sh", "demo", fail=True)
    cfg = root / ".env"
    port, subnet = INSTANCES[mode]
    updates = {
        "ZH_PORT": str(port),
        "ZH_BACK_PREFIX": f"172.29.{subnet}",
        "ZH_PUBLIC_URL": f"http://127.0.0.1:{port}",
        "COMPOSE_PROJECT_NAME": project(mode),
    }
    cfg.write_text(
        "".join(
            f"{k}={updates.get(k, v)}\n" for k, v in (s.split("=", 1) for s in cfg.read_text().splitlines())
        )
    )
    assert settings(mode)["ZH_MODE"] == "production"
    (root / "compose.override.yaml").write_text("networks:\n  front:\n    internal: true\n")
    try:
        run("sh", "scripts/start.sh")
        run("sh", "scripts/status.sh")
        for name in ["front", "back"]:
            result = run(
                "docker", "network", "inspect", "--format", "{{.Internal}}", project(mode) + "_" + name
            )
            assert result.stdout.strip() == "true"
        passed("全新生产实例在 Docker 两个内部网络中冷启动，启用 pull_policy never")
        Client.transport = staticmethod(IsolatedAPI)
        production(mode)
        query_sample()
        Client.transport = staticmethod(http.client.HTTPConnection)
        # Restart with the original ingress network, the same data volumes and zero pulls.
        dc(mode, "down", "--timeout", "18")
        (root / "compose.override.yaml").rename(root / "qa-internal.yaml")
        run("sh", "scripts/start.sh")
        wait_ready(mode, timeout=25)
        c = Client(mode).login("admin", (root / "secrets/.qa-password").read_text().strip())
        s = c.call("/sources")["items"][0]
        result = c.call("/query", plan(s["id"], ["income"], "c2", "2026-06-01", "2026-06-03"))
        approx(result["total"]["income"], 9250.75)
        passed("恢复默认入口后，经宿主机访问，Rill 重建及总额复核")
    finally:
        # Never operate on an existing project. Only this random fixture is removed.
        assert project(mode).startswith("zhiheng-qa-bundle-") and settings(mode)[
            "COMPOSE_PROJECT_NAME"
        ] == project(mode)
        dc(mode, "down", "--volumes", "--timeout", "18")


try:
    verify()
finally:
    if root.parent == ROOT / ".local" and root.name.startswith("qa-bundle-"):
        shutil.rmtree(root)
