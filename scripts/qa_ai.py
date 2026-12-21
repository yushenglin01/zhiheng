"""Regression checks for the intranet digital employees against synthetic data only."""
import json
import secrets
from concurrent.futures import ThreadPoolExecutor

from acceptance import Client, MODE, STAMP, live, passed, plan, wait
from qa import project, settings

if not __debug__ or MODE != "amd64" or settings(MODE)["ZH_MODE"] != "demo" or not project(MODE).startswith("zhiheng-qa-"):
    raise SystemExit("An isolated amd64 fixture is required")


def definition(code, **options):
    return {"name": code+STAMP, "code": code+STAMP, "active": True, **options}


def start(client, worker, text, want=200, **options):
    return client.call(f"/ai/agents/{worker['id']}/run", {"question": text, "key": secrets.token_hex(16), **options}, want=want)


def detail(client, item, want=200):
    return client.call(f"/ai/runs/{item['id']}", want=want)


def finish(client, item, expected="succeeded"):
    def poll():
        value = detail(client, item)
        if value["run"]["state"] in ("queued", "running"):
            return None
        assert value["run"]["state"]==expected, (value["run"]["state"], value["run"].get("detail"))
        return value
    return wait(poll, limit=50)


def check():
    admin=Client().login()
    chen=Client().login("chen")
    for path in ["agents","models","skills","runs","reviews","options","tools","tool-options"]:
        chen.call("/ai/"+path,want=403)
    assert admin.call("/ai/tools")=={"items":[],"targets":[],"verificationKeys":{},"bridge":True}
    admin.call("/ai/tools",definition("fake",service="unapproved",remote="status"),want=400)
    admin.call("/ai/skills",definition("fake",kind="tool",template="{{question}}"),want=400)
    sid=live(admin)["id"]
    models=admin.call("/ai/models")
    assert "endpoint" not in json.dumps(models) and "key" not in json.dumps(models)
    local=next(m for m in models["items"] if m["code"]=="local")
    assert admin.call(f"/ai/models/{local['id']}/test",{})["ok"]
    admin.call("/ai/models",definition("untrusted",provider="not_approved"),want=400)
    admin.call("/ai/models",definition("untrusted",provider="local",endpoint="http://invalid.invalid"),want=400)
    admin.call(f"/ai/models/{local['id']}",local,"PUT",403)
    admin.call("/ai/skills",definition("bad",kind="data",template="{{command}}"),want=400)
    data=admin.call("/ai/skills",definition("yesterday",kind="data",template="昨天{{question}}"))
    knowledge=next(s for s in admin.call("/ai/skills") if s["code"]=="lookup")
    chat=next(s for s in admin.call("/ai/skills") if s["code"]=="writer")
    admin.call("/ai/agents",definition("badchat",modelId=local["id"],skillId=chat["id"]),want=400)
    bot=admin.call("/ai/agents",definition("reviewed",modelId=local["id"],skillId=data["id"],requiresReview=True,sourceId=sid))
    admin.call(f"/ai/skills/{data['id']}",{"revision":data["revision"]},"DELETE",400)
    unused=admin.call("/ai/agents",definition("unused",modelId=local["id"],skillId=knowledge["id"]))
    admin.call(f"/ai/agents/{unused['id']}",{"revision":unused["revision"]},"DELETE")
    agents=admin.call("/ai/agents")["items"]
    analyst=next(x for x in agents if x["code"]=="analyst")
    librarian=next(x for x in agents if x["code"]=="librarian")
    assert any(x["id"]==bot["id"] for x in admin.call("/system/catalog")["agents"])
    passed("模型服务别名校验、本地测试、技能模板、数字员工配置、引用保护和内置项保护")

    role_codes=["ai:agent:view","ai:agent:run","ai:run:view","ai:run:cancel","ai:review:view","ai:review:decide","bi:query:execute","bi:ask:execute","knowledge:document:view","knowledge:document:search"]
    grant={"codes":role_codes,"scope":"department","clearance":"member","agents":[bot["id"],analyst["id"]],"selected":True,"sources":[{"id":sid,"metrics":["spend"],"dimensions":["c2"]}]}
    role=admin.call("/system/roles",definition("operator",grant=grant))
    other=admin.call("/system/roles",definition("wide",grant={"scope":"all","clearance":"manager","codes":["bi:query:execute","bi:ask:execute"]}))
    initial=secrets.token_hex(15)
    pw=secrets.token_hex(15)
    dto={"department":"华东运营","login":"ai"+STAMP,"name":"数字员工测试","roleIds":[role["id"],other["id"]],"password":initial,"active":True}
    acct=admin.call("/users",dto)
    user=Client().login(dto["login"],initial)
    user.call("/password",{"old":initial,"new":pw})
    user.login(dto["login"],pw)
    assert {x["id"] for x in user.call("/ai/agents")["items"]}=={analyst["id"],bot["id"]}
    desk=f"/ai/agents/{analyst['id']}/workspace"
    user.call(desk,want=403)
    admin.call(desk,{"path":"../a.txt","body":"bad"},want=400)
    admin.call(desk,{"path":"手册/配置.json","body":"oops"},want=400)
    file=admin.call(desk,{"path":"周报/口径.md","body":"只提供给所有者"})
    view="/ai/employee-files/"+str(file["id"])
    assert "body" not in next(x for x in admin.call(desk) if x["id"]==file["id"])
    user.call(view,want=403)
    admin.call(desk,{"path":file["path"],"body":"冲突"},want=409)
    body={"revision":1,"path":"定稿/口径.md","body":"已确认"}
    admin.call(view,body,"PUT")
    admin.call(view,body,"PUT",409)
    assert admin.call(view)["body"]=="已确认"
    admin.call(view,{"revision":2},"DELETE")
    admin.call(view,want=404)
    passed("员工独立工作区、虚拟目录限制、正文隔离、重名与并发冲突、重命名和删除")
    start(user,librarian,"投放 ROI",403)
    user.call("/ai/runs?all=1",want=403)
    start(user,bot,"投放消耗",403,sourceId=sid+10000)
    key=secrets.token_hex(16)
    with ThreadPoolExecutor(3) as pool:
        replay=list(pool.map(lambda _:start(user,analyst,"昨天投放消耗",sourceId=sid,key=key),range(3)))
    assert len({d["id"] for d in replay})==1
    start(user,analyst,"其它问题",409,sourceId=sid,key=key)
    result=finish(user,replay[0])["answer"]["result"]
    assert result["scope"]=="华东运营"
    assert result["total"]==chen.call("/query",plan(sid,["spend"]))["total"]
    assert result["total"]!=admin.call("/query",plan(sid,["spend"]))["total"]
    blocked=start(user,analyst,"按游戏呢",sourceId=sid,previousId=replay[0]["id"])
    assert "answer" not in finish(user,blocked,"failed")
    follow=start(user,analyst,"按渠道呢",sourceId=sid,previousId=replay[0]["id"])
    assert finish(user,follow)["answer"]["result"]["plan"]["group"]=="c2"
    denied=finish(user,start(user,analyst,"昨天充值收入",sourceId=sid),"failed")
    assert "answer" not in denied
    detail(admin,replay[0],404)
    assert all("question" not in row and "output" not in row for row in admin.call("/ai/runs?all=1"))
    passed("三次并发提交一次执行、连续追问、跨角色取数限制、Rill 对账和历史隔离")

    req=start(user,bot,"投放消耗")
    assert req["state"]=="pending"
    queue=f"/ai/threads/{req['threadId']}/queue"
    one={"key":secrets.token_hex(12),"anchorId":req["id"],"question":"按渠道呢"}
    admin.call(queue,want=404)
    queued=user.call(queue,one)
    assert user.call(queue,one)["id"]==queued["id"]
    user.call(queue,{**one,"question":"替换"},want=409)
    removed=user.call(queue,{**one,"key":secrets.token_hex(12)})
    user.call(queue,{"id":removed["id"]},"DELETE")
    assert len(user.call(queue)["items"])==1
    review=f"/ai/reviews/{req['id']}"
    user.call(review,{"decision":"approve"},want=403)
    row=next(i for i in admin.call("/ai/reviews") if i["id"]==req["id"])
    assert row["canReview"] and row["input"]=="投放消耗"
    admin.call(review,{"decision":"approve","reason":"核对统计口径"})
    admin.call(review,{"decision":"approve"},want=409)
    assert finish(user,req)["answer"]["result"]["total"]==result["total"]
    child=wait(lambda:next((v for v in admin.call("/ai/reviews") if v.get("previousId")==req["id"]),None),limit=15)
    assert user.call(queue)["latest"]==child["id"] and not user.call(queue)["items"]
    user.call(queue,{**one,"anchorId":child["id"],"key":secrets.token_hex(12)})
    admin.call(f"/ai/reviews/{child['id']}",{"decision":"reject","reason":"不继续"})
    assert wait(lambda:user.call(queue)["items"][0]["state"]=="blocked",limit=14)
    assert user.call(queue)["latest"]==child["id"]
    passed("审批期间排队、重复请求去重、移除、逐条重新审批和上轮拒绝后阻断后续追问")
    another=start(user,bot,"投放消耗")
    admin.call(f"/ai/reviews/{another['id']}",{"decision":"reject","reason":"重复请求"})
    assert finish(user,another,"rejected")["run"]["reason"]=="重复请求"
    cancelled=start(user,bot,"投放消耗")
    user.call(f"/ai/runs/{cancelled['id']}/cancel",{})
    assert finish(user,cancelled,"cancelled")
    admin.call(f"/ai/reviews/{cancelled['id']}",{"decision":"approve"},want=409)
    passed("审批双人制、批准、驳回、取消和重复审批防护")

    doc=admin.call("/documents",{"title":"指标口径"+STAMP,"body":"测试原文"+STAMP,"department":"*","level":"member"})
    found=start(admin,librarian,"指标口径"+STAMP)
    assert finish(admin,found)["answer"]["evidence"]["items"][0]["id"]==str(doc["id"])
    admin.call(f"/documents/{doc['id']}",{"revision":doc["revision"]},"DELETE")
    detail(admin,found,403)
    old=start(user,bot,"投放消耗")
    admin.call(f"/ai/agents/{bot['id']}",{**bot,"note":"更新配置"},"PUT")
    admin.call(f"/ai/reviews/{old['id']}",{"decision":"approve"},want=409)
    user.call(f"/ai/runs/{old['id']}/cancel",{})
    pending=start(user,bot,"投放消耗")
    admin.call(f"/users/{acct['id']}",{**dto,"revision":user.user["revision"],"password":"","limits":{"agents":[]}},"PUT")
    user.call("/ai/agents",want=401)
    user.login(dto["login"],pw)
    assert user.call("/ai/agents")["items"]==[]
    detail(user,replay[0],404)
    assert not any(d["id"]==pending["id"] for d in admin.call("/ai/reviews"))
    admin.call(f"/ai/reviews/{pending['id']}",{"decision":"approve"},want=(403,409))
    passed("文档撤回、配置变更、个人数字员工权限撤销，历史内容与待审请求失效")


if __name__=="__main__":
    check()
