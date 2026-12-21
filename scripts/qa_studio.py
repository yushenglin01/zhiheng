"""Per-library source authorization and deterministic synthetic knowledge pipeline."""
import json, secrets
from acceptance import wait, passed

def verify(admin, Client, chat, skill, sql):
    skill_drafts(admin,chat,sql)
    material={"title":"汇算说明","department":"华东运营","level":"member","body":"[[ZH]] 年度汇算需由财务核准。"}
    doc=admin.call("/documents",material)
    root="/knowledge/wiki"
    b=admin.call(root,{"title":"财务专题","focus":"年度汇算","materials":[{"id":doc["id"],"revision":1}]})
    path=root+"/"+str(b["id"])
    lab=path+"/studio"
    def read():return admin.call(lab)
    def action(url,body,method="POST",want=200):
        return admin.call(lab+url,{"revision":read()["book"]["revision"],**body},method,want)
    def run(kind,q="",state="succeeded"):
        item=action("/jobs",{"kind":kind,"question":q})
        result=admin.call(lab+"/jobs/"+str(item["id"]),headers={"Accept":"text/event-stream"},raw=True)
        frames=[json.loads(s[6:]) for s in result.decode().splitlines() if s.startswith("data: ")]
        assert frames and frames[-1]["state"]==state,frames[-1] if frames else "missing events"
        return frames[-1]
    rec=read()["plan"]["recipe"]
    rec.update(agentId=chat["id"],skillId=skill["id"],daily=True,hour=3,
        templates=[{"name":"财务摘要","scope":"collection","category":"figures","prompt":"年度汇算"}],
        entities=[{"kind":"系统","name":"知衡","aliases":["ZH"]}])
    action("",{"recipe":rec},"PUT",400)
    action("",{"recipe":rec,"consent":True},"PUT")
    run("process")
    v=read()
    assert v["chunks"]==1 and v["entities"][0]["name"]=="知衡" and v["plan"]["nextAt"]
    assert v["articles"][0]["body"]=="汇算须核准" and v["articles"][0]["needsReview"]
    assert "汇算须核准" not in str(admin.call(path+"/team"))
    run("process")
    v=read()
    assert v["reused"]==1 and v["articles"][0]["body"]=="已合并的汇算摘要"
    def page(row,op,**kw):return action("/pages",{"action":op,"id":row["id"],"version":row["revision"],**kw})
    page(v["articles"][0],"edit",title="财务摘要",body="人工核验稿")
    run("process")
    assert read()["articles"][0]["body"]=="人工核验稿"
    passed("专题模型分流、跨文档模板、增量抽取、证据核验、自动合并和人工正文保护")
    def shared(title,body):
        return admin.call(path+"/team",{"revision":read()["book"]["revision"],"category":"risk","title":title,"body":body})
    shared("政策","依据正文")
    shared("解释","见 [[政策]] 与 [[过期规定]]")
    def by(name):return next(x for x in read()["articles"] if x["title"]==name and not x["archived"])
    page(by("政策"),"rename",title="新政策")
    assert "[[新政策]]" in by("解释")["body"] and by("解释")["needsReview"]
    action("/pages",{"action":"repair","changes":{"过期规定":"新政策"}})
    assert not read()["broken"]
    shared("新政策","第二项依据")
    assert page(by("新政策"),"merge")["merged"]==1
    assert "第二项依据" in by("新政策")["body"]
    page(by("解释"),"archive")
    assert "解释" not in [x["title"] for x in admin.call(path+"/team")["articles"]]
    page(next(x for x in read()["articles"] if x["title"]=="解释"),"restore")
    page(by("解释"),"review")
    assert not by("解释")["needsReview"]
    passed("知识页改名修链、依赖标记、批量修复、同名页合并与归档恢复")
    run("research","年度汇算")
    assert "result" not in run("research","年度汇算无效证据","failed")
    api="/library/v1/"+str(b["id"])+"/"
    def issue(scopes):
        return action("/keys",{"name":"单库调用","days":1,"scopes":scopes})["token"]
    raw=issue(["search","source","graph","changes","research"])
    def request(s,payload=None,want=200,token=raw,root=api):
        return Client().call(root+s,payload,want=want,headers={"Authorization":"Bearer "+token})
    assert raw not in str(read())
    hits=request("search?q=%E6%B1%87%E7%AE%97")
    assert hits["items"][0]["documentId"]==doc["id"]
    assert request("source?chunk=1&version="+hits["version"])["revision"]==1
    assert request("graph?hops=2")["edges"] and request("changes?after=1")["after"]>1
    request("source?chunk=1&version=wrong",want=409)
    request("changes",want=401,root="/library/v1/"+str(b["id"]+1)+"/")
    other=issue(["changes"])
    request("graph",want=403,token=other)
    job=request("research",{"question":"年度汇算"})
    def report():
        res=request("research/"+str(job["id"]))
        return res if res["state"] not in ["queued","running"] else None
    assert wait(report)["result"]["evidence"][0]["quote"]=="年度汇算"
    action("/keys",{"revoke":next(t["id"] for t in read()["keys"] if raw.startswith(t["prefix"]))})
    request("changes",want=401)
    passed("独立研究与进度流、按库按用途授权、搜索和图谱、版本溯源、撤销、拒绝虚构引文")
    rule=admin.call("/ai/triggers",{"name":"夜间加工","enabled":True,"pattern":"cron","spec":{"target":"pipeline","targetId":b["id"],"filter":{"zone":"Asia/Shanghai","expression":"0 1 1 1 *","rate":5,"cooldown":0}}})
    cron="/ai/triggers/"+str(rule["id"])
    assert {"wiki","cron"}.issubset({x["kind"] for x in admin.call("/ai/schedules")["plans"]})
    admin.call(cron+"/run",{"revision":rule["revision"],"key":"start_studio_manual_1"})
    wait(lambda: any(x["origin"]=="cron" and x["state"]=="succeeded" for x in read()["jobs"]))
    admin.call(cron,{"revision":rule["revision"]},"DELETE")
    passed("集中计划手动派发整库加工，模板绑定与在途读取")
    sql("UPDATE wiki_recipes SET next_at=now()-interval '1 minute' WHERE book_id="+str(b["id"]))
    def automated(kind):
        return next((j for j in read()["jobs"] if j["origin"]==kind and j["state"]=="succeeded"),None)
    wait(lambda: automated("daily"),limit=25)
    rec["auto"]=True
    action("",{"recipe":rec,"consent":True},"PUT")
    first=wait(lambda: automated("arrival"),limit=25)
    rev=read()["book"]["revision"]
    admin.call("/documents/"+str(doc["id"]),{**material,"revision":1,"body":"年度汇算已改版，人工复核。"},"PUT")
    admin.call(lab,want=409)
    request("changes",want=403,token=other)
    admin.call(path+"/refresh",{"revision":rev})
    wait(lambda: (automated("arrival") or {}).get("id",0)>first["id"],limit=25)
    v=read()
    assert v["stale"]>=2 and "人工核验稿" not in str(v)
    admin.call(path,{"revision":v["book"]["revision"]},"DELETE")
    admin.call("/documents/"+str(doc["id"]),{"revision":2},"DELETE")
    passed("离线定时任务、资料更新自动加工、依赖待复核、历史授权与旧稿隔离")

def skill_drafts(admin, chat, sql):
    def run(text,**fields):
        d=admin.call("/ai/agents/"+str(chat["id"])+"/run",{"key":secrets.token_hex(14),"question":text,**fields})
        def done():
            x=admin.call("/ai/runs/"+str(d["id"]))["run"]
            return x if x["state"] not in ("running","queued") else None
        result=wait(done)
        assert result["state"]=="succeeded",result["state"]
        return result
    one=run("生成简报")
    run("继续完善",previousId=one["id"],threadId=one["threadId"])
    run("生成简报")
    sql("UPDATE ai_runs SET created_at=created_at-interval '1 day' WHERE id="+str(one["id"]))
    url="/ai/skill-lab"
    sources=admin.call(url+"/sources")
    source=next(x for x in sources if x["source"]=="thread" and x["count"]==2)
    repeated=next(x for x in sources if x["source"]=="repeat" and x["days"]==2)
    p={"fingerprint":source["fingerprint"],"consent":True}
    admin.call(url+"/draft",{**p,"consent":False},want=403)
    assert "继续完善" in admin.call(url+"/draft",p)["prompt"]
    assert "汇总助理"==admin.call(url+"/draft",{**p,"model":True})["name"]
    assert "生成简报" in admin.call(url+"/draft",{**p,"fingerprint":repeated["fingerprint"]})["prompt"]
    sql("UPDATE ai_threads SET state='trash' WHERE id="+str(one["threadId"]))
    admin.call(url+"/draft",p,want=409)
    passed("完整成功对话与跨日聚类提炼、明确授权、模型返回验证和来源失效拒绝")
