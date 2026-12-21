"""Single-use 8719 demo for browser tests requiring approved offline services."""
import hashlib
import base64
import qa_embed
import json
import os
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from threading import Thread
import secrets
import shutil
import subprocess
from acceptance import Client
from qa import INSTANCES, ROOT, ENV, install, directory, dc, project, settings, wait_ready

key="recovery-sandbox-"+secrets.token_hex(5)
INSTANCES[key]=(8719,219)
root=directory(key)

class Portal(BaseHTTPRequestHandler):
    def log_message(self,*args):
        pass
    def do_GET(self):
        if self.path!="/":
            self.send_error(404)
            return
        page="""<!doctype html><html lang="zh-CN"><meta charset="utf-8"><title>内网运营门户</title>
<body style="font-family:system-ui;background:#f5f6fc;color:#243255;padding:40px"><h1>内网运营门户</h1>
<p>合成测试站点</p>
<script>addEventListener("message", e=>document.body.dataset.events=(document.body.dataset.events||"")+JSON.stringify(e.data))</script>
<script defer src="http://127.0.0.1:8719/zh-chat.js" data-site="ops"></script></body></html>""".encode()
        self.send_response(200)
        self.send_header("Content-Type","text/html; charset=utf-8")
        self.send_header("Content-Length",str(len(page)))
        self.end_headers()
        self.wfile.write(page)

def exercise():
    path=root/"text_inspector.wasm"
    subprocess.run(["go","build","-trimpath","-o",str(path),"./cmd/textplugin"],cwd=ROOT,
        env=dict(ENV,GOOS="wasip1",GOARCH="wasm",CGO_ENABLED="0"),check=True)
    plugin={"module":"text_inspector","name":"文本检查员","version":"1.0.0","protocol":"plugin",
        "digest":hashlib.sha256(path.read_bytes()).hexdigest(),"readFiles":True,"writeFiles":True,"timeout":40}
    def secret():return "whsec_"+base64.b64encode(secrets.token_bytes(32)).decode()
    channels={k:{"name":label,"network":k,"tenant":"corp","allowAnswers":k!="dingtalk","appId":"qa-"+k,
        "endpoint":"https://127.0.0.1:9900/receive","incomingKey":secret(),"outgoingKey":secret()}
        for k,label in [("dingtalk","进度助手"),("feishu","资料助手"),("wecom","运营助手")]}
    (root/"secrets/services.json").write_text(json.dumps({"extensions":{"inspect":plugin},"channels":channels,
         "portals":{"ops":{"name":"运营门户","origin":"http://localhost:8729"}}}))
    (root/"compose.override.yaml").write_text("""services:
  app:
    volumes:
      - ./text_inspector.wasm:/opt/zhiheng/tools/text_inspector.wasm:ro
""")
    subprocess.run(["sh","scripts/start.sh"],cwd=root,env=ENV,check=True,stdout=subprocess.DEVNULL)
    wait_ready(key)
    qa_embed.verify(key)
    admin=Client(key).login()
    role=admin.call("/system/roles",{"name":"材料整理","code":"text_reviewer","active":True,
        "grant":{"scope":"department","clearance":"member",
        "codes":["ai:agent:view","ai:agent:run","ai:tool:execute","ai:agent:attach","ai:run:view"]}})
    initial,password=secrets.token_hex(14),secrets.token_hex(16)
    login="text.operator"
    admin.call("/users",{"name":"测试操作员","login":login,"department":"华东运营","active":True,"roleIds":[role["id"]],"password":initial})
    member=Client(key).login(login,initial)
    member.call("/password",{"old":initial,"new":password})
    env=dict(ENV,ZH_TEST_URL="http://127.0.0.1:8719",ZH_TEST_SANDBOX="1",ZH_SCREENSHOTS="1",ZH_TEST_PASS=password)
    env["ZH_RELAY_KEY"]=channels["wecom"]["incomingKey"][6:]
    if "ZH_CHROME" in os.environ:env["ZH_CHROME"]=os.environ["ZH_CHROME"]
    with ThreadingHTTPServer(("127.0.0.1",8729),Portal) as host:
        Thread(target=host.serve_forever,daemon=True).start()
        try:
            subprocess.run(["./node_modules/.bin/playwright","test","tests/e2e/extensions.spec.ts",
                "--output=test-results/extensions"],cwd=ROOT/"web",env=env,check=True)
        finally:
            host.shutdown()

if not __debug__ or root.exists() or os.getenv("ZH_QA_ARCH")!="amd64":
    raise SystemExit("Isolated amd64 demo required")
install(key)
try:
    exercise()
finally:
    assert (root.parent==ROOT/".local" and key.startswith("recovery-sandbox-") and
        settings(key)["COMPOSE_PROJECT_NAME"]==project(key) and settings(key)["ZH_PORT"]=="8719")
    dc(key,"down","--volumes","--timeout","18")
    shutil.rmtree(root)
