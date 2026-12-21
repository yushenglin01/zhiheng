"""Build and exercise the Linux amd64 desktop installer on an isolated tmpfs."""
import os
import subprocess
from tempfile import TemporaryDirectory
from pathlib import Path
from dist_config import ROOT, IMAGES
def exercise():
    env={**os.environ,"GOOS":"linux","GOARCH":"amd64","CGO_ENABLED":"0","GOPROXY":"off"}
    with TemporaryDirectory(prefix="desktop-qa-",dir=ROOT/".local") as tmp:
        p=Path(tmp)
        for name,command in [("setup",["build"]),("desktop.test",["test","-c"])]:
            subprocess.run(["go",*command,"-tags","nomsgpack","-trimpath","-ldflags=-s -w","-o",str(p/name),"./cmd/desktop"],cwd=ROOT,check=True,env=env)
            (p/name).chmod(0o755)
        subprocess.run(["go","test","-tags","nomsgpack","-count=1","./cmd/desktopfeed"],cwd=ROOT,check=True,
            env=dict(os.environ,ZH_DESKTOP_SIGN_TEST=str(p/"setup"),GOPROXY="off"))
        p.chmod(0o755)
        subprocess.run(["docker","run","--rm","--pull=never","--platform=linux/amd64","--read-only","--network=none",
            "--user=postgres","--cap-drop=ALL","--security-opt=no-new-privileges","--pids-limit=96","--memory=896m",
            "--tmpfs","/tmp:rw,exec,nosuid,nodev,mode=1777,size=320m","--mount","type=bind,source="+tmp+",target=/suite,readonly",
            "--workdir=/tmp","--env=ZH_QA_DESKTOP=/suite/setup","--entrypoint=/suite/desktop.test",
            IMAGES["PG"],"-test.v","-test.timeout=150s"],check=True,cwd=ROOT)
if __name__=="__main__":
    (ROOT/".local").mkdir(exist_ok=True)
    exercise()
