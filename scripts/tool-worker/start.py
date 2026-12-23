"""Start one local worker per pairing file. Its lock is released on process exit."""
from pathlib import Path
import fcntl
import os
import shutil
import subprocess
import sys
import time

os.umask(0o077)
config = Path(sys.argv[1]).resolve(strict=True)
root = Path(__file__).resolve().parent
with open(config.with_suffix(".pid"), "a+") as lock:
    try:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
    except BlockingIOError:
        print("Worker already running")
        sys.exit(0)
    env = {k: os.environ[k] for k in ("PATH", "HOME", "TMPDIR", "LANG", "DOCKER_CONTEXT", "DOCKER_CONFIG")
           if k in os.environ}
    with open(config.with_suffix(".log"), "ab") as logs:
        process = subprocess.Popen(
            [shutil.which("node"), str(root / "worker.mjs"), str(config)], env=env,
            cwd=root, pass_fds=(lock.fileno(),), stdin=subprocess.DEVNULL,
            stdout=logs, stderr=logs, start_new_session=True)
    time.sleep(0.45)
    if process.poll() is not None:
        raise SystemExit("Startup failed, check " + str(config.with_suffix(".log")))
    lock.truncate(0)
    lock.write(str(process.pid) + "\n")
    print("Tool worker PID", process.pid)
