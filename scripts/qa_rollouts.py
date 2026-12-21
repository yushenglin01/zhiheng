"""Per-workspace rollouts restrict existing privileges and never grant access."""
import secrets
from acceptance import passed, wait


def verify(admin, user, employee, skill, db):
    root = "/ai/rollouts"
    uid, aid = user.call("/me")["user"]["id"], admin.call("/me")["user"]["id"]
    catalog = {f["code"]: f for f in admin.call(root)}
    assert set(catalog) == {"wikiJobs", "chatCreation", "designAssistant"}
    assert all(f["mode"] == "all" and f["revision"] == 1 for f in catalog.values())
    user.call(root, want=403)
    user.call(root + "/wikiJobs", {"mode":"off","revision":1},"PUT",403)

    def update(code, mode, users=(), books=(), want=200, revision=None):
        rev = catalog[code]["revision"]
        body = dict(mode=mode,userIds=users,bookIds=books,revision=revision or rev)
        item = admin.call(root + "/" + code,body,"PUT",want)
        if want == 200:
            assert item["mode"] == mode and item["revision"] == rev+1
            catalog[code] = item

    for invalid in ([], [0], [-1], [uid,uid], [9007199254740991], list(range(1,202))):
        update("chatCreation","selected",invalid,want=400)
    update("chatCreation","selected",books=[1],want=400)
    update("chatCreation","off",[uid],want=400)
    update("chatCreation","selected",[aid])
    update("chatCreation","all",revision=1,want=409)
    assert user.call("/access")["features"] == {"chatCreation":False,"designAssistant":True}
    user.call(f"/ai/agents/{employee['id']}/run",{
        "skillId":skill["id"],"question":"回顾联调 生成封面","key":secrets.token_hex(18),
        "creation":{"provider":"image","confirm":True}},want=403)
    update("chatCreation","selected",[uid])
    assert user.call("/access")["features"]["chatCreation"]
    assert not admin.call("/access")["features"]["chatCreation"]
    update("chatCreation","all")
    update("designAssistant","off")
    admin.call("/ai/content/write",{"operation":"template"},want=403)
    admin.call("/ai/content/templates")
    update("designAssistant","all")

    doc=admin.call("/documents",{"title":"试用手册","body":"功能采用分批试用。","department":"华东运营","level":"member"})
    wiki="/knowledge/wiki"
    def make(name):
        b=admin.call(wiki,{"title":name,"focus":"试用","materials":[{"id":doc["id"],"revision":1}]})
        return wiki+"/"+str(b["id"]),b["id"]
    a,first=make("试用甲库")
    b,second=make("试用乙库")
    def read(path):
        return admin.call(path+"/studio")
    def submit(path,want):
        return admin.call(path+"/studio/jobs",{"revision":read(path)["book"]["revision"],"kind":"rebuild"},want=want)
    update("wikiJobs","selected",books=[first])
    assert read(a)["jobsEnabled"] and not read(b)["jobsEnabled"]
    user.call(a+"/studio",want=403)
    submit(b,403)
    job=submit(a,200)
    wait(lambda:any(j["id"]==job["id"] and j["state"]=="succeeded" for j in read(a)["jobs"]))
    update("wikiJobs","off")
    assert read(a)["jobs"][0]["state"]=="succeeded"
    submit(a,403)
    update("wikiJobs","selected",users=[aid],books=[second])
    assert read(a)["jobsEnabled"] and read(b)["jobsEnabled"]
    update("wikiJobs","all")
    for path in (a,b):
        admin.call(path,{"revision":read(path)["book"]["revision"]},"DELETE")
    admin.call("/documents/"+str(doc["id"]),{"revision":1},"DELETE")
    assert int(db("select count(*) from events where action='feature.rollout'"))==9
    passed("灰度按账号或知识库选择、版本冲突、服务端拒绝、历史保留、恢复开放及审计")
