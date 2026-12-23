"""Runs solely in the networkless tmpfs guest. No host paths or mounts."""
import base64
import json
import os
from pathlib import Path
import stat
import subprocess
import sys


def require(ok):
    if not ok:
        raise ValueError("invalid project")


def file_path(root, name):
    require(name and not name.startswith("/") and "\\" not in name)
    require(all(p and not p.startswith(".") for p in name.split("/")))
    return root / name


def snapshot(root):
    files = {}
    size = 0
    require(stat.S_ISDIR(root.lstat().st_mode))
    for path in root.rglob("*"):
        info = path.lstat()
        name = path.relative_to(root).as_posix()
        require(name.count("/") <= 5 and file_path(root, name) == path)
        if stat.S_ISDIR(info.st_mode):
            continue
        require(stat.S_ISREG(info.st_mode) and info.st_nlink == 1 and info.st_size <= 192 * 1024)
        with os.fdopen(os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK), "rb") as stream:
            block = stream.read(192 * 1024 + 1)
        size += len(block)
        require(size <= 256 * 1024 and len(block) <= 192 * 1024 and len(files) < 32)
        files[name] = base64.b64encode(block).decode("ascii")
    return files


def main():
    root = Path("/work/project")
    root.mkdir()
    job = json.load(sys.stdin)
    lib = Path("/work/library")
    wheels = []
    for name, data in job["wheels"].items():
        require("/" not in name and name.endswith(".whl"))
        path = file_path(Path("/work"), name)
        path.write_bytes(base64.b64decode(data, validate=True))
        wheels.append(str(path))
    if wheels:
        proc = subprocess.run([sys.executable, "-IB", "-m", "pip", "--isolated",
                               "--disable-pip-version-check", "--no-cache-dir", "install",
                               "--no-index", "--no-compile", "--no-deps", "--only-binary=:all:",
                               "--target", str(lib), *wheels], cwd="/work", stdin=subprocess.DEVNULL,
                              stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, check=False)
        if proc.returncode:
            return {"error": "install"}
    for name, data in job["files"].items():
        path = file_path(root, name)
        path.parent.mkdir(parents=True, exist_ok=True)
        with path.open("xb") as stream:
            stream.write(base64.b64decode(data, validate=True))
    script = Path("/work/main")
    script.write_text(job["code"], encoding="utf-8")
    env = dict(os.environ, PYTHONPATH=str(lib), PYTHONDONTWRITEBYTECODE="1", PYTHONNOUSERSITE="1")
    # User code runs as a subprocess. It can only write to this guest's tmpfs.
    args = ["/bin/sh"] if job["language"] == "sh" else [
        sys.executable, "-IBu", "-c",
        "import sys,runpy; sys.path[:0]=['/work/library','/work/project']; "
        "sys.argv=sys.argv[1:]; runpy.run_path(sys.argv[0],run_name='__main__')"]
    with open("/work/out", "w+b") as stdout, open("/work/err", "w+b") as stderr:
        proc = subprocess.run([*args, str(script), *job["argv"]], env=env, cwd=root, check=False,
                              input=job["stdin"].encode(), stdout=stdout, stderr=stderr)
        stdout.seek(0)
        stderr.seek(0)
        out, err = stdout.read(16001), stderr.read(16001)
    if len(out) + len(err) > 16000:
        return {"error": "limit"}
    result = {"status": proc.returncode, "out": out.decode("utf-8", "replace"), "err": err.decode("utf-8", "replace")}
    if proc.returncode == 0 and job["save"]:
        result["files"] = snapshot(root)
    return result


try:
    print(json.dumps(main(), ensure_ascii=False))
except Exception:
    print(json.dumps({"error": "files"}))
