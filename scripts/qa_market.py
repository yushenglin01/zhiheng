"""Organization market, bundle integrity, review and effective behavior."""
import io,base64,zipfile,secrets
from acceptance import Client,STAMP,passed,live
from qa_ai import definition,start,finish
from qa import IDENTITY_WASM
from qa_skill_lab import verify as verify_skill_lab

def pack(data):
    b=io.BytesIO()
    with zipfile.ZipFile(b,"w") as z:
        for name,value in data.items():
            z.writestr(name,value)
    return {"archive":base64.b64encode(b.getvalue()).decode()}

def check():
    admin,member=Client().login(),Client().login("chen")
    member.call("/ai/market",want=403)
    verify_skill_lab(admin,member,pack)
    manifest=f"---\nname: cost{STAMP}\ntitle: 成本复核{STAMP}\nkind: data\ndescription: 测试\n---\n"
    files={"cost/SKILL.md":manifest,"cost/LESSONS.md":"检查日期口径","cost/references/example.txt":"费用"}
    url="/ai/skills/bundle"
    for bad in ("cost/../danger.txt","cost/setup.py","cost/references/over.txt"):
        admin.call(url,pack({**files,bad:"x"*17000}),want=400)
    blocked=admin.call(url,pack({**files,"cost/transform.wasm":b"unknown"}))
    assert blocked["issue"]
    admin.call("/ai/skills",blocked["skill"],want=400)
    preview=admin.call(url,pack({**files,"cost/transform.wasm":IDENTITY_WASM}))
    assert not preview["issue"] and preview["hash"]
    skill=admin.call("/ai/skills",preview["skill"])
    assert not skill["active"]
    path=f"/ai/skills/{skill['id']}"
    archive=admin.call(path+"/bundle")
    assert admin.call(url,{"archive":archive["archive"]})["skill"]["bundle"]==skill["bundle"]
    skill=admin.call(path,{**skill,"active":True},"PUT")
    offer=admin.call(path+"/publish",{"revision":2})
    card="/ai/market/"+str(offer["id"])
    assert admin.call(card)["skill"]==skill
    args={"code":"installed"+STAMP,"name":"成本复核副本"+STAMP,"digest":offer["digest"]}
    admin.call(card+"/install",{**args,"digest":"old"},want=409)
    installed=admin.call(card+"/install",args)
    assert installed["bundle"]==skill["bundle"] and not installed["active"] and installed["revision"]==1
    admin.call(card,{},"DELETE")
    admin.call(card+"/install",args,want=404)
    passed("多文件 ZIP 预检、越界与未授权扩展拒绝、归档往返、市场校验、停用安装及下架")
    model=next(x for x in admin.call("/ai/models")["items"] if x["provider"]=="local")
    worker=admin.call("/ai/agents",definition("trainer",modelId=model["id"],skillId=skill["id"],sourceId=live(admin)["id"]))
    actual=finish(admin,start(admin,worker,"昨天投放消耗"))
    assert "spend" in actual["answer"]["result"]["total"]
    correction="把昨日广告成本改为昨天投放消耗"
    def propose(client):
        run=start(client,worker,correction)
        from acceptance import wait
        wait(lambda:client.call(f"/ai/runs/{run['id']}")["run"]["state"] in ["succeeded","failed"])
        link=f"/ai/runs/{run['id']}/lesson"
        draft=client.call(link)
        assert draft["example"]=="昨日广告成本" and draft["replacement"]=="昨天投放消耗"
        return client.call(link,{k:draft[k] for k in ("content","example","replacement")})
    proposal=propose(admin)
    decision={"action":"accepted","reason":"统一口径","revision":1}
    admin.call(f"/ai/lessons/{proposal['id']}/decision",decision,want=403)
    admin.call(f"/ai/lessons/{proposal['id']}",{"revision":1},"DELETE")
    grant={"codes":["ai:agent:view","ai:agent:run","ai:agent:teach","ai:run:view","bi:query:execute","bi:ask:execute"],"scope":"department","clearance":"member","agents":[worker["id"]]}
    role=admin.call("/system/roles",definition("author",grant=grant))
    initial,pw=secrets.token_hex(15),secrets.token_hex(15)
    login="author"+STAMP
    admin.call("/users",{"department":"华东运营","login":login,"name":"技能贡献者","roleIds":[role["id"]],"password":initial,"active":True})
    user=Client().login(login,initial)
    user.call("/password",{"old":initial,"new":pw})
    user.login(login,pw)
    proposal=propose(user)
    assert any(x["id"]==proposal["id"] and not x["mine"] for x in admin.call(path+"/lessons"))
    link=f"/ai/lessons/{proposal['id']}"
    user.call(link+"/decision",decision,want=403)
    admin.call(link+"/decision",decision)
    admin.call(link+"/decision",decision,want=409)
    after=finish(user,start(user,worker,"昨日广告成本"))
    assert after["run"]["skillRevision"]==3 and after["answer"]["result"]["scope"]=="华东运营"
    user.call(link,{"revision":2},"DELETE")
    assert admin.call(path+"/versions")[0]["revision"]==4
    user.call(f"/ai/runs/{after['run']['id']}",want=409)
    assert next(x for x in user.call("/ai/lessons") if x["id"]==proposal["id"])["state"]=="revoked"
    passed("受限转换实际问数、本人候选抽取、双人审批、精确改写、部门范围、撤回及历史失效")
if __name__=="__main__":
    check()
