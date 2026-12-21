#!/usr/bin/env python3
"""Check a trusted local build and its source archive without pulling any dependencies."""

import argparse
import base64
import hashlib
import io
import json
import os
import shutil
import subprocess
import tarfile
import tempfile
from pathlib import Path
from zipfile import ZipFile

from dist_config import IMAGES
from release import VERSION, ROOT, SKU, digest, source_files


def run(root, *cmd, **extra):
    env = {key: value for key, value in os.environ.items() if not key.startswith(("ZH_", "COMPOSE_"))}
    env.update(GOWORK="off", GOTOOLCHAIN="local", GOPROXY="off", GONOPROXY="none", npm_config_offline="true")
    env.update(npm_config_update_notifier="false")
    env.update(extra)
    subprocess.run(cmd, cwd=root, check=True, env=env)


def install_web(tree):
    """Stage only integrity-checked lockfile entries. Never change the original caches."""
    configured = os.environ.get("npm_config_cache") or os.environ.get("NPM_CONFIG_CACHE")
    caches = [ROOT / ".local/cache/npm", Path.home() / ".npm"]
    if configured:
        caches.insert(0, Path(configured).expanduser())
    with tempfile.TemporaryDirectory(prefix="zh-npm-") as scratch:
        lock = json.loads((tree / "web/package-lock.json").read_text())
        for name, entry in lock["packages"].items():
            if not name:
                continue
            algorithm, _, encoded = entry.get("integrity", "").partition("-")
            if algorithm != "sha512":
                raise SystemExit(f"Expected a SHA-512 lock entry for {name}")
            checksum = base64.b64decode(encoded, validate=True).hex()
            if len(checksum) != 128:
                raise SystemExit(f"Invalid dependency digest for {name}")
            # npm 11 cacache. npm ci rechecks integrity and resolves platform-specific optional packages.
            rel = Path("_cacache/content-v2/sha512") / checksum[:2] / checksum[2:4] / checksum[4:]
            for cache in caches:
                blob = cache / rel
                if not blob.is_file() or blob.is_symlink():
                    continue
                with blob.open("rb") as stream:
                    if hashlib.file_digest(stream, "sha512").hexdigest() != checksum:
                        continue
                target = Path(scratch) / rel
                target.parent.mkdir(parents=True, exist_ok=True)
                shutil.copyfile(blob, target)
                break
            else:
                if not entry.get("optional"):
                    raise SystemExit(f"Missing verified npm cache entry for {name}. Prepare dependencies on the build host.")
        run(tree / "web", "npm", "ci", "--offline", "--cache", scratch, "--ignore-scripts", "--no-audit", "--no-fund")


def check_init(tree):
    """Use a separate scratch directory so the test never opens an installed .env."""
    with tempfile.TemporaryDirectory(prefix="zh-init-") as scratch:
        root = Path(scratch)
        (root / "scripts").mkdir()
        for name in ("go.mod", "scripts/init.sh", "scripts/dist_config.py"):
            shutil.copy2(tree / name, root / name)
        projects = set()
        for mode in ("demo", "production"):
            dest = root / mode
            shutil.copytree(root / "scripts", dest / "scripts")
            shutil.copy2(root / "go.mod", dest / "go.mod")
            run(dest, "sh", "scripts/init.sh", mode)
            files = (dest / ".env", dest / "secrets/services.json")
            before = [digest(path) for path in files]
            env = dict(line.split("=", 1) for line in files[0].read_text().splitlines())
            project = env["COMPOSE_PROJECT_NAME"]
            if not project.startswith("zhiheng-src-" + mode + "-") or project in projects:
                raise SystemExit("Expected an isolated source project")
            projects.add(project)
            if env["ZH_MODE"] != mode or any(env.get(f"ZH_{k}_IMAGE") != tag for k, tag in IMAGES.items()):
                raise SystemExit("Source initialization does not match pinned images")
            if files[0].stat().st_mode & 0o077 or files[1].parent.stat().st_mode & 0o077:
                raise SystemExit("Exposed source configuration")
            retry = subprocess.run(["sh", "scripts/init.sh", mode], cwd=dest, capture_output=True)
            if retry.returncode == 0 or [digest(path) for path in files] != before:
                raise SystemExit("Rerunning init must preserve existing configuration")
    print("PASS Fresh source init, pinned image tags, private files and repeat protection")


def check_worktree():
    """Verify an unbundled checkout without invoking Docker or opening any deployment."""
    with tempfile.TemporaryDirectory(prefix="zh-clean-") as scratch:
        tree = Path(scratch) / "zhiheng"
        files = dict(source_files())
        for name, source in files.items():
            target = tree / name
            target.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(source, target)
        check_init(tree)
        install_web(tree)
        logs = str(Path(scratch) / "npm")
        run(tree, "make", "ui", npm_config_cache=logs)
        run(tree, "make", "test", npm_config_cache=logs)
        run(tree, "sh", "scripts/build.sh", "amd64", "app-only")
        if any(digest(tree / name) != digest(source) for name, source in files.items()):
            raise SystemExit("Source changed while verifying the working copy")
        binary = tree / "bin/linux_amd64/platform"
        print(f"PASS {len(files)} source files. Linux amd64 platform SHA-256 {digest(binary)}")


def check():
    archive = ROOT / "release" / VERSION / (SKU + ".tar.gz")
    if (archive.parent / "SHA256SUMS").read_text().split() != [digest(archive), archive.name]:
        raise SystemExit("Invalid outer checksum")
    with tarfile.open(archive) as bundle:
        blob = bundle.extractfile(SKU + "/source.zip").read()
        manifest = json.load(bundle.extractfile(SKU + "/manifest.json"))
    if hashlib.sha256(blob).hexdigest() != manifest["source_sha256"]:
        raise SystemExit("Invalid source checksum")
    expected = {"zhiheng/" + name: path for name, path in source_files()}
    with tempfile.TemporaryDirectory(dir=ROOT / ".local") as dest:
        base = Path(dest)
        with ZipFile(io.BytesIO(blob)) as src:
            if sorted(src.namelist()) != sorted(expected):
                raise SystemExit("Source listing changed after release")
            for name, path in expected.items():
                payload = src.read(name)
                if payload != path.read_bytes():
                    raise SystemExit("Source mismatch " + name)
                target = base / name
                target.parent.mkdir(parents=True, exist_ok=True)
                target.write_bytes(payload)
                target.chmod(src.getinfo(name).external_attr >> 16 & 0o777)
        tree = base / "zhiheng"
        print(f"PASS Verified {len(expected)} source files against the working copy")
        run(tree, "go", "test", "-tags", "nomsgpack", "./...")
        install_web(tree)
        run(tree / "web", "npm", "run", "build")
        run(tree / "web", "npm", "test")
        # Reuse only the pinned engine binary to exercise the same build script offline.
        out = tree / "bin/linux_amd64"
        out.mkdir(parents=True)
        engine = ROOT / "bin/linux_amd64/rill"
        if digest(engine) != manifest["files"]["rill"]:
            raise SystemExit("Wrong local engine")
        (out / "rill").symlink_to(engine)
        run(tree, "sh", "scripts/build.sh", "amd64")
        if digest(out / "platform") != manifest["files"]["platform"]:
            raise SystemExit("Binary differs. Use matching Go, Node, npm and build configuration.")
        print("PASS Clean offline rebuild of the packaged Linux amd64 application matches its SHA-256")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--worktree", action="store_true", help="Rebuild the working tree without a release")
    if parser.parse_args().worktree:
        check_worktree()
    else:
        check()
