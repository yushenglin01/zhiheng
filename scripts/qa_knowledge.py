"""Local documents, private notes and version-sensitive aggregated reading."""
import base64
import io
import zipfile
from acceptance import Client, STAMP, MODE, passed
from qa import project, settings
from qa_flows import prepare, db
from qa_ai import start, finish, detail

if not __debug__ or MODE != "amd64" or not project(MODE).startswith("zhiheng-qa-") or settings(MODE)["ZH_MODE"]!="demo":
    raise SystemExit("Use a disposable fixture")


def reference(entry):
    return {"id":entry["id"],"revision":entry["revision"]}


def check():
    admin=Client().login()
    regular=Client().login("chen")
    codes=["ai:agent:view","ai:agent:run","ai:agent:memory","ai:run:view",
           "knowledge:document:view","knowledge:document:search","ai:library:curate"]
    user,_=prepare(admin,"reader",codes,"department")
    regular.call("/knowledge/briefs",want=403)
    regular.call("/documents/import-preview",{},want=403)
    admin.call("/documents/import-preview",{"content":base64.b64encode(b"bad type").decode()},want=400)
    buf=io.BytesIO()
    with zipfile.ZipFile(buf,"w",zipfile.ZIP_DEFLATED) as z:
        z.writestr("[Content_Types].xml",'<Types><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>')
        z.writestr("word/document.xml",'<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>费用核对。ROI 先汇总分子。#财务</w:t></w:r><w:del><w:r><w:t>已删除文字</w:t></w:r></w:del></w:p></w:body></w:document>')
    out=admin.call("/documents/import-preview",{"content":base64.b64encode(buf.getvalue()).decode()})
    assert out=={"body":"费用核对。ROI 先汇总分子。#财务"}
    passed("Word 只读正文预览、忽略修订删除文字、错误格式和未授权请求拒绝")

    def add(name,body,dept="华东运营",level="member"):
        return admin.call("/documents",{"title":name+STAMP,"body":body,"department":dept,"level":level})
    left=add("费用明细",out["body"])
    right=add("回款准则","ROI 先汇总分母再相除。#财务","*")
    hidden=add("其他部门","不应展示部门资料","华南运营")
    secret=add("保密","不应展示高级权限资料",level="admin")
    allowed=user.call("/knowledge/briefs/materials?q="+STAMP)
    assert {v["id"] for v in allowed}=={left["id"],right["id"]}
    base={"title":"经营专题","focus":"ROI","materials":[reference(left),reference(right)]}
    root="/knowledge/briefs"
    for forbidden in (hidden,secret):
        user.call(root,{**base,"materials":[reference(left),reference(forbidden)]},want=403)
    user.call(root,{**base,"remote":True},want=403)
    user.call(root,{**base,"materials":[reference(left)]*2},want=400)
    record=user.call(root,base)
    url=root+"/"+str(record["id"])
    admin.call(url,want=404)
    value=user.call(url)
    assert [(x["citation"],x["matched"]) for x in value["readings"]]==[(1,True),(2,True)]
    assert {t["name"] for t in value["topics"]}=={"ROI","财务"}
    for i,row in enumerate(value["readings"]):
        assert row["quote"] in value["items"][i]["content"]
    assert "不应展示" not in str(value)
    assert "先汇总分子" not in db(f"select row_to_json(t) from knowledge_briefs t where id={record['id']};")
    passed("专题多资料摘录、术语关联、原文可核验、跨部门及密级过滤、管理员无权访问他人专题")

    admin.call(f"/documents/{left['id']}",{"title":left["title"],"revision":1,"body":"ROI 已按新口径修订。","department":"华东运营","level":"member"},"PUT")
    user.call(url,want=409)
    new=user.call(url+"/refresh",{"revision":1})
    assert "新口径" in str(user.call(url)) and "先汇总分子" not in str(user.call(url))
    user.call(url+"/refresh",{"revision":1},want=409)
    admin.call(f"/documents/{right['id']}",{"revision":1},"DELETE")
    user.call(url,want=403)
    user.call(url+"/refresh",{"revision":new["revision"]},want=403)
    user.call(url,{"revision":new["revision"]},"DELETE")
    assert not user.call(root)
    passed("变更后须更新引用、拒绝陈旧刷新、来源删除后禁止读取")

    bot=next(v for v in user.call("/ai/agents")["items"] if v["code"]=="librarian")
    path=f"/ai/agents/{bot['id']}/memory"
    listing=path+"?skillId="+str(bot["skillId"])
    payload={"skillId":bot["skillId"],"kind":"question","body":"ROI 计算口径","days":7,"pinned":True}
    regular.call(listing,want=403)
    user.call(path,{**payload,"kind":"preference"},want=400)
    note=user.call(path,payload)
    listed=user.call(listing)
    assert len(listed)==1 and listed[0]==note, [k for k in note if not listed or note[k]!=listed[0][k]]
    assert not admin.call(listing)
    updated=user.call(path,{**payload,**reference(note),"body":"更改问题","days":-1})
    assert updated['expiresAt']==note['expiresAt'] and user.call(listing)==[updated]
    note=updated
    user.call(path,{**payload,**reference(note),"revision":99},want=409)
    start(user,bot,"ROI",403,memories=[reference(note)])
    run=start(user,bot,"新口径")
    assert finish(user,run)["answer"]["evidence"]["items"][0]["title"]==left["title"]
    admin.call(f"/documents/{left['id']}",{"revision":2},"DELETE")
    detail(user,run,403)
    db(f"update ai_memories set expires_at=now()-interval '1 minute' where id={note['id']} and owner_id={user.user['id']};")
    assert not user.call(listing)
    term="CZ-"+str(int(STAMP.encode().hex(),16)%1000000000)
    partner=Client().login("zhou")
    regular.call("/knowledge/glossary",want=403)
    vocab=admin.call("/knowledge/glossary")
    admin.call("/knowledge/glossary",{"id":vocab["id"],"groups":[["重复","重复"]]},"PUT",400)
    vocab=admin.call("/knowledge/glossary",{"id":vocab["id"],"groups":vocab["groups"]},"PUT")
    sheet=add("出差办法",term+" 差旅报销规定，消费凭证应当完整。")
    match=next(v for v in user.call("/search",{"query":"出差报账"})["items"] if v["id"]==str(sheet["id"]))
    assert match["match"]=="synonym" and match["page"]==1 and match["paragraph"]==1
    assert user.call("/search",{"query":term})["items"][0]["id"]==match["id"]
    route=f"/documents/{sheet['id']}/page?revision=1&page=1"
    assert term in user.call(route)["body"]
    partner.call(route,want=404)
    admin.call(f"/documents/{sheet['id']}",{"revision":1},"DELETE")
    user.call(route,want=404)
    assert not user.call("/search",{"query":term})["items"]
    passed("本地稀疏向量与全文检索、企业词表、精确编号、原文定位、跨部门拒绝及撤回")
    passed("常用问题隔离、禁止知识技能注入偏好、过期过滤、删除来源后历史不可读")


if __name__=="__main__":
    check()
