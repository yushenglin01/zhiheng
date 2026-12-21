"""Only run against the isolated database."""
from acceptance import Client, MODE, STAMP, passed, wait
from qa import project, settings
import secrets
from qa_flows import prepare, db

if not __debug__ or MODE!="amd64" or not project(MODE).startswith("zhiheng-qa-") or settings(MODE)["ZH_MODE"]!="demo":
    raise SystemExit("Use a disposable fixture")


def check():
    admin=Client().login()
    user,_=prepare(admin,"wiki",["knowledge:document:view","knowledge:document:search","ai:library:curate"],"department")
    root="/knowledge/wiki"
    Client().login("chen").call(root,want=403)
    def add(name,body,dept="华东运营"):
        return admin.call("/documents",{"title":name+STAMP,"body":body,"department":dept,"level":"member"})
    a=add("费用明细","[[投放]]依赖[[财务]]。禁止跨期确认。审批后入账。")
    b=add("回款准则","ROI 定义为实际收入比成本。#财务 以 30 天为准。","*")
    c=add("其他部门","不应展示部门资料","华南运营")
    def ref(v):return {k:v[k] for k in ["id","revision"]}
    body={"title":"财务手册","focus":"财务","materials":[ref(a),ref(b)],"autoRefresh":True}
    user.call(root,{**body,"materials":[ref(c)]},want=403)
    user.call(root,{**body,"materials":[ref(a),ref(a)]},want=400)
    v=user.call(root,body)
    url=root+"/"+str(v["id"])
    admin.call(url,want=404)
    idx=user.call(url)["index"]
    assert len([p for p in idx["pages"] if p["kind"]=="template"])==7
    assert any(edge["from"]=="term/投放" and edge["to"]=="term/财务" and edge["label"]=="依赖" for edge in idx["edges"])
    assert "不应展示" not in str(idx)
    note={"revision":1,"key":"overview","note":"回顾 [[ROI]] 和 [[不存在]] [2]"}
    user.call(url+"/note",{**note,"note":"[3]"},want=400)
    user.call(url+"/note",note)
    user.call(url+"/note",note,want=409)
    u=user.call(url)
    assert u["index"]["pages"][0]["broken"]==["不存在"] and "term/roi" in u["index"]["pages"][0]["links"]
    assert len(u["history"])==2
    user.call(url+"/dispatch",{"key":"overview","revision":2,"mode":"draft","base":"east"},want=403)
    passed("Wiki 七类提取页、词条图、引用方向、权限及私人批注冲突")
    admin.call(f"/documents/{a['id']}",{**{k:a[k] for k in ["title","revision","department","level"]},"body":"新版本财务口径。"},"PUT")
    user.call(url,want=409)
    db(f"UPDATE wiki_books SET indexed_at=now()-interval '2 minutes' WHERE id={v['id']};")
    def changed():
        return user.call(root)["items"][0]["revision"]==3
    wait(changed,limit=30)
    after=user.call(url)
    assert "新版本财务口径" in str(after) and "禁止跨期" not in str(after) and "不存在" not in str(after)
    assert after["history"][0]["action"]=="automatic"
    admin.call(f"/documents/{b['id']}",{"revision":1},"DELETE")
    user.call(url,want=403)
    user.call(url+"/refresh",{"revision":3},want=403)
    user.call(url,{"revision":3},"DELETE")
    assert not user.call(root)["items"]
    passed("Wiki 检测来源修订、后台更新，旧批注隔离与来源撤回")

    shared_check(admin,root)

def shared_check(admin,root):
    codes=["knowledge:document:view","knowledge:document:search","ai:library:curate","ai:library:collaborate","ai:agent:view","ai:agent:run"]
    a,_=prepare(admin,"wiki_east",codes,"department")
    role=admin.call("/system/roles",{"code":"wiki_south"+STAMP,"name":"共建"+STAMP,"active":True,"grant":{"scope":"department","clearance":"member","codes":codes}})
    old,new=secrets.token_hex(16),secrets.token_hex(17)
    login="wiki.south"+STAMP
    uid=admin.call("/users",{"login":login,"name":"南区编辑","department":"华南运营","roleIds":[role["id"]],"password":old,"active":True})["id"]
    b=Client().login(login,old)
    b.call("/password",{"old":old,"new":new})
    b.login(login,new)
    bot=next(row for row in a.call("/ai/agents")["items"] if row["code"]=="librarian")
    doc=admin.call("/documents",{"title":"共建来源"+STAMP,"body":"风险提示。先提交，再审批。单位为元。","department":"*","level":"member"})
    book=admin.call(root,{"title":"共同管理"+STAMP,"focus":"费用","materials":[{"id":doc["id"],"revision":1}],"autoRefresh":False})
    url=root+"/"+str(book["id"])
    admin.call(url+"/note",{"revision":1,"key":"procedure","note":"本人草稿不可见"})
    a.call(url+"/team",want=403)
    a.call(url+"/sharing",want=403)
    grants=[{"department":"华东运营","rights":{"read":["procedure"],"write":["procedure"],"delete":[]}},
        {"subjectId":uid,"rights":{"read":["glossary","procedure"],"write":["glossary"],"delete":["procedure"]}},
        {"subjectId":a.user["id"],"agentId":bot["id"],"rights":{"read":["risk"],"write":[],"delete":[]}}]
    def share(members,rev):
        return admin.call(url+"/sharing",{"revision":rev,"members":members},"PUT")
    fresh=share(grants,2)
    assert any(x["id"]==book["id"] for x in a.call(root+"/team"))
    scoped=a.call(url+f"/team?agentId={bot['id']}")
    assert [p["key"] for p in scoped["pages"]]==["risk"]
    b.call(url+f"/team?agentId={bot['id']}",want=403)
    data=a.call(url+"/team")
    assert "本人草稿不可见" not in str(data) and [p["key"] for p in data["pages"]]==["procedure"]
    change={"revision":fresh["revision"],"category":"procedure","title":"内控","body":"核对审批"}
    b.call(url+"/team",change,want=403)
    a.call(url+"/team",{**change,"category":"glossary"},want=403)
    made=a.call(url+"/team",change)
    b.call(url+"/team",{**change,"category":"glossary"},want=409)
    later=b.call(url+"/team")
    assert "核对审批" in str(later)
    remove={"revision":later["book"]["revision"],"category":"procedure","articleId":made["id"],"version":1}
    a.call(url+"/team",remove,"DELETE",403)
    b.call(url+"/team",remove,"DELETE")
    sent=b.call(url+"/team",{**change,"revision":remove["revision"]+1,"category":"glossary","body":"只有授权范围可见"})
    assert "只有授权范围可见" not in str(a.call(url+"/team"))
    rev=b.call(url+"/team")["book"]["revision"]
    share([],rev)
    a.call(url+"/team",want=403)
    b.call(url+"/team",{**change,"revision":rev,"articleId":sent["id"],"version":1,"category":"glossary"},want=403)
    assert all(x["id"]!=book["id"] for x in b.call(root+"/team"))
    admin.call(url,{"revision":rev+1},"DELETE")
    admin.call(f"/documents/{doc['id']}",{"revision":1},"DELETE")
    passed("共建 Wiki 两个部门、员工限权、按页面类型读写删除、私人批注隔离、并发冲突、撤权后旧链接与修改拒绝")

if __name__=="__main__":
    check()
