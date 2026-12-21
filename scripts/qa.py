#!/usr/bin/env python3
"""Start an isolated Compose fixture with synthetic data and a read-only PG user.

Intentionally not part of the offline production bundle.
"""

import hashlib
import json
import os
import secrets
import shutil
import subprocess
import sys
import time
from pathlib import Path
from urllib.request import ProxyHandler, build_opener

from dist_config import distribution_compose

ROOT = Path(__file__).resolve().parents[1]
SUFFIX = hashlib.sha256(str(ROOT).encode()).hexdigest()[:8]
INSTANCES = {"demo": (8711, 236), "production": (8712, 235), "restore": (8713, 234), "amd64": (8714, 233)}
ENV = {k: v for k, v in os.environ.items() if not k.startswith(("ZH_", "COMPOSE_"))}
OPENER = build_opener(ProxyHandler({}))


def directory(mode):
    if mode not in INSTANCES:
        raise SystemExit("Unknown test instance")
    return ROOT / ".local" / ("qa-" + mode)


def project(mode):
    return "zhiheng-qa-" + mode + "-" + SUFFIX


def settings(mode):
    f = directory(mode) / ".env"
    values = dict(line.split("=", 1) for line in f.read_text().splitlines() if "=" in line)
    if values["COMPOSE_PROJECT_NAME"] != project(mode) or values["ZH_PORT"] != str(INSTANCES[mode][0]):
        raise SystemExit("Refusing to operate on an unrelated installation")
    return values


def dc(mode, *args, payload=None, quiet=False):
    settings(mode)
    return subprocess.run(
        ["docker", "compose", *args],
        check=True,
        cwd=directory(mode),
        input=payload,
        text=True,
        env=ENV,
        stdout=subprocess.PIPE if quiet else None,
    ).stdout


def sql(mode, query, database="postgres"):
    return dc(
        mode,
        "exec",
        "-T",
        "db",
        "psql",
        "-X",
        "-qAt",
        "-v",
        "ON_ERROR_STOP=1",
        "-U",
        "bootstrap",
        "-d",
        database,
        payload=query,
        quiet=True,
    ).strip()


def install(mode):
    dest = directory(mode)
    dest.mkdir(exist_ok=True, parents=True)
    dest.chmod(0o700)
    for path in [
        "compose.yaml",
        "deploy/init.sql",
        "scripts/init.sh",
        "scripts/backup.sh",
        "scripts/restore.sh",
        "scripts/start.sh",
        "scripts/status.sh",
        "scripts/verify.sh",
        "scripts/common.sh",
    ]:
        if (ROOT / path).exists():
            (dest / path).parent.mkdir(exist_ok=True)
            shutil.copy2(ROOT / path, dest / path)
    if mode == "amd64" or (mode.startswith("recovery-") and os.getenv("ZH_QA_ARCH") == "amd64"):
        (dest / "compose.yaml").write_text(distribution_compose())
    if not (dest / ".env").exists():
        subprocess.run(
            [
                "sh",
                "scripts/init.sh",
                "demo" if mode in ("restore", "amd64") or mode.startswith("recovery-") else mode,
            ],
            cwd=dest,
            check=True,
            env=ENV,
        )
        port, subnet = INSTANCES[mode]
        env_file = dest / ".env"
        lines = env_file.read_text().splitlines()
        new = {
            "ZH_PORT": str(port),
            "ZH_PUBLIC_URL": f"http://127.0.0.1:{port}",
            "COMPOSE_PROJECT_NAME": project(mode),
            "ZH_BACK_PREFIX": f"172.29.{subnet}",
        }
        env_file.write_text("".join(f"{k}={new.get(k, v)}\n" for k, v in (x.split("=", 1) for x in lines)))
    settings(mode)


IDENTITY_WASM=bytes.fromhex("0061736d0100000001070160027f7f017f030201000503010001071602066d656d6f72790200097472616e73666f726d00000a0601040020010b")


def register(mode):
    # Keep QA source tables out of the app's database. Never use this login for the app itself.
    path = directory(mode) / "secrets/services.json"
    if not (path.parent / ".qa-key").exists():
        (path.parent / ".qa-key").write_text(secrets.token_hex(24))
    key = (path.parent / ".qa-key").read_text().strip()
    path.write_text(
        json.dumps(
            {
                **({"openapi":{"enabled":True,"interactive":True},"approvedTransforms":[hashlib.sha256(IDENTITY_WASM).hexdigest()]} if mode=="amd64" else {}),
                "postgresTargets": {
                    "fixture": {"host": "db", "port": 5432, "database": "postgres", "allowPlaintext": True}
                },
                "sources": {
                    "orders": {
                        "name": "内网只读订单",
                        "dsn": f"postgres://qa_reader:{key}@db:5432/postgres?sslmode=disable&application_name=qa_ro",
                    }
                },
            },
            ensure_ascii=False,
        )
    )
    sql(
        mode,
        f"""
    DO $$ BEGIN
     IF NOT EXISTS(SELECT 1 FROM pg_roles WHERE rolname='qa_reader') THEN
      CREATE ROLE qa_reader LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE;
     END IF;
    END $$;
    ALTER ROLE qa_reader PASSWORD '{key}';
    ALTER ROLE qa_reader SET default_transaction_read_only=on;
    CREATE SCHEMA IF NOT EXISTS biz;
    CREATE TABLE IF NOT EXISTS biz.adjustments(id int PRIMARY KEY, amount numeric NOT NULL);
    INSERT INTO biz.adjustments VALUES (1,0) ON CONFLICT DO NOTHING;
    CREATE OR REPLACE VIEW biz.daily AS
    SELECT (CURRENT_TIMESTAMP AT TIME ZONE 'Asia/Shanghai')::date-i AS day,
       CASE WHEN d=1 THEN '华东运营' ELSE '华南运营' END AS dept,
       CASE WHEN d=1 THEN '杭州' ELSE '深圳' END AS city,
       (100*d + i + CASE WHEN i=1 AND d=1 THEN a.amount ELSE 0 END)::numeric(12,2) AS sales,
       CASE WHEN d=1 THEN 10 ELSE 20 END AS orders
    FROM generate_series(1,30) days(i) CROSS JOIN generate_series(1,2) depts(d)
    CROSS JOIN biz.adjustments a WHERE a.id=1;
    GRANT USAGE ON SCHEMA biz TO qa_reader;
    GRANT SELECT ON biz.daily TO qa_reader;
    """,
    )
    rights = sql(
        mode,
        "SELECT has_table_privilege('qa_reader','biz.daily','SELECT'),has_table_privilege('qa_reader','biz.adjustments','SELECT'),has_table_privilege('qa_reader','biz.daily','UPDATE');",
    )
    if rights != "t|f|f":
        raise RuntimeError("unexpected fixture grants")


def wait_ready(mode, timeout=160):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        try:
            url = settings(mode)["ZH_PUBLIC_URL"]
            with OPENER.open(url + "/readyz", timeout=4) as response:
                if response.status == 200:
                    print("Ready", mode, url, flush=True)
                    return
        except OSError:
            pass
        time.sleep(1)
    raise RuntimeError("fixture readiness timeout")


def up(mode):
    install(mode)
    dc(mode, "up", "-d", "--pull", "never", "--wait", "db")
    if mode in ("demo", "amd64"):
        subprocess.run(["sh","-c",". ./scripts/common.sh && require_install && prepare_workspace_store"],cwd=directory(mode),check=True,env=ENV)
        register(mode)
    dc(mode, "up", "-d", "--pull", "never")
    wait_ready(mode)


if __name__ == "__main__":
    if len(sys.argv) != 3 or sys.argv[1] not in ("start", "stop", "restart-rill", "status", "prepare"):
        sys.exit("Usage: scripts/qa.py start|stop|restart-rill|status|prepare demo|production|restore|amd64")
    task, instance = sys.argv[1:]
    if task == "start":
        up(instance)
    elif task == "prepare":
        install(instance)
    elif task == "status":
        dc(instance, "ps")
    elif task == "restart-rill":
        dc(instance, "restart", "rill")
        wait_ready(instance)
    else:
        dc(instance, "down", "--timeout", "18")
