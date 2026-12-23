#!/usr/bin/env python3
"""Isolated production-mode sign-in, private model and retrieval contract roundtrip."""

import base64
import qa_channels
import qa_crew
import qa_growth
import sys
import qa_native
import qa_a2a
import qa_onboarding
import qa_rollouts
import qa_telemetry
import qa_chat_media
import qa_embed
import qa_studio
import http.client
import hashlib
import time
import json
import secrets
import shutil
import subprocess
from urllib.parse import parse_qs, urlencode, urlparse

from acceptance import Client, approx, metric, passed, release, wait
from dist_config import IMAGES, distribution_compose
from qa import sql, ENV, INSTANCES, ROOT, dc, directory, project, settings

if not __debug__:
    raise SystemExit("Enable assertions")
mode = "enterprise-" + secrets.token_hex(5)
INSTANCES[mode] = (8716, 231)
root = directory(mode)
cert = root / "qa"
issuer = "https://fixture:9443"
external = "https://platform.test"
key = secrets.token_hex(36)
source_app = "--crew" in sys.argv or "--source-app" in sys.argv


def media_services():
    values = {}
    for kind in ["image","edit","tts","stt"]:
        values[kind] = {"protocol":"openai","endpoint":issuer+"/v1","name":"内网"+kind,"key":key,"model":kind,"kind":kind}
    values["tts"].update(voices=["qing"])
    values["edit"].update(daily=1)
    values["west"] = {**values["image"], "departments":["西区"]}
    for name in ["video","model3d","music","slow","invalid"]:
        values[name] = {
            "protocol":"comfyui","endpoint":issuer+"/render/"+name,"name":"测试"+name,"key":key,
            "kind":name if name in ["video","model3d","music"] else "image",
            "graph":{"1":{"class_type":"DemoNode","inputs":{"text":"","readonly":"fixed"}},"2":{"inputs":{}}},
            "inputNode":"1","inputKey":"text","outputNode":"2","filesKey":"items",
        }
    return values


def prepare():
    root.mkdir(mode=0o700)
    cert.mkdir()
    (root / "scripts").mkdir()
    (root / "deploy").mkdir()
    for name in ["deploy/init.sql", "scripts/init.sh", "scripts/common.sh", "scripts/start.sh"]:
        shutil.copy2(ROOT / name, root / name)
    subprocess.run(
        ["sh", "scripts/init.sh", "production"], cwd=root, check=True, env=ENV, stdout=subprocess.DEVNULL
    )
    cfg = root / ".env"
    port, subnet = INSTANCES[mode]
    updates = {
        "ZH_PORT": str(port),
        "ZH_BACK_PREFIX": f"172.29.{subnet}",
        "ZH_PUBLIC_URL": external,
        "COMPOSE_PROJECT_NAME": project(mode),
    }
    cfg.write_text(
        "".join(
            f"{k}={updates.get(k, v)}\n" for k, v in (s.split("=", 1) for s in cfg.read_text().splitlines())
        )
    )
    settings(mode)
    (cert / "extensions").write_text(
        "[req]\nprompt=no\ndistinguished_name=name\nx509_extensions=ext\n[name]\nCN=fixture\n[ext]\nsubjectAltName=DNS:fixture\nbasicConstraints=critical,CA:TRUE\n"
    )
    subprocess.run(
        [
            "openssl",
            "req",
            "-newkey",
            "rsa:2048",
            "-nodes",
            "-x509",
            "-days",
            "1",
            "-config",
            "extensions",
            "-keyout",
            "test.key",
            "-out",
            "test.pem",
        ],
        cwd=cert,
        check=True,
        stdout=subprocess.DEVNULL,
        stderr=subprocess.PIPE,
    )
    (cert / "service-key").write_text(key)
    for f in cert.iterdir():
        f.chmod(0o644)
    subprocess.run(
        ["go", "build", "-trimpath", "-o", str(cert / "fixture"), "./scripts/contract"],
        cwd=ROOT,
        check=True,
        env=dict(ENV, GOOS="linux", GOARCH="amd64", CGO_ENABLED="0"),
    )
    subprocess.run(["go","build","-trimpath","-o",str(cert/"local.wasm"),"./scripts/stdio"],
        cwd=ROOT, check=True, env=dict(ENV,GOOS="wasip1",GOARCH="wasm",CGO_ENABLED="0"))
    digest=hashlib.sha256((cert/"local.wasm").read_bytes()).hexdigest()
    def build_sample(path,name,os,arch):
        dest=cert/name
        subprocess.run(["go","build","-trimpath","-o",str(dest),path],cwd=ROOT,check=True,
            env=dict(ENV,GOOS=os,GOARCH=arch,CGO_ENABLED="0"))
        return hashlib.sha256(dest.read_bytes()).hexdigest()
    wasm=build_sample("./scripts/acp","coding.wasm","wasip1","wasm")
    binary=build_sample("./scripts/acp","coding","linux","amd64")
    build_sample("./cmd/acpbridge","bridge","linux","amd64")
    plugin=build_sample("./cmd/textplugin","text_inspector.wasm","wasip1","wasm")
    registered={"name":"本地检查","protocol":"plugin","version":"1.0.0","module":"text_inspector","digest":plugin,"readFiles":True,"writeFiles":True,"timeout":35}
    coding={"name":"代码校对","protocol":"acp","version":"1","module":"coding","digest":wasm,"readFiles":True,"writeFiles":True,"timeout":35}
    fields={"input":"query","login":"actor","department":"department","readOnly":True}
    (root / "secrets/services.json").write_text(
        json.dumps(
            {
                "oidc": {
                    "issuer": issuer,
                    "clientId": "zhiheng-test",
                    "clientSecret": key,
                    "authorizationUrl": issuer + "/authorize",
                    "tokenUrl": issuer + "/token",
                    "jwksUrl": issuer + "/jwks",
                },
                "oidcProviders":[{"name":"员工中心","code":"staff","selfLink":True,
                    "issuer":issuer+"/staff","clientId":"zhiheng-staff","clientSecret":key,
                    "authorizationUrl":issuer+"/authorize","tokenUrl":issuer+"/token","jwksUrl":issuer+"/jwks"}],
                "model": {
                    "endpoint": issuer + "/v1",
                    "key": key,
                    "name": "contract-test",
                    "knowledgeAnswers": True,
                },
                "memoryBackends":{"private":{"endpoint":issuer+"/mem0","key":key}},
                "staged":["model/staged","mcp/newoffice","extension/assistant_test"],
                "embeddings":{"vector":{"endpoint":issuer+"/v1","name":"vector-qa","key":key}},
                "toolCredentials":{"office":{"primary":key,"standby":key+"-other"}},
                "runtimeVersions":{"assistant_test":[{**{k:v for k,v in coding.items() if k!="module"},"version":"2","socket":"native","digest":binary},{**coding,"version":"bad","digest":"0"*64}]},
                "models": {
                    "staged":{"endpoint":issuer+"/v1","name":"office-qa","key":key,"allowedModels":["contract-test"],"concurrency":4,"discover":True},
                    "recovery": {"endpoint":issuer+"/recovery","key":key,"name":"recovery"},
                    "wrongcert": {"endpoint":"https://other-fixture:9443/v1","key":key,"name":"badcert"},
                    "textonly":{"endpoint":issuer+"/v1","key":key,"name":"office-qa"},
                    "office": {"endpoint": issuer + "/v1", "key": key, "name": "office-qa","knowledgeAnswers":True,"reasoning":True,"discover":True,"modalities":["image"]},
                    "busy": {"endpoint": issuer + "/v1", "key": key, "name": "busy","failoverTo":["fast"]},
                    "fast": {"endpoint": issuer + "/v1", "key": key, "name": "streaming","stream":True,"dailyRequests":2,"price":{"inputFenPerMillion":500,"outputFenPerMillion":2000}},
                    "budget": {"endpoint":issuer+"/v1","key":key,"name":"streaming","stream":True,"dailyOutputTokens":1606},
                    "unmetered":{"endpoint":issuer+"/v1","key":key,"name":"office-qa","dailyOutputTokens":1600}
                },
                "extensions":{"assistant_test":{**coding,"name":"版本测试"},"text_inspector":registered,"peer":coding,
                    "peer_limited":{**coding,"name":"限时检查","timeout":1},
                    "peer_untrusted":{**coding,"name":"摘要不符","digest":"0"*64},
                    "peer_wrong":{**registered,"name":"版本不符","version":"3.0"},
                    "peer_native":{k:v for k,v in {**coding,"name":"独立代理","socket":"native","digest":binary}.items() if k!="module"}},
                "portals":{"ops":{"name":"内网门户","origin":"https://portal.test"},"hr":{"name":"其他门户","origin":"https://hr.test"}},
                "channels": {**qa_channels.config(key,issuer),**qa_native.config(key,issuer)},
                "libraryFolders":{"inbox":{"name":"制度目录","department":"华东运营","level":"member"}},
                "webhooks": {kind:{"name":kind,"endpoint":issuer+"/hooks/"+kind,"key":"whsec_"+base64.b64encode(hashlib.sha256(key.encode()).digest()).decode()} for kind in ["retry","redirect"]},
                "media": media_services(),
                "openapi":{"enabled":True},
                "langfuse":{"endpoint":issuer,"projectId":"qa-only","secretKey":key},
                "a2a": True,
                "mcp": {"zpeer":{"endpoint":issuer+"/peer","key":key,"transport":"a2a","tools":{"private_peer":{"readOnly":True,"peerSkill":"qa_a"},"private_stream":{"readOnly":True,"peerSkill":"qa_sse","peerStream":True}}},"newoffice":{"endpoint":issuer+"/mcp","key":key,"tools":{"ticket_status":fields}},"office": {
                    "endpoint": issuer + "/mcp", "key": key,
                    "delegationSeed":base64.b64encode(hashlib.sha256((key+"qa-delegation").encode()).digest()).decode(),
                    "tools": {"ticket_status": {**fields, "keywords":["工单"],"reusable":True}},
                }, "offline":{"endpoint":issuer+"/offline","key":key,"tools":{"ticket_status":fields}}, "legacy":{"endpoint":issuer+"/legacy","key":key,"transport":"sse","tools":{"ticket_status":fields}},
                "stdio":{"transport":"stdio","module":"local","digest":digest,"timeout":40,"tools":{
                    "quota":{**fields,"keywords":["额度"],"params":{"count":{"type":"integer","label":"条数","required":True,"minimum":1,"maximum":8}}}
                }}},
                "knowledge": {
                    "endpoint": issuer,
                    "scopes": {"华东运营/member": {"key":key,"bases":["east"],"writeKeys":{"east":key+"-write"}}},
                },
            }
        )
    )
    if "--crew" in sys.argv:
        services_file = root / "secrets/services.json"
        services = json.loads(services_file.read_text())
        services["extensions"]["test_lab"] = dict(protocol="sandbox",name="测试计算器",version="1",workspace={})
        services["toolWorker"] = dict(key=secrets.token_hex(32))
        services_file.write_text(json.dumps(services))
    scan=cert/"policies"
    scan.mkdir(exist_ok=True)
    (scan/"first.md").write_text("SYNC-9083 报销凭证")
    (scan/"bad.txt").write_bytes(b"\x00")
    (root / "compose.yaml").write_text(distribution_compose())
    if source_app:
        subprocess.run(["go","build","-tags","nomsgpack","-trimpath","-buildvcs=false","-o",str(cert/"platform"),"./cmd/platform"],
                       cwd=ROOT, check=True, env=dict(ENV,GOOS="linux",GOARCH="amd64",CGO_ENABLED="0"))
    (root / "compose.override.yaml").write_text(f"""services:
  app:
    environment:
      SSL_CERT_FILE: /etc/zhiheng/issuer.pem
    volumes:
      - ./qa/test.pem:/etc/zhiheng/issuer.pem:ro
      {"- ./qa/platform:/platform:ro" if source_app else ""}
      - ./qa/policies:/mnt/zhiheng/library/inbox:ro
      - ./qa/local.wasm:/opt/zhiheng/tools/local.wasm:ro
      - ./qa/coding.wasm:/opt/zhiheng/tools/coding.wasm:ro
      - ./qa/text_inspector.wasm:/opt/zhiheng/tools/text_inspector.wasm:ro
      - ipc:/run/zhiheng/acp:ro
    depends_on:
      native:
        condition: service_started
  native:
    image: {IMAGES["APP"]}
    platform: linux/amd64
    pull_policy: never
    entrypoint: ["/qa-bridge","native"]
    network_mode: none
    read_only: true
    cap_drop: [ALL]
    security_opt: ["no-new-privileges:true"]
    pids_limit: 48
    environment:
      GOMAXPROCS: "2"
    tmpfs: ["/tmp:mode=1777,size=8m,noexec", "/workspace:mode=0555,size=1m,noexec"]
    volumes:
      - ./qa/bridge:/qa-bridge:ro
      - ./qa/coding:/opt/zhiheng-agent:ro
      - ipc:/run/zhiheng/acp
  fixture:
    image: {IMAGES["APP"]}
    platform: linux/amd64
    pull_policy: never
    entrypoint: /qa/fixture
    read_only: true
    cap_drop: [ALL]
    networks:
      back:
        aliases: [other-fixture]
    volumes:
      - ./qa:/qa:ro
volumes:
  ipc:
    driver_opts:
      type: tmpfs
      device: tmpfs
      o: "uid=65532,gid=65532,mode=0700,size=1m"
""")


class LocalClient(Client):
    def __init__(self):
        self.mode = mode
        self.port = INSTANCES[mode][0]
        self.url = external
        self.cookie = self.csrf = ""
        self.user = {}


def callback(subject, allowed, provider="", link=None, misroute=False):
    port = INSTANCES[mode][0]
    h = http.client.HTTPConnection("127.0.0.1", port, timeout=15)
    headers={"Origin":external,"Content-Type":"application/json"}
    if link:
        headers.update({"Cookie":link.cookie,"X-CSRF-Token":link.csrf})
    h.request("POST","/api/sso/link/start" if link else "/api/sso/start",json.dumps({"provider":provider}).encode(),headers)
    r = h.getresponse()
    assert r.status == 200
    cookie = r.getheader("Set-Cookie")
    assert "__Host-zh-oidc=" in cookie and all(
        v in cookie for v in ("HttpOnly", "SameSite=Lax", "Secure", "Path=/")
    )
    u = urlparse(json.loads(r.read())["url"])
    assert u.netloc == "fixture:9443" and u.path == "/authorize" and key not in u.query
    params = parse_qs(u.query)
    assert params["code_challenge_method"] == ["S256"] and params["redirect_uri"] == [
        external + "/api/sso/callback" + ("/"+provider if provider else "")
    ]
    # The test identity service signs a synthetic grant bound to this login.
    grant = json.dumps(
        {"Nonce": params["nonce"][0], "Challenge": params["code_challenge"][0], "Subject": subject}
    ).encode()
    path = "/api/sso/callback"+("/"+provider if provider and not misroute else "")+"?" + urlencode(
        {"state": params["state"][0], "code": base64.urlsafe_b64encode(grant).decode().rstrip("=")}
    )
    actor = LocalClient()
    for expect in (allowed, False):
        h.request("GET", path, None, {"Cookie": cookie.split(";")[0]})
        r = h.getresponse()
        r.read()
        assert r.status == 303 and r.getheader("Location") == (("/?sso=confirm" if link else "/") if expect else "/?sso=denied"), (
            expect,
            r.status,
            r.getheader("Location"),
        )
        sessions = [
            x for name, x in r.getheaders() if name.lower() == "set-cookie" and x.startswith("zh_session=")
        ]
        assert bool(sessions) == (expect and not link)
        if sessions:
            assert "Secure" in sessions[0] and "HttpOnly" in sessions[0]
            actor.cookie = sessions[0].split(";")[0]
    h.close()
    return actor


def verify_login_sources(admin,account,info,password):
    assert [p["code"] for p in info["providers"]]==["default","staff"]
    assert issuer not in str(info) and key not in str(info) and "zhiheng-staff" not in str(info)
    admin.call("/sso/start",{"provider":"invalid"},want=404)
    admin.call("/sso/link/start",{"provider":"default"},want=403)
    admin.call("/sso/link/start",{"provider":"staff"},headers={"X-CSRF-Token":""},want=403)
    admin.call("/users",{**account,"login":"personnel.demo","provider":"staff"})
    subject=account["subject"]
    callback(subject,False,"staff",misroute=True)
    assert callback(subject,True,"staff").call("/me")["user"]["login"]=="personnel.demo"
    def proof(subject):
        callback(subject,True,"staff",link=admin)
        v=admin.call("/sso/links")["pending"]
        assert v["code"]=="staff" and v["subject"]==subject
        return {"ticket":v["ticket"],"confirm":True,"password":password}
    finish="/sso/link/confirm"
    admin.call(finish,proof(subject),want=409)
    other=LocalClient().login("admin",password)
    req=proof("independent-person")
    assert not other.call("/sso/links")["pending"]
    other.call(finish,req,want=400)
    admin.call(finish,{**req,"confirm":False},want=400)
    admin.call(finish,{**req,"password":"invalid-local-credential"},want=403)
    callback("independent-person",False,"staff")
    admin.call(finish,req)
    admin.call(finish,req,want=400)
    signed=callback("independent-person",True,"staff")
    me=signed.call("/me")["user"]
    assert me["login"]=="admin" and me["sso"]
    signed.call("/sso/links",want=403)
    signed.call("/password",{"old":password,"new":secrets.token_hex(15)},want=403)
    entry=signed.call("/developer/tokens",{"name":"搜索","scopes":["search"],"days":2})
    headers={"Authorization":"Bearer "+entry["token"],"Cookie":"","X-CSRF-Token":""}
    signed.call("/me",headers=headers,want=403)
    t=admin.call("/sso/links")["items"][0]
    assert t["code"]=="staff" and "subject" not in t
    admin.call("/sso/unlink",{"confirm":True,"password":password,"id":t["id"]})
    signed.call("/me",want=401)
    signed.call("/me",headers=headers,want=401)
    callback("independent-person",False,"staff")
    assert not admin.call("/sso/links")["items"] and not admin.call("/me")["user"].get("sso")
    passed("第二身份源、回调隔离、身份冲突、绑定二次确认、跨会话拒绝、解绑吊销会话和开发者令牌")


def verify_media(user, admin, run_id):
    path="/ai/media"
    def db(cmd):
        return sql(mode,cmd,"zhiheng")
    meta=user.call(path)
    assert len(meta["providers"])==9 and not any(x in str(meta) for x in (issuer,key,"DemoNode","west"))
    def submit(provider, want=200, **params):
        return user.call(path, {"provider":provider,"prompt":"内部简报","key":secrets.token_hex(12),"consent":True,**params}, want=want)
    def job(row,state="succeeded"):
        def check():
            j=next(t for t in user.call(path)["items"] if t["id"]==row["id"])
            if j["state"]==state:return j
            assert j["state"] in ("queued","submitting","polling"),(j["provider"],j["state"],j.get("detail"))
        return wait(check,limit=40)
    def file(j):
        return f"{path}/{j['id']}/file"
    submit("image",400,consent=False)
    submit("west",403)
    submit("tts",400,voice="invalid")
    submit("stt",400)
    nonce=secrets.token_hex(13)
    a=submit("image",key=nonce,runId=run_id)
    assert submit("image",key=nonce,runId=run_id)["id"]==a["id"]
    submit("image",409,key=nonce,runId=run_id,prompt="重复")
    assert len(user.call(path+"?runId="+str(run_id))["items"])==1
    png=user.call(file(job(a)),raw=True)
    assert png.startswith(b"\x89PNG")
    admin.call(file(a),want=404)
    copied=user.call("/ai/content/images",{"mediaId":a["id"],"consent":True})
    assert base64.b64decode(copied["body"]).startswith(b"\xff\xd8") and copied["width"]==8
    admin.call("/ai/content/images",{"mediaId":a["id"],"consent":True},want=404)
    passed("已获准的内网生成图可作为稿件配图副本，跨账号复用被拒绝")
    admin.call(path,{"provider":"image","prompt":"内部简报","key":secrets.token_hex(12),"consent":True,"runId":run_id},want=404)
    original={"name":"demo.png","data":base64.b64encode(png).decode()}
    submit("stt",400,file=original)
    edit=job(submit("edit",file=original))
    assert edit["mime"]=="image/png" and "sourceName" not in edit
    submit("edit",429,file=original)
    audio=user.call(file(job(submit("tts",voice="qing"))),raw=True)
    assert audio.startswith(b"RIFF")
    result=submit("stt",prompt="",file={"name":"a.wav","data":base64.b64encode(audio).decode()})
    assert user.call(file(job(result)),raw=True).decode()=="内网转写样例"
    job(submit("image",prompt="外链"),"failed")
    job(submit("image",prompt="中断"),"uncertain")
    passed("内网文生图、原消息绑定、图像编辑、语音合成转写、幂等限额、外链和越权拦截")
    records=[submit(k) for k in ["video","music","model3d","invalid"]]
    for v,magic in zip(records[:3],[b"ftyp",b"RIFF",b"glTF"]):
        assert magic in user.call(file(job(v)),raw=True)[:16]
    job(records[-1],"failed")
    user.call(f"{path}/{edit['id']}",{"revision":edit["revision"]},"DELETE")
    user.call(file(edit),want=404)
    assert db(f"select count(*) from ai_media_content where media_id={edit['id']}")=="0"
    assert db(f"select prompt from ai_media where id={edit['id']}")==""
    passed("固定工作流生成视频、音乐和三维模型，拒绝异常路径，清除作品和原素材")
    slow=job(submit("slow"),"polling")
    # Simulate a crash between the remote POST and the durable receipt.
    db(f"update ai_media set state='submitting', next_at=null, submitted_at=now() where id={a['id']}")
    dc(mode,"restart","app",quiet=True)
    def online():
        try:
            return user.call("/info")
        except (OSError,http.client.HTTPException,AssertionError):
            return None
    wait(online)
    job(a,"uncertain")
    live=job(slow,"polling")
    assert live["revision"]==slow["revision"]
    user.call(f"{path}/{live['id']}/cancel",{"revision":1},want=409)
    user.call(f"{path}/{live['id']}/cancel",{"revision":live["revision"]})
    job(live,"cancelled")
    assert db(f"select count(*) from ai_media_content where media_id={a['id']}")=="0"
    passed("隔离重启后不盲重发，已接收任务恢复轮询，旧版本取消被拒绝")


def verify_planning(user,admin,chat,alternate,writer,bot,skill):
    root="/ai/plans"
    lead={"agentId":chat["id"],"skillId":writer["id"]}
    def choice(x,s,q,need=False):
        return {"task":{"title":q,"question":q,"agentId":x["id"],"skillId":s["id"]},"required":need}
    pool=[choice(bot,skill,"工单 317",True),choice(alternate,writer,"员工核对"),choice(chat,writer,"可选资料")]
    def start(mode,goal,options=pool,**params):
        p={"title":"规划联调","goal":goal,"mode":mode,"runtime":"model","share":True,"summarize":True,
            "lead":lead,"maxActions":len(options),"options":options,"key":secrets.token_hex(12),**params}
        return root+"/"+str(user.call(root,p)["id"])
    def until(path,state):
        def get():
            x=user.call(path+"?summary=1")["board"]
            if x["state"]==state or state=="pending" and any(s["state"]=="pending" for s in x["steps"]):return x
            assert x["state"]=="working",(x["state"],x.get("issue"),[s.get("issue","") for s in x["steps"]])
        return wait(get,limit=45)
    for mode in ["react","plan"]:
        path=start(mode,"规划联测")
        x=until(path,"pending")
        selected=[s for s in x["steps"] if s["planRole"]=="action"]
        assert [s["option"] for s in selected]==([1,2] if mode=="plan" else [1])
        if mode=="plan":
            assert selected[1]["task"]["needs"]==[2] and selected[1]["state"]=="waiting" and selected[1]["task"]["consult"]
        review=f"/ai/reviews/{selected[0]['jobId']}"
        user.call(review,{"decision":"approve"},want=403)
        admin.call(review,{"decision":"approve"})
        x=until(path,"completed")
        assert x["planning"]["round"]==(1 if mode=="plan" else 2)
        assert x["planning"]["decisions"]==(2 if mode=="plan" else 3)
        answers=user.call(path)["answers"]
        assert len(answers)==3 and answers[str(len(x["steps"]))]["text"]=="审核中，已核验"
        assert all("steps" not in v["text"] for v in answers.values())
        assert "审核中，已核验" not in str(x)
    passed("模型逐轮读取已授权观察，先规划模式生成依赖，选用 MCP 保持双人审批，复核后汇总")
    path=start("react","错误决策",[choice(alternate,writer,"员工核对",True)],summarize=False)
    x=until(path,"paused")
    assert x["planning"]["decisions"]==2 and all(s["planRole"]=="decision" for s in x["steps"])
    req={"revision":x["revision"],"action":"runtime","runtime":"local"}
    after=user.call(path+"/action",req)
    user.call(path+"/action",req,want=409)
    user.call(path+"/action",{"revision":after["revision"],"action":"resume"})
    x=until(path,"completed")
    assert x["planning"]["runtime"]=="local" and list(user.call(path)["answers"].values())[0]["text"]=="核对完毕"
    passed("越界模型动作拒绝、一次纠偏与暂停，切换本地运行时后不重复执行")


def verify_processes(admin,user,ext,run,done):
    user.call("/ai/extensions/bridge",{"service":"peer"},want=403)
    for name,status in [("peer",200),("peer_native",200),("peer_untrusted",502),("peer_wrong",409),("text_inspector",200)]:
        # This suite and the A2A scenarios share an administrator's eight
        # probes per minute. Only retry throttling, never accept it as passing.
        def probe():
            admin.call("/ai/tools/"+str(ext[name]["toolId"])+"/test",{},want=(status,429))
            return admin.last_status==status
        wait(probe,limit=70,interval=3)
    agents={e["id"]:e for e in user.call("/ai/agents")["items"]}
    assert agents[ext["peer"]["id"]]["skills"][0]["extension"]["protocol"]=="acp"
    bare=admin.call("/system/roles",{"code":"no_files","name":"仅执行扩展","active":True,
        "grant":{"scope":"department","clearance":"member","codes":["ai:agent:view","ai:agent:run","ai:tool:execute"]}})
    initial,changed=secrets.token_hex(17),secrets.token_hex(17)
    admin.call("/users",{"login":"text.only","department":"华东运营","name":"纯文本","active":True,"roleIds":[bare["id"]],"password":initial})
    text_only=LocalClient().login("text.only",initial)
    text_only.call("/password",{"old":initial,"new":changed})
    text_only.login("text.only",changed)
    item=next(e for e in text_only.call("/ai/agents")["items"] if e["id"]==ext["peer"]["id"])
    assert item["run"] and not item["skills"][0]["extension"]["readFiles"]
    text_only.call(f"/ai/agents/{item['id']}/run",{"key":secrets.token_hex(16),"question":"校对","arguments":{"writable":True}},want=403)
    files=[{"path":"demo/file.go","content":"first\noriginal\nlast"}]
    for bad in [{"env":{"blocked":True}},{"files":[{"path":"../tmp","content":"x"}]},{"files":files*2},{"files":[{"path":"large.txt","content":"x"*14000}]}]:
        run(ext["peer"],"测试",400,arguments=bad)
    def call(name,writable=True,state="succeeded",text="检查文本"):
        args={"files":files,"writable":writable}
        pending=run(ext[name],text,arguments=args)
        assert pending["state"]=="pending"
        review=next(r for r in admin.call("/ai/reviews") if r["id"]==pending["id"])
        assert json.loads(review["arguments"])==args
        assert "original" not in str(admin.call("/ai/runs?all=1"))
        admin.call("/ai/reviews/"+str(pending["id"]),{"decision":"approve"})
        result=done(pending,state)
        assert "never-display-internal-note" not in str(result)
        return result.get("answer",result["run"])
    answer=call("text_inspector")
    assert "3 行" in answer["text"] and answer["files"][0]["path"]=="result/summary.txt"
    assert "files" not in call("text_inspector",False)
    passed("插件 SDK 的真实 WASI 进程、版本与摘要、逐次复核、文件范围及只读模式")
    for alias in ["peer_native","peer"]:
        answer=call(alias)
        assert answer["text"]=="开始校对 · 校对完成" and answer["files"]==[{"path":"demo/file.go","content":"updated"}]
    assert "files" not in call("peer_native",False)
    assert "超时" in call("peer_limited",state="failed",text="超时")["detail"]
    passed("禁网原生 ACP 与 WASI 代理、分段读取、虚拟写入、权限拒绝、进程超时和回复分片")

def verify_facts(user,admin,chat,skill,run,done):
    import io,zipfile
    url=f"/ai/agents/{chat['id']}/facts"
    tail="?skillId="+str(skill["id"])
    def get(who=user):
        v=who.call(url+tail)
        assert key not in str(v) and issuer not in str(v)
        return v
    def change(action,row={},body=None,want=200):
        return user.call(url+tail,{"action":action,"id":row.get("id",0),"revision":row.get("revision",0),"value":body or {}},want=want)
    def options(**kw):
        user.call(url+"/settings"+tail,{"revision":get()["options"]["revision"],"consent":True,**kw},"PUT")
    assert not get()["options"]["recall"] and not get()["items"]
    user.call(url+"/settings"+tail,{"revision":0,"recall":True},"PUT",403)
    options(recall=True,backend="private")
    v={"layer":"fact","file":"运营","section":"业务","label":"区域","body":"东区按周报送"}
    change("add",body={**v,"body":"密码不能留存"},want=400)
    first=change("add",body=v)
    assert first["state"]=="active" and first["id"]>0 and not get(admin)["items"]
    admin.call(url+tail,{"action":"forget","id":first["id"],"revision":first["revision"]},want=409)
    sync=url+"/sync"+tail
    assert user.call(sync,{"consent":True})["count"]==1
    assert get()["copies"]==1
    out=done(run(chat,"事实召回联调"))
    assert out["answer"]["text"]=="已按本地事实整理" and out["run"]["factCount"]==1
    user.call(f"/ai/runs/{out['run']['id']}/transcript",{"allow":True},"PUT",404)
    newer=change("add",body={**v,"body":"东区改为按月报送"})
    assert newer["state"]=="proposed" and newer["priorId"]==first["id"]
    accepted=change("accept",newer,{"body":"东区改为按月报送"})
    change("accept",newer,{"body":"重复提交"},409)
    user.call(f"/ai/runs/{out['run']['id']}",want=409)
    wrong=change("wrong",accepted)
    assert wrong["confidence"]<50
    ok=change("correct",wrong)
    assert ok["confidence"]>50
    assert user.call(sync,{"consent":True})["count"]>=1
    options(recall=True)
    user.call(sync,{"consent":True})
    assert get()["copies"]==0
    passed("分层记忆、独立内网索引同步和移除、本人授权、跨用户拒绝、冲突取舍、可信度和旧版本失效")
    archive=user.call(url+"/archive"+tail,raw=True)
    files=zipfile.ZipFile(io.BytesIO(archive))
    assert "manifest.json" in files.namelist() and "writer/fact.json" in files.namelist()
    upload={"data":base64.b64encode(archive).decode()}
    prev=user.call(url+"/archive"+tail,upload)
    assert prev["skipped"]>=1
    change("forget",ok)
    user.call(url+"/archive"+tail,{**upload,"token":prev["token"],"confirm":True},want=409)
    prev=user.call(url+"/archive"+tail,upload)
    assert prev["added"]==1 and not get()["items"]
    user.call(url+"/archive"+tail,{**upload,"token":prev["token"],"confirm":True})
    row=get()["items"][0]
    assert row["state"]=="proposed"
    change("dismiss",row)
    passed("员工级 ZIP 快照、逐项差异预览、状态变化拒绝导入和候选确认")
    msg=run(chat,"回顾联调，我喜欢先看结论")
    done(msg)
    path=url+"/extract"+tail
    user.call(path,{"threadId":msg["threadId"],"consent":False},want=403)
    assert user.call(path,{"threadId":msg["threadId"],"consent":True})["count"]==1
    items=get()["items"]
    assert len(items)==1 and items[0]["layer"]=="profile"
    item=change("accept",items[0],{"body":"喜欢先看结论，再列明细"})
    receipt=done(run(chat,"记忆回顾复核"))
    assert receipt["answer"]["text"]=="已按本人画像回答"
    change("forget",item)
    options(recall=False,daily=True)
    sql(mode,f"update ai_fact_options set next_review=now()-interval '5 minutes',updated_at=now()-interval '48 hours' where agent_id={chat['id']} and daily; update ai_runs set created_at=date_trunc('day',now() at time zone 'Asia/Shanghai') at time zone 'Asia/Shanghai'-interval '12 hours' where id={msg['id']};","zhiheng")
    reviewed=wait(lambda:get()["items"] or None,limit=36)
    assert len(reviewed)==1 and reviewed[0]["state"]=="proposed"
    sql(mode,f"update ai_threads set state='trash' where id={msg['threadId']};","zhiheng")
    assert not get()["items"] and get()["unavailable"]
    change("accept",reviewed[0],{"body":"喜欢先看结论"},403)
    change("forget",reviewed[0])
    options()
    passed("会话逐句提炼、虚构来源拦截、画像编辑后召回、次日自动回顾和来源进入回收站后拒绝读取")
    source={"kind":"agent","key":"plan","name":"起草报告","agentId":chat["id"],"skillId":skill["id"],"needs":[],"question":"生成简报"}
    approval={"kind":"approval","key":"approved","name":"批准报告","needs":["plan"]}
    note={"kind":"write_memory","key":"memo","name":"结论","section":"运营","agentId":chat["id"],"strategy":"upsert_kv","needs":["approved"]}
    draft={"name":"流程记忆联测","nodes":[source,approval,note]}
    saved=user.call("/ai/flows",{"draft":draft})
    flows=f"/ai/flows/{saved['id']}"
    user.call(flows+"/publish",{"revision":saved["revision"]})
    job=user.call(flows+"/run",{"version":1,"key":secrets.token_hex(12)})
    path=f"/ai/flow-runs/{job['id']}"
    def until(state):
        x=next(i for i in user.call("/ai/flow-runs") if i["id"]==job["id"])
        assert x["state"] in (state,"queued","running","review"),x["state"]
        return x if x["state"]==state else None
    wait(lambda:until("review"),limit=35)
    admin.call(path+"/review",{"decision":"approve","reason":"已核对"})
    wait(lambda:until("succeeded"),limit=35)
    lines=user.call(f"/ai/agents/{chat['id']}/journal")
    assert len(lines)==1
    journal=lines[0]["id"]
    preview=user.call(url+"/workflow"+tail,{"id":journal})
    assert "内部简报草稿" in preview["body"]
    entry={"layer":"workflow","file":"周报","section":"运营","label":"工作流","body":preview["body"]}
    pending=user.call(url+tail,{"action":"add","value":entry,"journalId":journal})
    assert pending["state"]=="proposed"
    written=change("accept",pending,{"body":preview["body"]})
    options(recall=True)
    result=done(run(chat,"工作流召回验证"))
    assert result["answer"]["text"]=="引用已复核的工作流结论"
    user.call(f"/ai/journal/{journal}",{},"DELETE")
    user.call(f"/ai/runs/{result['run']['id']}",want=409)
    change("forget",written)
    options()
    passed("复核工作流结论写入个人文件、按键召回和上游记录停用时旧会话失效")

def verify_catalog(admin,user,skill):
    path="/ai/services"
    user.call(path,want=403)
    def item(alias):
        doc=admin.call(path)
        assert key not in str(doc) and issuer not in str(doc)
        return {"revision":doc["revision"],"choice":next(x["choice"] for x in doc["items"] if x["choice"]["alias"]==alias)}
    def update(alias,want=200,**params):
        p=item(alias)
        p["choice"].update(params)
        return admin.call(path,p,method="PUT",want=want)
    m=item("staged")
    assert not m["choice"]["active"]
    assert admin.call(path+"/check",m)["ok"]
    update("staged",400,model="forbidden",active=True)
    update("staged",400,concurrency=5,active=True)
    update("staged",400,endpoint=issuer,active=True)
    update("staged",model="contract-test",concurrency=2,active=True)
    admin.call(path,m,method="PUT",want=409)
    assert any(x["alias"]=="staged" for x in admin.call("/ai/models")["providers"])
    update("staged",active=False)
    assert all(x["alias"]!="staged" for x in admin.call("/ai/models")["providers"])
    update("vector",active=True)
    assert item("vector")["choice"]["active"]
    update("vector",active=False)
    update("newoffice",400,active=True,tools=["arbitrary"])
    update("newoffice",active=True,discovery="menu")
    assert admin.call(path+"/check",item("newoffice"))["tools"]==["ticket_status"]
    update("newoffice",active=False)
    passed("工作空间内批准别名接入、模型限额与停启、向量默认项、MCP 只读工具刷新和配置冲突")
    update("assistant_test",active=True,trust="text")
    update("assistant_test",active=True,version="2",trust="read")
    assert item("assistant_test")["choice"]["version"]=="2"
    update("assistant_test",502,version="bad")
    assert item("assistant_test")["choice"]["version"]=="2"
    update("assistant_test",version="1")
    assert item("assistant_test")["choice"]["version"]=="1"
    update("assistant_test",active=False)
    update("text_inspector",trust="text")
    update("text_inspector",trust="copy")
    passed("隔离代理注册、WASI 与原生服务间切换、摘要错误时保留原版、验证回滚和插件信任级别")
    cred=f"/ai/skills/{skill['id']}/credential"
    user.call(cred,want=403)
    for slot in ["invalid","standby","primary",""]:
        row=admin.call(cred)
        assert key not in str(row) and issuer not in str(row)
        admin.call(cred,{"slot":slot,"revision":row["revision"]},method="PUT" if slot else "DELETE",want=400 if slot=="invalid" else 200)
        if slot!="invalid":
            assert admin.call(cred).get("slot","")==slot
    passed("技能独立凭据登记、更新、删除、按服务校验与无权限拒绝")

def verify_assistants(admin):
    def create(collection, code, want=200, **kw):
        return admin.call("/ai/" + collection, {"name": code, "code": code, "active": True, **kw}, want=want)

    models = admin.call("/ai/models")
    tools = admin.call("/ai/tools")
    for value in (models, tools):
        assert key not in str(value) and issuer not in str(value)
    assert tools["verificationKeys"].get("office") and "delegationSeed" not in str(tools)
    def history_check():
        checks=admin.call("/ai/diagnostics")
        assert issuer not in str(checks) and key not in str(checks)
        return checks if any(v["state"]=="down" and v["service"]=="recovery" for v in checks["history"]) else None
    checks=wait(history_check,limit=12)
    assert any(v["service"]=="wrongcert" and "证书" in v["detail"] for v in checks["items"])
    local = next(m["id"] for m in models["items"] if m["code"] == "local")
    assert tools["targets"][0]["remote"] == "ticket_status"
    assert admin.call("/ai/providers/office/discover",{})==["office-qa"]
    create("models","bad_temp",400,provider="office",tune={"temperature":3})
    create("models","bad_name",400,provider="office",selected="forbidden")
    profile = create("models", "assistant", provider="office",tune={"temperature":0,"maxOutput":300})
    assert admin.call(f"/ai/models/{profile['id']}/test", {})["ok"]
    writer = next(s for s in admin.call("/ai/skills") if s["code"] == "writer")
    other_profile=create("models","second",provider="office",tune={"maxOutput":600})
    plain=create("models","text_only",provider="textonly")
    chat = create("agents", "draft", modelId=profile["id"], skillId=writer["id"],bindings={"models":[other_profile["id"],plain["id"]]})
    qa_native.verify(admin,chat,writer,cert,lambda cmd:sql(mode,cmd,"zhiheng"))
    qa_studio.verify(admin,LocalClient,chat,writer,lambda cmd:sql(mode,cmd,"zhiheng"))
    create("tools", "fake", 400, service="office", remote="unknown")
    tool = create("tools", "ticket", service="office", remote="ticket_status")
    assert admin.call(f"/ai/tools/{tool['id']}/test", {})["ok"]
    assert admin.call("/ai/tool-options") == [{"name": "ticket", "id": tool["id"]}]
    create("tools","offline",service="offline",remote="ticket_status")
    def rediagnose():
        result=admin.call("/ai/diagnostics",{},want=(200,409))
        return result if result and "items" in result else None
    checked=wait(rediagnose,limit=14)
    assert any(v["state"]=="reachable" and v["service"]=="recovery" for v in checked["items"])
    assert any(v["state"]=="down" and v["service"]=="recovery" for v in checked["history"])
    assert any(v["state"]=="down" and v["service"]=="offline" for v in checked["items"])
    assert any(v["state"]=="ok" and v["service"]=="ticket" for v in checked["items"])
    passed("启动探测、证书错误、MCP 不可用、人工复查恢复及历史记录")
    create("skills", "bad", 400, kind="tool", toolId=tool["id"], template="改写{{question}}")
    skill = create("skills", "tickets", kind="tool", toolId=tool["id"], template="{{question}}")
    create("agents", "unsafe", 400, modelId=local, skillId=skill["id"])
    create("agents", "nonlocal", 400, modelId=profile["id"], skillId=skill["id"], requiresReview=True)
    legacy=create("tools","legacy",service="legacy",remote="ticket_status")
    assert admin.call(f"/ai/tools/{legacy['id']}/test", {})["ok"]
    local_tool=create("tools","local_quota",service="stdio",remote="quota")
    assert admin.call(f"/ai/tools/{local_tool['id']}/test", {})["ok"]
    local_skill=create("skills","quota",kind="tool",toolId=local_tool["id"],template="{{question}}")
    legacy_skill=create("skills","legacy_ticket",kind="tool",toolId=legacy["id"],template="{{question}}")
    bot = create("agents", "ticket_agent", modelId=local, skillId=skill["id"], extraSkills=[local_skill["id"],legacy_skill["id"]], requiresReview=True)
    admin.call(f"/ai/tools/{tool['id']}", {"revision":1}, "DELETE", 400)
    create("models", "invalid_fallback",400,provider="busy",fallbacks=["office"])
    chain=create("models","failover",provider="busy",fallbacks=["fast"])
    streaming=create("agents","streamer",modelId=chain["id"],skillId=writer["id"])
    def budget_model(alias):
        m=create("models","model_"+alias,provider=alias)
        return create("agents","agent_"+alias,modelId=m["id"],skillId=writer["id"])
    budget,unmetered=budget_model("budget"),budget_model("unmetered")
    alternate=create("agents","second_writer",modelId=profile["id"],skillId=writer["id"])
    ext={}
    for name in ["text_inspector","peer","peer_native","peer_untrusted","peer_wrong","peer_limited"]:
        entry=admin.call("/ai/extensions/bridge",{"service":name})
        ext[name]={"id":entry["agentId"],**entry}
    admin.call("/ai/extensions/bridge",{"service":"peer"},want=409)
    admin.call("/ai/extensions/bridge",{"service":"peer","command":"blocked"},want=400)
    codes = ["ai:flow:view","ai:flow:edit","ai:flow:publish","ai:flow:run","ai:content:view","ai:content:edit","ai:plan:view","ai:plan:run","ai:plan:discuss","ai:media:view","ai:media:generate","ai:media:export","ai:media:remove","ai:goal:view","ai:goal:run","ai:team:view","ai:team:run","ai:team:discuss","ai:agent:view", "ai:agent:run", "ai:run:view", "ai:tool:execute","ai:agent:memory","ai:agent:attach","ai:agent:guide","ai:agent:route","ai:agent:export","knowledge:document:view","knowledge:document:search","ai:library:curate","ai:library:push","ai:library:approve"]
    codes.extend(["ai:media:chat","ai:embed:view","ai:embed:connect","ai:embed:tool","ai:embed:files"])
    role = admin.call("/system/roles", {"code":"fixture", "name":"合同测试用户", "active":True,
        "grant": {"scope":"department", "clearance":"member", "codes":codes, "agents":[chat["id"],alternate["id"],bot["id"],streaming["id"],budget["id"],unmetered["id"]]+[x["id"] for x in ext.values()]}})
    start = secrets.token_hex(16)
    password = secrets.token_hex(18)
    admin.call("/users", {"login":"tool.tester", "department":"华东运营","name":"工具联调","active":True,"roleIds":[role["id"]],"password":start})
    user = LocalClient().login("tool.tester", start)
    user.call("/password", {"old":start, "new":password})
    user.login("tool.tester", password)
    user.call("/ai/diagnostics",want=403)
    user.call("/ai/tools", want=403)
    qa_embed.verify_private(admin,user,LocalClient,chat,writer,bot,skill)
    qa_rollouts.verify(admin,user,chat,writer,lambda cmd:sql(mode,cmd,"zhiheng"))
    qa_telemetry.verify(admin,user,chat,issuer,key)
    qa_a2a.verify(admin,LocalClient,create,chat,writer,local,profile,issuer,key)
    qa_chat_media.verify(admin,user,chat,writer,lambda cmd:sql(mode,cmd,"zhiheng"))
    verify_catalog(admin,user,skill)
    advisor=f"/ai/agents/{chat['id']}/skill-guide"
    data={"question":"联调建议额度 3 条","consent":True,"chatSkillId":writer["id"],"toolAgentId":bot["id"]}
    user.call(advisor,{**data,"consent":False},want=403)
    user.call(advisor,{**data,"question":"联调建议额度越界"},want=400)
    draft=user.call(advisor,data)
    assert draft["arguments"]=={"count":3} and draft["skillId"]==local_skill["id"]
    passed("技能推荐只传目录、第二轮只传所选参数定义、拒绝越界或未同意的建议")
    user.call("/ai/tool-options", want=403)

    # Pace the synthetic sequence exactly as a normal user. Do not bypass the production limiter.
    requests=[]
    def run(emp, text, want=200, **opts):
        if len(requests)>=30:
            time.sleep(max(0,61-(time.monotonic()-requests[-30])))
        requests.append(time.monotonic())
        return user.call(f"/ai/agents/{emp['id']}/run", {"key":secrets.token_hex(16), "question":text, **opts}, want=want)

    def done(job, state="succeeded"):
        def check():
            v = user.call(f"/ai/runs/{job['id']}")
            assert key not in str(v)
            if v["run"]["state"] in ("running", "queued"):
                return None
            assert v["run"]["state"] == state, (v["run"]["state"], v["run"].get("detail"))
            return v
        return wait(check, limit=45)

    verify_facts(user,admin,chat,writer,run,done)
    article={"title":"来源联测","body":"确认后计入。需要核实财务口径。","department":"*","level":"member"}
    ref=admin.call("/documents",article)
    content="/ai/content"
    spec={"title":"内网简报草稿","layout":"article","theme":"pine","audience":"department","sources":[{"id":ref["id"],"revision":ref["revision"]}]}
    writing={"spec":spec,"key":secrets.token_hex(15),"operation":"compose","agentId":chat["id"],"skillId":writer["id"],"notes":"核实分母","consent":True}
    admin.call(content+"/write",{**writing,"consent":False},want=400)
    user.call(content+"/write",writing,want=403)
    draft=admin.call(content+"/write",writing)
    assert admin.call(content+"/write",writing)["id"]==draft["id"]
    admin.call(content+"/write",{**writing,"notes":"另一个请求"},want=409)
    outpath=content+"/write/"+str(draft["id"])
    def suggested():
        v=admin.call(outpath)
        if v["state"] in ("queued","running"):return
        assert v["state"]=="succeeded" and "财务确认后计入" in v["body"],v["state"]
        return v
    wait(suggested)
    artwork=admin.call(content+"/write",{**writing,"key":secrets.token_hex(15),"operation":"template","spec":{**spec,"body":"不要发出"},"notes":"生成松绿三节周报"})
    def design_received():
        d=admin.call(content+"/write/"+str(artwork["id"]))
        if d["state"] in ("queued","running"):return
        assert "body" not in d and d["design"]["theme"]=="pine" and len(d["design"]["sections"])==3,d
        return d
    wait(design_received)
    assert not admin.call(content+"?view=mine")["items"]
    admin.call("/documents/"+str(ref["id"]),{**article,"revision":ref["revision"],"body":"调整后的表述。"},"PUT")
    admin.call(outpath,want=409)
    admin.call("/documents/"+str(ref["id"]),{"revision":ref["revision"]+1},"DELETE")
    passed("内网员工依据指定版本素材起草、重复提交去重、未采纳不入库和来源变更后禁止读取")
    verify_processes(admin,user,ext,run,done)
    first = run(chat, "生成简报")
    assert done(first)["answer"]["text"] == "内部简报草稿"
    assert done(run(chat, "继续完善", previousId=first["id"]))["answer"]["text"] == "简报已完善"
    assert "answer" not in done(run(chat, "敏感回传测试"), "failed")
    quoted=run(chat,"引用这句",threadId=first["threadId"],previousId=first["id"],quoteId=first["id"])
    assert done(quoted)["answer"]["text"]=="引用已核实"
    run(chat,"生成简报",403,overrideId=local)
    alt=run(chat,"生成简报",overrideId=other_profile["id"])
    assert done(alt)["run"]["modelName"]=="second"
    run(chat,"继续完善",409,threadId=alt["threadId"],previousId=alt["id"])
    switched=run(chat,"继续完善",threadId=alt["threadId"],previousId=alt["id"],changeModel=True)
    assert done(switched)["answer"]["text"]=="简报已完善"
    assert user.call(f"/ai/threads/{alt['threadId']}")["items"][0]["run"]["modelName"]=="second"
    assert done(run(chat,"核实推理档",effort="high"))["answer"]["text"]=="推理强度已传递"
    run(chat,"错误强度",400,effort="high",overrideId=plain["id"])
    run(chat,"片段核验",400,threadId=alt["threadId"],previousId=switched["id"],quoteId=alt["id"],quoteFragment="不存在的内容")
    quoteopts={"threadId":first["threadId"],"previousId":first["id"],"quoteId":first["id"]}
    again=run(chat,"引用这句",replaceId=quoted["id"],**quoteopts)
    assert done(again)["answer"]["text"]=="引用已核实"
    fragment=run(chat,"片段核验",threadId=alt["threadId"],previousId=switched["id"],quoteId=alt["id"],quoteFragment="简报")
    assert done(fragment)["answer"]["text"]=="片段正确"
    passed("原会话切换授权模型、沿用前文、按能力传递推理强度、引用片段核验与引用重发")
    file={"name":"内部资料.md","data":base64.b64encode("附件合成样例".encode()).decode()}
    assert user.call("/ai/files/preview",file)["text"]=="附件合成样例"
    run(chat,"提取要点",400,files=[file])
    m=run(chat,"提取要点",files=[file],consent=True)
    assert done(m)["answer"]["text"]=="内网附件要点"
    loc=f"/ai/runs/{m['id']}/files"
    assert user.call(loc)[0]["data"]==file["data"]
    admin.call(loc,want=403)
    replay=run(chat,"提取要点",threadId=m["threadId"],replaceId=m["id"],reuseFiles=True,consent=True)
    assert done(replay)["answer"]["text"]=="内网附件要点"
    assert user.call(f"/ai/runs/{replay['id']}/files")[0]["data"]==file["data"]
    img={"name":"test.png","data":"iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="}
    page={"agentId":chat["id"],"skillId":writer["id"],"image":img,"consent":True}
    user.call("/knowledge/ocr",page,want=403)
    admin.call("/knowledge/ocr",{**page,"consent":False},want=403)
    recognized=admin.call("/knowledge/ocr",page)
    assert user.call("/ai/files/page",page)["body"]==recognized["body"]
    user.call("/ai/files/page",{**page,"consent":False},want=403)
    assert recognized["body"]=="附件图像已识别"
    document={"title":"测试扫描页","department":"华东运营","level":"member","confirm":True,"key":secrets.token_hex(16),
        "pages":[{"body":"表格 序号 金额 单位"},{"body":recognized["body"],"image":img}]}
    d=admin.call("/knowledge/import",document)
    assert d["pageCount"]==2 and admin.call("/knowledge/import",document)["id"]==d["id"]
    admin.call("/knowledge/import",{**document,"title":"已变动"},want=409)
    hits=user.call("/search",{"query":"附件图像已识别"})["items"]
    assert hits[0]["id"]==str(d["id"]) and hits[0]["page"]==2 and "raster" not in str(hits)
    evidence=f"/documents/{d['id']}/page?revision=1&page=2"
    assert user.call(evidence)["raster"]
    admin.call(f"/documents/{d['id']}",{"revision":1},"DELETE")
    user.call(evidence,want=404)
    passed("授权内网视觉识别、逐页核对、导入去重、精确定位与撤回")
    assert done(run(chat,"看图",files=[img],consent=True))["answer"]["text"]=="附件图像已识别"
    run(streaming,"看图",400,files=[img],consent=True)
    files={"overrideId":plain["id"],"files":[img],"consent":True}
    run(chat,"转述图片",400,**files)
    assisted=done(run(chat,"转述图片",routeFiles=True,**files))
    assert assisted["answer"]["text"]=="主模型依据转录回答"
    assert assisted["answer"]["route"]=={"model":"assistant","service":"office","count":1}
    assert assisted["run"]["serviceAlias"]=="textonly"
    assert sql(mode,f"select string_agg(service,',' order by id) from ai_usage where run_id={assisted['run']['id']};","zhiheng")=="office,textonly"
    passed("纯文本员工拒绝未同意的跨模型处理，显式同意后按模态分流、独立计量和标注服务")
    begin=run(chat,"长对话验收 2026年六月 华东运营 净回款",files=[file],consent=True)
    previous=done(begin)
    for i in range(2,10):
        previous=done(run(chat,f"长对话验收 第{i}轮",threadId=begin["threadId"],previousId=previous["run"]["id"]))
        if i>=8:
            assert previous["answer"]["text"]=="2026年六月 华东运营 净回款"
            assert previous["answer"]["context"]=={"recent":6,"summarized":i-7,"reused":i==9}
            assert "historyCache" not in previous["run"]
    ident=previous["run"]["id"]
    sql(mode,f"delete from ai_files where run_id={begin['id']};","zhiheng")
    user.call(f"/ai/runs/{ident}",want=403)
    run(chat,"长对话验收 重试",403,threadId=begin["threadId"],previousId=ident,quoteId=begin["id"])
    passed("第八轮保留初始口径，第九轮复用摘要，首轮附件撤回后读取与引用都拒绝")
    passed("内网对话固定模型、引用回答、资料预览、图文附件与备用服务授权隔离")
    verify_media(user,admin,first["id"])
    material=admin.call("/documents",{"title":"本地指标","department":"华东运营","level":"member","body":"财务核准计入发生日。"})
    dossier=user.call("/knowledge/briefs",{"title":"跨库核对","focus":"收款","materials":[{"id":material["id"],"revision":1}],"remote":True})
    reading=user.call(f"/knowledge/briefs/{dossier['id']}")
    assert [h["source"] for h in reading["items"]]==["平台知识库","WeKnora"] and "unapproved" not in str(reading)
    assert reading["readings"][1]["matched"] and "收款" in reading["readings"][1]["quote"]
    admin.call(f"/knowledge/briefs/{dossier['id']}",want=404)
    passed("本地专题与授权 WeKnora 资料合并，过滤越权来源")
    wiki="/knowledge/wiki"
    assert user.call(wiki)["targets"]==["east"] and not admin.call(wiki)["targets"]
    book=user.call(wiki,{"title":"财务手册","focus":"财务","materials":[{"id":material["id"],"revision":1}]})
    bookpath=wiki+"/"+str(book["id"])
    current=user.call(bookpath+"/note",{"revision":1,"key":"overview","note":"私人说明 [1]"})
    dispatch={"revision":current["revision"],"mode":"draft","base":"east","key":"overview"}
    user.call(bookpath+"/dispatch",{**dispatch,"base":"south"},want=403)
    def submit(**delta):
        return user.call(bookpath+"/dispatch",{**dispatch,**delta})
    req=submit()
    out=wiki+"/outbox/"
    assert req["id"] in [v["id"] for v in admin.call(wiki+"/outbox?review=1")]
    payload=admin.call(out+str(req["id"]))
    assert "私人说明" not in str(payload) and "核准计入发生日" in payload["payload"]["content"] and key not in str(payload)
    user.call(bookpath+"/dispatch",dispatch,want=409)
    action={"decision":"approve","digest":req["digest"]}
    user.call(out+str(req["id"]),action,want=403)
    admin.call(out+str(req["id"]),{**action,"digest":"bad"},want=409)
    receipt=admin.call(out+str(req["id"]),action)
    assert receipt["status"]=="sent" and receipt["remoteId"]=="manual-01",receipt
    admin.call(out+str(req["id"]),action,want=409)
    unconfirmed=submit(mode="publish")
    assert admin.call(out+str(unconfirmed["id"]),{"decision":"approve","digest":unconfirmed["digest"]})["status"]=="uncertain"
    user.call(bookpath+"/dispatch",{**dispatch,"mode":"publish"},want=409)
    passed("WeKnora 独立写入凭证、目标限制、复核、防重复、未确认不重放、私人批注不写回")
    note_path=f"/ai/agents/{chat['id']}/memory"
    prefs={"kind":"preference","body":"用三条短句","days":7,"skillId":writer["id"],"pinned":True}
    note=user.call(note_path,prefs)
    note_id=note["id"]
    refs=[{"id":note_id,"revision":note["revision"]}]
    assert admin.call(note_path+"?skillId="+str(writer["id"]))==[]
    admin.call(f"/ai/memory/{note_id}",{"revision":1},"DELETE",404)
    remembered=run(chat,"生成简报",memories=refs)
    out=done(remembered)
    assert out["answer"]["text"]=="记忆已用于本次简报" and out["run"]["memoryCount"]==1
    assert "用三条短句" not in str(out)
    assert done(run(chat,"生成简报"))["answer"]["text"]=="内部简报草稿"
    run(chat,"继续完善",409,previousId=remembered['id'])
    user.call(note_path,{**prefs,**refs[0],"body":"只写一句"})
    user.call(f"/ai/runs/{remembered['id']}",want=409)
    run(chat,"生成简报",409,memories=refs)
    user.call(f"/ai/memory/{note_id}",{"revision":2},"DELETE")
    run(chat,"生成简报",409,memories=[{"id":note_id,"revision":2}])
    passed("偏好逐次选择、管理员不可读、禁用后不携带、撤回与旧上下文失效")
    passed("登记内网模型、服务测试、数字员工多轮文本对话和敏感响应拒绝")
    hub=note_path+"-hub"
    def memory_view(who=user):
        return who.call(hub+"?skillId="+str(writer["id"]))
    config={"skillId":writer["id"],"revision":0,"enabled":True,"consolidate":False}
    done(run(chat,"以后请用三条短句"))
    assert memory_view()["inbox"]==[] and not memory_view()["settings"]["enabled"]
    user.call(hub,config,"PUT")
    user.call(hub,config,"PUT",409)
    done(run(chat,"请记住：密码不能留存"))
    assert not memory_view()["inbox"]
    for i in range(2):
        done(run(chat,"以后请用三条短句"))
    candidate=memory_view()["inbox"][0]
    assert candidate["score"]==2 and candidate["body"]=="用三条短句"
    assert not memory_view(admin)["inbox"]
    path=f"/ai/memory-inbox/{candidate['id']}"
    confirm={"revision":candidate["revision"],"accept":True,"days":7,"body":candidate["body"]}
    admin.call(path,confirm,want=404)
    user.call(path,{**confirm,"revision":1},want=409)
    ref={"id":user.call(path,confirm)["id"],"revision":1}
    src=f"/ai/memory/{ref['id']}"
    target={"agentId":alternate["id"],"skillId":writer["id"],"revision":1}
    dest=f"/ai/agents/{alternate['id']}/memory"
    url=dest+"?skillId="+str(writer["id"])
    run(alternate,"生成简报",409,memories=[ref])
    link=user.call(src+"/link",target)
    assert user.call(url)[0]["linkId"]==link["id"] and not admin.call(url)
    linked={**ref,"linkId":link["id"]}
    cross=run(alternate,"生成简报",memories=[linked])
    assert done(cross)["answer"]["text"]=="记忆已用于本次简报"
    assert user.call(url)[0]["recalls"]==1
    user.call(f"/ai/memory-links/{link['id']}",{"revision":1},"DELETE")
    assert not user.call(url)
    user.call(src+"/link",target)
    user.call(f"/ai/runs/{cross['id']}",want=409)
    extra=user.call(note_path,{**prefs,"body":"复核来源"})
    user.call(hub,{**config,"revision":1,"now":True},"PUT")
    sug=memory_view()["inbox"][0]
    assert sug["kind"]=="summary" and "复核来源" in sug["body"]
    user.call(f"/ai/memory-inbox/{sug['id']}",{"revision":sug["revision"],"accept":False})
    user.call(hub,{**config,"revision":2,"now":True},"PUT")
    user.call(note_path,{**prefs,**ref,"body":"新的偏好"})
    assert not user.call(url) and not memory_view()["inbox"]
    value={"kind":"preference","body":"中文标题"}
    archive={"confirm":True,"format":"zhiheng.preferences.v1","skillId":writer["id"],"items":[value,value]}
    user.call(dest+"-import",archive,want=400)
    assert not user.call(url)
    user.call(dest+"-import",{**archive,"items":[value]})
    assert len(user.call(url))==1
    done(run(chat,"请记住：优先列出来源"))
    assert memory_view()["inbox"]
    user.call(hub,{**config,"revision":3,"enabled":False,"consolidate":True},"PUT")
    assert not [v for v in memory_view()["inbox"] if v["kind"]=="preference"]
    passed("按需自动提取、敏感偏好过滤、记忆归纳、确认与撤销、跨员工授权及快照导入回滚")
    assert "answer" not in done(run(streaming,"拒绝切换"),"failed")
    job=run(streaming,"经营简报")
    prefix=f"/ai/runs/{job['id']}"
    admin.call(prefix+"/stream",want=404)
    payload=user.call(prefix+"/stream",raw=True).decode()
    assert key not in payload and "event: progress" in payload
    frames=[json.loads(s[6:]) for s in payload.splitlines() if s.startswith("data: ")]
    assert any(f.get("draft") in ("本周","本周费用") for f in frames) and frames[-1]["state"]=="succeeded"
    answer=done(job)
    assert answer["run"]["switched"] and answer["answer"]["text"]=="本周费用下降"
    assert answer["run"]["serviceAlias"]=="fast"
    user.call("/ai/runtime",want=403)
    stats=admin.call("/ai/runtime")
    assert key not in str(stats) and "费用下降" not in str(stats)
    fast=next(v for v in stats["services"] if v["service"]=="fast")
    assert fast["calls"]==1 and fast["input"]==71 and fast["output"]==6 and fast["quota"]==2
    user.call("/ai/costs",want=403)
    user.call("/ai/runtime/"+str(job["id"])+"/events",want=403)
    events=user.call(prefix+"/events")
    assert "经营简报" not in str(events) and "本周费用下降" not in str(events)
    assert all("amount" not in x for x in events["attempts"])
    assert events["events"][0]["state"]=="queued" and events["events"][-1]["state"]=="succeeded"
    trace=admin.call("/ai/runtime/"+str(job["id"])+"/events")
    assert [x["service"] for x in trace["attempts"]]==["busy","fast"],trace["attempts"]
    assert trace["attempts"][-1]["amount"]=="0.00047500"
    price={"enabled":True,"inputRate":1000,"outputRate":4000,"revision":0}
    admin.call("/ai/providers/fast/price",price,"PUT")
    admin.call("/ai/providers/fast/price",price,"PUT",409)
    assert done(run(streaming,"再来一份"))["answer"]["text"]=="本周费用下降"
    limited=done(run(streaming,"配额不足"),"failed")
    assert "今日请求限额" in limited["run"]["detail"]
    priced=next(x for x in admin.call("/ai/costs")["items"] if x["service"]=="fast")
    assert priced["billed"]==2 and priced["amount"]=="0.00142500",priced
    unpriced=next(x for x in admin.call("/ai/costs")["items"] if x["service"]=="office")
    assert unpriced["billed"]==0
    passed("服务发现、参数拦截、切换事件、成本隔离、历史单价和缺失用量")
    passed("内网模型故障切换、拒绝授权时不切换、真实 SSE 增量、用量计数与每日限额")
    def usage(alias):
        return next((s for s in admin.call("/ai/runtime")["services"] if s["service"]==alias),None)
    # Keep both submissions inside one rate-limit and same-day accounting window.
    if len(requests)>=29:
        time.sleep(max(0,61-time.monotonic()+requests[-29]))
    midnight=(time.time()+8*3600)%86400
    if midnight>=86375:
        time.sleep(86401-midnight)
    first=run(budget,"等待额度复核")
    reserved=wait(lambda:usage("budget"),limit=8)
    assert reserved["outputQuota"]==1606 and reserved["held"]==1600 and not reserved["output"]
    try:
        assert "今日输出额度不足" in done(run(budget,"并发申请"),"failed")["run"]["detail"]
        assert usage("budget")["held"]==1600
    finally:
        (cert/"release-budget").write_text("ok")
    assert done(first)["answer"]["text"]=="本周费用下降"
    assert not usage("budget")["held"] and usage("budget")["output"]==6
    assert done(run(budget,"按实结算后"))["answer"]["text"]=="本周费用下降"
    assert "今日输出额度不足" in done(run(budget,"超出额度"),"failed")["run"]["detail"]
    assert usage("budget")["calls"]==2 and usage("budget")["output"]==12
    assert done(run(unmetered,"生成简报"))["answer"]["text"]=="内部简报草稿"
    assert "今日输出额度不足" in done(run(unmetered,"生成简报"),"failed")["run"]["detail"]
    assert usage("unmetered")["held"]==1600 and usage("unmetered")["outputCount"]==0
    passed("模型并发预留、按实际输出结算、超额拦截和未返回用量时保守计费")
    run(bot, "工单 317", 400, actor="another")
    pending = run(bot, "工单 317")
    assert pending["state"] == "pending"
    review = admin.call("/ai/reviews")[0]
    assert (review["id"],review["login"],review["department"],review["toolName"],review["execution"]) == (pending["id"],"tool.tester","华东运营","office/ticket_status","工单 317")
    path = f"/ai/reviews/{pending['id']}"
    user.call(path, {"decision":"approve"}, want=403)
    admin.call(path, {"decision":"approve"})
    admin.call(path, {"decision":"approve"}, want=409)
    assert done(pending)["answer"]["text"] == "工单 317 · 华东运营 · 审核中"
    assert "工单 317" not in str(admin.call("/ai/runs?all=1"))
    assert sql(mode,f"select count(*) from ai_delegation_receipts where run_id={pending['id']};","zhiheng")=="1"
    assert int(sql(mode,"select count(*) from events where action='mcp.refuse';","zhiheng"))>=2
    old,updated=secrets.token_hex(16),secrets.token_hex(18)
    admin.call("/system/departments",{"name":"华西运营","key":"华西运营","active":True})
    admin.call("/users",{"login":"tool.west","department":"华西运营","name":"跨部门工具","active":True,"roleIds":[role["id"]],"password":old})
    west=LocalClient().login("tool.west",old)
    west.call("/password",{"old":old,"new":updated})
    west.login("tool.west",updated)
    def west_call(question):
        x=west.call(f"/ai/agents/{bot['id']}/run",{"key":secrets.token_hex(16),"question":question})
        assert x['state']=='pending'
        admin.call(f"/ai/reviews/{x['id']}",{"decision":"approve"})
        return x["id"]
    wid=west_call("工单 317")
    assert wait(lambda:(west.call(f"/ai/runs/{wid}").get("answer") or {}).get("text"),limit=18)=="工单 317 · 华西运营 · 已完成"
    revoked=west_call("工单 718")
    wait(lambda:sql(mode,f"select count(*) from events where action='mcp.issue' and target='office · #{revoked}';","zhiheng")=="1",limit=12)
    west.call("/password",{"old":updated,"new":secrets.token_hex(18)})
    wait(lambda:sql(mode,f"select state from ai_runs where id={revoked};","zhiheng")=="failed",limit=14)
    assert sql(mode,f"select count(*) from ai_delegation_receipts where run_id={revoked};","zhiheng")=="0"
    passed("MCP 签名身份委托、跨部门区分、端点验签、一次性核销与执行中撤权")
    initial_ticket=pending
    path=f"/ai/agents/{bot['id']}/route-tool"
    assert user.call(path,{"question":"申请额度"})["choice"]["skillId"]==local_skill["id"]
    assert user.call(path,{"question":"什么时间"})=={"matched":False}
    assert user.call(path,{"question":"工单 额度"})=={"matched":False}
    for args in ({},{"count":0},{"count":9},{"count":2.3},{"count":2,"actor":"admin"}):
        run(bot,"申请额度",400,skillId=local_skill["id"],arguments=args)
    pending=run(bot,"申请额度",skillId=local_skill["id"],arguments={"count":2})
    assert json.loads(admin.call("/ai/reviews")[0]["arguments"])=={"count":2}
    admin.call(f"/ai/reviews/{pending['id']}", {"decision":"approve"})
    answer=done(pending)["answer"]
    assert answer["structured"]=={"count":2,"status":"ok"} and answer["text"]=="tool.tester · 华东运营 · 2"
    pending=run(bot,"工单 317",skillId=legacy_skill["id"])
    admin.call(f"/ai/reviews/{pending['id']}", {"decision":"approve"})
    assert done(pending)["answer"]["text"]=="工单 317 · 华东运营 · 审核中"
    passed("MCP 独立 SSE、标准流 WASI 进程、选工具歧义、参数限制与双人审批")
    verify_planning(user,admin,chat,alternate,writer,bot,skill)
    same=run(bot,"工单 317")
    approve={"decision":"approve","reason":"受限只读查询","reuse":{"scope":"employee","minutes":15,"count":2}}
    assert next(r for r in admin.call("/ai/reviews") if r["id"]==same["id"])["canReuse"]
    admin.call(f"/ai/reviews/{same['id']}",{**approve,"reuse":{**approve["reuse"],"count":11}},want=400)
    admin.call(f"/ai/reviews/{same['id']}",approve)
    done(same)
    grant=admin.call("/ai/tool-approvals")[0]
    approved=run(bot,"工单 317")
    assert approved["state"]=="queued" and approved["reuseId"]==grant["id"]
    assert done(approved)["answer"]["text"].endswith("审核中")
    assert admin.call("/ai/tool-approvals")[0]["remaining"]==1
    assert run(bot,"工单 318")["state"]=="pending"
    user.call("/ai/tool-approvals",want=403)
    admin.call(f"/ai/tool-approvals/{grant['id']}",{},method="DELETE")
    assert admin.call("/ai/tool-approvals")[0]["revokedAt"]
    passed("同参数只读审批授权、次数上限、换参数重新审批、拒绝越权和撤销")
    policy="/ai/tool-policy"
    user.call(policy,want=403)
    draft={"base":0,"rules":[{"name":"只读演练","enabled":True,"tool":"office/ticket_status","block":True}]}
    admin.call(policy+"/preview",{"base":0,"rules":[{"name":"非法","allow":True}]},want=400)
    preview=admin.call(policy+"/preview",draft)
    assert preview["blocked"]>0 and preview["added"]==preview["blocked"]
    admin.call(policy,{**draft,"rules":[],"token":preview["token"]},"PUT",409)
    version=admin.call(policy,{**draft,"token":preview["token"]},"PUT")
    run(bot,"工单 317",403)
    user.call(f"/ai/runs/{approved['id']}",want=403)
    next_rules={"base":version["id"],"rules":[{**draft["rules"][0],"enabled":False}]}
    token=admin.call(policy+"/preview",next_rules)["token"]
    admin.call(policy,{**next_rules,"token":token},"PUT")
    assert len(admin.call(policy))==2
    passed("策略预览范围、预览内容绑定、禁用后禁止读取、原权限重查与版本留痕")
    another = run(bot, "工单 317")
    assert another["state"]=="pending"
    admin.call(f"/ai/tools/{tool['id']}", {**tool, "note":"升级服务说明"}, "PUT")
    admin.call(f"/ai/reviews/{another['id']}", {"decision":"approve"}, want=409)
    user.call(f"/ai/runs/{initial_ticket['id']}", want=409)
    assert user.call(f"/ai/runs/{pending['id']}")["answer"]["text"]=="工单 317 · 华东运营 · 审核中"
    passed("MCP 只读清单、强制审批、身份注入、重复决策与工具变更后阻断旧请求")

    roster = [{"agentId":x["id"],"skillId":writer["id"],"duty":name} for x,name in [(chat,"负责总结"),(alternate,"负责复核")]]
    t = admin.call("/ai/teams",{"config":{"name":"讨论组","enabled":True,"leadId":chat["id"],"members":roster,"coordinator":True}})
    b = user.call(f"/ai/teams/{t['id']}/start",{"revision":1,"key":secrets.token_hex(12),"goal":"团队内测","share":True,"rounds":1})
    url = f"/ai/team-runs/{b['id']}"
    def reviewed():
        status=user.call(url+"?summary=1")["board"]
        assert status["state"] in ("working","completed"),[(x["state"],x.get("issue")) for x in status["steps"]]
        return status["state"]=="completed"
    wait(reviewed,limit=42)
    result=user.call(url)
    assert [x["text"] for x in result["answers"].values()]==["原始候选","复核提出补充","已核实两方意见"]
    assert "原始候选" not in str(result["board"])
    user.call(url+"/action",dict(revision=result["board"]["revision"],action="reply",step=1,message="追问前序成员"))
    wait(reviewed,limit=40)
    appended=user.call(url)
    assert appended["board"]["id"]==b["id"] and appended["answers"]["4"]["text"]=="原成员已追加说明"
    assert appended["board"]["steps"][3]["task"]["needs"]==[1]
    assert user.call(url+"/member?step=4")["attempts"][0]["answer"]["text"]=="原成员已追加说明"
    passed("同一内网模型拆分与复核、指定成员单独追问、审批记录回放和原任务同步")
    draft_goal=done(run(chat,"/目标 起草复核"))
    assert draft_goal["answer"]["goalTool"]["tool"]=="setGoal"
    seed=draft_goal["run"]
    import datetime, io, zipfile
    today=datetime.datetime.now(datetime.timezone(datetime.timedelta(hours=8))).date().isoformat()
    def dialogue_sheet(consent=True):
        payload=admin.call("/ai/runtime/operations",{"from":today,"to":today,"transcript":consent},raw=True)
        with zipfile.ZipFile(io.BytesIO(payload)) as book:
            return book.read("xl/worksheets/sheet5.xml").decode()
    access_url=f"/ai/runs/{seed['id']}/transcript"
    assert "/目标 起草复核" not in dialogue_sheet()
    admin.call(access_url,{"allow":True},"PUT",404)
    user.call(access_url,{"allow":True},"PUT")
    assert "/目标 起草复核" not in dialogue_sheet(False)
    assert "/目标 起草复核" in dialogue_sheet()
    user.call(access_url,{"allow":False},"PUT")
    assert "/目标 起草复核" not in dialogue_sheet()
    passed("运营报告双重授权、正文逐条同意、默认隐藏、禁止代授权、撤回生效")
    command=dict(runId=seed["id"])
    goal_row=user.call("/ai/goals/from-chat",command)
    assert user.call("/ai/goals/from-chat",command)["id"]==goal_row["id"]
    task_url="/ai/goals/"+str(goal_row["id"])
    def ready_goal(state):
        def fetch_goal():
            row=user.call(task_url+"?summary=1")["board"]
            assert row["state"] in (state,"working"),row["state"]
            return row if row["state"]==state else None
        return wait(fetch_goal,limit=35)
    first=ready_goal("inspect")
    extra=done(run(chat,"/目标 检查来源",threadId=seed["threadId"],previousId=seed["id"]))["run"]
    data=dict(revision=first["revision"],action="appendCheck",proposalId=extra["id"])
    user.call(task_url+"/action",data)
    second=ready_goal("inspect")
    assert len(second["steps"])==2 and second["steps"][1]["state"]=="waiting"
    user.call(task_url+"/action",{**data,"revision":second["revision"]},want=409)
    user.call(task_url+"/action",dict(action="accept",step=1,revision=second["revision"]))
    final=ready_goal("inspect")
    assert final["steps"][1]["state"]=="inspect"
    ending=done(run(chat,"/目标 申请结束",threadId=seed["threadId"],previousId=extra["id"]))["run"]
    different=done(run(chat,"/目标 申请结束"))["run"]
    request_end=dict(action="finish",step=2,revision=final["revision"],proposalId=ending["id"])
    user.call(task_url+"/action",{**request_end,"proposalId":different["id"]},want=404)
    user.call(task_url+"/action",request_end)
    ready_goal("completed")
    passed("员工目标建议、用户确认、幂等建立与追加条件、逐步验收、跨会话拒绝完成")

    def goal(question,calls,state):
        task={"title":"汇总","question":question,"agentId":chat["id"],"skillId":writer["id"]}
        rule={"kind":"json","slot":"brief","fields":["summary","items"]}
        b=user.call("/ai/goals",{"title":"验收","goal":"报告校验","key":secrets.token_hex(14),"tasks":[task],"checks":[rule],"budget":{"calls":calls,"repairs":3}})
        path="/ai/goals/"+str(b["id"])
        def finished():
            x=user.call(path+"?summary=1")["board"]
            if x["state"]==state:return x
            assert x["state"] in ("cooldown","working"),(x["state"],x.get("issue"),x["steps"][0].get("issue"))
        return wait(finished,limit=32),path
    x,path=goal("尝试修订",1,"paused")
    assert x["policy"]["modelCalls"]==1 and len(user.call(path+"/attempts"))==1
    user.call(path+"/action",{"revision":x["revision"],"action":"budget","budget":{"calls":2}})
    user.call(path+"/action",{"revision":x["revision"]+1,"action":"resume"})
    wait(lambda:user.call(path+"?summary=1")["board"]["state"]=="completed",limit=35)
    assert [v["state"] for v in user.call(path+"/attempts")]==["accepted","revision"]
    x,path=goal("保持不变",4,"blocked")
    assert x["policy"]["modelCalls"]==2 and "未变化" in x["steps"][0]["issue"]
    passed("目标按模型请求预算暂停与续跑、按输出内容验收、重复产物自动中止修订")
    qa_crew.verify(admin, profile["id"])


def verify_folders(admin,user):
    scan=root/"qa"/"policies"
    folders="/knowledge/folders"
    user.call(folders,want=403)
    def read():return admin.call(folders)[0]
    def act(action):
        return admin.call(folders+"/inbox",{"revision":read()["revision"],"action":action,"minutes":5})
    def records():return {x["path"]:x for x in read()["files"]}
    assert not act("enable")["issue"]
    first=records()["first.md"]
    assert first["state"]=="synced" and records()["bad.txt"]["state"]=="failed"
    path=f"/documents/{first['documentId']}/page?revision=1&page=1"
    assert "SYNC-9083" in user.call(path)["body"]
    act("scan")
    assert first==records()["first.md"]
    (scan/"bad.txt").write_text("SYNC-2502 更正")
    def retry_until(action,check):
        # The host-to-VM read-only bind may become visible after the first scan.
        for _ in range(5):
            result=act(action)
            data=records()
            if check(data):return
            time.sleep(0.6)
        raise AssertionError((result,data))
    retry_until("retry",lambda rows:rows["bad.txt"]["state"]=="synced")
    (scan/".first.tmp").write_text("SYNC-9918 发布")
    (scan/".first.tmp").replace(scan/"first.md")
    (scan/"third.txt").write_text("SYNC-5297 新制度")
    def updated(rows):
        return len(rows)==3 and all(v["state"]=="synced" for v in rows.values()) and rows["first.md"]["updatedAt"]!=first["updatedAt"] and sql(mode,f"select body from documents where id={first['documentId']} and not retired;","zhiheng").startswith("SYNC-9918")
    retry_until("scan",updated)
    revision=int(sql(mode,f"select revision from documents where id={first['documentId']};","zhiheng"))
    assert revision>=2
    assert len(records())==3 and first["documentId"]==records()["first.md"]["documentId"]
    user.call(path,want=404)
    assert "SYNC-9918" in user.call(path.replace("revision=1",f"revision={revision}"))["body"]
    admin.call("/documents/"+str(first["documentId"]),{"revision":revision},method="DELETE",want=409)
    (scan/"first.md").unlink()
    retry_until("scan",lambda rows:rows["first.md"]["state"]=="withdrawn")
    user.call(path.replace("revision=1",f"revision={revision}"),want=404)
    act("pause")
    assert all(v["state"]=="withdrawn" for v in records().values())
    passed("目录新增、变更、撤回、停止、同内容去重、异常重试和手工删除保护")


def verify_hooks(a):
    base="/developer/hooks"
    p={"topics":["business.event"]}
    a.call(base,{**p,"alias":"retry","url":"https://unlisted"},want=400)
    a.call(base,{"topics":["unknown"],"alias":"retry"},want=400)
    def subscribe(name):
        result=a.call(base,{**p,"alias":name})
        return base+"/"+str(result["id"])
    target=subscribe("retry")
    a.call(base,{**p,"alias":"retry"},want=409)
    blocked=subscribe("redirect")
    assert key not in str(a.call("/developer"))
    n=a.call(blocked+"/test",{})
    def history(path,state):
        def check():
            rows=a.call(path+"/history")
            if rows and rows[0]["state"]==state:return rows[0]
        return wait(check,limit=18)
    failed=history(blocked,"failed")
    assert failed["httpCode"]==307 and failed["attempts"]==1
    a.call("/developer/deliveries/"+str(n["id"])+"/retry",{})
    assert history(blocked,"delivered")["attempts"]==2
    a.call(blocked,{},"DELETE")
    a.call(blocked+"/test",{},want=403)
    pat=a.call("/developer/tokens",{"name":"内网接口","scopes":["event"],"days":1})
    headers={"Authorization":"Bearer "+pat["token"],"Cookie":"","X-CSRF-Token":""}
    body={"eventId":secrets.token_hex(16),"topic":"sales.closed","content":"禁止出现在回调中的业务内容"}
    for _ in range(2):a.call("/ai/events",body,headers=headers)
    good=history(target,"delivered")
    assert good["attempts"]==2 and good["httpCode"]==204 and good["topic"]=="business.event"
    assert len(a.call(target+"/history"))==1 and body["content"] not in str(good)
    a.call(target,{},"DELETE")
    a.call("/developer/tokens/"+str(pat["item"]["id"]),{},"DELETE")
    passed("签名出站通知、仅状态、业务事件去重、临时故障自动重投、拒绝重定向与人工重试")

def verify():
    subprocess.run(["sh", "scripts/start.sh"], cwd=root, env=ENV, check=True, stdout=subprocess.DEVNULL)
    guest = LocalClient()
    info = guest.call("/info")
    assert info["oidc"] and info["weknora"] and info["model"] and not info["demo"]
    initial = settings(mode)["ZH_ADMIN_PASSWORD"]
    admin = guest.login("admin", initial)
    fresh = secrets.token_hex(18)
    qa_onboarding.verify(LocalClient,admin,initial,fresh)
    if "--crew" in sys.argv:
        model = admin.call("/ai/models", {"name":"联调模型","code":"crew_trial","active":True,"provider":"office"})
        completed = qa_crew.verify(admin, model["id"])
        member = qa_crew.rejection(admin, LocalClient, model["id"])
        qa_growth.verify(admin, member, completed)
        return
    account = {
        "login": "sso.demo",
        "name": "内网联调",
        "role": "member",
        "department": "华东运营",
        "active": True,
        "subject": "synthetic-employee",
    }
    saved = admin.call("/users", account)
    assert saved["sso"] and not saved["mustChange"]
    admin.call("/users", {**account, "login": "same.subject"}, want=409)
    admin.call("/users", {**account, "password": secrets.token_hex(18)}, want=400)
    path = "/users/" + str(saved["id"])
    admin.call(path, {**account, "subject": "another", "revision": 1}, "PUT", 409)
    guest = LocalClient()
    guest.call("/login", {"login": account["login"], "password": "testing-local-login"}, want=401)
    callback("unknown-identity", False)
    actor = callback(account["subject"], True)
    who = actor.call("/me")["user"]
    assert who["sso"] and who["role"] == "member" and who["department"] == "华东运营"
    assert "subject" not in who and "subject" not in str(actor.call("/users"))
    actor.call("/password", {"old": "ignored", "new": secrets.token_hex(18)}, want=403)
    actor.call("/events", want=403)
    passed("模拟内网 OIDC 服务，HTTPS/JWKS、PKCE、重复回调、未绑定身份、重复绑定和角色隔离")
    verify_login_sources(admin,account,info,fresh)
    data = {"kind": "csv", "name": "合同测试", "csv": (ROOT / "deploy/sample.csv").read_text()}
    s = admin.call("/sources", data)
    spec = {
        "dateField": "c0",
        "deptField": "c1",
        "dimensions": [{"name": "城市", "key": "c2", "level": "member"}],
        "metrics": [metric("sales", "收入", "c3"), metric("restricted_metric", "管控指标", "c4", "admin")],
    }
    release(admin, admin.call(f"/sources/{s['id']}/publish", {"revision": s["revision"], "spec": spec}))
    q = {"question": "六月前三天各城市收入", "sourceId": s["id"]}
    result = actor.call("/ask", q)["result"]
    approx(result["total"]["sales"], 5400.5)
    assert result["scope"] == "华东运营" and len(result["rows"]) == 2
    actor.call("/ask", {**q, "question": "越权指标"}, want=403)
    actor.call("/ask", {**q, "question": "服务故障"}, want=502)
    passed("模拟内网模型生成计划后由 Rill 取数，隐藏字段未发往模型，未授权计划拒绝，服务故障不返回虚构值")
    knowledge = {"query": "哪一天计入？", "answer": True}
    evidence = actor.call("/search", knowledge)
    assert (
        len(evidence["items"]) == 1
        and evidence["items"][0]["source"] == "WeKnora"
        and "unapproved" not in str(evidence)
    )
    assert evidence["quotes"] == [{"citation": 1, "text": "订单在财务确认收款后计入日报。"}]
    bad = actor.call("/search", {**knowledge, "query": "引用不存在"})
    assert bad["warning"] and not bad["quotes"] and "unapproved" not in str(bad)
    assert not admin.call("/search", knowledge)["items"]
    verify_hooks(admin)
    verify_folders(admin,actor)
    qa_channels.verify(admin,s['id'],LocalClient,key,lambda cmd:sql(mode,cmd,'zhiheng'))
    verify_assistants(admin)
    admin.call(path, {**account, "revision": 1, "active": False}, "PUT")
    actor.call("/me", want=401)
    callback(account["subject"], False)
    passed("模拟 WeKnora 检索的部门密钥、知识库白名单、引文核验和单点登录账号停用")


prepare()
try:
    verify()
finally:
    assert (
        root.parent == ROOT / ".local"
        and root.name.startswith("qa-enterprise-")
        and settings(mode)["COMPOSE_PROJECT_NAME"] == project(mode)
    )
    dc(mode, "down", "--volumes", "--timeout", "18")
    shutil.rmtree(root)
