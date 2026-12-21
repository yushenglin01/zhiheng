"""Skill asset roundtrip and reversible curation on synthetic data only."""
import base64
import io
import zipfile
from urllib.parse import quote
from acceptance import STAMP
from qa_ai import definition

def verify(admin, member, pack):
    from qa_flows import prepare,passed
    root="/ai/skill-lab"
    member.call(root,want=403)
    submit,_=prepare(admin,"propose",["ai:skill:view","ai:skill:suggest"],"department")
    manifest=f"---\nname: pack{STAMP}\ntitle: 技能目录{STAMP}\nkind: chat\ndescription: 测试\n---\n输出摘要。\n"
    asset="references/财务/借款/说明.pdf"
    pdf=b"%PDF-1.7\n1 0 obj\n<< /Type /Catalog >>\nendobj\n%%EOF"
    files={"demo/SKILL.md":manifest,"demo/"+asset:pdf,"demo/templates/年度/模板.md":"列明口径"}
    inspect="/ai/skills/bundle"
    for name,body in [("demo/templates/年度/附件.pdf",pdf),("demo/references/../越界.pdf",pdf),("demo/references/无效.pdf",b"123"),("demo/references/动态图.pdf",b"%PDF-1.4 /OpenAction %%EOF")]:
        admin.call(inspect,pack({**files,name:body}),want=400)
    pre=admin.call(inspect,pack(files))["skill"]
    admin.call("/ai/skills",{**pre,"active":True},want=400)
    skill=admin.call("/ai/skills",pre)
    addr="/ai/skills/"+str(skill["id"])
    item=skill["bundle"]["assets"][asset]
    assert "data" not in item and item["size"]==len(pdf)
    url="/ai/skill-assets/"+item["ref"]+"?path="+quote(asset)
    assert base64.b64decode(admin.call(url)["data"])==pdf
    member.call(url,want=403)
    archive=admin.call(addr+"/bundle")["archive"]
    with zipfile.ZipFile(io.BytesIO(base64.b64decode(archive))) as z:
        assert z.read(asset)==pdf and z.read("templates/年度/模板.md").decode()=="列明口径"
    passed("多级目录、PDF 下载及原包往返、伪造内容或主动内容拒绝")
    lock=root+"/"+str(skill["id"])+"/lock"
    admin.call(lock,{"lock":True,"reason":"复核","revision":1},"PUT")
    admin.call(addr,{**skill,"active":True},"PUT",409)
    admin.call(addr,{"revision":1},"DELETE",409)
    propose=root+"/suggestions"
    suggestion=submit.call(propose,{"skillId":skill["id"],"base":1,"consent":True,"name":"准则","body":"依次说明引用与计算依据。"})
    review=propose+"/"+str(suggestion["id"])
    accept={"accept":True,"reason":"同意"}
    submit.call(review,accept,want=403)
    admin.call(review,accept,want=409)
    entry=next(x for x in admin.call(root)["locks"] if x["skillId"]==skill["id"])
    admin.call(lock,{"revision":1,"reason":"复核完成","since":entry["createdAt"]},"PUT")
    assert admin.call(review,accept)["id"]==skill["id"]
    admin.call(review,accept,want=409)
    proposal=submit.call(propose,{"consent":True,"name":"候选"+STAMP,"body":"列明对比依据，先给结论。"})
    new=admin.call(propose+"/"+str(proposal["id"]),{**accept,"code":"derived"+STAMP})
    def current(s):
        return next((x for x in admin.call("/ai/skills") if x["id"]==s["id"]),None)
    assert not current(new)["active"]
    passed("技能治理锁、更新与删除拦截、异人审核、候选落为停用版本")
    def plan(payload):
        preview=admin.call(root+"/preview",{"selection":payload})
        assert not preview["blockers"],preview["blockers"]
        return {"selection":payload,"token":preview["token"]}
    def apply(body):return admin.call(root+"/apply",body)
    body=plan({"ids":[skill["id"]],"target":new["id"]})
    admin.call(root+"/apply",{**body,"token":"stale"},want=409)
    batch=apply(body)
    assert not current(skill) and "计算依据" in current(new)["prompt"] and current(new)["bundle"]["assets"][asset]["ref"]==item["ref"]
    plan_restore=plan({"restore":batch["id"]})
    apply(plan_restore)
    assert current(skill)["revision"]==4 and "计算依据" not in current(new)["prompt"]
    admin.call(root+"/apply",plan_restore,want=409)
    archive=apply(plan({"ids":[skill["id"],new["id"]]}))
    assert not current(skill) and not current(new)
    apply(plan({"restore":archive["id"]}))
    assert current(skill) and current(new)
    passed("按使用预演、合并附件和指令、变更前快照、整批恢复与过期令牌拒绝")
