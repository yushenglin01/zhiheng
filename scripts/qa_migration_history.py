"""Exercise the real server migrator from historical schema boundaries on disposable databases."""
import hashlib
import os
import secrets
import shutil
import subprocess

from qa import ENV, INSTANCES, ROOT, dc, directory, install, project, settings, sql, wait_ready


def exercise(count):
    migrations = sorted((ROOT / "internal/store/migrations").glob("*.sql"))
    assert len(migrations) > count and int(migrations[count - 1].name[:3]) == count
    mode = "recovery-schema-" + secrets.token_hex(6)
    INSTANCES[mode] = (8734, 213)
    root = directory(mode)
    assert not root.exists()

    def query(statement):
        return sql(mode, statement, "zhiheng")

    try:
        install(mode)
        dc(mode, "up", "-d", "--pull", "never", "--wait", "db")
        subprocess.run(["sh", "-ec", ". ./scripts/common.sh && require_install && prepare_workspace_store"],
                       cwd=root, env=ENV, check=True)
        statements = [
            "BEGIN; SET LOCAL ROLE zhiheng;",
            "CREATE TABLE schema_versions (name text PRIMARY KEY, digest text NOT NULL, installed_at timestamptz DEFAULT now());",
        ]
        for path in migrations[:count]:
            digest = hashlib.sha256(path.read_bytes()).hexdigest()
            statements.extend([path.read_text(), f"INSERT INTO schema_versions(name,digest) VALUES ('migrations/{path.name}','{digest}');"])
        statements.extend([
            """INSERT INTO sources(name,kind,connection,columns,revision,created_at,updated_at)
               VALUES ('history-check','csv','{}','[]',7,now(),now());""",
            "COMMIT;",
        ])
        query("\n".join(statements))
        assert query("SELECT count(*) FROM schema_versions;") == str(count)
        original = query("SELECT to_jsonb(s)::text FROM sources s WHERE name='history-check';")
        assert original and "warn_hours" not in original
        for attempt in range(2):
            if attempt:
                dc(mode, "restart", "app")
            else:
                dc(mode, "up", "-d", "--pull", "never")
            wait_ready(mode)
            assert query("SELECT count(*) FROM schema_versions;") == str(len(migrations))
            assert query("""SELECT (to_jsonb(s)-'warn_hours'-'stop_hours'-'last_read_at')::text
                         FROM sources s WHERE name='history-check' AND warn_hours=0
                         AND stop_hours=0 AND last_read_at IS NULL;""") == original
        print(f"PASS schema {count} -> {len(migrations)}, existing fields preserved, defaults and restart", flush=True)
    finally:
        if (root / ".env").exists() and settings(mode)["COMPOSE_PROJECT_NAME"] == project(mode):
            dc(mode, "down", "--volumes", "--timeout", "15")
            shutil.rmtree(root)


if __name__ == "__main__":
    if not __debug__ or os.getenv("ZH_QA_ARCH") != "amd64":
        raise SystemExit("Use make migration-test")
    for baseline in (14, 33, 64):
        exercise(baseline)
