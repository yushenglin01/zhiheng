"""Bearer scope isolation and revocation in the synthetic QA project only."""
import secrets
from acceptance import Client, live, plan, wait, passed
from qa_flows import prepare, db
from qa_spaces import ensure, in_space

def issue(c,scopes,sources=None,agents=None,want=200,**extra):
    payload={"name":"部门系统","scopes":scopes,"sourceIds":sources or [],"agentIds":agents or [],"days":7,**extra}
    return c.call("/developer/tokens",payload,want=want)

def headers(entry):
    return {"Authorization":"Bearer "+entry["token"],"Cookie":"","X-CSRF-Token":""}

def run():
    a=Client().login()
    c,revoke=prepare(a,"robotpat",["ai:developer:view","ai:developer:issue","ai:agent:view","ai:agent:run","bi:query:execute","bi:ask:execute","knowledge:document:view","knowledge:document:search"],"department")
    split,_=prepare(a,"splitpat",["ai:developer:view","ai:developer:issue"],"department",["bi:query:execute"])
    c.call("/openapi.json",want=403)
    doc=a.call("/openapi.json")
    assert doc["openapi"]=="3.1.0" and doc["x-interactive"] and len(doc["paths"])==6
    assert not any(path.startswith(("/system","/users","/login")) for path in doc["paths"])
    assert all("operationId" in action and "200" in action["responses"] for path in doc["paths"].values() for action in path.values())
    sid=live(a)["id"]
    q=plan(sid,["spend"])
    assert split.call("/developer")["options"]["scopes"]==[]
    issue(split,["query"],[sid],want=403)
    Client().login("chen").call("/developer",want=403)
    c.call("/developer/hooks",{},want=403)
    a.call("/developer/hooks",{"alias":"unknown","topics":["agent.finished"]},want=403)
    issue(c,["query"],want=400)
    issue(c,["query"],[sid],want=400,days=91)
    issue(c,["query"],[999999],want=403)
    issue(c,["agent"],agents=[999999],want=403)
    issue(c,["event"],want=403)
    entry=issue(c,["query"],[sid])
    head=headers(entry)
    t=entry["item"]
    assert entry["token"].startswith("zhp_") and entry["token"] not in str(c.call("/developer"))
    assert db(f"select length(digest) from dev_tokens where id={t['id']}")=="64"
    assert c.call("/query",q,headers=head)["total"]==c.call("/query",q)["total"]
    assert c.call("/developer")["tokens"][0]["lastUsedAt"]
    c.call("/query",q,headers={"Authorization":head["Authorization"]},want=401)
    for path,p in [("/query",{**q,"export":True}),("/query",{**q,"sourceId":sid+1}),("/ask",{}),("/developer",None),("/system/roles",None),("/ai/agents",None),("/me",None),("/logout",{}),("/sources",None)]:
        c.call(path,p,headers=head,want=403)
    a.call(f"/developer/tokens/{t['id']}",{},"DELETE",404)
    c.call(f"/developer/tokens/{t['id']}",{},"DELETE")
    c.call("/query",q,headers=head,want=401)
    passed("同一角色授权、令牌仅显示一次、行权限与导出隔离、冲突身份拒绝和本人撤销")
    agent=next(x for x in c.call("/ai/agents")["items"] if x["code"]=="analyst")
    path=f"/ai/agents/{agent['id']}/run"
    limited=headers(issue(c,["agent"],agents=[agent["id"]]))
    body={"key":secrets.token_hex(16),"question":"昨天投放消耗","sourceId":sid,"skillId":agent["skillId"]}
    c.call(path,body,headers=limited,want=403)
    head=headers(issue(c,["agent","ask"],[sid],[agent["id"]]))
    other=headers(issue(c,["agent","ask"],[sid],[agent["id"]]))
    c.call("/ask",{**{"sourceId":sid,"question":"昨天投放消耗"},"conversationId":1},headers=head,want=403)
    for prop in ["threadId","quoteId","previousId","overrideId","replaceId"]:
        c.call(path,{**body,prop:1},headers=head,want=403)
    row=c.call(path,body,headers=head)
    assert not row.get("threadId") and c.call(path,body,headers=head)["id"]==row["id"]
    c.call(path,body,headers=other,want=409)
    c.call(path,body,want=409)
    check="/ai/runs/"+str(row["id"])
    c.call(check,headers=other,want=403)
    def task():
        out=c.call(check,headers=head)
        assert out["run"]["state"] in ["queued","running","succeeded"],out["run"]
        return out.get("answer")
    assert wait(task)["result"]["scope"]=="华东运营"
    passed("数字员工、问数范围、会话隔离和令牌内幂等，相同用户的第二枚令牌不能读取结果")
    test=issue(c,["search"])
    assert "items" in c.call("/search",{"query":"ROI"},headers=headers(test))
    db(f"update dev_tokens set expires_at=now()-interval '1 minute' where id={test['item']['id']}")
    c.call("/search",{"query":"ROI"},headers=headers(test),want=401)
    ws=in_space(a,ensure(a,"测试空间甲"))
    scoped=issue(ws,["search"])
    ws.call("/search",{"query":"ROI"},headers=headers(scoped))
    a.call("/search",{"query":"ROI"},headers=headers(scoped),want=401)
    ws.call("/developer/tokens/"+str(scoped["item"]["id"]),{},"DELETE")
    revoke()
    c.call(check,headers=head,want=401)
    passed("过期、工作空间错配、收回员工授权后拒绝访问")
if __name__=="__main__":run()
